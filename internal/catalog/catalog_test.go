package catalog

import (
	"slices"
	"strings"
	"testing"

	"github.com/sayadyanh/recipe-agent-go/internal/nutrition"
)

func recipe(t *testing.T, id string) *Recipe {
	t.Helper()
	r, ok := Default().Get(id)
	if !ok {
		t.Fatalf("recipe %q not found", id)
	}
	return r
}

func TestEmbeddedCatalog(t *testing.T) {
	c := Default()
	if n := len(c.Recipes()); n != 26 {
		t.Fatalf("got %d recipes, want 26", n)
	}
	for _, r := range c.Recipes() {
		if r.PerServing.Kcal <= 0 {
			t.Errorf("%s: no calories computed", r.ID)
		}
	}
}

func TestLoadRejectsUnknownIngredient(t *testing.T) {
	data := `{"recipes":[{"id":"x","name":"X","meal":"dinner","minutes":5,"servings":1,
		"ingredients":[{"item":"unobtainium","qty":1,"unit":"g"}],"steps":["s"]}]}`
	if _, err := Load([]byte(data), nutrition.Default()); err == nil || !strings.Contains(err.Error(), "unobtainium") {
		t.Errorf("Load: got %v, want an error naming the ingredient", err)
	}
}

// Diet labels come from ingredient flags, so they can be checked one by one.
func TestDiets(t *testing.T) {
	tests := []struct {
		id      string
		has     []Diet
		hasNot  []Diet
		because string
	}{
		{"orange-chicken", []Diet{DairyFree, NutFree}, []Diet{Vegetarian, GlutenFree}, "chicken; soy sauce has wheat"},
		{"peanut-noodles", []Diet{Vegan, GlutenFree}, []Diet{NutFree}, "tamari instead of soy sauce; peanuts"},
		{"shakshuka", []Diet{Vegetarian, GlutenFree}, []Diet{Vegan, DairyFree}, "eggs and feta"},
		{"garlic-butter-shrimp", []Diet{Pescatarian, GlutenFree}, []Diet{Vegetarian}, "shrimp"},
		{"blueberry-overnight-oats", []Diet{Vegetarian}, []Diet{Vegan, GlutenFree}, "honey and dairy; oats"},
		{"chicken-caesar-salad", nil, []Diet{Pescatarian, GlutenFree, DairyFree}, "caesar dressing has fish and dairy; croutons"},
		{"red-lentil-soup", []Diet{Vegan, GlutenFree, DairyFree, NutFree}, nil, "plants only"},
	}
	for _, tt := range tests {
		r := recipe(t, tt.id)
		for _, d := range tt.has {
			if !slices.Contains(r.Diets, d) {
				t.Errorf("%s: missing %s (%s)", tt.id, d, tt.because)
			}
		}
		for _, d := range tt.hasNot {
			if slices.Contains(r.Diets, d) {
				t.Errorf("%s: wrongly labeled %s (%s)", tt.id, d, tt.because)
			}
		}
	}
}

// No recipe may carry a label that one of its ingredients rules out.
func TestDietLabelsNeverContradictIngredients(t *testing.T) {
	for _, r := range Default().Recipes() {
		for _, d := range r.Diets {
			for _, l := range r.lines {
				for _, flag := range excludes[d] {
					if slices.Contains(l.ingredient.Contains, flag) {
						t.Errorf("%s is labeled %s but %s contains %s", r.ID, d, l.Item, flag)
					}
				}
			}
		}
	}
}

func TestSearchRanking(t *testing.T) {
	tests := map[string]string{
		"orange chicken":     "orange-chicken",
		"lentil soup":        "red-lentil-soup",
		"Hummus":             "classic-hummus",
		"tomatoes and basil": "tomato-basil-pasta",
		"salmon":             "lemon-garlic-salmon",
	}
	for q, want := range tests {
		hits, _ := Default().Search(Query{Text: q})
		if len(hits) == 0 || hits[0].Recipe.ID != want {
			got := "nothing"
			if len(hits) > 0 {
				got = hits[0].Recipe.ID
			}
			t.Errorf("Search(%q): top hit %s, want %s", q, got, want)
		}
	}
	if hits, total := Default().Search(Query{Text: "zzz"}); len(hits) != 0 || total != 0 {
		t.Errorf("Search(zzz) = %d hits, want 0", len(hits))
	}
}

