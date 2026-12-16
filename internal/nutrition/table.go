// Package nutrition turns ingredient amounts into nutrition facts, computed in
// code from USDA data rather than estimated by a language model.
package nutrition

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
)

//go:embed data/ingredients.json
var ingredientsJSON []byte

// Nutrients holds nutrition facts for some amount of food.
type Nutrients struct {
	Kcal     float64 `json:"kcal"`
	ProteinG float64 `json:"protein_g"`
	FatG     float64 `json:"fat_g"`
	CarbsG   float64 `json:"carbs_g"`
	FiberG   float64 `json:"fiber_g"`
	SugarG   float64 `json:"sugar_g"`
	SodiumMg float64 `json:"sodium_mg"`
}

// Add returns the sum of n and o.
func (n Nutrients) Add(o Nutrients) Nutrients {
	return Nutrients{
		Kcal:     n.Kcal + o.Kcal,
		ProteinG: n.ProteinG + o.ProteinG,
		FatG:     n.FatG + o.FatG,
		CarbsG:   n.CarbsG + o.CarbsG,
		FiberG:   n.FiberG + o.FiberG,
		SugarG:   n.SugarG + o.SugarG,
		SodiumMg: n.SodiumMg + o.SodiumMg,
	}
}

// Scale returns n multiplied by f.
func (n Nutrients) Scale(f float64) Nutrients {
	return Nutrients{
		Kcal:     n.Kcal * f,
		ProteinG: n.ProteinG * f,
		FatG:     n.FatG * f,
		CarbsG:   n.CarbsG * f,
		FiberG:   n.FiberG * f,
		SugarG:   n.SugarG * f,
		SodiumMg: n.SodiumMg * f,
	}
}

