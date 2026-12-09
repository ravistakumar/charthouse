package rules_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/extract/extracttest"
	"github.com/ravistakumar/charthouse/internal/extract/rules"
	"github.com/ravistakumar/charthouse/internal/fixture"
	"github.com/ravistakumar/charthouse/internal/index"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/repo"
)

func load(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func run(t *testing.T, name string) *extract.Collector {
	t.Helper()
	return extracttest.Run(t, rules.New(), load(t, name), extracttest.Options{})
}

func titles(facts []model.Fact) []string {
	var out []string
	for _, f := range facts {
		out = append(out, f.Title)
	}
	return out
}

// byTitle returns the facts with the given title, in emission order.
func byTitle(facts []model.Fact, title string) []model.Fact {
	var out []model.Fact
	for _, f := range facts {
		if f.Title == title {
			out = append(out, f)
		}
	}
	return out
}

func one(t *testing.T, facts []model.Fact, title string) model.Fact {
	t.Helper()
	fs := byTitle(facts, title)
	if len(fs) != 1 {
		t.Fatalf("%d facts titled %q; have %q", len(fs), title, titles(facts))
	}
	return fs[0]
}

func globScope(exprs ...string) model.Scope {
	var s model.Scope
	for _, e := range exprs {
		s.Patterns = append(s.Patterns, model.Pattern{Dialect: "glob", Expr: e})
	}
	return s
}

func checkScope(t *testing.T, f model.Fact, want model.Scope) {
	t.Helper()
	if !slices.Equal(f.Scope.Patterns, want.Patterns) {
		t.Errorf("%q: scope %+v, want %+v", f.Title, f.Scope.Patterns, want.Patterns)
	}
}

func checkAlways(t *testing.T, f model.Fact, want bool) {
	t.Helper()
	if f.Attrs.Convention == nil || f.Attrs.Convention.Always != want {
		t.Errorf("%q: always %+v, want %v", f.Title, f.Attrs.Convention, want)
	}
}

func TestContract(t *testing.T) {
	x := rules.New()
	if x.Name() != "rules" || x.Phase() != extract.PhaseKnowledge || x.UsesHistory() || x.Version() < 1 {
		t.Fatalf("bad contract: %s %v %v %d", x.Name(), x.Phase(), x.UsesHistory(), x.Version())
	}
}

func TestAgentsNested(t *testing.T) {
	col := run(t, "agents_nested.txtar")
	fs := col.Facts
	if len(fs) != 8 {
		t.Fatalf("%d facts: %q", len(fs), titles(fs))
	}
	tabs := byTitle(fs, "Use tabs.")
	if len(tabs) != 2 || tabs[0].ID == tabs[1].ID {
		t.Fatalf("same rule in different dirs must differ: %+v", tabs)
	}
	for _, f := range tabs {
		switch f.Sources[0].Path {
		case "AGENTS.md":
			checkScope(t, f, model.RepoWide())
			checkAlways(t, f, true)
		case "services/api/AGENTS.md":
			checkScope(t, f, model.DirScope("services/api"))
			checkAlways(t, f, false)
		default:
			t.Errorf("unexpected source %+v", f.Sources)
		}
	}
	cases := []struct {
		title  string
		scope  model.Scope
		always bool
	}{
		{"Run `go test ./...` before committing.", model.DirScope("services/api"), false},
		{"Keep handlers thin.", model.DirScope("services/api/internal"), false},
		{"Prefer table tests.", model.DirScope("services/api"), false},
		{"Avoid default exports.", model.DirScope("web"), false},
		{"Use semantic commits.", model.RepoWide(), true},
		{"Write docs for every exported name.", model.RepoWide(), true},
	}
	for _, c := range cases {
		f := one(t, fs, c.title)
		checkScope(t, f, c.scope)
		checkAlways(t, f, c.always)
	}
	f := one(t, fs, "Run `go test ./...` before committing.")
	if f.Kind != model.Convention || f.Extractor != "rules" || f.Trust != model.Stated || f.Status != model.Active {
		t.Errorf("shape: %+v", f)
	}
	if s := f.Sources[0]; s.Path != "services/api/AGENTS.md" || s.Start != 2 || s.End != 2 {
		t.Errorf("source: %+v", s)
	}
	if !slices.Equal(f.Attrs.Convention.Files, []string{"services/api/AGENTS.md"}) {
		t.Errorf("files: %v", f.Attrs.Convention.Files)
	}
	if f.ID != model.NewID(model.Convention, "services/api", "run `go test ./...` before committing") {
		t.Errorf("id %s", f.ID)
	}
	if f.Anchor.Path != "services/api/AGENTS.md" || !slices.Contains(f.Anchor.Tokens, "committing") {
		t.Errorf("anchor: %+v", f.Anchor)
	}
}

func TestCursorMdc(t *testing.T) {
	fs := run(t, "cursor_mdc.txtar").Facts
	if len(fs) != 5 {
		t.Fatalf("%d facts: %q", len(fs), titles(fs))
	}
	f := one(t, fs, "Use strict null checks.")
	checkScope(t, f, globScope("*.ts"))
	checkAlways(t, f, false)
	if f.ID != model.NewID(model.Convention, "*.ts", "use strict null checks") {
		t.Errorf("id keyed by glob: %s", f.ID)
	}
	if f.Sources[0].Start != 6 {
		t.Errorf("line after front matter: %+v", f.Sources[0])
	}

	f = one(t, fs, "Keep functions short.")
	checkScope(t, f, model.RepoWide())
	checkAlways(t, f, true)

	f = one(t, fs, "Log with the shared logger.")
	checkScope(t, f, model.RepoWide())
	checkAlways(t, f, true)

	f = one(t, fs, "Validate inputs at the boundary.")
	checkScope(t, f, globScope("api/**", "web/**"))
	checkAlways(t, f, false)
	if f.ID != model.NewID(model.Convention, "api/**|web/**", "validate inputs at the boundary") {
		t.Errorf("id keyed by sorted globs: %s", f.ID)
	}

	f = one(t, fs, "Use the design tokens.")
	checkScope(t, f, model.RepoWide())
	checkAlways(t, f, false)
}

func TestClaudeRulesPaths(t *testing.T) {
	fs := run(t, "claude_rules_paths.txtar").Facts
	if len(fs) != 3 {
		t.Fatalf("%d facts: %q", len(fs), titles(fs))
	}
	f := one(t, fs, "Return typed errors.")
	checkScope(t, f, globScope("lib/**", "src/api/**/*.ts"))
	checkAlways(t, f, false)
	if !slices.Equal(f.Anchor.Headings, []string{"api-rules"}) {
		t.Errorf("headings: %v", f.Anchor.Headings)
	}
	f = one(t, fs, "Run the formatter before committing.")
	checkScope(t, f, model.RepoWide())
	checkAlways(t, f, true)
	f = one(t, fs, "Wrap prose at 80 columns.")
	checkScope(t, f, globScope("docs/**"))
	checkAlways(t, f, false)
}

func TestCopilotApplyTo(t *testing.T) {
	fs := run(t, "copilot_apply_to.txtar").Facts
	if len(fs) != 4 {
		t.Fatalf("%d facts: %q", len(fs), titles(fs))
	}
	f := one(t, fs, "Use conventional commits.")
	checkScope(t, f, model.RepoWide())
	checkAlways(t, f, true)
	f = one(t, fs, "Prefer interfaces over type aliases.")
	checkScope(t, f, globScope("**/*.ts", "**/*.tsx"))
	checkAlways(t, f, false)
	f = one(t, fs, "Keep comments in English.")
	checkScope(t, f, model.RepoWide())
	checkAlways(t, f, false)
	f = one(t, fs, "Use type hints.")
	checkScope(t, f, globScope("**/*.py"))
}

func TestKiroSteering(t *testing.T) {
	fs := run(t, "kiro_steering.txtar").Facts
	if len(fs) != 4 {
		t.Fatalf("%d facts: %q", len(fs), titles(fs))
	}
	for _, title := range []string{"Keep the product name in sentence case.", "Use Postgres for persistence."} {
		f := one(t, fs, title)
		checkScope(t, f, model.RepoWide())
		checkAlways(t, f, true)
	}
	f := one(t, fs, "Version every endpoint.")
	checkScope(t, f, globScope("app/api/**/*"))
	checkAlways(t, f, false)
	f = one(t, fs, "Tag releases from main only.")
	checkScope(t, f, model.RepoWide())
	checkAlways(t, f, false)
	if f.Attrs.Extra["inclusion"] != "manual" {
		t.Errorf("manual inclusion not recorded: %+v", f.Attrs.Extra)
	}
}

func imports(f model.Fact) []string {
	if f.Attrs.Convention == nil {
		return nil
	}
	return f.Attrs.Convention.Imports
}

func TestClaudeImports(t *testing.T) {
	col := run(t, "claude_imports.txtar")
	fs := col.Facts
	cases := map[string][]string{
		"Root rule from CLAUDE.": nil,
		"Agents rule.":           {".claude/CLAUDE.md", "CLAUDE.md"},
		"Conventions rule.":      {"CLAUDE.md"},
		"Style rule.":            {"CLAUDE.md"},
		"Contributing rule.":     {"CLAUDE.md"},
		"Not imported.":          nil,
	}
	if len(fs) != len(cases) {
		t.Fatalf("%d facts: %q", len(fs), titles(fs))
	}
	for title, want := range cases {
		if got := imports(one(t, fs, title)); !slices.Equal(got, want) {
			t.Errorf("%q imports %v, want %v", title, got, want)
		}
	}
	if len(col.Warnings) != 1 {
		t.Fatalf("warnings: %+v", col.Warnings)
	}
	w := col.Warnings[0]
	if w.Path != "CLAUDE.md" || w.Line != 4 || w.Extractor != "rules" || w.Message != "@import missing.md not indexed" {
		t.Errorf("warning: %+v", w)
	}
}

func TestClaudeImportsDepth(t *testing.T) {
	fs := run(t, "claude_imports_depth.txtar").Facts
	for _, title := range []string{"Rule one.", "Rule two.", "Rule three.", "Rule four.", "Rule five."} {
		if got := imports(one(t, fs, title)); !slices.Equal(got, []string{"CLAUDE.md"}) {
			t.Errorf("%q imports %v", title, got)
		}
	}
	if got := imports(one(t, fs, "Rule six.")); got != nil {
		t.Errorf("depth 6 must not be followed: %v", got)
	}
}

func TestSeverity(t *testing.T) {
	fs := run(t, "severity.txtar").Facts
	cases := map[string]model.Severity{
		"You MUST run lint.":              model.Must,
		"Never push to main.":             model.Must,
		"DO NOT edit generated files.":    model.Must,
		"Do not use globals.":             model.Must,
		"Don't log tokens.":               model.Must,
		"ALWAYS add tests.":               model.Must,
		"Keep tests fast; never sleep.":   model.Must,
		"Changes MUST NOT break the API.": model.Must,
		"Prefer composition.":             "",
		"Commits must be signed.":         "",
		"Avoid MUSTARD naming.":           "",
		"Use the NEVERMIND flag.":         "",
	}
	if len(fs) != len(cases) {
		t.Fatalf("%d facts: %q", len(fs), titles(fs))
	}
	for title, want := range cases {
		if got := one(t, fs, title).Severity; got != want {
			t.Errorf("%q: severity %q, want %q", title, got, want)
		}
	}
}

func TestDuplicateRuleOneID(t *testing.T) {
	fs := run(t, "duplicate.txtar").Facts
	if len(fs) != 4 {
		t.Fatalf("%d facts: %q", len(fs), titles(fs))
	}
	ids := map[string]string{}
	for _, f := range fs {
		ids[f.Sources[0].Path] = f.ID
	}
	root := ids["AGENTS.md"]
	if ids["CLAUDE.md"] != root || ids["CONTRIBUTING.md"] != root {
		t.Errorf("same root rule must share an ID: %v", ids)
	}
	if ids["services/x/AGENTS.md"] == root {
		t.Errorf("nested rule must differ: %v", ids)
	}
	if root != model.NewID(model.Convention, "", "use pnpm for scripts") {
		t.Errorf("id %s", root)
	}
}

func TestSkipsNonRules(t *testing.T) {
	fs := run(t, "skips.txtar").Facts
	want := []string{"Use Go 1.26.", "Run make.", "Use the linter.", "You should run make before pushing."}
	if got := titles(fs); !slices.Equal(got, want) {
		t.Fatalf("titles %q, want %q", got, want)
	}
	f := one(t, fs, "Use Go 1.26.")
	if !slices.Equal(f.Anchor.Headings, []string{"rules-you-must-follow"}) {
		t.Errorf("headings: %v", f.Anchor.Headings)
	}
}

func TestLongRule(t *testing.T) {
	text := "Use " + strings.Repeat("é", 200) + " everywhere."
	col := extracttest.Run(t, rules.New(), []byte("-- AGENTS.md --\n- "+text+"\n"), extracttest.Options{})
	f := col.Facts[0]
	if !strings.HasSuffix(f.Title, "…") || len(f.Title) > 300+len("…") || !utf8.ValidString(f.Title) {
		t.Errorf("title not cut on a rune boundary: %q (%d bytes)", f.Title, len(f.Title))
	}
	if f.Body != text {
		t.Errorf("body %q", f.Body)
	}
	col = extracttest.Run(t, rules.New(), []byte("-- AGENTS.md --\n- Use   short\n  wrapped rule.\n"), extracttest.Options{})
	if f := col.Facts[0]; f.Title != "Use short wrapped rule." || f.Body != "" {
		t.Errorf("short rule: %+v", f)
	}
}

func TestAcmeFixture(t *testing.T) {
	ctx := context.Background()
	r, err := repo.Open(ctx, fixture.Build(t))
	if err != nil {
		t.Fatal(err)
	}
	res, err := index.Build(ctx, r, index.Options{Extractors: []extract.Extractor{rules.New()}, NoHistory: true})
	if err != nil {
		t.Fatal(err)
	}
	var fs []model.Fact
	for _, f := range res.Index.Facts {
		if f.Extractor == "rules" {
			fs = append(fs, f)
		}
	}
	if len(fs) != 15 {
		t.Fatalf("%d facts: %q", len(fs), titles(fs))
	}
	if len(byTitle(fs, "Monorepo for the Acme storefront.")) != 0 {
		t.Error("intro paragraph indexed as a rule")
	}
	agents := []struct {
		title string
		sev   model.Severity
	}{
		{"Use pnpm for all package scripts.", ""},
		{"Run `make test` before pushing.", ""},
		{"Never commit secrets; configuration comes from the environment.", model.Must},
		{"API responses use `application/json`; see https://example.com/api-guide for details.", ""},
	}
	for _, a := range agents {
		f := one(t, fs, a.title)
		if f.Severity != a.sev {
			t.Errorf("%q severity %q", a.title, f.Severity)
		}
		if f.Sources[0].Path != "AGENTS.md" || !slices.Equal(imports(f), []string{"CLAUDE.md"}) {
			t.Errorf("%q: sources %+v imports %v", a.title, f.Sources, imports(f))
		}
		checkScope(t, f, model.RepoWide())
		checkAlways(t, f, true)
	}
	f := one(t, fs, "Keep pull requests under 400 changed lines.")
	if f.Sources[0].Path != "CLAUDE.md" || f.Sources[0].Start != 3 || imports(f) != nil {
		t.Errorf("CLAUDE.md rule: %+v", f)
	}
	checkAlways(t, f, true)

	var payments []model.Fact
	for _, f := range fs {
		if f.Sources[0].Path == "services/payments/AGENTS.md" {
			payments = append(payments, f)
			checkScope(t, f, model.DirScope("services/payments"))
			checkAlways(t, f, false)
		}
	}
	if len(payments) != 2 || one(t, payments, "Every payment mutation MUST carry an idempotency key.").Severity != model.Must {
		t.Errorf("payments rules: %+v", payments)
	}

	n := 0
	for _, f := range fs {
		if f.Sources[0].Path == "CONTRIBUTING.md" {
			n++
			checkScope(t, f, model.RepoWide())
			checkAlways(t, f, false)
		}
	}
	if n != 5 {
		t.Errorf("CONTRIBUTING.md: %d rules", n)
	}

	f = one(t, fs, "MUST use the Money type for amounts, never float.")
	if f.Severity != model.Must || f.Sources[0].Path != "docs/style.md" || !slices.Equal(f.Anchor.Headings, []string{"style-guide", "payments"}) {
		t.Errorf("style rule: %+v", f)
	}
	if one(t, fs, "Prefer small, pure functions for pricing logic.").Severity != "" {
		t.Error("prefer is not must")
	}

	f = one(t, fs, "Format prices with the shared `formatPrice` helper.")
	checkScope(t, f, globScope("services/checkout/**/*.ts"))
	checkAlways(t, f, false)
	if f.Sources[0].Path != ".cursor/rules/checkout.mdc" {
		t.Errorf("cursor rule: %+v", f.Sources)
	}
}

func TestUnitKeepsSection(t *testing.T) {
	facts := run(t, "sections.txtar").Facts
	section := func(title string) string {
		f := one(t, facts, title)
		return f.Attrs.Convention.Section
	}
	if got := section("They are welcome, and held to the same standard as any other. You must understand every line you submit."); got != "Contributions made with AI assistance" {
		t.Errorf("paragraph section %q", got)
	}
	for item, want := range map[string]string{
		"Keep the pull request small.":                        "Contributions made with AI assistance",
		"Removing or renaming an exported identifier.":        "What counts as a breaking change",
		"Adding an exported identifier.":                      "The following are not breaking, and may land in a minor or patch release",
		"Refactoring that leaves the exported API unchanged.": "The following are not breaking, and may land in a minor or patch release",
		"Update the changelog.":                               "Before tagging",
		"Sign your commits.":                                  "",
	} {
		if got := section(item); got != want {
			t.Errorf("list item %q: section %q, want %q", item, got, want)
		}
	}
	if got := section("Always open an issue before a large change."); got != "" {
		t.Errorf("paragraph under H1 got section %q", got)
	}
	long := section("Never paste secrets.")
	if len(long) > 81+len("…") || !strings.HasSuffix(long, "…") || !strings.HasPrefix(long, "Very long heading") {
		t.Errorf("long section %q", long)
	}
}

func TestProcessSections(t *testing.T) {
	facts := run(t, "process.txtar").Facts
	for title, want := range map[string]bool{
		"Sign your commits.":                         false,
		"Run `make release` and tag the commit.":     true,
		"Never force-push the release branch.":       false,
		"Install Go 1.26 and run `make tools` once.": true,
		"Use gofmt.": false,
		"Use table tests for the release-notes parser.":          false,
		"Label new issues within a week.":                        true,
		"Run benchmarks with `-benchmem` on an idle machine.":    true,
		"Maintainers should review pull requests within a week.": true,
	} {
		if got := one(t, facts, title).Attrs.Convention.Process; got != want {
			t.Errorf("%q: Process %v, want %v", title, got, want)
		}
	}
}
