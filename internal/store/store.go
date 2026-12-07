// Package store holds one index in memory for queries.
//
// A Store is immutable once built: the service swaps in a new Store after
// each rebuild, so readers never lock. Building compiles every fact's scope
// once and fails on duplicate fact IDs.
package store

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/scope"
)

// Store is an immutable, queryable index.
type Store struct {
	ix       *model.Index
	byID     map[string]*model.Fact
	pos      map[string]int
	matchers [][]*scope.Matcher
	catalog  *extract.Catalog
	owners   []scope.OwnerRule
	bm       *bm25
}

// Match is a fact that applies to a path, with the specificity of its
// narrowest matching pattern.
type Match struct {
	Fact        *model.Fact
	Specificity int
}

// Hit is a search result.
type Hit struct {
	Fact  *model.Fact
	Score float64
}

// New builds a Store.
func New(ix *model.Index) (*Store, error) {
	s := &Store{ix: ix, byID: map[string]*model.Fact{}, pos: map[string]int{}, catalog: &extract.Catalog{Components: ix.Components}}
	s.matchers = make([][]*scope.Matcher, len(ix.Facts))
	for i := range ix.Facts {
		f := &ix.Facts[i]
		if _, dup := s.byID[f.ID]; dup {
			return nil, fmt.Errorf("store: duplicate fact id %s", f.ID)
		}
		s.byID[f.ID] = f
		s.pos[f.ID] = i
		for _, p := range f.Scope.Patterns {
			if m, err := scope.Compile(p); err == nil {
				s.matchers[i] = append(s.matchers[i], m)
			}
		}
		if a := f.Attrs.Ownership; a != nil && isCodeowners(f) {
			s.owners = append(s.owners, scope.OwnerRule{Pattern: f.Scope.Patterns[0], Owners: a.Owners, Section: a.Section, Exclude: a.Exclude, Order: a.Order, Ref: f.ID})
		}
	}
	s.bm = newBM25(ix.Facts)
	return s, nil
}

// Index returns the underlying index. Callers must not modify it.
func (s *Store) Index() *model.Index { return s.ix }

// Fact returns the fact with the given ID, or nil.
func (s *Store) Fact(id string) *model.Fact { return s.byID[id] }

// Applicable returns every fact whose scope matches path, in index order.
func (s *Store) Applicable(path string) []Match {
	var out []Match
	for i := range s.ix.Facts {
		best := -1
		for _, m := range s.matchers[i] {
			if m.Match(path) && m.Specificity() > best {
				best = m.Specificity()
			}
		}
		if best >= 0 {
			out = append(out, Match{Fact: &s.ix.Facts[i], Specificity: best})
		}
	}
	return out
}

// Component returns the component containing path (longest root), or nil.
func (s *Store) Component(path string) *model.Component { return s.catalog.ComponentFor(path) }

// ComponentByName returns the component with the given name or alias, or nil.
func (s *Store) ComponentByName(name string) *model.Component { return s.catalog.ByName(name) }

// ComponentByID returns a component, or nil.
func (s *Store) ComponentByID(id string) *model.Component {
	for i := range s.ix.Components {
		if s.ix.Components[i].ID == id {
			return &s.ix.Components[i]
		}
	}
	return nil
}

// Owners returns path's owners from CODEOWNERS and the sources of the rules
// that decided them. Without a CODEOWNERS match it falls back to the
// Backstage owner of the enclosing component.
func (s *Store) Owners(path string) ([]string, []model.Source) {
	var owners []string
	var srcs []model.Source
	for _, r := range scope.WinningRules(s.owners, path) {
		owners = append(owners, r.Owners...)
		if f := s.byID[r.Ref]; f != nil {
			srcs = append(srcs, f.Sources...)
		}
	}
	if len(owners) > 0 {
		return model.SortedSet(owners), srcs
	}
	best := -1
	for _, m := range s.Applicable(path) {
		f := m.Fact
		if f.Kind != model.Ownership || f.Attrs.Ownership == nil || isCodeowners(f) || m.Specificity < best {
			continue
		}
		if m.Specificity > best {
			best, owners, srcs = m.Specificity, nil, nil
		}
		owners = append(owners, f.Attrs.Ownership.Owners...)
		srcs = append(srcs, f.Sources...)
	}
	return model.SortedSet(owners), srcs
}

// isCodeowners reports whether f is a CODEOWNERS rule (as opposed to a
// Backstage owner, which is scoped to a directory).
func isCodeowners(f *model.Fact) bool {
	if len(f.Scope.Patterns) != 1 {
		return false
	}
	d := f.Scope.Patterns[0].Dialect
	return d == "github" || d == "gitlab"
}

// EdgesTo returns edges pointing at id.
func (s *Store) EdgesTo(id string) []model.Edge {
	var out []model.Edge
	for _, e := range s.ix.Edges {
		if e.To == id {
			out = append(out, e)
		}
	}
	return out
}

// Search ranks facts against q with BM25, optionally filtered to kinds and
// to facts applicable to any of paths. Ties break by kind then ID.
func (s *Store) Search(q string, kinds []model.Kind, paths []string, limit int) []Hit {
	scores := s.bm.score(q)
	var hits []Hit
	for i, sc := range scores {
		if sc <= 0 {
			continue
		}
		f := &s.ix.Facts[i]
		if len(kinds) > 0 && !slices.Contains(kinds, f.Kind) {
			continue
		}
		if len(paths) > 0 && !s.appliesToAny(i, paths) {
			continue
		}
		hits = append(hits, Hit{Fact: f, Score: sc})
	}
	slices.SortFunc(hits, func(a, b Hit) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Fact.Kind, b.Fact.Kind), cmp.Compare(a.Fact.ID, b.Fact.ID))
	})
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

// Relevance scores the facts ids against q, which may hold path words and
// a task description, comparing them with each other only (see
// subsetScore). Unknown IDs are skipped; facts scoring zero are left out.
func (s *Store) Relevance(q string, ids []string) map[string]float64 {
	var idxs []int
	for _, id := range ids {
		if i, ok := s.pos[id]; ok {
			idxs = append(idxs, i)
		}
	}
	out := map[string]float64{}
	for k, sc := range s.bm.subsetScore(q, idxs) {
		if sc > 0 {
			out[s.ix.Facts[idxs[k]].ID] = sc
		}
	}
	return out
}

func (s *Store) appliesToAny(i int, paths []string) bool {
	for _, p := range paths {
		for _, m := range s.matchers[i] {
			if m.Match(p) {
				return true
			}
		}
		for _, l := range s.ix.Facts[i].Links.Paths {
			if extract.UnderDir(l, strings.TrimSuffix(p, "/")) {
				return true
			}
		}
	}
	return false
}
