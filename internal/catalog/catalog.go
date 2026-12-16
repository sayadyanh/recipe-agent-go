// Package catalog holds the recipe catalog: loading and validating recipes,
// deriving diet labels from ingredients, search, scaling and shopping lists.
package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"sync"

	"github.com/sayadyanh/recipe-agent-go/internal/nutrition"
)

//go:embed data/recipes.json
var recipesJSON []byte

// Line is one ingredient line of a recipe, as stored in the catalog.
type Line struct {
	Item string  `json:"item"`
	Qty  float64 `json:"qty"`
	Unit string  `json:"unit"`
	Note string  `json:"note,omitempty"`
}

// Recipe is a catalog recipe. Diets, Contains and PerServing are computed when
// the catalog loads; they are never written by hand.
type Recipe struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Cuisine     string   `json:"cuisine"`
	Meal        string   `json:"meal"`
	Summary     string   `json:"summary"`
	Minutes     int      `json:"minutes"`
	Servings    int      `json:"servings"`
	Difficulty  string   `json:"difficulty"`
	Ingredients []Line   `json:"ingredients"`
	Steps       []string `json:"steps"`

	Diets      []Diet              `json:"-"`
	Contains   []string            `json:"-"`
	PerServing nutrition.Nutrients `json:"-"`

	lines []resolvedLine
}

type resolvedLine struct {
	Line
	ingredient *nutrition.Ingredient
	unit       nutrition.Unit
	grams      float64
}

// Meals are the meal types a recipe can have.
var Meals = []string{"breakfast", "lunch", "dinner", "snack", "dessert"}

// Catalog is a validated, searchable set of recipes.
type Catalog struct {
	table   *nutrition.Table
	recipes []*Recipe
	byID    map[string]*Recipe
	index   *index
}

var defaultCatalog = sync.OnceValue(func() *Catalog {
	c, err := Load(recipesJSON, nutrition.Default())
	if err != nil {
		panic("embedded recipes.json: " + err.Error())
	}
	return c
})

// Default returns the catalog embedded in the binary.
func Default() *Catalog { return defaultCatalog() }

// Load parses and validates recipes. Every ingredient line must name an
// ingredient in the nutrition table and use a unit that converts to grams, so
// nutrition and diet labels can always be computed.
func Load(data []byte, table *nutrition.Table) (*Catalog, error) {
	var doc struct {
		Recipes []*Recipe `json:"recipes"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	c := &Catalog{table: table, byID: map[string]*Recipe{}}
	for _, r := range doc.Recipes {
		if err := c.prepare(r); err != nil {
			return nil, fmt.Errorf("recipe %q: %w", r.ID, err)
		}
		if _, dup := c.byID[r.ID]; dup {
			return nil, fmt.Errorf("duplicate recipe id %q", r.ID)
		}
		c.byID[r.ID] = r
		c.recipes = append(c.recipes, r)
	}
	sort.Slice(c.recipes, func(i, j int) bool { return c.recipes[i].ID < c.recipes[j].ID })
	c.index = newIndex(c.recipes)
	return c, nil
}

func (c *Catalog) prepare(r *Recipe) error {
	switch {
	case r.ID == "" || r.Name == "":
		return fmt.Errorf("id and name are required")
	case r.Servings < 1 || r.Minutes < 1:
		return fmt.Errorf("servings and minutes must be positive")
	case !slices.Contains(Meals, r.Meal):
		return fmt.Errorf("unknown meal %q", r.Meal)
	case len(r.Ingredients) == 0 || len(r.Steps) == 0:
		return fmt.Errorf("ingredients and steps are required")
	}
	contains := map[string]bool{}
	var total nutrition.Nutrients
	for _, l := range r.Ingredients {
		in, ok := c.table.Get(l.Item)
		if !ok {
			return fmt.Errorf("ingredient %q is not a key in the nutrition table", l.Item)
		}
		u, err := nutrition.ParseUnit(l.Unit)
		if err != nil {
			return fmt.Errorf("ingredient %q: %w", l.Item, err)
		}
		g, err := in.Grams(l.Qty, u)
		if err != nil {
			return fmt.Errorf("ingredient %q: %w", l.Item, err)
		}
		total = total.Add(in.NutrientsFor(g))
		for _, f := range in.Contains {
			contains[f] = true
		}
		r.lines = append(r.lines, resolvedLine{Line: l, ingredient: in, unit: u, grams: g})
	}
	r.PerServing = total.Scale(1 / float64(r.Servings)).Rounded()
	for f := range contains {
		r.Contains = append(r.Contains, f)
	}
	sort.Strings(r.Contains)
	r.Diets = dietsFor(contains)
	return nil
}

// Get returns the recipe with this id.
func (c *Catalog) Get(id string) (*Recipe, bool) {
	r, ok := c.byID[id]
	return r, ok
}

// Recipes returns every recipe, sorted by id.
func (c *Catalog) Recipes() []*Recipe { return c.recipes }

// Table returns the nutrition table the catalog was validated against.
func (c *Catalog) Table() *nutrition.Table { return c.table }

// Uses reports whether the recipe uses the ingredient with this key.
func (r *Recipe) Uses(key string) bool {
	for _, l := range r.lines {
		if l.ingredient.Key == key {
			return true
		}
	}
	return false
}
