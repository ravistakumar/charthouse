package history_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/extract/extracttest"
	"github.com/ravistakumar/charthouse/internal/extract/history"
	"github.com/ravistakumar/charthouse/internal/fixture"
	"github.com/ravistakumar/charthouse/internal/index"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/repo"
)

func sha(n int) string { return strings.Repeat(fmt.Sprintf("%04x", n), 10) }

func TestContract(t *testing.T) {
	x := history.New()
	if x.Name() != "history" || !x.UsesHistory() || x.Phase() != extract.PhaseKnowledge || x.Inputs(config.Default()) != nil {
		t.Errorf("bad contract: %s %v %v %v", x.Name(), x.UsesHistory(), x.Phase(), x.Inputs(config.Default()))
	}
	// Nil history must not panic or emit.
	c := extracttest.Run(t, x, nil, extracttest.Options{})
	if len(c.Facts) != 0 {
		t.Errorf("facts from nil history: %+v", c.Facts)
	}
}

func TestRevertFacts(t *testing.T) {
	archive := []byte("-- src/a.go --\n-- src/b.go --\n")
	h := &repo.History{Commits: []repo.Commit{
		// Reverts a commit outside the window: ignored.
		{SHA: sha(9), Date: "2025-06-01T10:00:00Z", Subject: `Revert "old"`, Body: "This reverts commit " + sha(99)[:12] + ".", Files: []string{"src/a.go"}},
		// Reverts sha(5) whose files are all gone: no fact.
		{SHA: sha(8), Date: "2025-05-01T10:00:00Z", Subject: `Revert "gone"`, Body: "This reverts commit " + sha(5) + ".", Files: []string{"src/deleted.go"}},
		// Subject says revert but body lacks the line: ignored.
		{SHA: sha(7), Date: "2025-04-02T10:00:00Z", Subject: `Revert "Try caching"`, Files: []string{"src/a.go"}},
		// Short SHA prefix.
		{SHA: sha(6), Date: "2025-04-01T10:00:00+02:00", Subject: `Revert "Try caching"`, Body: "This reverts commit " + sha(4)[:7] + ".\n\nBroke prod.", Files: []string{"src/b.go", "src/a.go", "src/deleted.go"}},
		{SHA: sha(5), Date: "2025-03-01T10:00:00Z", Subject: "gone", Files: []string{"src/deleted.go"}},
		{SHA: sha(4), Date: "2025-02-01T10:00:00Z", Subject: "Try caching", Files: []string{"src/a.go", "src/b.go"}},
	}}
	c := extracttest.Run(t, history.New(), archive, extracttest.Options{History: h})
	facts := extracttest.ByKind(c, model.Incident)
	if len(facts) != 1 {
		t.Fatalf("incident facts = %+v", facts)
	}
	f := facts[0]
	if f.ID != model.NewID(model.Incident, "revert", sha(4)) {
		t.Errorf("id = %s", f.ID)
	}
	if f.Title != `"Try caching" was reverted` || f.Date != "2025-04-01" || f.Extractor != "history" {
		t.Errorf("title %q date %q extractor %q", f.Title, f.Date, f.Extractor)
	}
	if f.Trust != model.Derived || f.Status != model.Active {
		t.Errorf("trust %s status %s", f.Trust, f.Status)
	}
	wantScope := []model.Pattern{{Dialect: "glob", Expr: "src/a.go"}, {Dialect: "glob", Expr: "src/b.go"}}
	if fmt.Sprint(f.Scope.Patterns) != fmt.Sprint(wantScope) {
		t.Errorf("scope = %+v, want %+v", f.Scope.Patterns, wantScope)
	}
	if len(f.Sources) != 1 || f.Sources[0] != (model.Source{Commit: sha(6), Date: "2025-04-01"}) {
		t.Errorf("sources = %+v", f.Sources)
	}
	in := f.Attrs.Incident
	if in == nil || !in.Revert || fmt.Sprint(in.Refs) != fmt.Sprint([]string{sha(4), sha(6)}) {
		t.Errorf("attrs = %+v", in)
	}
}

// commits builds n commits, newest first, each touching files.
func commits(start, n int, files ...string) []repo.Commit {
	var out []repo.Commit
	for i := n - 1; i >= 0; i-- {
		out = append(out, repo.Commit{SHA: sha(start + i), Date: fmt.Sprintf("2025-01-%02dT00:00:00Z", 1+start%20+i), Subject: "c", Files: files})
	}
	return out
}

