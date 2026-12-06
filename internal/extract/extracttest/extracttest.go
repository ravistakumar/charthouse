// Package extracttest runs an extractor over a txtar mini-repository the
// way the pipeline does: reads are restricted to the extractor's declared
// inputs, and any read outside them fails the test.
package extracttest

import (
	"context"
	"errors"
	"testing"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/repo"
	"github.com/ravistakumar/charthouse/internal/txtar"
)

// Options are optional inputs for Run.
type Options struct {
	History *repo.History
	Catalog *extract.Catalog
	Config  *config.Config
	// Commits maps path to {sha, date} for Source.Commit.
	Commits map[string][2]string
}

// Snapshot builds an in-memory snapshot from a txtar archive.
func Snapshot(archive []byte) *repo.MemSnapshot {
	s := &repo.MemSnapshot{FileMap: map[string]string{}}
	for _, f := range txtar.Parse(archive).Files {
		s.FileMap[f.Name] = string(f.Data)
	}
	return s
}

// Run runs x over the archive and returns what it emitted. It fails the
// test if x returns an error or reads an undeclared file.
func Run(t testing.TB, x extract.Extractor, archive []byte, opts Options) *extract.Collector {
	t.Helper()
	snap := Snapshot(archive)
	snap.Commits = opts.Commits
	cfg := config.Default()
	if opts.Config != nil {
		cfg = *opts.Config
	}
	guard := &guarded{Snapshot: extract.Restrict(snap, x.Inputs(cfg)), t: t}
	col := &extract.Collector{}
	err := x.Extract(context.Background(), extract.Input{Snapshot: guard, History: opts.History, Catalog: opts.Catalog, Config: cfg}, col)
	if err != nil {
		t.Fatalf("%s: %v", x.Name(), err)
	}
	for _, f := range col.Facts {
		if f.ID == "" || len(f.Sources) == 0 || f.Kind == "" || f.Extractor != x.Name() || len(f.Scope.Patterns) == 0 {
			t.Errorf("incomplete fact (needs id, kind, extractor, sources, scope): %+v", f)
		}
		if len(f.Body) > 4096 {
			t.Errorf("body over 4 KiB in %s", f.ID)
		}
		if len(f.Links.Paths)+len(f.Links.Commits)+len(f.Checks) > 0 {
			t.Errorf("extractors must not write links or checks: %s", f.ID)
		}
	}
	return col
}

type guarded struct {
	repo.Snapshot
	t testing.TB
}

func (g *guarded) ReadFile(p string) ([]byte, error) {
	b, err := g.Snapshot.ReadFile(p)
	if errors.Is(err, extract.ErrUndeclared) {
		g.t.Errorf("read of undeclared input %s", p)
	}
	return b, err
}

// ByKind returns the facts of kind k.
func ByKind(c *extract.Collector, k model.Kind) []model.Fact {
	var out []model.Fact
	for _, f := range c.Facts {
		if f.Kind == k {
			out = append(out, f)
		}
	}
	return out
}
