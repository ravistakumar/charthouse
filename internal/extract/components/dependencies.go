package components

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/model"
)

// NewDependencies returns the dependencies extractor (knowledge phase).
//
// It reads the same files as New and keeps only references whose both ends
// resolve to catalog components (by root directory, else by name or alias;
// Python names compare the PEP 503 way):
//
//   - manifest: package.json dependencies, devDependencies, peerDependencies
//     and optionalDependencies (any version, "workspace:*" included); go.mod
//     require; Cargo dependencies by path or by crate name; pyproject
//     [project] dependencies and optional-dependencies (version specifiers
//     stripped) and Poetry dependency tables.
//   - compose: depends_on, list or map form.
//   - backstage: spec.dependsOn and spec.consumesApis, resolved by the name
//     after the last ":" or "/" ("component:default/money" -> "money").
//
// Each distinct (type, from, to) gives one fact:
//
//	ID      model.NewID(model.Dependency, type, fromComponentID, toComponentID)
//	Kind    model.Dependency, Extractor "dependencies"
//	Title   "<from name> depends on <to name>"
//	Attrs   Dependency{Type: type, From: from name, To: to name}
//	Scope   a "dir" pattern for each rooted end (a rootless end adds none)
//	Sources every line declaring it; Trust Derived; Status Active
//
// and one model.Edge{Type: EdgeDependsOn, From: fromID, To: toID, Fact: ID}.
// Self-dependencies, and dependencies between two rootless components
// (they would have no scope), are skipped. Parse problems are not reported
// again here; the catalog extractor already warned about them.
func NewDependencies() extract.Extractor { return depsExtractor{} }

type depsExtractor struct{}

func (depsExtractor) Name() string                  { return "dependencies" }
func (depsExtractor) Version() int                  { return 1 }
func (depsExtractor) Phase() extract.Phase          { return extract.PhaseKnowledge }
func (depsExtractor) Inputs(config.Config) []string { return slices.Clone(inputs) }
func (depsExtractor) UsesHistory() bool             { return false }

// Extract implements extract.Extractor.
func (x depsExtractor) Extract(ctx context.Context, in extract.Input, out extract.Emitter) error {
	if in.Catalog == nil || len(in.Catalog.Components) == 0 {
		return nil
	}
	p := parseAll(in.Snapshot)
	if err := ctx.Err(); err != nil {
		return err
	}
	r := newResolver(in.Catalog)
	var order []string
	facts := map[string]*model.Fact{}
	edges := map[string]model.Edge{}
	for _, rf := range p.refs {
		from, to := r.find(rf.from), r.find(rf.to)
		if from == nil || to == nil || from.ID == to.ID || from.Rootless && to.Rootless {
			continue
		}
		src := extract.Source(in.Snapshot, rf.file, rf.line, rf.line)
		id := model.NewID(model.Dependency, rf.typ, from.ID, to.ID)
		if f, ok := facts[id]; ok {
			if !slices.Contains(f.Sources, src) {
				f.Sources = append(f.Sources, src)
			}
			continue
		}
		var scope model.Scope
		for _, c := range []*model.Component{from, to} {
			if !c.Rootless {
				scope.Patterns = append(scope.Patterns, model.DirScope(c.Root).Patterns...)
			}
		}
		order = append(order, id)
		facts[id] = &model.Fact{
			ID:        id,
			Kind:      model.Dependency,
			Extractor: x.Name(),
			Title:     from.Name + " depends on " + to.Name,
			Scope:     scope,
			Sources:   []model.Source{src},
			Trust:     model.Derived,
			Status:    model.Active,
			Attrs:     model.Attrs{Dependency: &model.DependencyAttrs{Type: rf.typ, From: from.Name, To: to.Name}},
			Anchor:    model.Anchor{Path: rf.file},
		}
		edges[id] = model.Edge{Type: model.EdgeDependsOn, From: from.ID, To: to.ID, Fact: id}
	}
	for _, id := range order {
		out.Fact(*facts[id])
		out.Edge(edges[id])
	}
	return nil
}

// resolver finds catalog components by root or name.
type resolver struct {
	cat    *extract.Catalog
	byRoot map[string]*model.Component
	byPy   map[string]*model.Component
}

func newResolver(cat *extract.Catalog) *resolver {
	r := &resolver{cat: cat, byRoot: map[string]*model.Component{}, byPy: map[string]*model.Component{}}
	for i := range cat.Components {
		c := &cat.Components[i]
		if !c.Rootless {
			r.byRoot[c.Root] = c
		}
		for _, n := range append([]string{c.Name}, c.Aliases...) {
			if k := pyNorm(n); r.byPy[k] == nil {
				r.byPy[k] = c
			}
		}
	}
	return r
}

func (r *resolver) find(t target) *model.Component {
	if t.hasRoot {
		if c := r.byRoot[t.root]; c != nil {
			return c
		}
	}
	if t.name == "" {
		return nil
	}
	if c := r.cat.ByName(t.name); c != nil {
		return c
	}
	if t.python {
		return r.byPy[pyNorm(t.name)]
	}
	return nil
}

var pySep = regexp.MustCompile(`[-_.]+`)

// pyNorm normalises a Python distribution name (PEP 503).
func pyNorm(s string) string { return pySep.ReplaceAllString(strings.ToLower(s), "-") }
