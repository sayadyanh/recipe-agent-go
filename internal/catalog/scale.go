package catalog

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/sayadyanh/recipe-agent-go/internal/nutrition"
)

// ScaledLine is an ingredient line scaled to a number of servings.
type ScaledLine struct {
	Text  string  `json:"text"`
	Item  string  `json:"item"`
	Qty   float64 `json:"qty"`
	Unit  string  `json:"unit"`
	Grams float64 `json:"grams"`
	Aisle string  `json:"aisle"`
}

// Scaled returns the ingredient lines for the given number of servings.
func (r *Recipe) Scaled(servings int) []ScaledLine {
	if servings < 1 {
		servings = r.Servings
	}
	f := float64(servings) / float64(r.Servings)
	out := make([]ScaledLine, 0, len(r.lines))
	for _, l := range r.lines {
		qty := roundQty(l.Qty*f, l.unit)
		text := describe(l.ingredient, qty, l.unit)
		if l.Note != "" {
			text += ", " + l.Note
		}
		out = append(out, ScaledLine{
			Text:  text,
			Item:  l.ingredient.Key,
			Qty:   qty,
			Unit:  string(l.unit),
			Grams: roundGrams(l.grams * f),
			Aisle: l.ingredient.Aisle,
		})
	}
	return out
}

// roundQty rounds to amounts a cook can measure: quarters of a piece, cup or
// tablespoon, eighths of a teaspoon, whole grams and milliliters.
func roundQty(q float64, u nutrition.Unit) float64 {
	switch u {
	case nutrition.Piece, nutrition.Cup, nutrition.Tablespoon:
		return math.Max(0.25, math.Round(q*4)/4)
	case nutrition.Teaspoon:
		return math.Max(0.125, math.Round(q*8)/8)
	default:
		return roundGrams(q)
	}
}

func roundGrams(g float64) float64 {
	switch {
	case g >= 100:
		return math.Round(g/5) * 5
	case g >= 10:
		return math.Round(g)
	default:
		return math.Round(g*10) / 10
	}
}

// describe writes an amount the way a recipe would: "3 cloves of garlic",
// "2 large eggs", "½ medium red onion", "2 tbsp soy sauce", "600 g chicken thigh".
func describe(in *nutrition.Ingredient, qty float64, u nutrition.Unit) string {
	amount := formatQty(qty)
	if u != nutrition.Piece {
		return amount + " " + string(u) + " " + in.Key
	}
	label := in.Piece.Label
	if qty > 1 {
		label = plural(label)
	}
	if strings.Contains(in.Piece.Label, lastWord(in.Key)) {
		return amount + " " + label
	}
	return amount + " " + label + " of " + in.Key
}

var fractions = map[int]string{1: "⅛", 2: "¼", 3: "⅜", 4: "½", 5: "⅝", 6: "¾", 7: "⅞"}

func formatQty(q float64) string {
	whole := math.Floor(q)
	eighths := int(math.Round((q - whole) * 8))
	if eighths == 8 {
		whole, eighths = whole+1, 0
	}
	frac, ok := fractions[eighths]
	switch {
	case eighths == 0:
		return strconv.FormatFloat(whole, 'f', -1, 64)
	case !ok:
		return strconv.FormatFloat(q, 'f', -1, 64)
	case whole == 0:
		return frac
	default:
		return fmt.Sprintf("%g%s", whole, frac)
	}
}

func plural(label string) string {
	words := strings.Fields(label)
	last := words[len(words)-1]
	switch {
	case last == "tomato" || last == "potato":
		last += "es"
	case strings.HasSuffix(last, "s"):
	default:
		last += "s"
	}
	words[len(words)-1] = last
	return strings.Join(words, " ")
}

// lastWord returns the last word of s in the singular ("tomatoes" → "tomato").
func lastWord(s string) string {
	f := strings.Fields(s)
	w := f[len(f)-1]
	if strings.HasSuffix(w, "oes") {
		return strings.TrimSuffix(w, "es")
	}
	return strings.TrimSuffix(w, "s")
}
