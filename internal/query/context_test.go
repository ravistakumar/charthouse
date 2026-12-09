package query

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ravistakumar/charthouse/internal/golden"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/store"
)

func src(p string, line int) []model.Source { return []model.Source{{Path: p, Start: line, End: line}} }

func conv(id, title string, sev model.Severity, sc model.Scope, file string, line int) model.Fact {
	return model.Fact{ID: id, Kind: model.Convention, Title: title, Severity: sev, Scope: sc, Sources: src(file, line), Status: model.Active,
		Attrs: model.Attrs{Convention: &model.ConventionAttrs{Files: []string{file}}}}
}

func sampleStore(t *testing.T) *store.Store {
	t.Helper()
	stale := conv("cnv_stale", "Use the helpers in `src/legacy/money` for currency math.", "", model.RepoWide(), "CONTRIBUTING.md", 9)
	stale.Checks = []model.Check{{Code: model.DeadPath, Message: "src/legacy/money is gone; moved to packages/money in c838c88"}}
	native := conv("cnv_native", "Keep pull requests small.", "", model.RepoWide(), "CLAUDE.md", 3)
	ix := &model.Index{
		Components: []model.Component{
			{ID: "cmp_p", Name: "payments", Kind: "service", Root: "services/payments"},
			{ID: "cmp_c", Name: "checkout", Kind: "service", Root: "services/checkout"},
		},
		Facts: []model.Fact{
			{ID: "own_1", Kind: model.Ownership, Extractor: "ownership", Title: "*", Scope: model.Scope{Patterns: []model.Pattern{{Dialect: "github", Expr: "*"}}}, Sources: src(".github/CODEOWNERS", 2), Attrs: model.Attrs{Ownership: &model.OwnershipAttrs{Owners: []string{"@acme/core"}, Order: 2}}},
			{ID: "own_2", Kind: model.Ownership, Extractor: "ownership", Title: "/services/payments/", Scope: model.Scope{Patterns: []model.Pattern{{Dialect: "github", Expr: "/services/payments/"}}}, Sources: src(".github/CODEOWNERS", 4), Attrs: model.Attrs{Ownership: &model.OwnershipAttrs{Owners: []string{"@acme/payments"}, Order: 4}}},
			conv("cnv_money", "MUST use the Money type for amounts, never float.", model.Must, model.RepoWide(), "docs/style.md", 5),
			conv("cnv_idem", "Every payment mutation MUST carry an idempotency key.", model.Must, model.DirScope("services/payments"), "services/payments/AGENTS.md", 3),
			conv("cnv_pnpm", "Use pnpm for all package scripts.", "", model.RepoWide(), "AGENTS.md", 7),
			conv("cnv_checkout", "Format prices with formatPrice.", "", model.DirScope("services/checkout"), ".cursor/rules/checkout.mdc", 6),
			stale, native,
			{ID: "dec_7", Kind: model.Decision, Title: "Idempotency keys on every payment mutation", Date: "2025-03-02", Status: model.Active, Scope: model.DirScope("services/payments"), Sources: []model.Source{{Path: "docs/adr/0007-idempotency-keys.md", Start: 1, End: 14}}, Attrs: model.Attrs{Decision: &model.DecisionAttrs{Number: "0007"}}},
			{ID: "dec_2", Kind: model.Decision, Title: "Use floats for money", Status: model.Superseded, Scope: model.RepoWide(), Sources: src("docs/adr/0002-use-floats-for-money.md", 1), Attrs: model.Attrs{Decision: &model.DecisionAttrs{Number: "0002"}}},
			{ID: "dep_1", Kind: model.Dependency, Title: "checkout depends on payments", Scope: model.Scope{Patterns: []model.Pattern{{Dialect: "dir", Base: "services/payments"}, {Dialect: "dir", Base: "services/checkout"}}}, Sources: src("services/checkout/package.json", 6), Attrs: model.Attrs{Dependency: &model.DependencyAttrs{Type: "manifest", From: "checkout", To: "payments"}}},
			{ID: "dep_2", Kind: model.Dependency, Title: "co", Scope: model.Scope{Patterns: []model.Pattern{{Dialect: "dir", Base: "services/payments/migrations"}, {Dialect: "dir", Base: "services/payments/src"}}}, Sources: []model.Source{{Commit: "07d357f415d5ead3b10488bfde968ed49b88539a"}}, Attrs: model.Attrs{Dependency: &model.DependencyAttrs{Type: "cochange", From: "services/payments/migrations", To: "services/payments/src", Count: 7, Total: 7}}},
			{ID: "inc_1", Kind: model.Incident, Title: "Double refunds after a retry storm", Date: "2026-02-11", Scope: model.RepoWide(), Sources: []model.Source{{Path: "docs/postmortems/2026-02-11-double-refund.md", Start: 1, End: 22}, {Path: "docs/postmortems/2026-02-11-double-refund.md", Start: 20, End: 20}},
				Attrs: model.Attrs{Incident: &model.IncidentAttrs{IncidentID: "INC-482", Severity: "SEV2", Lesson: "Check the idempotency key before the ledger write."}},
				Links: model.Links{Paths: []string{"services/payments/src/refund.ts"}, Commits: []string{"e97a2db0000000000000000000000000000000000"}, Changed: []string{"services/payments/src/refund.ts"}}},
			{ID: "inc_2", Kind: model.Incident, Title: `"Switch refunds to async queue" was reverted`, Date: "2025-11-05", Scope: model.Scope{Patterns: []model.Pattern{{Dialect: "glob", Expr: "services/payments/src/refund.ts"}}}, Sources: []model.Source{{Commit: "3edc1cf0000000000000000000000000000000000"}}, Attrs: model.Attrs{Incident: &model.IncidentAttrs{Revert: true}}},
		},
	}
	ix.Normalize()
	s, err := store.New(ix)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func nativeClaude(f *model.Fact) (string, bool) {
	if a := f.Attrs.Convention; a != nil && len(a.Files) == 1 && a.Files[0] == "CLAUDE.md" {
		return "CLAUDE.md", true
	}
	return "", false
}

func TestContextGolden(t *testing.T) {
	got := Context(sampleStore(t), ContextRequest{Paths: []string{"services/payments/src/refund.ts"}, Native: nativeClaude})
	golden.Assert(t, "testdata/context.golden", []byte(got))
	for _, want := range []string{"owners: @acme/payments (.github/CODEOWNERS:4)", "(!) \"Use the helpers", "1 rule from CLAUDE.md is already loaded", "used by checkout", "usually changes with services/payments/migrations/", "This file changed in the fix e97a2db", TrustLine} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(got, "floats") {
		t.Error("superseded decision shown")
	}
	if strings.Index(got, "MUST use the Money") > strings.Index(got, "Use pnpm") {
		t.Error("must rules not first")
	}
}

func TestContextBudget(t *testing.T) {
	got := Context(sampleStore(t), ContextRequest{Paths: []string{"services/payments/src/refund.ts"}, MaxTokens: 200})
	body, _, _ := strings.Cut(got, "\n\n") // header
	if len(got) > 200*4+400 || !strings.Contains(got, "more") || body == "" {
		t.Fatalf("budget not applied (%d bytes):\n%s", len(got), got)
	}
}

func TestContextOffsetPages(t *testing.T) {
	st := sampleStore(t)
	// Caps of 2 leave no room for every convention, so the repository-wide
	// ones are chosen by the task and follow the scoped one.
	req := ContextRequest{Paths: []string{"services/payments/src/refund.ts"}, Task: "add a pnpm package script"}
	req.Caps.Conventions, req.Caps.Decisions, req.Caps.Dependencies, req.Caps.Incidents = 2, 3, 4, 3
	p1 := Context(st, req)
	if !strings.Contains(p1, "more conventions: call again with offset 2.") || !strings.Contains(p1, "idempotency key") || !strings.Contains(p1, "Use pnpm") {
		t.Fatalf("%s", p1)
	}
	req.Offset = 2
	p2 := Context(st, req)
	if !strings.Contains(p2, "MUST use the Money") || strings.Contains(p2, "Use pnpm") || !strings.Contains(p2, "(!)") {
		t.Fatalf("page 2:\n%s", p2)
	}
}

func TestContextKindsFilter(t *testing.T) {
	got := Context(sampleStore(t), ContextRequest{Paths: []string{"services/payments/src/refund.ts"}, Kinds: []model.Kind{model.Incident}})
	if strings.Contains(got, "Conventions") || strings.Contains(got, "owners:") || !strings.Contains(got, "INC-482") {
		t.Fatalf("%s", got)
	}
}

func TestContextEmpty(t *testing.T) {
	st, _ := store.New(&model.Index{})
	got := Context(st, ContextRequest{Paths: []string{"x/y.go"}})
	if got != "No recorded conventions, decisions, owners, dependencies or incidents apply to x/y.go.\n" {
		t.Fatalf("%q", got)
	}
}

func TestContextMultiplePaths(t *testing.T) {
	got := Context(sampleStore(t), ContextRequest{Paths: []string{"services/payments/src/refund.ts", "services/checkout/src/cart.ts"}})
	for _, want := range []string{"- services/checkout/src/cart.ts: checkout (service)", "Format prices", "used by checkout", "depends on payments"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestNormalisePath(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "services", "payments"), 0o755)
	cases := []struct{ cwd, in, want string }{
		{root, "./services/payments/", "services/payments"},
		{root, filepath.Join(root, "services", "x.go"), "services/x.go"},
		{root, `services\payments\new.ts`, "services/payments/new.ts"},
		{filepath.Join(root, "services"), "payments/a.ts", "services/payments/a.ts"},
		{root, ".", ""},
	}
	for _, c := range cases {
		got, err := NormalisePath(root, c.cwd, c.in)
		if err != nil || got != c.want {
			t.Errorf("%q: %q %v, want %q", c.in, got, err, c.want)
		}
	}
	for _, bad := range []string{"../outside", "/etc/passwd", ""} {
		if _, err := NormalisePath(root, root, bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestContextRepoWideDecisionsOnlyAtRoot(t *testing.T) {
	st := sampleStore(t)
	ix := st.Index()
	ix.Facts = append(ix.Facts, model.Fact{ID: "dec_1", Kind: model.Decision, Title: "Record architecture decisions", Date: "2025-01-20", Status: model.Active, Scope: model.RepoWide(),
		Sources: src("docs/adr/0001-record-architecture-decisions.md", 1), Attrs: model.Attrs{Decision: &model.DecisionAttrs{Number: "0001"}}})
	ix.Normalize()
	st, err := store.New(ix)
	if err != nil {
		t.Fatal(err)
	}
	got := Context(st, ContextRequest{Paths: []string{"services/payments/src/refund.ts"}})
	if strings.Contains(got, "Record architecture decisions") || !strings.Contains(got, "ADR-0007") {
		t.Errorf("repo-wide decision in a file briefing:\n%s", got)
	}
	root := Context(st, ContextRequest{Paths: []string{""}})
	if !strings.Contains(root, "ADR-0001 Record architecture decisions") {
		t.Errorf("repo-wide decision missing at the root:\n%s", root)
	}
}

func TestContextConventionSection(t *testing.T) {
	c := conv("cnv_ai", "They are welcome, and held to the same standard.", "", model.RepoWide(), "CONTRIBUTING.md", 104)
	c.Attrs.Convention.Section = "Contributions made with AI assistance"
	ix := &model.Index{Facts: []model.Fact{c}}
	ix.Normalize()
	st, err := store.New(ix)
	if err != nil {
		t.Fatal(err)
	}
	got := Context(st, ContextRequest{Paths: []string{"a.go"}})
	want := "- Contributions made with AI assistance: They are welcome, and held to the same standard. (CONTRIBUTING.md:104)"
	if !strings.Contains(got, want) {
		t.Errorf("want %q in\n%s", want, got)
	}
	if line := SearchLine(&ix.Facts[0]); !strings.Contains(line, "] Contributions made with AI assistance: They are welcome") {
		t.Errorf("search line %q", line)
	}
}

func TestContextHeadingWithoutOwnerOrComponent(t *testing.T) {
	ix := &model.Index{Facts: []model.Fact{
		{ID: "dep_c", Kind: model.Dependency, Title: "co", Scope: model.Scope{Patterns: []model.Pattern{{Dialect: "dir", Base: "src"}, {Dialect: "dir", Base: "tests"}}}, Sources: []model.Source{{Commit: "b47d383000000000000000000000000000000000"}}, Attrs: model.Attrs{Dependency: &model.DependencyAttrs{Type: "cochange", From: "src", To: "tests", Count: 5, Total: 7}}},
	}}
	ix.Normalize()
	st, err := store.New(ix)
	if err != nil {
		t.Fatal(err)
	}
	got := Context(st, ContextRequest{Paths: []string{"src/adr-new"}})
	if !strings.HasPrefix(got, "# src/adr-new\n\nUsed by / changes with\n") {
		t.Errorf("briefing should open with the path heading:\n%s", got)
	}
}

func TestCitesSkipsRangesInsideEarlierOnes(t *testing.T) {
	f := &model.Fact{Sources: []model.Source{
		{Path: "docs/postmortems/x.md", Start: 1, End: 18},
		{Path: "docs/postmortems/x.md", Start: 17, End: 17},
		{Path: "docs/other.md", Start: 3, End: 3},
	}}
	if got, want := cites(f), "docs/postmortems/x.md:1-18; docs/other.md:3"; got != want {
		t.Errorf("cites = %q, want %q", got, want)
	}
	g := &model.Fact{Sources: []model.Source{{Path: "a.md", Start: 2, End: 2}, {Path: "a.md", Start: 9, End: 9}, {Path: "b.md", Start: 1, End: 1}}}
	if got, want := cites(g), "a.md:2; a.md:9; +1 more"; got != want {
		t.Errorf("cites = %q, want %q", got, want)
	}
}

// The budget holds within a section, not only between sections, and a
// section the budget left out entirely is not sent back to the same offset.
func TestContextBudgetIsTight(t *testing.T) {
	st := sampleStore(t)
	ix := st.Index()
	for i := range 12 {
		ix.Facts = append(ix.Facts, conv(fmt.Sprintf("cnv_x%02d", i), fmt.Sprintf("Rule number %02d keeps the payments service tidy and well documented.", i), "", model.DirScope("services/payments"), "services/payments/AGENTS.md", 10+i))
	}
	ix.Normalize()
	st, err := store.New(ix)
	if err != nil {
		t.Fatal(err)
	}
	for _, tokens := range []int{200, 300, 500} {
		got := Context(st, ContextRequest{Paths: []string{"services/payments/src/refund.ts"}, MaxTokens: tokens})
		// The body is everything but the footer lines and the trust line.
		var lines []string
		for _, l := range strings.Split(got, "\n") {
			if !strings.Contains(l, ": call again with") && l != TrustLine {
				lines = append(lines, l)
			}
		}
		if n := len(strings.TrimSpace(strings.Join(lines, "\n"))); n > tokens*4 {
			t.Errorf("max_tokens %d: body is %d bytes, over %d:\n%s", tokens, n, tokens*4, got)
		}
		if strings.Contains(got, "offset 0.") {
			t.Errorf("max_tokens %d: footer sends the caller back to offset 0:\n%s", tokens, got)
		}
	}
}

// A rule that no longer matches the repository is the line an agent most
// needs to see, so it must not fall off the first page behind ordinary
// rules with a narrower scope.
func TestContextStaleRulesRankAfterMustBeforeTheRest(t *testing.T) {
	stale := conv("cnv_stale", "Use the helpers in `src/legacy/money`.", "", model.RepoWide(), "CONTRIBUTING.md", 9)
	stale.Checks = []model.Check{{Code: model.DeadPath, Message: "gone"}}
	ix := &model.Index{Facts: []model.Fact{
		conv("cnv_scoped", "Scoped ordinary rule.", "", model.DirScope("svc"), "svc/AGENTS.md", 2),
		conv("cnv_must", "Root rule that MUST hold.", model.Must, model.RepoWide(), "AGENTS.md", 3),
		stale,
	}}
	ix.Normalize()
	st, err := store.New(ix)
	if err != nil {
		t.Fatal(err)
	}
	got := Context(st, ContextRequest{Paths: []string{"svc/a.go"}})
	must, bang, scoped := strings.Index(got, "MUST hold"), strings.Index(got, "(!)"), strings.Index(got, "Scoped ordinary")
	if must < 0 || bang < 0 || scoped < 0 || !(must < bang && bang < scoped) {
		t.Errorf("want must, then (!), then the scoped rule:\n%s", got)
	}
}

// manyRepoWide is a repository with more repository-wide conventions than
// a briefing has room for, as in large projects' CONTRIBUTING files.
func manyRepoWide(t *testing.T) *store.Store {
	t.Helper()
	facts := []model.Fact{
		conv("cnv_scoped", "Handlers log through the shared logger.", "", model.DirScope("api"), "api/AGENTS.md", 2),
	}
	for i, title := range []string{
		"Prerequisites: Go 1.26+",
		"Prerequisites: Docker for integration tests",
		"Do not open public issues for security vulnerabilities.",
		"A pull request is ready to merge after one day.",
		"Do not add comments that restate the code.",
		"Name tests that run under the race detector with the suffix ConcurrentSafe.",
		"Stable interfaces MUST NOT be modified.",
		"Changelog entries go under Unreleased.",
		"Release notes are written by maintainers.",
		"Benchmarks report allocations.",
	} {
		facts = append(facts, conv(fmt.Sprintf("cnv_%02d", i), title, "", model.RepoWide(), "CONTRIBUTING.md", 10*(i+1)))
	}
	ix := &model.Index{Facts: facts}
	ix.Normalize()
	st, err := store.New(ix)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// With more repository-wide rules than fit, file order must not decide
// which ones an agent sees: they are chosen by their match with the paths
// and the task, and the rest are counted, not listed.
func TestContextRepoWideRankedByRelevance(t *testing.T) {
	st := manyRepoWide(t)
	got := Context(st, ContextRequest{Paths: []string{"api/handler_test.go"}, Task: "add a concurrency test for the race detector"})
	for _, want := range []string{"Handlers log through", "ConcurrentSafe", "MUST NOT be modified", "other repository-wide conventions"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	for _, not := range []string{"Prerequisites: Go", "ready to merge", "Release notes"} {
		if strings.Contains(got, not) {
			t.Errorf("unrelated %q shown in\n%s", not, got)
		}
	}
	if strings.Index(got, "Handlers log") > strings.Index(got, "ConcurrentSafe") {
		t.Errorf("scoped rule not first:\n%s", got)
	}
}

// The same paths without a task still pick by the paths ("test" from a
// test file), and a client that sends no task gets a shorter briefing,
// never one padded with unrelated rules.
func TestContextRepoWideWithoutTask(t *testing.T) {
	st := manyRepoWide(t)
	got := Context(st, ContextRequest{Paths: []string{"api/handler_test.go"}})
	if !strings.Contains(got, "ConcurrentSafe") || strings.Contains(got, "Release notes") {
		t.Errorf("paths only:\n%s", got)
	}
	got = Context(st, ContextRequest{Paths: []string{"api/server.go"}})
	if strings.Contains(got, "Prerequisites") || !strings.Contains(got, "MUST NOT be modified") || !strings.Contains(got, "other repository-wide conventions") {
		t.Errorf("no match:\n%s", got)
	}
}

// When every repository-wide rule fits, nothing is chosen or hidden.
func TestContextFewRepoWideAllShown(t *testing.T) {
	got := Context(sampleStore(t), ContextRequest{Paths: []string{"services/payments/src/refund.ts"}, Task: "unrelated words"})
	want := Context(sampleStore(t), ContextRequest{Paths: []string{"services/payments/src/refund.ts"}})
	if got != want {
		t.Errorf("a task changed a briefing with room for every rule:\n%s\nvs\n%s", got, want)
	}
}

// A repository-wide rule about process (releases, setup, triage) is left to
// search when rules must be chosen, even when its words match the paths;
// a scoped one, or one marked (!), is still shown.
func TestContextProcessRulesLeftToSearch(t *testing.T) {
	facts := []model.Fact{}
	for i, title := range []string{
		"Run the handler tests with -race before a release.",
		"Handler tests use table tests.",
		"Rule three.", "Rule four.", "Rule five.", "Rule six.", "Rule seven.",
	} {
		facts = append(facts, conv(fmt.Sprintf("cnv_%02d", i), title, "", model.RepoWide(), "CONTRIBUTING.md", 10*(i+1)))
	}
	facts[0].Attrs.Convention.Process = true
	scoped := conv("cnv_scoped", "Release handler changes behind a flag.", "", model.DirScope("api"), "api/AGENTS.md", 2)
	scoped.Attrs.Convention.Process = true
	facts = append(facts, scoped)
	ix := &model.Index{Facts: facts}
	ix.Normalize()
	st, err := store.New(ix)
	if err != nil {
		t.Fatal(err)
	}
	got := Context(st, ContextRequest{Paths: []string{"api/handler_test.go"}})
	if strings.Contains(got, "before a release") || !strings.Contains(got, "Handler tests use table tests") || !strings.Contains(got, "behind a flag") {
		t.Errorf("process rule handling:\n%s", got)
	}
	ix.Facts[slices.IndexFunc(ix.Facts, func(f model.Fact) bool { return f.ID == "cnv_00" })].Checks = []model.Check{{Code: model.DeadPath, Message: "gone"}}
	st, _ = store.New(ix)
	if got := Context(st, ContextRequest{Paths: []string{"api/handler_test.go"}}); !strings.Contains(got, "before a release") {
		t.Errorf("a (!) process rule must stay:\n%s", got)
	}
}
