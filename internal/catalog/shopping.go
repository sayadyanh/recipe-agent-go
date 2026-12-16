package catalog

import (
	"fmt"
	"math"
	"sort"

	"github.com/sayadyanh/recipe-agent-go/internal/nutrition"
)

// Order is one recipe to shop for and the servings wanted.
type Order struct {
	ID       string `json:"id"`
	Servings int    `json:"servings,omitempty"`
}

// ShoppingItem is one ingredient to buy, summed across recipes.
type ShoppingItem struct {
	Item    string   `json:"item"`
	Amount  string   `json:"amount"`
	Grams   float64  `json:"grams"`
	Recipes []string `json:"recipes"`
}

// AisleGroup is the items to buy in one store aisle.
type AisleGroup struct {
	Aisle string         `json:"aisle"`
	Items []ShoppingItem `json:"items"`
}

// ShoppingList is a list grouped by aisle in walking order.
type ShoppingList struct {
	Aisles []AisleGroup `json:"aisles"`
	Count  int          `json:"item_count"`
}

var aisleOrder = []string{"Produce", "Meat & seafood", "Dairy & eggs", "Refrigerated", "Bakery", "Pantry", "Canned goods", "Baking", "Spices", "Frozen"}

// ShoppingList combines the ingredients of several recipes. Amounts of the same
// ingredient are added together: in their own unit when every recipe uses the
// same one ("7 cloves of garlic"), or in grams when units differ. Whole items
// are rounded up, since a shop sells whole onions.
func (c *Catalog) ShoppingList(orders []Order) (ShoppingList, error) {
	type acc struct {
		in      *nutrition.Ingredient
		byUnit  map[nutrition.Unit]float64
		grams   float64
		recipes []string
	}
	items := map[string]*acc{}
	var keys []string
	for _, o := range orders {
		r, ok := c.Get(o.ID)
		if !ok {
			return ShoppingList{}, fmt.Errorf("unknown recipe id %q", o.ID)
		}
		servings := o.Servings
		if servings < 1 {
			servings = r.Servings
		}
		f := float64(servings) / float64(r.Servings)
		for _, l := range r.lines {
			a, ok := items[l.ingredient.Key]
			if !ok {
				a = &acc{in: l.ingredient, byUnit: map[nutrition.Unit]float64{}}
				items[l.ingredient.Key] = a
				keys = append(keys, l.ingredient.Key)
			}
			a.byUnit[l.unit] += l.Qty * f
			a.grams += l.grams * f
			if len(a.recipes) == 0 || a.recipes[len(a.recipes)-1] != r.ID {
				a.recipes = append(a.recipes, r.ID)
			}
		}
	}

	groups := map[string][]ShoppingItem{}
	for _, k := range keys {
		a := items[k]
		var amount string
		if len(a.byUnit) == 1 {
			for u, q := range a.byUnit {
				if u == nutrition.Piece {
					q = math.Ceil(q - 1e-9) // whole onions and lemons, not 1¾
				}
				amount = describe(a.in, roundQty(q, u), u)
			}
		} else {
			amount = describe(a.in, roundGrams(a.grams), nutrition.Gram)
		}
		groups[a.in.Aisle] = append(groups[a.in.Aisle], ShoppingItem{
			Item:    k,
			Amount:  amount,
			Grams:   roundGrams(a.grams),
			Recipes: a.recipes,
		})
	}

	var list ShoppingList
	for _, aisle := range aisleOrder {
		its := groups[aisle]
		if len(its) == 0 {
			continue
		}
		sort.Slice(its, func(i, j int) bool { return its[i].Item < its[j].Item })
		list.Aisles = append(list.Aisles, AisleGroup{Aisle: aisle, Items: its})
		list.Count += len(its)
		delete(groups, aisle)
	}
	if len(groups) > 0 {
		return ShoppingList{}, fmt.Errorf("ingredients in an aisle with no place in the store order: %v", groups)
	}
	return list, nil
}
