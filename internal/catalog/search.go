package catalog

import (
	"math"
	"sort"
	"strings"
	"unicode"
)

// Query is a catalog search. Text is ranked with BM25; the other fields are
// hard filters, applied before ranking.
type Query struct {
	Text       string
	Diets      []Diet
	Meal       string
	MaxMinutes int
	Exclude    []string // ingredient names the recipe must not use
	Limit      int
}

// Hit is one search result.
type Hit struct {
	Recipe *Recipe
	Score  float64
}

// Search returns recipes that pass the filters, best match first. With no
// text it returns every recipe that passes, quickest first.
func (c *Catalog) Search(q Query) (hits []Hit, total int) {
	if q.Limit <= 0 {
		q.Limit = 5
	}
	excluded := c.excludedKeys(q.Exclude)
	terms := tokenize(q.Text)
	for i, r := range c.recipes {
		if !r.Fits(q.Diets) || (q.Meal != "" && r.Meal != q.Meal) || (q.MaxMinutes > 0 && r.Minutes > q.MaxMinutes) {
			continue
		}
		if usesAny(r, excluded) {
			continue
		}
		score := c.index.score(i, terms)
		if len(terms) > 0 && score == 0 {
			continue
		}
		hits = append(hits, Hit{Recipe: r, Score: math.Round(score*100) / 100})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		if hits[i].Recipe.Minutes != hits[j].Recipe.Minutes {
			return hits[i].Recipe.Minutes < hits[j].Recipe.Minutes
		}
		return hits[i].Recipe.ID < hits[j].Recipe.ID
	})
	total = len(hits)
	if len(hits) > q.Limit {
		hits = hits[:q.Limit]
	}
	return hits, total
}

// groupFlags maps words for food groups onto ingredient flags, so excluding
// "dairy" or "seafood" works as a cook expects.
var groupFlags = map[string][]string{
	"dairy": {"dairy"}, "egg": {"egg"}, "gluten": {"gluten"}, "soy": {"soy"}, "sesame": {"sesame"},
	"meat": {"meat", "poultry"}, "poultry": {"poultry"}, "fish": {"fish"}, "shellfish": {"shellfish"},
	"seafood": {"fish", "shellfish"}, "nut": {"peanut", "tree_nut"}, "peanut": {"peanut"}, "honey": {"honey"},
}

// excludedKeys maps the names to exclude onto ingredient keys. A name can be an
// ingredient ("mushrooms"), a food group ("dairy", "seafood"), or a word that
// appears in ingredient names ("beef", "chicken").
func (c *Catalog) excludedKeys(names []string) map[string]bool {
	keys := map[string]bool{}
	for _, n := range names {
		words := tokenize(n)
		flags := groupFlags[strings.Join(words, " ")] // "eggs" also rules out egg noodles
		exact, resolved := c.table.Resolve(n)
		if resolved {
			keys[exact.Key] = true
		}
		if len(words) == 0 || (resolved && flags == nil) {
			continue
		}
		for _, in := range c.table.Ingredients() {
			byName := !resolved && containsAll(tokenize(in.Key+" "+in.Name), words)
			if byName || hasAny(in.Contains, flags) {
				keys[in.Key] = true
			}
		}
	}
	return keys
}

func hasAny(have, want []string) bool {
	for _, h := range have {
		for _, w := range want {
			if h == w {
				return true
			}
		}
	}
	return false
}

func usesAny(r *Recipe, keys map[string]bool) bool {
	for _, l := range r.lines {
		if keys[l.ingredient.Key] {
			return true
		}
	}
	return false
}

func containsAll(have, want []string) bool {
	set := map[string]bool{}
	for _, h := range have {
		set[h] = true
	}
	for _, w := range want {
		if !set[w] {
			return false
		}
	}
	return true
}

// index is a BM25 index over recipe text. Fields are weighted by repeating
// their terms: the name counts three times, cuisine and meal twice, and the
// ingredients and summary once.
type index struct {
	docs   []map[string]float64
	lens   []float64
	avgLen float64
	df     map[string]int
}

const (
	bm25K1 = 1.2
	bm25B  = 0.75
)

func newIndex(recipes []*Recipe) *index {
	ix := &index{df: map[string]int{}}
	var sum float64
	for _, r := range recipes {
		tf := map[string]float64{}
		add := func(text string, weight float64) {
			for _, t := range tokenize(text) {
				tf[t] += weight
			}
		}
		add(r.Name, 3)
		add(r.Cuisine+" "+r.Meal, 2)
		for _, l := range r.lines {
			add(l.ingredient.Key, 1)
		}
		add(r.Summary, 1)
		for _, d := range r.Diets {
			add(strings.ReplaceAll(string(d), "_", " "), 1)
		}
		var n float64
		for t, f := range tf {
			ix.df[t]++
			n += f
		}
		ix.docs = append(ix.docs, tf)
		ix.lens = append(ix.lens, n)
		sum += n
	}
	if len(recipes) > 0 {
		ix.avgLen = sum / float64(len(recipes))
	}
	return ix
}

func (ix *index) score(doc int, terms []string) float64 {
	n := float64(len(ix.docs))
	var s float64
	for _, t := range terms {
		f := ix.docs[doc][t]
		if f == 0 {
			continue
		}
		df := float64(ix.df[t])
		idf := math.Log(1 + (n-df+0.5)/(df+0.5))
		s += idf * f * (bm25K1 + 1) / (f + bm25K1*(1-bm25B+bm25B*ix.lens[doc]/ix.avgLen))
	}
	return s
}

var stopwords = map[string]bool{
	"a": true, "an": true, "and": true, "the": true, "with": true, "for": true, "of": true,
	"in": true, "on": true, "to": true, "me": true, "my": true, "i": true, "some": true,
	"recipe": true, "recipes": true, "dish": true, "dishes": true, "something": true,
	"want": true, "make": true, "food": true, "meal": true, "meals": true, "idea": true, "ideas": true,
}

// tokenize lowercases, splits on anything that isn't a letter or digit, drops
// stopwords and strips plural endings, so "Tomatoes" and "tomato" match.
func tokenize(s string) []string {
	fields := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	out := fields[:0]
	for _, f := range fields {
		if stopwords[f] {
			continue
		}
		out = append(out, stem(f))
	}
	return out
}

func stem(w string) string {
	switch {
	case len(w) > 4 && strings.HasSuffix(w, "ies"):
		return strings.TrimSuffix(w, "ies") + "y"
	case len(w) > 4 && strings.HasSuffix(w, "oes"):
		return strings.TrimSuffix(w, "es")
	case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us"):
		return strings.TrimSuffix(w, "s")
	}
	return w
}