func TestCoChangeThresholds(t *testing.T) {
	archive := []byte(strings.Join([]string{
		"-- api/h.go --", "-- db/m.sql --", "-- ui/x.ts --", "-- web/y.ts --",
		"-- lib/z.go --", "-- lib/sub/w.go --", "-- root.go --", "-- go.sum --",
		"-- gen/a.pb.go --", "-- docs/CHANGELOG.md --", "-- docs/r.md --",
	}, "\n") + "\n")
	var cs []repo.Commit
	// api+db: 5 joint of 6 api, 5 db -> 5/5 = 100%: emitted.
	cs = append(cs, commits(100, 5, "api/h.go", "db/m.sql")...)
	cs = append(cs, commits(110, 1, "api/h.go")...)
	// ui+web: 5 joint, ui 5, web 11 -> min 5, 100%: emitted.
	cs = append(cs, commits(200, 5, "ui/x.ts", "web/y.ts")...)
	cs = append(cs, commits(210, 6, "web/y.ts")...)
	// api+ui: 4 joint: below MinCommits.
	// lib + lib/sub: ancestor pair, never emitted.
	cs = append(cs, commits(300, 6, "lib/z.go", "lib/sub/w.go")...)
	// Root files, lockfiles, generated files, changelogs and deleted files never count.
	cs = append(cs, commits(400, 6, "root.go", "go.sum", "gen/a.pb.go", "docs/CHANGELOG.md", "gone/q.go", "api/h.go")...)
	// docs+gen would pair only through ignored files; with r.md docs counts but gen doesn't.
	cs = append(cs, commits(500, 6, "docs/r.md", "gen/a.pb.go")...)
	// Newest first overall: sort by SHA descending isn't needed; the extractor
	// takes the first joint commit it meets as the newest.
	h := &repo.History{Commits: cs}

	c := extracttest.Run(t, history.New(), archive, extracttest.Options{History: h})
	got := map[string]model.Fact{}
	for _, f := range extracttest.ByKind(c, model.Dependency) {
		d := f.Attrs.Dependency
		got[d.From+"|"+d.To] = f
	}
	if len(got) != 2 {
		t.Fatalf("pairs = %v", keys(got))
	}
	f, ok := got["api|db"]
	if !ok {
		t.Fatalf("missing api|db: %v", keys(got))
	}
	d := f.Attrs.Dependency
	if d.Type != "cochange" || d.Count != 5 || d.Total != 5 {
		t.Errorf("api|db attrs = %+v", d)
	}
	if f.ID != model.NewID(model.Dependency, "cochange", "api", "db") || f.Title != "api/ and db/ change together" {
		t.Errorf("id %s title %q", f.ID, f.Title)
	}
	wantScope := []model.Pattern{{Dialect: "dir", Base: "api"}, {Dialect: "dir", Base: "db"}}
	if fmt.Sprint(f.Scope.Patterns) != fmt.Sprint(wantScope) {
		t.Errorf("scope = %+v", f.Scope.Patterns)
	}
	if len(f.Sources) != 1 || f.Sources[0].Commit != sha(104) || f.Sources[0].Path != "" || f.Sources[0].Date == "" {
		t.Errorf("sources = %+v", f.Sources)
	}
	if f.Trust != model.Derived || f.Status != model.Active || f.Kind != model.Dependency {
		t.Errorf("trust %s status %s kind %s", f.Trust, f.Status, f.Kind)
	}
	if d := got["ui|web"].Attrs.Dependency; d == nil || d.Count != 5 || d.Total != 5 {
		t.Errorf("ui|web attrs = %+v", d)
	}

	// Percent threshold: with ui touched 6 more times alone, 5 of 11 < 50%.
	cs2 := append(append([]repo.Commit(nil), cs...), commits(600, 6, "ui/x.ts")...)
	c = extracttest.Run(t, history.New(), archive, extracttest.Options{History: &repo.History{Commits: cs2}})
	for _, f := range c.Facts {
		if f.Attrs.Dependency != nil && f.Attrs.Dependency.From == "ui" {
			t.Errorf("ui|web should fail MinPercent: %+v", f.Attrs.Dependency)
		}
	}

	// Raised MinCommits removes everything.
	cfg := config.Default()
	cfg.History.MinCommits = 6
	c = extracttest.Run(t, history.New(), archive, extracttest.Options{History: h, Config: &cfg})
	if n := len(extracttest.ByKind(c, model.Dependency)); n != 0 {
		t.Errorf("MinCommits 6: %d facts", n)
	}
}

