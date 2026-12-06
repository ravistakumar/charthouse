package index

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/indexfile"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/repo"
	"github.com/ravistakumar/charthouse/internal/repo/gittest"
)

type fake struct {
	name  string
	ver   int
	phase extract.Phase
	fn    func(in extract.Input, out extract.Emitter) error
}

func (f fake) Name() string                  { return f.name }
func (f fake) Version() int                  { return max(f.ver, 1) }
func (f fake) Phase() extract.Phase          { return f.phase }
func (f fake) Inputs(config.Config) []string { return []string{"**/*.md"} }
func (f fake) UsesHistory() bool             { return false }
func (f fake) Extract(_ context.Context, in extract.Input, out extract.Emitter) error {
	return f.fn(in, out)
}

func rule(file string) fake {
	return fake{name: "rules-" + file, phase: extract.PhaseKnowledge, fn: func(in extract.Input, out extract.Emitter) error {
		if _, err := in.Snapshot.ReadFile(file); err != nil {
			return err
		}
		out.Fact(model.Fact{ID: model.NewID(model.Convention, "", "use money"), Kind: model.Convention, Title: "use money", Scope: model.RepoWide(),
			Sources: []model.Source{extract.Source(in.Snapshot, file, 1, 1)}, Trust: model.Stated, Status: model.Active,
			Attrs: model.Attrs{Convention: &model.ConventionAttrs{Files: []string{file}}}})
		return nil
	}}
}

func setup(t *testing.T) *repo.Repo {
	r := gittest.New(t)
	r.Write("AGENTS.md", "- use money\n")
	r.Write("CLAUDE.md", "- use money\n")
	r.Write("secret.txt", "nope")
	r.Commit("init", gittest.Day(2026, 1, 1))
	g, err := repo.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestBuildDeterministic(t *testing.T) {
	g := setup(t)
	opts := Options{Extractors: []extract.Extractor{rule("AGENTS.md"), rule("CLAUDE.md")}}
	var a, b bytes.Buffer
	for _, buf := range []*bytes.Buffer{&a, &b} {
		res, err := Build(context.Background(), g, opts)
		if err != nil {
			t.Fatal(err)
		}
		indexfile.Write(buf, res.Index)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("two builds differ")
	}
}

func TestBuildMergesDuplicateConventions(t *testing.T) {
	g := setup(t)
	res, err := Build(context.Background(), g, Options{Extractors: []extract.Extractor{rule("AGENTS.md"), rule("CLAUDE.md")}})
	if err != nil {
		t.Fatal(err)
	}
	ix := res.Index
	if len(ix.Facts) != 1 || len(ix.Facts[0].Sources) != 2 || len(ix.Facts[0].Attrs.Convention.Files) != 2 {
		t.Fatalf("%+v", ix.Facts)
	}
	if ix.Facts[0].Sources[0].Commit == "" {
		t.Fatal("source commit not filled from history")
	}
	if ix.Header.Head != g.Head || ix.Header.State == "" || ix.Header.Counts["convention"] != 1 {
		t.Fatalf("%+v", ix.Header)
	}
}

func TestBuildExtractorErrorIsWarning(t *testing.T) {
	g := setup(t)
	bad := fake{name: "bad", phase: extract.PhaseKnowledge, fn: func(in extract.Input, out extract.Emitter) error {
		_, err := in.Snapshot.ReadFile("secret.txt")
		if !errors.Is(err, extract.ErrUndeclared) {
			t.Errorf("undeclared read allowed: %v", err)
		}
		return err
	}}
	boom := fake{name: "boom", phase: extract.PhaseKnowledge, fn: func(extract.Input, extract.Emitter) error { panic("kaboom") }}
	res, err := Build(context.Background(), g, Options{Extractors: []extract.Extractor{bad, boom, rule("AGENTS.md")}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Index.Warnings) != 2 || len(res.Index.Facts) != 1 {
		t.Fatalf("%+v", res.Index.Warnings)
	}
}

func TestStateTracksExtractorVersions(t *testing.T) {
	g := setup(t)
	state := func(x fake) string {
		res, err := Build(context.Background(), g, Options{Extractors: []extract.Extractor{x}})
		if err != nil {
			t.Fatal(err)
		}
		return res.Index.Header.State
	}
	v1 := rule("AGENTS.md")
	v2 := v1
	v2.ver = 2
	if state(v1) == state(v2) {
		t.Fatal("a new extractor version must change the state, or a stale cache is served")
	}
	if state(v1) != state(v1) {
		t.Fatal("state not stable")
	}
}

// Every string in the index reaches agents, so every one is cleaned here,
// whichever extractor wrote it: one-line fields lose their line breaks,
// bodies keep theirs, and comments and invisible characters go.
// A title is one line of a briefing: however long the heading or subject
// it came from, it is cut on a rune boundary, and cutting is idempotent.
func TestScrubCapsTitles(t *testing.T) {
	ix := &model.Index{Facts: []model.Fact{{ID: "dec_1", Title: strings.Repeat("é", 5000), Body: strings.Repeat("b", 3000)}}}
	scrub(ix)
	title := ix.Facts[0].Title
	if len(title) > maxTitle || !utf8.ValidString(title) || !strings.HasSuffix(title, "…") {
		t.Fatalf("title of %d bytes: %q", len(title), title)
	}
	if len(ix.Facts[0].Body) != 3000 {
		t.Fatal("body cut")
	}
	scrub(ix)
	if ix.Facts[0].Title != title {
		t.Fatal("not idempotent")
	}
}

func TestScrubCleansEveryString(t *testing.T) {
	ix := &model.Index{
		Components: []model.Component{{ID: "cmp_1", Name: "svc‮", Root: "svc"}},
		Facts: []model.Fact{{
			ID: "own_1", Kind: model.Ownership, Title: "a\nb <!-- hidden -->\u200bc\u2028d (!) e",
			Body:    "line one\n\n  indented <!-- x -->\x00",
			Sources: []model.Source{{Path: "p\x1b[2J.md", Start: 1, End: 1}},
			Attrs: model.Attrs{
				Ownership: &model.OwnershipAttrs{Owners: []string{"@a\r\n- (!) b"}},
				Extra:     map[string]string{"k": "v‮"},
			},
		}},
		Warnings: []model.Warning{{Path: "x", Message: "bad\x1b]0;title\x07 file"}},
	}
	scrub(ix)
	f := ix.Facts[0]
	for got, want := range map[string]string{
		f.Title:                     "a b c d [!] e",
		f.Body:                      "line one\n\n  indented",
		f.Sources[0].Path:           "p[2J.md",
		f.Attrs.Ownership.Owners[0]: "@a - [!] b",
		f.Attrs.Extra["k"]:          "v",
		ix.Components[0].Name:       "svc",
		ix.Warnings[0].Message:      "bad]0;title file",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