// Rounded rounds for display: whole calories and milligrams, grams to one decimal.
func (n Nutrients) Rounded() Nutrients {
	return Nutrients{
		Kcal:     math.Round(n.Kcal),
		ProteinG: round1(n.ProteinG),
		FatG:     round1(n.FatG),
		CarbsG:   round1(n.CarbsG),
		FiberG:   round1(n.FiberG),
		SugarG:   round1(n.SugarG),
		SodiumMg: math.Round(n.SodiumMg),
	}
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// PieceWeight is the USDA weight of one whole item, such as one large egg.
type PieceWeight struct {
	Label string  `json:"label"`
	Grams float64 `json:"grams"`
}

// USDARef points at the USDA FoodData Central record behind an ingredient.
type USDARef struct {
	FDCID       int    `json:"fdc_id"`
	Description string `json:"description"`
}

// Ingredient is one row of the nutrition table.
type Ingredient struct {
	Key        string       `json:"key"`
	Name       string       `json:"name"`
	Aliases    []string     `json:"aliases"`
	Contains   []string     `json:"contains"`
	Aisle      string       `json:"aisle"`
	USDA       USDARef      `json:"usda"`
	Per100g    Nutrients    `json:"per_100g"`
	Piece      *PieceWeight `json:"piece,omitempty"`
	GramsPerML float64      `json:"grams_per_ml,omitempty"`
}

// Grams converts an amount of this ingredient to grams. Volumes need a USDA
// density and pieces need a USDA piece weight; without one it returns an error
// instead of guessing.
func (in *Ingredient) Grams(qty float64, u Unit) (float64, error) {
	if qty < 0 || math.IsNaN(qty) || math.IsInf(qty, 0) {
		return 0, fmt.Errorf("quantity must be a positive number, got %v", qty)
	}
	if g, ok := massGrams[u]; ok {
		return qty * g, nil
	}
	if ml, ok := volumeML[u]; ok {
		if in.GramsPerML == 0 {
			return 0, fmt.Errorf("no USDA volume weight for %s; give the amount in grams", in.Key)
		}
		return qty * ml * in.GramsPerML, nil
	}
	if u == Piece {
		if in.Piece == nil {
			return 0, fmt.Errorf("no USDA piece weight for %s; give the amount in grams", in.Key)
		}
		return qty * in.Piece.Grams, nil
	}
	return 0, fmt.Errorf("unsupported unit %q", u)
}

// NutrientsFor returns the nutrition facts for the given weight.
func (in *Ingredient) NutrientsFor(grams float64) Nutrients {
	return in.Per100g.Scale(grams / 100)
}

// Table is the ingredient nutrition table.
type Table struct {
	Source string
	list   []*Ingredient
	byName map[string]*Ingredient
}

var defaultTable = sync.OnceValue(func() *Table {
	t, err := Load(ingredientsJSON)
	if err != nil {
		panic("embedded ingredients.json: " + err.Error())
	}
	return t
})

// Default returns the table embedded in the binary.
func Default() *Table { return defaultTable() }

// Load parses a table in the format written by scripts/usda/build_ingredients.py.
func Load(data []byte) (*Table, error) {
	var doc struct {
		Source      string        `json:"source"`
		Ingredients []*Ingredient `json:"ingredients"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	t := &Table{Source: doc.Source, byName: map[string]*Ingredient{}}
	for _, in := range doc.Ingredients {
		names := append([]string{in.Key}, in.Aliases...)
		for _, n := range names {
			n = normalize(n)
			if prev, dup := t.byName[n]; dup {
				return nil, fmt.Errorf("name %q is used by both %q and %q", n, prev.Key, in.Key)
			}
			t.byName[n] = in
		}
		t.list = append(t.list, in)
	}
	sort.Slice(t.list, func(i, j int) bool { return t.list[i].Key < t.list[j].Key })
	return t, nil
}

// Ingredients returns every ingredient, sorted by key.
func (t *Table) Ingredients() []*Ingredient { return t.list }

// Get returns the ingredient with exactly this key.
func (t *Table) Get(key string) (*Ingredient, bool) {
	in, ok := t.byName[normalize(key)]
	if ok && in.Key != key {
		return nil, false
	}
	return in, ok
}

// descriptors are words a cook adds that don't change which food it is.
var descriptors = map[string]bool{
	"fresh": true, "chopped": true, "minced": true, "diced": true, "sliced": true,
	"grated": true, "large": true, "medium": true, "small": true, "raw": true,
	"finely": true, "thinly": true, "roughly": true, "whole": true, "organic": true,
	"ripe": true, "peeled": true, "crushed": true, "shredded": true, "cubed": true,
}

// Resolve finds the ingredient a cook means by name. It tries the exact name
// or alias, then the singular, then the name without descriptive words such as
// "fresh" or "diced". It never guesses beyond that: an unknown name is
// reported to the caller, not mapped to the nearest food.
func (t *Table) Resolve(name string) (*Ingredient, bool) {
	n := normalize(name)
	if in, ok := t.lookup(n); ok {
		return in, true
	}
	var kept []string
	for _, w := range strings.Fields(n) {
		if !descriptors[w] {
			kept = append(kept, w)
		}
	}
	if len(kept) > 0 {
		return t.lookup(strings.Join(kept, " "))
	}
	return nil, false
}

func (t *Table) lookup(n string) (*Ingredient, bool) {
	if in, ok := t.byName[n]; ok {
		return in, true
	}
	for _, s := range singulars(n) {
		if in, ok := t.byName[s]; ok {
			return in, true
		}
	}
	return nil, false
}

func singulars(n string) []string {
	var out []string
	switch {
	case strings.HasSuffix(n, "ies"):
		out = append(out, strings.TrimSuffix(n, "ies")+"y")
	case strings.HasSuffix(n, "oes"):
		out = append(out, strings.TrimSuffix(n, "es"))
	}
	if strings.HasSuffix(n, "s") && !strings.HasSuffix(n, "ss") {
		out = append(out, strings.TrimSuffix(n, "s"))
	}
	return out
}

func normalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.IndexByte(s, '('); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, ','); i >= 0 {
		s = s[:i]
	}
	s = strings.NewReplacer("-", " ", "_", " ").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}
