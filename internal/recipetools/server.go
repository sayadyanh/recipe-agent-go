// Package recipetools exposes the recipe catalog and the nutrition table as an
// MCP server with four read-only tools.
package recipetools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/sayadyanh/recipe-agent-go/internal/catalog"
	"github.com/sayadyanh/recipe-agent-go/internal/nutrition"
)

const instructions = `Recipe tools backed by a fixed catalog and USDA nutrition data.
Use search_recipes to find recipes, get_recipe for the full recipe scaled to any number of servings,
nutrition_facts for nutrition of any ingredient list, and shopping_list to combine several recipes.
Nutrition is computed from USDA data in code: quote the numbers the tools return instead of estimating.`

// NewServer returns an MCP server with the recipe tools registered.
func NewServer(c *catalog.Catalog, version string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "recipe-mcp", Title: "Recipe tools", Version: version},
		&mcp.ServerOptions{Instructions: instructions})
	h := handlers{c: c}
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(false)}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "search_recipes",
		Title:       "Search recipes",
		Description: "Search the recipe catalog by keywords and filters. Diet labels are derived from each recipe's ingredients. Returns short summaries with calories and protein per serving; call get_recipe for the full recipe.",
		InputSchema: searchSchema(),
		Annotations: readOnly,
	}, h.search)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_recipe",
		Title:       "Get recipe",
		Description: "Get one recipe by id, scaled to any number of servings. Returns ingredients, steps, diet labels and nutrition per serving computed from USDA data.",
		Annotations: readOnly,
	}, h.get)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "nutrition_facts",
		Title:       "Nutrition facts",
		Description: "Compute nutrition facts for a list of ingredient amounts. Returns calories, protein, fat, carbs, fiber, sugar and sodium from USDA FoodData Central values. Ingredients the table doesn't know are listed under 'unmatched' and left out of the totals; 'complete' is false when that happens.",
		InputSchema: nutritionSchema(),
		Annotations: readOnly,
	}, h.nutrition)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "shopping_list",
		Title:       "Shopping list",
		Description: "Combine catalog recipes into one shopping list. Ingredients are scaled to the servings wanted, added together and grouped by store aisle.",
		Annotations: readOnly,
	}, h.shopping)

	return s
}

// SearchInput is the input of search_recipes.
type SearchInput struct {
	Query              string   `json:"query,omitempty" jsonschema:"keywords such as a dish, cuisine or ingredient; leave empty to list everything that passes the filters"`
	Diets              []string `json:"diets,omitempty" jsonschema:"every returned recipe fits all of these diets"`
	Meal               string   `json:"meal,omitempty" jsonschema:"only recipes for this meal"`
	MaxMinutes         int      `json:"max_minutes,omitempty" jsonschema:"only recipes ready in this many minutes or fewer"`
	ExcludeIngredients []string `json:"exclude_ingredients,omitempty" jsonschema:"leave out recipes that use any of these ingredients, e.g. mushrooms or beef"`
	Limit              int      `json:"limit,omitempty" jsonschema:"maximum results to return, 1 to 20 (default 5)"`
}

// RecipeSummary is one search result.
type RecipeSummary struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Cuisine           string   `json:"cuisine"`
	Meal              string   `json:"meal"`
	Summary           string   `json:"summary"`
	Minutes           int      `json:"minutes"`
	Servings          int      `json:"servings"`
	Diets             []string `json:"diets"`
	KcalPerServing    float64  `json:"kcal_per_serving"`
	ProteinPerServing float64  `json:"protein_g_per_serving"`
	Score             float64  `json:"score"`
}

// SearchOutput is the output of search_recipes.
type SearchOutput struct {
	Results      []RecipeSummary `json:"results"`
	TotalMatches int             `json:"total_matches"`
}

// GetInput is the input of get_recipe.
type GetInput struct {
	ID       string `json:"id" jsonschema:"recipe id from search_recipes"`
	Servings int    `json:"servings,omitempty" jsonschema:"scale the ingredients to this many servings (default: the recipe's own)"`
}

// RecipeDetail is the output of get_recipe.
type RecipeDetail struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	Cuisine     string               `json:"cuisine"`
	Meal        string               `json:"meal"`
	Summary     string               `json:"summary"`
	Minutes     int                  `json:"minutes"`
	Difficulty  string               `json:"difficulty"`
	Servings    int                  `json:"servings"`
	Diets       []string             `json:"diets"`
	Contains    []string             `json:"contains"`
	Ingredients []catalog.ScaledLine `json:"ingredients"`
	Steps       []string             `json:"steps"`
	PerServing  nutrition.Nutrients  `json:"nutrition_per_serving"`
	Source      string               `json:"nutrition_source"`
}

// NutritionInput is the input of nutrition_facts.
type NutritionInput struct {
	Ingredients []nutrition.Line `json:"ingredients" jsonschema:"ingredient amounts, e.g. {name: 'olive oil', quantity: 2, unit: 'tbsp'}"`
	Servings    int              `json:"servings,omitempty" jsonschema:"divide the totals by this many servings (default 1)"`
}

// ShoppingInput is the input of shopping_list.
type ShoppingInput struct {
	Recipes []catalog.Order `json:"recipes" jsonschema:"recipe ids and the servings wanted for each"`
}

