// Package components finds the units a repository is made of and the
// dependencies between them.
//
// New is the catalog-phase extractor. It reads package manifests (go.mod,
// package.json, pyproject.toml, Cargo.toml), compose files and Backstage
// catalog-info files and emits one model.Component per root directory: every
// file that declares something rooted at the same directory folds into it.
// Its ID is model.ComponentID(root). A thing without a directory (a compose
// service built from an image, a Backstage API or Resource) is Rootless with
// ID model.ComponentID("name:" + name), unless a rooted component already
// carries that name, in which case it folds into that one.
//
// The component's Name and Kind come from the strongest declaration:
// Backstage metadata.name and spec.type (else the lowercase entity kind),
// then the compose service name with kind "service", then the manifest name
// with kind "go-module", "package", "python-package" or "crate". Ties go to
// the file that sorts first. Every other name is an alias, and so is the
// unscoped form of a scoped npm name ("@acme/money" also answers to
// "money"). Sources cite the line declaring the name, one per file.
//
// NewDependencies is the knowledge-phase extractor. It resolves references
// between catalog components and emits one model.Dependency fact and one
// model.EdgeDependsOn edge per (type, from, to); see NewDependencies.
//
// Neither extractor ever returns an error for a bad file: a manifest that
// cannot be parsed is skipped with a model.Warning (emitted once, by the
// catalog extractor) naming the file.
package components

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/model"
)

// New returns the components extractor (catalog phase).
func New() extract.Extractor { return catalogExtractor{} }

type catalogExtractor struct{}

func (catalogExtractor) Name() string                  { return "components" }
func (catalogExtractor) Version() int                  { return 1 }
func (catalogExtractor) Phase() extract.Phase          { return extract.PhaseCatalog }
func (catalogExtractor) Inputs(config.Config) []string { return slices.Clone(inputs) }
func (catalogExtractor) UsesHistory() bool             { return false }

// Extract implements extract.Extractor.
func (x catalogExtractor) Extract(ctx context.Context, in extract.Input, out extract.Emitter) error {
	p := parseAll(in.Snapshot)
	for _, pr := range p.problems {
		out.Warn(model.Warning{Path: pr.file, Extractor: x.Name(), Message: pr.msg})
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, c := range merge(p.decls, in) {
		out.Component(c)
	}
	return nil
}

// merge folds declarations into one component per root (or per name for
// rootless ones) and returns them sorted by ID.
func merge(decls []decl, in extract.Input) []model.Component {
	groups := map[string][]decl{}
	nameToRoot := map[string]string{}
	for _, d := range decls {
		if !d.rootless {
			groups[d.root] = append(groups[d.root], d)
		}
	}
	// A rootless declaration whose name a rooted component already uses is
	// the same thing (say, a compose override without a build section).
	for root, ds := range groups {
		for _, d := range ds {
			if prev, ok := nameToRoot[d.name]; !ok || root < prev {
				nameToRoot[d.name] = root
			}
		}
	}
	for _, d := range decls {
		if !d.rootless {
			continue
		}
		if root, ok := nameToRoot[d.name]; ok {
			groups[root] = append(groups[root], d)
			continue
		}
		groups["\x00"+d.name] = append(groups["\x00"+d.name], d)
	}

	var out []model.Component
	for key, ds := range groups {
		slices.SortStableFunc(ds, func(a, b decl) int {
			return cmp.Or(cmp.Compare(b.rank, a.rank), cmp.Compare(a.file, b.file), cmp.Compare(a.line, b.line))
		})
		top := ds[0]
		c := model.Component{Name: top.name, Kind: top.kind}
		if rest, ok := strings.CutPrefix(key, "\x00"); ok {
			c.Rootless = true
			c.ID = model.ComponentID("name:" + rest)
		} else {
			c.Root = key
			c.ID = model.ComponentID(key)
		}
		seen := map[string]bool{}
		var aliases []string
		for _, d := range ds {
			aliases = append(aliases, d.name, unscoped(d.name))
			if !seen[d.file] {
				seen[d.file] = true
				c.Sources = append(c.Sources, extract.Source(in.Snapshot, d.file, d.line, d.line))
			}
		}
		aliases = slices.DeleteFunc(aliases, func(a string) bool { return a == c.Name })
		c.Aliases = model.SortedSet(aliases)
		slices.SortFunc(c.Sources, func(a, b model.Source) int {
			return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Start, b.Start))
		})
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b model.Component) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// unscoped returns the bare name of a scoped npm package ("@acme/money" ->
// "money"), or "".
func unscoped(name string) string {
	if !strings.HasPrefix(name, "@") {
		return ""
	}
	_, bare, ok := strings.Cut(name, "/")
	if !ok {
		return ""
	}
	return bare
}
