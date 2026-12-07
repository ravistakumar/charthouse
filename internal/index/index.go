// Package index runs the pipeline that turns a repository into an index:
// snapshot and history, then the catalog, extract, link and check stages.
//
// The result is deterministic: the same repository state gives the same
// index. An extractor that fails or panics becomes a warning; it never
// stops the build.
package index

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"

	"github.com/ravistakumar/charthouse/internal/check"
	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/link"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/repo"
)

// Options control a build.
type Options struct {
	Extractors []extract.Extractor
	// NoHistory skips the history pass entirely.
	NoHistory bool
	// History, when set, is reused instead of reading history again.
	History *repo.History
}

// Result is a built index and what it was built from.
type Result struct {
	Index   *model.Index
	History *repo.History
	Config  config.Config
}

// Build indexes r.
func Build(ctx context.Context, r *repo.Repo, opts Options) (*Result, error) {
	snap, err := r.Snapshot(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer snap.Close()
	var warnings []model.Warning
	cfg, err := config.Load(snap.ReadFile)
	if err != nil {
		warnings = append(warnings, model.Warning{Path: config.Path, Message: err.Error()})
	}
	if len(cfg.Ignore) > 0 {
		snap.Close()
		if snap, err = r.Snapshot(ctx, cfg.Ignore); err != nil {
			return nil, err
		}
	}

	h := opts.History
	if h == nil && !opts.NoHistory {
		if h, err = r.History(ctx, cfg.History); err != nil {
			warnings = append(warnings, model.Warning{Message: "history unavailable: " + err.Error()})
			h = nil
		}
	}
	if h != nil && h.Shallow {
		warnings = append(warnings, model.Warning{Message: "shallow clone: history facts (reverts, co-change, rename targets) are off; fetch full history to enable them"})
		h = nil
	}
	snap.AttachHistory(h)

	col := &extract.Collector{}
	run := func(phase extract.Phase, cat *extract.Catalog) {
		for _, x := range opts.Extractors {
			if x.Phase() != phase || x.UsesHistory() && h == nil {
				continue
			}
			in := extract.Input{Snapshot: extract.Restrict(snap, x.Inputs(cfg)), History: h, Catalog: cat, Config: cfg}
			if err := safeRun(ctx, x, in, col); err != nil {
				col.Warn(model.Warning{Extractor: x.Name(), Message: err.Error()})
			}
		}
	}
	run(extract.PhaseCatalog, nil)
	cat := &extract.Catalog{Components: dedupeComponents(col.Components)}
	run(extract.PhaseKnowledge, cat)

	ix := &model.Index{
		Components: cat.Components,
		Facts:      mergeFacts(col.Facts),
		Edges:      col.Edges,
		Warnings:   append(warnings, col.Warnings...),
	}
	ix.Normalize()
	scrub(ix)
	in := extract.Input{Snapshot: snap, History: h, Catalog: cat, Config: cfg}
	link.Apply(ix, in)
	check.Apply(ix, in)
	scrub(ix) // check messages quote repository text and git output

	inputs := inputGlobs(opts.Extractors, cfg)
	ix.Header = model.Header{
		Head:      r.Head,
		Dirty:     r.Dirty(ctx),
		Shallow:   r.Shallow,
		NoHistory: opts.NoHistory,
		State:     state(r.ContentState(snap, func(p string) bool { return matchesAny(inputs, p) }), opts.Extractors),
	}
	ix.Normalize()
	return &Result{Index: ix, History: h, Config: cfg}, nil
}

func safeRun(ctx context.Context, x extract.Extractor, in extract.Input, out extract.Emitter) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("extractor panicked: %v", p)
		}
	}()
	return x.Extract(ctx, in, out)
}

// mergeFacts folds facts with the same ID into one: identical rules in
// several files become one fact with several sources.
func mergeFacts(facts []model.Fact) []model.Fact {
	byID := map[string]int{}
	var out []model.Fact
	for _, f := range facts {
		i, ok := byID[f.ID]
		if !ok {
			byID[f.ID] = len(out)
			out = append(out, f)
			continue
		}
		g := &out[i]
		g.Sources = append(g.Sources, f.Sources...)
		g.Scope.Patterns = append(g.Scope.Patterns, f.Scope.Patterns...)
		if f.Severity == model.Must {
			g.Severity = model.Must
		}
		if f.Attrs.Convention != nil {
			if g.Attrs.Convention == nil {
				g.Attrs.Convention = &model.ConventionAttrs{}
			}
			g.Attrs.Convention.Files = append(g.Attrs.Convention.Files, f.Attrs.Convention.Files...)
			g.Attrs.Convention.Imports = append(g.Attrs.Convention.Imports, f.Attrs.Convention.Imports...)
			g.Attrs.Convention.Always = g.Attrs.Convention.Always || f.Attrs.Convention.Always
			if g.Attrs.Convention.Section == "" {
				g.Attrs.Convention.Section = f.Attrs.Convention.Section
			}
		}
	}
	return out
}

func dedupeComponents(cs []model.Component) []model.Component {
	slices.SortStableFunc(cs, func(a, b model.Component) int { return cmp.Compare(a.ID, b.ID) })
	var out []model.Component
	for _, c := range cs {
		if n := len(out); n > 0 && out[n-1].ID == c.ID {
			out[n-1].Sources = append(out[n-1].Sources, c.Sources...)
			continue
		}
		out = append(out, c)
	}
	return out
}

func inputGlobs(xs []extract.Extractor, cfg config.Config) []string {
	var g []string
	for _, x := range xs {
		g = append(g, x.Inputs(cfg)...)
	}
	g = append(g, link.Inputs()...)
	g = append(g, check.Inputs()...)
	return append(g, config.Path)
}

func matchesAny(globs []string, p string) bool {
	for _, g := range globs {
		if repo.MatchGlob(g, p) {
			return true
		}
	}
	return false
}

// StagesVersion versions what the link and check stages and pattern
// matching (internal/scope) write into the index. Bump it whenever their
// output can change, as extractors bump Version(), so cached indexes rebuild.
//
//   - 2: a CODEOWNERS pattern ending in "/" also matches the directory itself.
//   - 3: every string in the index is cleaned (scrub), and paths with
//     control or format characters are skipped.
//   - 4: "(!)" in repository text becomes "[!]"; history records that git
//     did not list are dropped.
//   - 5: the sanitiser drops default-ignorable characters and caps runs of
//     combining marks.
//   - 6: titles are cut to 512 bytes.
//   - 7: markdown nesting is capped (md.Parse), which every markdown
//     extractor reads through.
//   - 8: decisions link from paths named anywhere in the ADR
//     (Attrs.Decision.Mentions), and dead_path stays quiet on a path that
//     still exists under another directory.
const StagesVersion = 8

// state folds the stages version, the extractor set and their versions into
// the content state, so a cached index built by other code is never taken
// for a current one.
func state(content string, xs []extract.Extractor) string {
	h := sha256.New()
	fmt.Fprintf(h, "content %s\n", content)
	fmt.Fprintf(h, "stages %d\n", StagesVersion)
	var names []string
	for _, x := range xs {
		names = append(names, fmt.Sprintf("%s@%d", x.Name(), x.Version()))
	}
	slices.Sort(names)
	for _, n := range names {
		fmt.Fprintf(h, "extractor %s\n", n)
	}
	return hex.EncodeToString(h.Sum(nil))
}
