package nutrition

import (
	"math"
	"testing"
)

func TestEmbeddedTable(t *testing.T) {
	tab := Default()
	if n := len(tab.Ingredients()); n < 90 {
		t.Fatalf("got %d ingredients, want at least 90", n)
	}
	for _, in := range tab.Ingredients() {
		if in.USDA.FDCID == 0 || in.USDA.Description == "" {
			t.Errorf("%s: missing USDA reference", in.Key)
		}
		if in.Aisle == "" {
			t.Errorf("%s: missing aisle", in.Key)
		}
		if in.Piece == nil && in.GramsPerML == 0 && len(in.Contains) == 0 && in.Per100g.Kcal == 0 && in.Key != "salt" {
			t.Errorf("%s: looks empty", in.Key)
		}
	}
}

// Spot checks against USDA SR Legacy values per 100 g.
func TestUSDAValues(t *testing.T) {
	tests := []struct {
		key           string
		kcal, protein float64
	}{
		{"chicken breast", 120, 22.5},
		{"egg", 143, 12.56},
		{"olive oil", 884, 0},
		{"flour", 364, 10.33},
	}
	for _, tt := range tests {
		in, ok := Default().Get(tt.key)
		if !ok {
			t.Fatalf("%s: not found", tt.key)
		}
		if in.Per100g.Kcal != tt.kcal || in.Per100g.ProteinG != tt.protein {
			t.Errorf("%s: got %v kcal, %v g protein; want %v, %v", tt.key, in.Per100g.Kcal, in.Per100g.ProteinG, tt.kcal, tt.protein)
		}
	}
}

func TestResolve(t *testing.T) {
	tests := map[string]string{
		"egg":                      "egg",
		"Eggs":                     "egg",
		"large eggs":               "egg",
		"cherry tomatoes":          "cherry tomatoes",
		"Tomatoes":                 "tomato",
		"garlic cloves":            "garlic",
		"fresh basil":              "basil",
		"finely diced red onion":   "red onion",
		"Scallions":                "green onion",
		"chicken thigh, boneless":  "chicken thigh",
		"extra-virgin olive oil":   "olive oil",
		"Parmigiano Reggiano":      "parmesan",
		"crushed tomatoes":         "crushed tomatoes",
		"red pepper flakes (opt.)": "red pepper flakes",
	}
	for name, want := range tests {
		in, ok := Default().Resolve(name)
		if !ok {
			t.Errorf("Resolve(%q): not found, want %q", name, want)
			continue
		}
		if in.Key != want {
			t.Errorf("Resolve(%q) = %q, want %q", name, in.Key, want)
		}
	}
	for _, name := range []string{"dragon fruit", "", "fresh"} {
		if in, ok := Default().Resolve(name); ok {
			t.Errorf("Resolve(%q) = %q, want no match", name, in.Key)
		}
	}
}

func TestGrams(t *testing.T) {
	get := func(key string) *Ingredient {
		in, ok := Default().Get(key)
		if !ok {
			t.Fatalf("%s: not found", key)
		}
		return in
	}
	tests := []struct {
		key  string
		qty  float64
		unit Unit
		want float64
	}{
		{"olive oil", 1, Tablespoon, 13.5}, // USDA: 1 tablespoon = 13.5 g
		{"flour", 1, Cup, 125},             // USDA: 1 cup = 125 g
		{"egg", 2, Piece, 100},             // USDA: 1 large = 50 g
		{"garlic", 3, Piece, 9},            // USDA: 1 clove = 3 g
		{"ground beef", 1, Pound, 453.592},
		{"milk", 1, Liter, 1031.3},
	}
	for _, tt := range tests {
		got, err := get(tt.key).Grams(tt.qty, tt.unit)
		if err != nil {
			t.Errorf("%v %s %s: %v", tt.qty, tt.unit, tt.key, err)
			continue
		}
		if math.Abs(got-tt.want) > 0.1 {
			t.Errorf("%v %s %s = %.2f g, want %.2f", tt.qty, tt.unit, tt.key, got, tt.want)
		}
	}

	// No USDA weight for the unit: an error, not a guess.
	if _, err := get("chickpeas").Grams(1, Piece); err == nil {
		t.Error("1 piece of chickpeas: want an error")
	}
	if _, err := get("salmon").Grams(1, Cup); err == nil {
		t.Error("1 cup of salmon: want an error")
	}
	if _, err := get("salt").Grams(-1, Gram); err == nil {
		t.Error("negative quantity: want an error")
	}
}

func TestParseUnit(t *testing.T) {
	tests := map[string]Unit{
		"g": Gram, "Grams": Gram, "tablespoons": Tablespoon, "Tbsp.": Tablespoon,
		"cups": Cup, "fl oz": FluidOunce, "cloves": Piece, "": Piece, "LBS": Pound,
	}
	for in, want := range tests {
		got, err := ParseUnit(in)
		if err != nil || got != want {
			t.Errorf("ParseUnit(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := ParseUnit("handful"); err == nil {
		t.Error(`ParseUnit("handful"): want an error`)
	}
}

func TestAnalyze(t *testing.T) {
	a := Default().Analyze([]Line{
		{Name: "chicken breast", Quantity: 200, Unit: "g"},
		{Name: "olive oil", Quantity: 1, Unit: "tbsp"},
		{Name: "dragon fruit", Quantity: 1, Unit: "piece"},
		{Name: "chickpeas", Quantity: 1, Unit: "piece"},
	}, 2)

	if a.Complete {
		t.Error("Complete = true with unmatched lines")
	}
	if len(a.Lines) != 2 || len(a.Unmatched) != 2 {
		t.Fatalf("got %d lines and %d unmatched, want 2 and 2", len(a.Lines), len(a.Unmatched))
	}
	// 200 g chicken breast = 240 kcal; 13.5 g olive oil = 119.3 kcal.
	if a.Total.Kcal != 359 {
		t.Errorf("total = %v kcal, want 359", a.Total.Kcal)
	}
	if a.PerServing.Kcal != 180 || a.PerServing.ProteinG != 22.5 {
		t.Errorf("per serving = %v kcal, %v g protein; want 180, 22.5", a.PerServing.Kcal, a.PerServing.ProteinG)
	}
	if a.Lines[0].USDAFDCID != 171077 {
		t.Errorf("chicken breast fdc_id = %d, want 171077", a.Lines[0].USDAFDCID)
	}
}

func TestAnalyzeComplete(t *testing.T) {
	a := Default().Analyze([]Line{{Name: "egg", Quantity: 1, Unit: "piece"}}, 0)
	if !a.Complete || a.Servings != 1 {
		t.Errorf("Complete = %v, Servings = %d; want true, 1", a.Complete, a.Servings)
	}
	if a.Total.Kcal != 72 { // 50 g × 143 kcal / 100 g = 71.5
		t.Errorf("one egg = %v kcal, want 72", a.Total.Kcal)
	}
}
