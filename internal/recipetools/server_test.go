package recipetools

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/sayadyanh/recipe-agent-go/internal/catalog"
)

// session connects an MCP client to the server over in-memory transports, so
// every call goes through the real protocol: JSON-RPC, schema validation and all.
func session(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	if _, err := NewServer(catalog.Default(), Version).Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func call[T any](t *testing.T, cs *mcp.ClientSession, name string, args any) (T, *mcp.CallToolResult) {
	t.Helper()
	var out T
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if !res.IsError {
		text := res.Content[0].(*mcp.TextContent).Text
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			t.Fatalf("%s: decode %s: %v", name, text, err)
		}
	}
	return out, res
}

func errorText(res *mcp.CallToolResult) string {
	if len(res.Content) == 0 {
		return ""
	}
	return res.Content[0].(*mcp.TextContent).Text
}

func TestListTools(t *testing.T) {
	res, err := session(t).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s: not marked read-only", tool.Name)
		}
		if tool.OutputSchema == nil {
			t.Errorf("%s: no output schema", tool.Name)
		}
		if tool.Name == "search_recipes" {
			raw, _ := json.Marshal(tool.InputSchema)
			if !strings.Contains(string(raw), `"enum":["vegan","vegetarian"`) {
				t.Errorf("search_recipes schema has no diet enum: %s", raw)
			}
		}
	}
	want := []string{"get_recipe", "nutrition_facts", "search_recipes", "shopping_list"}
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Errorf("tools = %v, want %v", names, want)
	}
}

func TestSearch(t *testing.T) {
	out, _ := call[SearchOutput](t, session(t), "search_recipes", map[string]any{
		"query": "dinner", "diets": []string{"vegan"}, "limit": 3,
	})
	if len(out.Results) == 0 || len(out.Results) > 3 {
		t.Fatalf("got %d results, want 1 to 3", len(out.Results))
	}
	for _, r := range out.Results {
		if !slices.Contains(r.Diets, "vegan") || r.KcalPerServing <= 0 {
			t.Errorf("%s: diets %v, %v kcal", r.ID, r.Diets, r.KcalPerServing)
		}
	}
}

func TestBadInputIsAToolError(t *testing.T) {
	cs := session(t)
	tests := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"search_recipes", map[string]any{"diets": []string{"keto"}}, "keto"},
		{"get_recipe", map[string]any{"id": "nope"}, "unknown recipe id"},
		{"get_recipe", map[string]any{}, "id"},
		{"nutrition_facts", map[string]any{"ingredients": []any{}}, "at least one"},
		{"shopping_list", map[string]any{"recipes": []any{map[string]any{"id": "nope"}}}, "unknown recipe id"},
	}
	for _, tt := range tests {
		// The model must see these errors to correct itself, so they come back
		// as tool results with IsError set, not as protocol errors.
		_, res := call[json.RawMessage](t, cs, tt.tool, tt.args)
		if !res.IsError || !strings.Contains(errorText(res), tt.want) {
			t.Errorf("%s %v: IsError=%v, text %q; want an error mentioning %q", tt.tool, tt.args, res.IsError, errorText(res), tt.want)
		}
	}
}

func TestGetRecipe(t *testing.T) {
	out, _ := call[RecipeDetail](t, session(t), "get_recipe", map[string]any{"id": "classic-hummus", "servings": 3})
	if out.Servings != 3 || out.Ingredients[0].Grams != 240 { // 480 g chickpeas for 6 → 240 g for 3
		t.Errorf("servings %d, chickpeas %v g; want 3, 240", out.Servings, out.Ingredients[0].Grams)
	}
	if out.PerServing.Kcal == 0 || !strings.Contains(out.Source, "USDA") {
		t.Errorf("nutrition missing: %+v %q", out.PerServing, out.Source)
	}
}

func TestShoppingList(t *testing.T) {
	out, _ := call[catalog.ShoppingList](t, session(t), "shopping_list", map[string]any{
		"recipes": []any{map[string]any{"id": "guacamole"}, map[string]any{"id": "black-bean-tacos", "servings": 2}},
	})
	if out.Count == 0 || out.Aisles[0].Aisle != "Produce" {
		t.Errorf("unexpected list: %+v", out)
	}
}
