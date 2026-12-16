// Package agent runs a tool-calling loop: Claude decides which tools to call,
// the agent runs those calls on an MCP server and sends the results back,
// until Claude has a final answer.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// DefaultModel is the Claude model the agent uses unless told otherwise.
const DefaultModel = "claude-opus-5-5"

const systemPrompt = `You are a cooking assistant with tools for a recipe catalog and USDA nutrition data.
Use the tools for facts: recipe details, nutrition numbers and shopping lists come from tool results, never from memory.
When you recommend catalog recipes, name them and give their ids.
If a tool reports unmatched ingredients or an incomplete total, tell the user what was left out.
Keep answers short and practical.`

// Options configures an Agent.
type Options struct {
	Model    string // default DefaultModel
	Effort   string // "low", "medium", "high", "xhigh" or "max"; default "medium"
	MaxTurns int    // model calls allowed per question; default 12

	// OnToolCall, if set, is called before and after every tool call, for logging.
	OnToolCall func(ToolEvent)
}

// ToolEvent describes one tool call.
type ToolEvent struct {
	Name     string
	Input    json.RawMessage
	Done     bool // false before the call, true after
	IsError  bool
	Duration time.Duration
}

// Agent answers questions with Claude and the tools of one MCP session.
// It keeps the conversation, so follow-up questions have context.
// An Agent is not safe for concurrent use.
type Agent struct {
	client  anthropic.Client
	session *mcp.ClientSession
	opts    Options
	tools   []anthropic.BetaToolUnionParam
	history []anthropic.BetaMessageParam
}

// ErrTooManyTurns is returned when Claude keeps calling tools past Options.MaxTurns.
var ErrTooManyTurns = errors.New("agent: stopped after too many tool-calling turns")

// RefusalError is returned when Claude declines to answer.
type RefusalError struct{ Category, Explanation string }

func (e *RefusalError) Error() string {
	return fmt.Sprintf("agent: the model declined (%s): %s", e.Category, e.Explanation)
}

// New lists the session's tools and returns an Agent that offers them to Claude.
func New(ctx context.Context, client anthropic.Client, session *mcp.ClientSession, opts Options) (*Agent, error) {
	if opts.Model == "" {
		opts.Model = DefaultModel
	}
	if opts.Effort == "" {
		opts.Effort = "medium"
	}
	if opts.MaxTurns <= 0 {
		opts.MaxTurns = 12
	}
	res, err := session.ListTools(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("agent: list MCP tools: %w", err)
	}
	tools := make([]anthropic.BetaToolUnionParam, 0, len(res.Tools))
	for _, t := range res.Tools {
		p, err := toolParam(t)
		if err != nil {
			return nil, fmt.Errorf("agent: tool %s: %w", t.Name, err)
		}
		tools = append(tools, anthropic.BetaToolUnionParam{OfTool: p})
	}
	return &Agent{client: client, session: session, opts: opts, tools: tools}, nil
}

// toolParam converts an MCP tool definition into a Claude tool definition.
// The JSON Schema passes through as is.
func toolParam(t *mcp.Tool) (*anthropic.BetaToolParam, error) {
	raw, err := json.Marshal(t.InputSchema)
	if err != nil {
		return nil, err
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, err
	}
	in := anthropic.BetaToolInputSchemaParam{Properties: schema["properties"], ExtraFields: map[string]any{}}
	if req, ok := schema["required"].([]any); ok {
		for _, r := range req {
			if s, ok := r.(string); ok {
				in.Required = append(in.Required, s)
			}
		}
	}
	for k, v := range schema {
		switch k {
		case "type", "properties", "required", "$schema", "$id":
		default:
			in.ExtraFields[k] = v
		}
	}
	return &anthropic.BetaToolParam{
		Name:        t.Name,
		Description: anthropic.String(t.Description),
		InputSchema: in,
	}, nil
}

// Ask sends one user message and runs the tool loop until Claude answers.
// If it fails, the conversation is rolled back to where it was before the
// call, so the agent stays usable.
func (a *Agent) Ask(ctx context.Context, question string) (string, error) {
	mark := len(a.history)
	answer, err := a.ask(ctx, question)
	if err != nil {
		a.history = a.history[:mark]
	}
	return answer, err
}

