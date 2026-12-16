// Command recipe-agent is a cooking assistant in the terminal: Claude plans
// and answers, and the recipe tools run on an MCP server.
//
//	recipe-agent "question"          ask one question
//	recipe-agent                     chat; an empty line or Ctrl-D ends it
//	recipe-agent tools               list the MCP tools
//	recipe-agent call TOOL '{json}'  call one tool directly (no API key needed)
//
// By default the MCP server runs in-process. Use -mcp-cmd to start one over
// stdio, or -mcp-url to connect to one over streamable HTTP.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/sayadyanh/recipe-agent-go/internal/agent"
	"github.com/sayadyanh/recipe-agent-go/internal/catalog"
	"github.com/sayadyanh/recipe-agent-go/internal/recipetools"
)

type config struct {
	model, effort  string
	mcpURL, mcpCmd string
	quiet          bool
}

func main() {
	var cfg config
	flag.StringVar(&cfg.model, "model", agent.DefaultModel, "Claude model id")
	flag.StringVar(&cfg.effort, "effort", "medium", "effort level: low, medium, high, xhigh or max")
	flag.StringVar(&cfg.mcpURL, "mcp-url", "", "connect to an MCP server over streamable HTTP, e.g. http://localhost:8080/mcp")
	flag.StringVar(&cfg.mcpCmd, "mcp-cmd", "", "start an MCP server over stdio with this command, e.g. recipe-mcp")
	flag.BoolVar(&cfg.quiet, "quiet", false, "don't print tool calls")
	flag.Usage = usage
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, cfg, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) && (apiErr.StatusCode == 401 || apiErr.StatusCode == 403) {
			fmt.Fprintln(os.Stderr, "Sign in with `ant auth login`, or set ANTHROPIC_API_KEY.")
		}
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `Usage:
  recipe-agent [flags] "question"          ask one question
  recipe-agent [flags]                     chat; an empty line or Ctrl-D ends it
  recipe-agent [flags] tools               list the MCP tools
  recipe-agent [flags] call TOOL '{json}'  call one tool directly (no API key needed)

Flags:
`)
	flag.PrintDefaults()
}

func run(ctx context.Context, cfg config, args []string) error {
	session, err := connect(ctx, cfg)
	if err != nil {
		return err
	}
	defer session.Close()

	if len(args) > 0 {
		switch args[0] {
		case "tools":
			return listTools(ctx, session)
		case "call":
			if len(args) != 3 {
				return errors.New(`usage: recipe-agent call TOOL '{"arg": "value"}'`)
			}
			return callTool(ctx, session, args[1], args[2])
		}
	}

	a, err := agent.New(ctx, anthropic.NewClient(), session, agent.Options{
		Model:      cfg.model,
		Effort:     cfg.effort,
		OnToolCall: traceTo(os.Stderr, cfg.quiet),
	})
	if err != nil {
		return err
	}
	if len(args) > 0 {
		answer, err := a.Ask(ctx, strings.Join(args, " "))
		if err != nil {
			return err
		}
		fmt.Println(answer)
		return nil
	}
	return chat(ctx, a, os.Stdin)
}

// connect opens an MCP client session to the configured server.
func connect(ctx context.Context, cfg config) (*mcp.ClientSession, error) {
	client := mcp.NewClient(&mcp.Implementation{Name: "recipe-agent", Version: recipetools.Version}, nil)
	switch {
	case cfg.mcpURL != "":
		return client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: cfg.mcpURL}, nil)
	case cfg.mcpCmd != "":
		f := strings.Fields(cfg.mcpCmd)
		return client.Connect(ctx, &mcp.CommandTransport{Command: exec.Command(f[0], f[1:]...)}, nil)
	default:
		server := recipetools.NewServer(catalog.Default(), recipetools.Version)
		st, ct := mcp.NewInMemoryTransports()
		if _, err := server.Connect(ctx, st, nil); err != nil {
			return nil, err
		}
		return client.Connect(ctx, ct, nil)
	}
}

func chat(ctx context.Context, a *agent.Agent, in io.Reader) error {
	sc := bufio.NewScanner(in)
	for {
		fmt.Print("\nyou> ")
		if !sc.Scan() {
			fmt.Println()
			return sc.Err()
		}
		q := strings.TrimSpace(sc.Text())
		if q == "" {
			return nil
		}
		answer, err := a.Ask(ctx, q)
		if err != nil {
			return err
		}
		fmt.Println("\n" + answer)
	}
}

func listTools(ctx context.Context, s *mcp.ClientSession) error {
	res, err := s.ListTools(ctx, nil)
	if err != nil {
		return err
	}
	for _, t := range res.Tools {
		desc, _, _ := strings.Cut(t.Description, ". ")
		fmt.Printf("%-16s %s\n", t.Name, strings.TrimSuffix(desc, "."))
		raw, _ := json.Marshal(t.InputSchema)
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		_ = json.Unmarshal(raw, &schema)
		params := slices.Sorted(maps.Keys(schema.Properties))
		fmt.Printf("%-16s (%s)\n\n", "", strings.Join(params, ", "))
	}
	return nil
}

func callTool(ctx context.Context, s *mcp.ClientSession, name, args string) error {
	if !json.Valid([]byte(args)) {
		return fmt.Errorf("arguments must be JSON, got %s", args)
	}
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
	if err != nil {
		return err
	}
	if res.IsError {
		for _, c := range res.Content {
			if t, ok := c.(*mcp.TextContent); ok {
				return errors.New(t.Text)
			}
		}
		return errors.New("tool returned an error")
	}
	// The text content is the result as JSON in the server's field order.
	for _, c := range res.Content {
		if t, ok := c.(*mcp.TextContent); ok {
			var out bytes.Buffer
			if json.Indent(&out, []byte(t.Text), "", "  ") != nil {
				fmt.Println(t.Text)
				continue
			}
			fmt.Println(out.String())
		}
	}
	return nil
}

// traceTo prints each tool call on one line, dimmed when w is a terminal.
func traceTo(w *os.File, quiet bool) func(agent.ToolEvent) {
	if quiet {
		return nil
	}
	dim, reset := "", ""
	if st, err := w.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
		dim, reset = "\x1b[2m", "\x1b[0m"
	}
	return func(e agent.ToolEvent) {
		if !e.Done {
			fmt.Fprintf(w, "%s→ %s %s%s\n", dim, e.Name, e.Input, reset)
			return
		}
		mark := "✓"
		if e.IsError {
			mark = "✗"
		}
		fmt.Fprintf(w, "%s%s %s (%d ms)%s\n", dim, mark, e.Name, e.Duration.Milliseconds(), reset)
	}
}
