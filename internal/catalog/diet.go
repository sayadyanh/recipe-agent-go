package catalog

import "fmt"

// Diet is a dietary label.
type Diet string

const (
	Vegan       Diet = "vegan"
	Vegetarian  Diet = "vegetarian"
	Pescatarian Diet = "pescatarian"
	GlutenFree  Diet = "gluten_free"
	DairyFree   Diet = "dairy_free"
	NutFree     Diet = "nut_free"
)

// Diets lists every label in a stable order.
var Diets = []Diet{Vegan, Vegetarian, Pescatarian, GlutenFree, DairyFree, NutFree}

// excludes maps each diet to the ingredient flags it rules out. A recipe gets
// a label only when none of its ingredients carries one of these flags, so
// labels follow from the ingredient list and can't drift from it. (Soy sauce
// carries "gluten", for example, so a stir-fry made with it is never labeled
// gluten-free; the same dish made with tamari is.)
var excludes = map[Diet][]string{
	Vegan:       {"meat", "poultry", "fish", "shellfish", "egg", "dairy", "honey"},
	Vegetarian:  {"meat", "poultry", "fish", "shellfish"},
	Pescatarian: {"meat", "poultry"},
	GlutenFree:  {"gluten"},
	DairyFree:   {"dairy"},
	NutFree:     {"peanut", "tree_nut"},
}

// ParseDiet validates a diet name.
func ParseDiet(s string) (Diet, error) {
	for _, d := range Diets {
		if string(d) == s {
			return d, nil
		}
	}
	return "", fmt.Errorf("unknown diet %q (use one of vegan, vegetarian, pescatarian, gluten_free, dairy_free, nut_free)", s)
}

func dietsFor(contains map[string]bool) []Diet {
	var out []Diet
	for _, d := range Diets {
		ok := true
		for _, f := range excludes[d] {
			if contains[f] {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, d)
		}
	}
	return out
}

// Fits reports whether the recipe carries every one of the given labels.
func (r *Recipe) Fits(diets []Diet) bool {
	for _, want := range diets {
		found := false
		for _, have := range r.Diets {
			if have == want {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