func (a *Agent) ask(ctx context.Context, question string) (string, error) {
	a.history = append(a.history, anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(question)))
	for turn := 0; turn < a.opts.MaxTurns; turn++ {
		resp, err := a.client.Beta.Messages.New(ctx, a.params())
		if err != nil {
			return "", fmt.Errorf("agent: Messages API: %w", err)
		}
		// Keep the whole response, thinking blocks included: they must go
		// back unchanged on the next request.
		a.history = append(a.history, resp.ToParam())

		switch resp.StopReason {
		case anthropic.BetaStopReasonToolUse:
			results := a.runTools(ctx, resp.Content)
			a.history = append(a.history, anthropic.NewBetaUserMessage(results...))
		case anthropic.BetaStopReasonPauseTurn:
			// The API paused a long turn; sending the history again resumes it.
		case anthropic.BetaStopReasonRefusal:
			return "", &RefusalError{Category: string(resp.StopDetails.Category), Explanation: resp.StopDetails.Explanation}
		case anthropic.BetaStopReasonMaxTokens:
			return text(resp), fmt.Errorf("agent: the answer hit the %d-token limit and is cut off", maxTokens)
		default:
			return text(resp), nil
		}
	}
	return "", ErrTooManyTurns
}

const maxTokens = 16000

func (a *Agent) params() anthropic.BetaMessageNewParams {
	return anthropic.BetaMessageNewParams{
		Model:     a.opts.Model,
		MaxTokens: maxTokens,
		System:    []anthropic.BetaTextBlockParam{{Text: systemPrompt}},
		Messages:  a.history,
		Tools:     a.tools,
		OutputConfig: anthropic.BetaOutputConfigParam{
			Effort: anthropic.BetaOutputConfigEffort(a.opts.Effort),
		},
		// If a safety classifier declines a request, the API retries it on a
		// fallback model chosen for the refusal category, in the same call.
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	}
}

// runTools runs every tool call in the response at the same time and returns
// all the results, in order, for one user message.
func (a *Agent) runTools(ctx context.Context, content []anthropic.BetaContentBlockUnion) []anthropic.BetaContentBlockParamUnion {
	var calls []anthropic.BetaToolUseBlock
	for _, block := range content {
		if call, ok := block.AsAny().(anthropic.BetaToolUseBlock); ok {
			calls = append(calls, call)
		}
	}
	results := make([]anthropic.BetaContentBlockParamUnion, len(calls))
	var wg sync.WaitGroup
	for i, call := range calls {
		wg.Go(func() {
			out, isErr := a.callTool(ctx, call)
			results[i] = anthropic.NewBetaToolResultBlock(call.ID, out, isErr)
		})
	}
	wg.Wait()
	return results
}

func (a *Agent) callTool(ctx context.Context, call anthropic.BetaToolUseBlock) (string, bool) {
	input := json.RawMessage(call.JSON.Input.Raw())
	if !json.Valid(input) {
		input = json.RawMessage("{}")
	}
	a.event(ToolEvent{Name: call.Name, Input: input})
	start := time.Now()
	res, err := a.session.CallTool(ctx, &mcp.CallToolParams{Name: call.Name, Arguments: input})
	var out string
	var isErr bool
	if err != nil {
		out, isErr = "tool call failed: "+err.Error(), true
	} else {
		out, isErr = resultText(res), res.IsError
	}
	a.event(ToolEvent{Name: call.Name, Input: input, Done: true, IsError: isErr, Duration: time.Since(start)})
	return out, isErr
}

func (a *Agent) event(e ToolEvent) {
	if a.opts.OnToolCall != nil {
		a.opts.OnToolCall(e)
	}
}

func resultText(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if t, ok := c.(*mcp.TextContent); ok {
			b.WriteString(t.Text)
		}
	}
	if b.Len() == 0 && res.StructuredContent != nil {
		raw, _ := json.Marshal(res.StructuredContent)
		b.Write(raw)
	}
	return b.String()
}

func text(resp *anthropic.BetaMessage) string {
	var b strings.Builder
	for _, block := range resp.Content {
		if t, ok := block.AsAny().(anthropic.BetaTextBlock); ok {
			b.WriteString(t.Text)
		}
	}
	return strings.TrimSpace(b.String())
}
