package nutrition

import (
	"fmt"
	"math"
)

// Line is one ingredient amount to analyze.
type Line struct {
	Name     string  `json:"name"`
	Quantity float64 `json:"quantity"`
	Unit     string  `json:"unit"`
}

// LineFacts is the analysis of one line that matched the table.
type LineFacts struct {
	Input     string    `json:"input"`
	Matched   string    `json:"matched"`
	USDAFDCID int       `json:"usda_fdc_id"`
	Grams     float64   `json:"grams"`
	Nutrients Nutrients `json:"nutrients"`
}

// Problem is a line that could not be analyzed, with the reason.
type Problem struct {
	Input  string `json:"input"`
	Reason string `json:"reason"`
}

// Analysis is the result of Analyze.
type Analysis struct {
	Lines      []LineFacts `json:"lines"`
	Unmatched  []Problem   `json:"unmatched"`
	Servings   int         `json:"servings"`
	Total      Nutrients   `json:"total"`
	PerServing Nutrients   `json:"per_serving"`
	Complete   bool        `json:"complete"`
	Source     string      `json:"source"`
}

// Analyze computes nutrition facts for a list of ingredient amounts. Lines it
// cannot match or convert are listed in Unmatched and left out of the totals,
// and Complete is false, so a caller never mistakes a partial total for a full one.
func (t *Table) Analyze(lines []Line, servings int) Analysis {
	if servings < 1 {
		servings = 1
	}
	a := Analysis{Lines: []LineFacts{}, Unmatched: []Problem{}, Servings: servings, Source: t.Source}
	for _, l := range lines {
		input := fmt.Sprintf("%g %s %s", l.Quantity, l.Unit, l.Name)
		in, ok := t.Resolve(l.Name)
		if !ok {
			a.Unmatched = append(a.Unmatched, Problem{input, fmt.Sprintf("%q is not in the ingredient table", l.Name)})
			continue
		}
		u, err := ParseUnit(l.Unit)
		if err != nil {
			a.Unmatched = append(a.Unmatched, Problem{input, err.Error()})
			continue
		}
		g, err := in.Grams(l.Quantity, u)
		if err != nil {
			a.Unmatched = append(a.Unmatched, Problem{input, err.Error()})
			continue
		}
		n := in.NutrientsFor(g)
		a.Total = a.Total.Add(n)
		a.Lines = append(a.Lines, LineFacts{
			Input:     input,
			Matched:   in.Name,
			USDAFDCID: in.USDA.FDCID,
			Grams:     math.Round(g*10) / 10,
			Nutrients: n.Rounded(),
		})
	}
	a.PerServing = a.Total.Scale(1 / float64(servings)).Rounded()
	a.Total = a.Total.Rounded()
	a.Complete = len(a.Unmatched) == 0
	return a
}
