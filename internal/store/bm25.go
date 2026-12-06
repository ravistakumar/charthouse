package store

import (
	"math"
	"regexp"
	"strings"

	"github.com/ravistakumar/charthouse/internal/model"
)

const (
	k1 = 1.2
	b  = 0.75
)

// bm25 is a small Okapi BM25 index over fact text. Titles count twice.
type bm25 struct {
	docs  []map[string]int
	lens  []int
	avg   float64
	df    map[string]int
	total int
}

var wordRe = regexp.MustCompile(`[\p{L}\p{N}]+`)

func terms(s string) []string { return wordRe.FindAllString(strings.ToLower(s), -1) }

func factText(f *model.Fact) string {
	parts := []string{f.Title, f.Title, f.Body, f.ID, string(f.Kind)}
	if a := f.Attrs.Incident; a != nil {
		parts = append(parts, a.IncidentID, a.Lesson)
	}
	if a := f.Attrs.Convention; a != nil && a.Section != "" {
		parts = append(parts, a.Section)
	}
	if a := f.Attrs.Decision; a != nil && a.Number != "" {
		parts = append(parts, "adr", a.Number)
	}
	if a := f.Attrs.Ownership; a != nil {
		parts = append(parts, strings.Join(a.Owners, " "), "owner owns codeowners")
	}
	for _, s := range f.Sources {
		parts = append(parts, s.Path)
	}
	return strings.Join(parts, " ")
}

func newBM25(facts []model.Fact) *bm25 {
	x := &bm25{df: map[string]int{}, total: len(facts)}
	sum := 0
	for i := range facts {
		tf := map[string]int{}
		ts := terms(factText(&facts[i]))
		for _, t := range ts {
			tf[t]++
		}
		for t := range tf {
			x.df[t]++
		}
		x.docs = append(x.docs, tf)
		x.lens = append(x.lens, len(ts))
		sum += len(ts)
	}
	if len(facts) > 0 {
		x.avg = float64(sum) / float64(len(facts))
	}
	return x
}

func (x *bm25) score(q string) []float64 {
	out := make([]float64, len(x.docs))
	seen := map[string]bool{}
	for _, t := range terms(q) {
		if seen[t] {
			continue
		}
		seen[t] = true
		df := x.df[t]
		if df == 0 {
			continue
		}
		idf := math.Log(1 + (float64(x.total)-float64(df)+0.5)/(float64(df)+0.5))
		for i, tf := range x.docs {
			f := float64(tf[t])
			if f == 0 {
				continue
			}
			out[i] += idf * f * (k1 + 1) / (f + k1*(1-b+b*float64(x.lens[i])/x.avg))
		}
	}
	return out
}
