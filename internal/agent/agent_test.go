package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/sayadyanh/recipe-agent-go/internal/catalog"
	"github.com/sayadyanh/recipe-agent-go/internal/recipetools"
)

// fakeAPI is a scripted stand-in for the Messages API. Each request gets the
// next response in the script; requests are kept so tests can inspect them.
type fakeAPI struct {
	mu        sync.Mutex
	responses []string
	requests  []map[string]any
	headers   []http.Header
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	var req map[string]any
	_ = json.Unmarshal(body, &req)
	f.requests = append(f.requests, req)
	f.headers = append(f.headers, r.Header.Clone())
	if len(f.responses) == 0 {
		http.Error(w, `{"type":"error","error":{"type":"api_error","message":"script ran out"}}`, http.StatusInternalServerError)
		return
	}
	resp := f.responses[0]
	f.responses = f.responses[1:]
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, resp)
}

func message(stop string, content ...string) string {
	return `{"id":"msg_test","type":"message","role":"assistant","model":"claude-opus-5-5",` +
		`"content":[` + strings.Join(content, ",") + `],"stop_reason":"` + stop + `","stop_sequence":null,` +
		`"usage":{"input_tokens":10,"output_tokens":5}}`
}

func toolUse(id, name, input string) string {
	return `{"type":"tool_use","id":"` + id + `","name":"` + name + `","input":` + input + `}`
}

func textBlock(s string) string { return `{"type":"text","text":"` + s + `"}` }

// newAgent wires an Agent to the fake API and to the real recipe MCP server.
func newAgent(t *testing.T, api *fakeAPI, opts Options) *Agent {
	t.Helper()
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)
	client := anthropic.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"), option.WithMaxRetries(0))

	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	if _, err := recipetools.NewServer(catalog.Default(), "test").Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })

	a, err := New(ctx, client, cs, opts)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// messages returns the "messages" array of a recorded request.
func messages(req map[string]any) []map[string]any {
	var out []map[string]any
	for _, m := range req["messages"].([]any) {
		out = append(out, m.(map[string]any))
	}
	return out
}

func TestToolLoop(t *testing.T) {
	api := &fakeAPI{responses: []string{
		message("tool_use",
			`{"type":"thinking","thinking":"","signature":"sig-1"}`,
			toolUse("toolu_1", "search_recipes", `{"query":"orange chicken","limit":1}`)),
		message("end_turn", textBlock("Try Orange Chicken (orange-chicken).")),
	}}
	var events []ToolEvent
	a := newAgent(t, api, Options{OnToolCall: func(e ToolEvent) { events = append(events, e) }})

	answer, err := a.Ask(context.Background(), "What should I cook?")
	if err != nil {
		t.Fatal(err)
	}
	if answer != "Try Orange Chicken (orange-chicken)." {
		t.Errorf("answer = %q", answer)
	}

	first := api.requests[0]
	if first["model"] != DefaultModel {
		t.Errorf("model = %v, want %s", first["model"], DefaultModel)
	}
	if n := len(first["tools"].([]any)); n != 4 {
		t.Errorf("sent %d tools, want 4", n)
	}
	if first["fallbacks"] != "default" {
		t.Errorf("fallbacks = %v, want default", first["fallbacks"])
	}
	if beta := api.headers[0].Get("anthropic-beta"); !strings.Contains(beta, "server-side-fallback-2026-07-01") {
		t.Errorf("anthropic-beta header = %q", beta)
	}

	// The second request carries the assistant turn back unchanged (thinking
	// block included) and then the tool result for the right call id.
	msgs := messages(api.requests[1])
	if len(msgs) != 3 {
		t.Fatalf("second request has %d messages, want 3", len(msgs))
	}
	assistant := msgs[1]["content"].([]any)
	if th := assistant[0].(map[string]any); th["type"] != "thinking" || th["signature"] != "sig-1" {
		t.Errorf("thinking block not passed back: %v", th)
	}
	result := msgs[2]["content"].([]any)[0].(map[string]any)
	if result["type"] != "tool_result" || result["tool_use_id"] != "toolu_1" || result["is_error"] == true {
		t.Errorf("tool result = %v", result)
	}
	if body, _ := json.Marshal(result["content"]); !strings.Contains(string(body), "orange-chicken") {
		t.Errorf("tool result doesn't contain the recipe: %s", body)
	}

	if len(events) != 2 || events[0].Name != "search_recipes" || !events[1].Done {
		t.Errorf("events = %+v", events)
	}
}

func TestParallelToolCallsAnsweredInOneMessage(t *testing.T) {
	api := &fakeAPI{responses: []string{
		message("tool_use",
			toolUse("toolu_a", "get_recipe", `{"id":"guacamole"}`),
			toolUse("toolu_b", "get_recipe", `{"id":"not-a-recipe"}`)),
		message("end_turn", textBlock("done")),
	}}
	a := newAgent(t, api, Options{})
	if _, err := a.Ask(context.Background(), "two recipes"); err != nil {
		t.Fatal(err)
	}
	msgs := messages(api.requests[1])
	results := msgs[len(msgs)-1]["content"].([]any)
	if len(results) != 2 {
		t.Fatalf("got %d tool results in the last message, want 2", len(results))
	}
	a0, b0 := results[0].(map[string]any), results[1].(map[string]any)
	if a0["tool_use_id"] != "toolu_a" || a0["is_error"] == true {
		t.Errorf("first result = %v", a0)
	}
	// A bad id is reported to the model as an error result, not a crash.
	if b0["tool_use_id"] != "toolu_b" || b0["is_error"] != true {
		t.Errorf("second result = %v", b0)
	}
}

func TestFailedAskRollsBackHistory(t *testing.T) {
	api := &fakeAPI{responses: []string{
		message("tool_use", toolUse("toolu_1", "search_recipes", `{"query":"soup"}`)),
		// The script runs out here, so the second request fails with a 500.
	}}
	a := newAgent(t, api, Options{})
	if _, err := a.Ask(context.Background(), "soup?"); err == nil {
		t.Fatal("want an error")
	}
	if len(a.history) != 0 {
		t.Fatalf("history has %d messages after a failed Ask, want 0", len(a.history))
	}

	api.responses = []string{message("end_turn", textBlock("hello"))}
	if answer, err := a.Ask(context.Background(), "hi"); err != nil || answer != "hello" {
		t.Fatalf("Ask after failure = %q, %v", answer, err)
	}
	if n := len(messages(api.requests[len(api.requests)-1])); n != 1 {
		t.Errorf("request after rollback has %d messages, want 1", n)
	}
}

func TestRefusal(t *testing.T) {
	refusal := strings.Replace(message("refusal"), `"stop_sequence":null`,
		`"stop_sequence":null,"stop_details":{"type":"refusal","category":"cyber","explanation":"not allowed"}`, 1)
	a := newAgent(t, &fakeAPI{responses: []string{refusal}}, Options{})
	_, err := a.Ask(context.Background(), "x")
	var re *RefusalError
	if !errors.As(err, &re) || re.Category != "cyber" {
		t.Fatalf("err = %v, want a RefusalError", err)
	}
}

func TestMaxTurns(t *testing.T) {
	loop := message("tool_use", toolUse("toolu_1", "search_recipes", `{}`))
	a := newAgent(t, &fakeAPI{responses: []string{loop, loop, loop}}, Options{MaxTurns: 2})
	if _, err := a.Ask(context.Background(), "x"); !errors.Is(err, ErrTooManyTurns) {
		t.Fatalf("err = %v, want ErrTooManyTurns", err)
	}
}