func TestSearchFilters(t *testing.T) {
	hits, total := Default().Search(Query{Diets: []Diet{Vegan}, MaxMinutes: 30, Limit: 20})
	if total == 0 || len(hits) != total {
		t.Fatalf("got %d of %d hits", len(hits), total)
	}
	for _, h := range hits {
		if !slices.Contains(h.Recipe.Diets, Vegan) || h.Recipe.Minutes > 30 {
			t.Errorf("%s: not vegan or over 30 minutes", h.Recipe.ID)
		}
	}
	// With no text, the quickest come first.
	for i := 1; i < len(hits); i++ {
		if hits[i].Recipe.Minutes < hits[i-1].Recipe.Minutes {
			t.Errorf("results not sorted by time: %s before %s", hits[i-1].Recipe.ID, hits[i].Recipe.ID)
		}
	}

	if hits, _ := Default().Search(Query{Meal: "dessert", Limit: 20}); len(hits) != 2 {
		t.Errorf("desserts: got %d, want 2", len(hits))
	}
}

func TestSearchExclude(t *testing.T) {
	tests := []struct {
		exclude string
		gone    []string
		kept    []string
	}{
		{"mushrooms", []string{"mushroom-risotto", "vegetable-omelette"}, []string{"shakshuka"}},
		{"beef", []string{"beef-chili", "beef-broccoli", "spaghetti-bolognese"}, []string{"orange-chicken"}},
		{"dairy", []string{"shakshuka", "banana-pancakes", "chocolate-chip-cookies"}, []string{"guacamole"}},
		{"eggs", []string{"shakshuka", "chicken-noodle-soup", "chicken-caesar-salad"}, []string{"greek-salad"}},
		{"seafood", []string{"lemon-garlic-salmon", "garlic-butter-shrimp"}, []string{"beef-chili"}},
	}
	for _, tt := range tests {
		hits, _ := Default().Search(Query{Exclude: []string{tt.exclude}, Limit: 100})
		var ids []string
		for _, h := range hits {
			ids = append(ids, h.Recipe.ID)
		}
		for _, id := range tt.gone {
			if slices.Contains(ids, id) {
				t.Errorf("exclude %q: %s still listed", tt.exclude, id)
			}
		}
		for _, id := range tt.kept {
			if !slices.Contains(ids, id) {
				t.Errorf("exclude %q: %s missing", tt.exclude, id)
			}
		}
	}
}

func TestScaled(t *testing.T) {
	lines := recipe(t, "orange-chicken").Scaled(6) // from 4 servings
	text := map[string]string{}
	for _, l := range lines {
		text[l.Item] = l.Text
	}
	want := map[string]string{
		"chicken thigh": "900 g chicken thigh, cut into bite-size pieces",
		"egg":           "1½ large eggs",
		"garlic":        "4½ cloves of garlic, minced",
		"soy sauce":     "3 tbsp soy sauce",
		"green onion":   "3 green onions, sliced",
	}
	for item, w := range want {
		if text[item] != w {
			t.Errorf("%s: got %q, want %q", item, text[item], w)
		}
	}

	same := recipe(t, "greek-salad").Scaled(0)
	if same[2].Text != "½ medium red onion, thinly sliced" {
		t.Errorf("unscaled red onion: got %q", same[2].Text)
	}
}

func TestFormatQty(t *testing.T) {
	tests := map[float64]string{1: "1", 0.5: "½", 1.25: "1¼", 0.125: "⅛", 2.75: "2¾", 600: "600", 7.5: "7½", 1.999: "2"}
	for q, want := range tests {
		if got := formatQty(q); got != want {
			t.Errorf("formatQty(%v) = %q, want %q", q, got, want)
		}
	}
}

func TestShoppingList(t *testing.T) {
	list, err := Default().ShoppingList([]Order{{ID: "shakshuka", Servings: 2}, {ID: "red-lentil-soup"}})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]ShoppingItem{}
	var aisles []string
	for _, g := range list.Aisles {
		aisles = append(aisles, g.Aisle)
		for _, it := range g.Items {
			got[it.Item] = it
		}
	}
	if aisles[0] != "Produce" {
		t.Errorf("first aisle %q, want Produce", aisles[0])
	}
	// Shakshuka for 2 of 3 servings: 2 cloves; lentil soup: 3 cloves.
	if g := got["garlic"]; g.Amount != "5 cloves of garlic" || !slices.Equal(g.Recipes, []string{"shakshuka", "red-lentil-soup"}) {
		t.Errorf("garlic: %+v", g)
	}
	// ⅔ + 1 onion rounds up to 2 whole onions.
	if a := got["onion"].Amount; a != "2 medium onions" {
		t.Errorf("onion: got %q, want 2 medium onions", a)
	}
	if a := got["canned tomatoes"].Amount; a != "935 g canned tomatoes" {
		t.Errorf("canned tomatoes: got %q", a)
	}

	if _, err := Default().ShoppingList([]Order{{ID: "nope"}}); err == nil {
		t.Error("unknown recipe: want an error")
	}
}