func TestCoChangeCap(t *testing.T) {
	// 25 dirs all changing together give 300 pairs; at most 200 are kept.
	var files, entries []string
	for i := 0; i < 25; i++ {
		p := fmt.Sprintf("d%02d/f.go", i)
		files = append(files, p)
		entries = append(entries, "-- "+p+" --")
	}
	archive := []byte(strings.Join(entries, "\n") + "\n")
	c := extracttest.Run(t, history.New(), archive, extracttest.Options{History: &repo.History{Commits: commits(1, 5, files...)}})
	if n := len(c.Facts); n != 200 {
		t.Errorf("facts = %d, want 200", n)
	}
}

func keys(m map[string]model.Fact) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestAcmeFixture(t *testing.T) {
	ctx := context.Background()
	r, err := repo.Open(ctx, fixture.Build(t))
	if err != nil {
		t.Fatal(err)
	}
	res, err := index.Build(ctx, r, index.Options{Extractors: []extract.Extractor{history.New()}})
	if err != nil {
		t.Fatal(err)
	}
	if res.History == nil {
		t.Fatal("no history")
	}
	bySubject := map[string]string{}
	for _, c := range res.History.Commits {
		bySubject[c.Subject] = c.SHA
	}
	asyncSHA, revertSHA := bySubject["Switch refunds to async queue"], bySubject[`Revert "Switch refunds to async queue"`]
	if asyncSHA == "" || revertSHA == "" {
		t.Fatalf("fixture commits missing: %v", bySubject)
	}
	var reverts, cochange []model.Fact
	for _, f := range res.Index.Facts {
		switch {
		case f.Extractor != "history":
		case f.Kind == model.Incident:
			reverts = append(reverts, f)
		case f.Kind == model.Dependency:
			cochange = append(cochange, f)
		}
	}
	if len(reverts) != 1 {
		t.Fatalf("reverts = %+v", reverts)
	}
	rv := reverts[0]
	t.Logf("revert fact %s: reverted %s by %s", rv.ID, asyncSHA, revertSHA)
	if rv.Title != `"Switch refunds to async queue" was reverted` || rv.Date != "2025-11-05" {
		t.Errorf("title %q date %q", rv.Title, rv.Date)
	}
	if len(rv.Scope.Patterns) != 1 || rv.Scope.Patterns[0] != (model.Pattern{Dialect: "glob", Expr: "services/payments/src/refund.ts"}) {
		t.Errorf("scope = %+v", rv.Scope)
	}
	if in := rv.Attrs.Incident; in == nil || !in.Revert || fmt.Sprint(in.Refs) != fmt.Sprint([]string{asyncSHA, revertSHA}) {
		t.Errorf("attrs = %+v", rv.Attrs.Incident)
	}
	found := false
	for _, f := range cochange {
		d := f.Attrs.Dependency
		t.Logf("cochange %s: %s <-> %s %d/%d (%s)", f.ID, d.From, d.To, d.Count, d.Total, f.Sources[0].Commit)
		if d.From == "services/payments/migrations" && d.To == "services/payments/src" {
			found = true
			if d.Count != 7 || d.Total != 7 {
				t.Errorf("payments co-change = %+v", d)
			}
			if f.Sources[0].Commit != bySubject["payments: disputes"] {
				t.Errorf("source commit %s, want newest joint (payments: disputes)", f.Sources[0].Commit)
			}
		}
	}
	if !found {
		t.Errorf("no payments co-change fact in %+v", cochange)
	}
	for _, w := range res.Index.Warnings {
		if w.Extractor == "history" {
			t.Errorf("warning: %+v", w)
		}
	}
}

// A reverted commit's subject is the author's text, of any length: the
// title keeps at most maxSubject bytes of it.
func TestRevertTitleCapsSubject(t *testing.T) {
	archive := []byte("-- src/a.go --\n")
	long := strings.Repeat("é", 5000)
	h := &repo.History{Commits: []repo.Commit{
		{SHA: sha(6), Date: "2025-04-01T10:00:00Z", Subject: "Revert", Body: "This reverts commit " + sha(4) + ".", Files: []string{"src/a.go"}},
		{SHA: sha(4), Date: "2025-02-01T10:00:00Z", Subject: long, Files: []string{"src/a.go"}},
	}}
	c := extracttest.Run(t, history.New(), archive, extracttest.Options{History: h})
	facts := extracttest.ByKind(c, model.Incident)
	if len(facts) != 1 {
		t.Fatalf("facts %+v", facts)
	}
	if n := len(facts[0].Title); n > 300 || !utf8.ValidString(facts[0].Title) || !strings.Contains(facts[0].Title, "…") {
		t.Fatalf("title of %d bytes: %q", n, facts[0].Title)
	}
}
