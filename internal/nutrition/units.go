package nutrition

import (
	"fmt"
	"strings"
)

// Unit is a unit of measure for an ingredient amount.
type Unit string

const (
	Gram       Unit = "g"
	Kilogram   Unit = "kg"
	Ounce      Unit = "oz"
	Pound      Unit = "lb"
	Milliliter Unit = "ml"
	Liter      Unit = "l"
	Teaspoon   Unit = "tsp"
	Tablespoon Unit = "tbsp"
	Cup        Unit = "cup"
	FluidOunce Unit = "fl_oz"
	Piece      Unit = "piece"
)

// Units lists every unit the tools accept, in a stable order.
var Units = []Unit{Gram, Kilogram, Ounce, Pound, Milliliter, Liter, Teaspoon, Tablespoon, Cup, FluidOunce, Piece}

var massGrams = map[Unit]float64{
	Gram:     1,
	Kilogram: 1000,
	Ounce:    28.3495,
	Pound:    453.592,
}

// US customary measures.
var volumeML = map[Unit]float64{
	Milliliter: 1,
	Liter:      1000,
	Teaspoon:   4.92892,
	Tablespoon: 14.7868,
	Cup:        236.588,
	FluidOunce: 29.5735,
}

var unitAliases = map[string]Unit{
	"g": Gram, "gram": Gram, "grams": Gram, "gr": Gram,
	"kg": Kilogram, "kilogram": Kilogram, "kilograms": Kilogram,
	"oz": Ounce, "ounce": Ounce, "ounces": Ounce,
	"lb": Pound, "lbs": Pound, "pound": Pound, "pounds": Pound,
	"ml": Milliliter, "milliliter": Milliliter, "milliliters": Milliliter, "millilitre": Milliliter, "millilitres": Milliliter,
	"l": Liter, "liter": Liter, "liters": Liter, "litre": Liter, "litres": Liter,
	"tsp": Teaspoon, "teaspoon": Teaspoon, "teaspoons": Teaspoon,
	"tbsp": Tablespoon, "tablespoon": Tablespoon, "tablespoons": Tablespoon,
	"cup": Cup, "cups": Cup,
	"fl_oz": FluidOunce, "fl oz": FluidOunce, "fluid ounce": FluidOunce, "fluid ounces": FluidOunce,
	"piece": Piece, "pieces": Piece, "pc": Piece, "pcs": Piece, "whole": Piece, "each": Piece,
	"clove": Piece, "cloves": Piece, "stalk": Piece, "stalks": Piece, "": Piece,
}

// ParseUnit reads a unit as a cook might write it ("tablespoons", "Tbsp", "cloves").
// An empty unit means a count of whole items.
func ParseUnit(s string) (Unit, error) {
	key := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(s, ".")))
	if u, ok := unitAliases[key]; ok {
		return u, nil
	}
	return "", fmt.Errorf("unknown unit %q (use one of g, kg, oz, lb, ml, l, tsp, tbsp, cup, fl_oz, piece)", s)
}
