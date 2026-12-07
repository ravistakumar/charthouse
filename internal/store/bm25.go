package store

import (
	"math"
	"regexp"
	"strings"
	"unicode"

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

// terms splits s into lowercase search terms, the same way for documents
// and queries. A camelCase word also yields its parts ("formatPrice" gives
// formatprice, format and price), and plurals fold onto their singular, so
// "price" finds "prices" and "formatPrice".
func terms(s string) []string {
	var out []string
	for _, w := range wordRe.FindAllString(s, -1) {
		out = append(out, stem(strings.ToLower(w)))
		if parts := camelParts(w); len(parts) > 1 {
			for _, p := range parts {
				out = append(out, stem(strings.ToLower(p)))
			}
		}
	}
	return out
}

// camelParts splits w where a lowercase letter is followed by an uppercase one.
func camelParts(w string) []string {
	var parts []string
	start := 0
	rs := []rune(w)
	for i := 1; i < len(rs); i++ {
		if unicode.IsLower(rs[i-1]) && unicode.IsUpper(rs[i]) {
			parts = append(parts, string(rs[start:i]))
			start = i
		}
	}
	return append(parts, string(rs[start:]))
}

// stem folds a regular English plural onto its singular: policies → policy,
// processes → process, prices → price. Words ending in ss, us or is are left
// alone (process, status, analysis), and so is anything of three letters or
// fewer.
func stem(w string) string {
	switch {
	case len(w) <= 3:
		return w
	case strings.HasSuffix(w, "ies") && len(w) > 4:
		return w[:len(w)-3] + "y"
	case strings.HasSuffix(w, "sses"):
		return w[:len(w)-2]
	case strings.HasSuffix(w, "ss"), strings.HasSuffix(w, "us"), strings.HasSuffix(w, "is"):
		return w
	case strings.HasSuffix(w, "s"):
		return w[:len(w)-1]
	}
	return w
}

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
		stopwords[stem(w)] = true // query terms are compared after stemming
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

// subsetScore scores the documents idxs against q with IDF taken over the
// subset alone. A term in more than a quarter of a subset of eight or more
// documents tells them apart too little to count ("go" in a Go repository).
func (x *bm25) subsetScore(q string, idxs []int) []float64 {
	out := make([]float64, len(idxs))
	if len(idxs) == 0 {
		return out
	}
	n := float64(len(idxs))
	sum := 0
	for _, i := range idxs {
		sum += x.lens[i]
	}
	avg := float64(sum) / n
	seen := map[string]bool{}
	for _, t := range queryTerms(q) {
		if seen[t] {
			continue
		}
		seen[t] = true
		df := 0
		for _, i := range idxs {
			if x.docs[i][t] > 0 {
				df++
			}
		}
		if df == 0 || (len(idxs) >= 8 && 4*df > len(idxs)) {
			continue
		}
		idf := math.Log(1 + (n-float64(df)+0.5)/(float64(df)+0.5))
		for k, i := range idxs {
			f := float64(x.docs[i][t])
			if f == 0 {
				continue
			}
			out[k] += idf * f * (k1 + 1) / (f + k1*(1-b+b*float64(x.lens[i])/avg))
		}
	}
	return out
}
