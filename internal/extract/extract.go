// Package extract defines what an extractor is and what it may touch.
//
// Extractors run in two phases. Catalog extractors find components; the
// catalog is then frozen and handed to knowledge extractors, which emit
// facts and edges. An extractor reads only the files matching the globs
// its Inputs method declares (Restrict enforces this), and never writes
// Links or Checks: the link and check stages own those.
package extract

import (
	"context"
	"strings"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/repo"
)

// Phase says when an extractor runs.
type Phase int

const (
	PhaseCatalog Phase = iota
	PhaseKnowledge
)

// Catalog is the frozen set of components.
type Catalog struct {
	Components []model.Component
}

// ComponentFor returns the component whose root is the longest prefix of
// path, or nil.
func (c *Catalog) ComponentFor(path string) *model.Component {
	if c == nil {
		return nil
	}
	var best *model.Component
	for i := range c.Components {
		comp := &c.Components[i]
		if comp.Rootless {
			continue
		}
		if !UnderDir(path, comp.Root) {
			continue
		}
		if comp.Root == "" && best != nil {
			continue
		}
		if best == nil || len(comp.Root) > len(best.Root) {
			best = comp
		}
	}
	return best
}

// ByName returns the component with the given name or alias, or nil.
func (c *Catalog) ByName(name string) *model.Component {
	if c == nil || name == "" {
		return nil
	}
	for i := range c.Components {
		if c.Components[i].Name == name {
			return &c.Components[i]
		}
	}
	for i := range c.Components {
		for _, a := range c.Components[i].Aliases {
			if a == name {
				return &c.Components[i]
			}
		}
	}
	return nil
}

// UnderDir reports whether path is dir itself or inside it. "" is the root.
func UnderDir(path, dir string) bool {
	return dir == "" || path == dir || strings.HasPrefix(path, dir+"/")
}

// Input is what an extractor gets.
type Input struct {
	Snapshot repo.Snapshot
	History  *repo.History // nil when history is off
	Catalog  *Catalog      // nil in the catalog phase
	Config   config.Config
}

// Emitter receives an extractor's output.
type Emitter interface {
	Fact(model.Fact)
	Component(model.Component)
	Edge(model.Edge)
	Warn(model.Warning)
}

// Extractor turns sources into facts.
type Extractor interface {
	Name() string
	Version() int
	Phase() Phase
	// Inputs returns the globs (doublestar, repo-relative) of every file the
	// extractor may read.
	Inputs(cfg config.Config) []string
	UsesHistory() bool
	Extract(ctx context.Context, in Input, out Emitter) error
}

// Collector is an Emitter that keeps everything in memory.
type Collector struct {
	Facts      []model.Fact
	Components []model.Component
	Edges      []model.Edge
	Warnings   []model.Warning
}

func (c *Collector) Fact(f model.Fact)           { c.Facts = append(c.Facts, f) }
func (c *Collector) Component(m model.Component) { c.Components = append(c.Components, m) }
func (c *Collector) Edge(e model.Edge)           { c.Edges = append(c.Edges, e) }
func (c *Collector) Warn(w model.Warning)        { c.Warnings = append(c.Warnings, w) }

// Source builds a Source for path and line range, filling the last commit
// from the snapshot.
func Source(s repo.Snapshot, path string, start, end int) model.Source {
	sha, date := s.LastCommit(path)
	return model.Source{Path: path, Start: start, End: end, Commit: sha, Date: date}
}
