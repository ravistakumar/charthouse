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

// stopwords are left out of queries, not of documents: in "what happened
// in INC-482" only "happened", "inc" and "482" should rank results.
// Negations (no, not, never) and modal verbs that make a rule (must,
// should, shall, may, might) carry meaning and are kept.
var stopwords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a an the and or but if then so of in on at to for with by from
		into onto about as is are was were be been being am do does did done doing have has had
		having it its this that these those there here what which who whom whose why how when where
		we our ours us you your yours i me my mine he she they them their his her
		can could would will just also very any some all each
		there's what's it's`) {
		stopwords[w] = true
	}
}

// queryTerms are the terms of q without stopwords, or all of them when q
// has nothing else.
func queryTerms(q string) []string {
	all := terms(q)
	var out []string
	for _, t := range all {
		if !stopwords[t] {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return all
	}
	return out
}

func factText(f *model.Fact) string {
	// The ID without its kind prefix: "inc_…" would make the word "inc" in
	// any query about INC-482 match every incident.
	_, id, _ := strings.Cut(f.ID, "_")
	parts := []string{f.Title, f.Title, f.Body, id, string(f.Kind)}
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
	for _, t := range queryTerms(q) {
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