type handlers struct{ c *catalog.Catalog }

func (h handlers) search(_ context.Context, _ *mcp.CallToolRequest, in SearchInput) (*mcp.CallToolResult, SearchOutput, error) {
	q := catalog.Query{Text: in.Query, Meal: in.Meal, MaxMinutes: in.MaxMinutes, Exclude: in.ExcludeIngredients, Limit: in.Limit}
	if q.Limit > 20 {
		q.Limit = 20
	}
	for _, s := range in.Diets {
		d, err := catalog.ParseDiet(s)
		if err != nil {
			return nil, SearchOutput{}, err
		}
		q.Diets = append(q.Diets, d)
	}
	hits, total := h.c.Search(q)
	out := SearchOutput{Results: []RecipeSummary{}, TotalMatches: total}
	for _, hit := range hits {
		r := hit.Recipe
		out.Results = append(out.Results, RecipeSummary{
			ID: r.ID, Name: r.Name, Cuisine: r.Cuisine, Meal: r.Meal, Summary: r.Summary,
			Minutes: r.Minutes, Servings: r.Servings, Diets: dietNames(r.Diets),
			KcalPerServing: r.PerServing.Kcal, ProteinPerServing: r.PerServing.ProteinG, Score: hit.Score,
		})
	}
	return textResult(out), out, nil
}

func (h handlers) get(_ context.Context, _ *mcp.CallToolRequest, in GetInput) (*mcp.CallToolResult, RecipeDetail, error) {
	r, ok := h.c.Get(in.ID)
	if !ok {
		return nil, RecipeDetail{}, fmt.Errorf("unknown recipe id %q; use search_recipes to find ids", in.ID)
	}
	servings := in.Servings
	if servings < 1 {
		servings = r.Servings
	}
	if servings > 100 {
		return nil, RecipeDetail{}, fmt.Errorf("servings must be 100 or fewer")
	}
	out := RecipeDetail{
		ID: r.ID, Name: r.Name, Cuisine: r.Cuisine, Meal: r.Meal, Summary: r.Summary,
		Minutes: r.Minutes, Difficulty: r.Difficulty, Servings: servings,
		Diets: dietNames(r.Diets), Contains: nonNil(r.Contains),
		Ingredients: r.Scaled(servings), Steps: r.Steps,
		PerServing: r.PerServing, Source: h.c.Table().Source,
	}
	return textResult(out), out, nil
}

func (h handlers) nutrition(_ context.Context, _ *mcp.CallToolRequest, in NutritionInput) (*mcp.CallToolResult, nutrition.Analysis, error) {
	if len(in.Ingredients) == 0 {
		return nil, nutrition.Analysis{}, fmt.Errorf("give at least one ingredient")
	}
	if len(in.Ingredients) > 100 {
		return nil, nutrition.Analysis{}, fmt.Errorf("give at most 100 ingredients")
	}
	out := h.c.Table().Analyze(in.Ingredients, in.Servings)
	return textResult(out), out, nil
}

func (h handlers) shopping(_ context.Context, _ *mcp.CallToolRequest, in ShoppingInput) (*mcp.CallToolResult, catalog.ShoppingList, error) {
	if len(in.Recipes) == 0 {
		return nil, catalog.ShoppingList{}, fmt.Errorf("give at least one recipe")
	}
	if len(in.Recipes) > 20 {
		return nil, catalog.ShoppingList{}, fmt.Errorf("give at most 20 recipes")
	}
	list, err := h.c.ShoppingList(in.Recipes)
	if err != nil {
		return nil, catalog.ShoppingList{}, err
	}
	return textResult(list), list, nil
}

// textResult returns v as JSON text in struct field order, without HTML
// escaping, so it reads well to a model and to a person. The SDK fills in
// the structured content from the handler's typed output.
func textResult(v any) *mcp.CallToolResult {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil // fall back to the SDK's own encoding
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimSpace(b.String())}}}
}

func dietNames(ds []catalog.Diet) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = string(d)
	}
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// searchSchema adds enums and bounds to the inferred schema, so a model sees
// the allowed diets and meals up front instead of learning them from errors.
func searchSchema() *jsonschema.Schema {
	s, err := jsonschema.For[SearchInput](nil)
	if err != nil {
		panic(err)
	}
	s.Properties["diets"].Items.Enum = enum(dietNames(catalog.Diets))
	s.Properties["meal"].Enum = enum(catalog.Meals)
	s.Properties["limit"].Minimum, s.Properties["limit"].Maximum = new(1.0), new(20.0)
	s.Properties["max_minutes"].Minimum = new(1.0)
	return s
}

func nutritionSchema() *jsonschema.Schema {
	s, err := jsonschema.For[NutritionInput](nil)
	if err != nil {
		panic(err)
	}
	units := make([]string, len(nutrition.Units))
	for i, u := range nutrition.Units {
		units[i] = string(u)
	}
	line := s.Properties["ingredients"].Items
	line.Properties["unit"].Enum = enum(units)
	line.Properties["quantity"].Minimum = new(0.0)
	s.Properties["servings"].Minimum = new(1.0)
	return s
}

func enum(vals []string) []any {
	out := make([]any, len(vals))
	for i, v := range vals {
		out[i] = v
	}
	return out
}
