package model

import (
	"cmp"
	"slices"
)

// FormatVersion is the index file format. It changes on any removal,
// rename, retype, reordering or ID-recipe change.
const FormatVersion = 1

// Header describes the repository state an index was built from.
type Header struct {
	Format  int    `json:"format"`
	Head    string `json:"head,omitempty"`
	Dirty   bool   `json:"dirty"`
	Shallow bool   `json:"shallow"`
	// NoHistory is set when the history pass was skipped on request, so
	// such an index is never reused by a run that wants history.
	NoHistory bool           `json:"no_history,omitempty"`
	State     string         `json:"state"`
	Counts    map[string]int `json:"counts"`
}

// Index is everything extracted from one repository state.
type Index struct {
	Header     Header
	Components []Component
	Facts      []Fact
	Edges      []Edge
	Warnings   []Warning
}

// Normalize sorts every list and set into its canonical order (see the
// index-format doc) and recomputes Header.Counts.
func (ix *Index) Normalize() {
	for i := range ix.Components {
		c := &ix.Components[i]
		c.Sources = sortSources(c.Sources)
		c.Aliases = SortedSet(c.Aliases)
	}
	slices.SortFunc(ix.Components, func(a, b Component) int {
		return cmp.Or(cmp.Compare(a.Root, b.Root), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	for i := range ix.Facts {
		normalizeFact(&ix.Facts[i])
	}
	slices.SortFunc(ix.Facts, func(a, b Fact) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.ID, b.ID))
	})
	slices.SortFunc(ix.Edges, func(a, b Edge) int {
		return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To), cmp.Compare(a.Fact, b.Fact))
	})
	ix.Edges = slices.Compact(ix.Edges)
	slices.SortFunc(ix.Warnings, func(a, b Warning) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Extractor, b.Extractor), cmp.Compare(a.Message, b.Message))
	})
	ix.Warnings = slices.Compact(ix.Warnings)

	ix.Header.Format = FormatVersion
	counts := map[string]int{
		"components": len(ix.Components),
		"edges":      len(ix.Edges),
		"warnings":   len(ix.Warnings),
	}
	for _, k := range Kinds {
		counts[string(k)] = 0
	}
	for _, f := range ix.Facts {
		counts[string(f.Kind)]++
	}
	ix.Header.Counts = counts
}

func normalizeFact(f *Fact) {
	f.Sources = sortSources(f.Sources)
	slices.SortFunc(f.Scope.Patterns, func(a, b Pattern) int {
		return cmp.Or(cmp.Compare(a.Dialect, b.Dialect), cmp.Compare(a.Base, b.Base), cmp.Compare(a.Expr, b.Expr))
	})
	f.Scope.Patterns = slices.Compact(f.Scope.Patterns)
	f.Links.Paths = SortedSet(f.Links.Paths)
	f.Links.Commits = SortedSet(f.Links.Commits)
	f.Links.Changed = SortedSet(f.Links.Changed)
	f.Links.Components = SortedSet(f.Links.Components)
	f.Anchor.Tokens = SortedSet(f.Anchor.Tokens)
	slices.SortFunc(f.Checks, func(a, b Check) int {
		return cmp.Or(cmp.Compare(a.Code, b.Code), cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Message, b.Message))
	})
	f.Checks = slices.Compact(f.Checks)
	if a := f.Attrs.Decision; a != nil {
		a.Supersedes = SortedSet(a.Supersedes)
		a.SupersededBy = SortedSet(a.SupersededBy)
		a.Mentions = SortedSet(a.Mentions)
	}
	if a := f.Attrs.Incident; a != nil {
		a.Refs = SortedSet(a.Refs)
	}
	if a := f.Attrs.Ownership; a != nil {
		a.Owners = SortedSet(a.Owners)
	}
	if a := f.Attrs.Convention; a != nil {
		a.Files = SortedSet(a.Files)
		a.Imports = SortedSet(a.Imports)
	}
}

func sortSources(s []Source) []Source {
	slices.SortFunc(s, func(a, b Source) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Start, b.Start), cmp.Compare(a.End, b.End), cmp.Compare(a.Commit, b.Commit))
	})
	return slices.Compact(s)
}

// SortedSet returns s sorted with duplicates and empty strings removed. It
// returns nil for an empty result so JSON omits the field.
func SortedSet(s []string) []string {
	out := slices.DeleteFunc(slices.Clone(s), func(v string) bool { return v == "" })
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) == 0 {
		return nil
	}
	return out
}
