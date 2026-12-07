package check_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ravistakumar/charthouse/internal/check"
	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/extract/registry"
	"github.com/ravistakumar/charthouse/internal/fixture"
	"github.com/ravistakumar/charthouse/internal/index"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/repo"
)

// conv is a convention fact read from line n of file, whose source text is
// the file's line n.
func conv(file string, n int, text string) model.Fact {
	return model.Fact{
		ID: model.NewID(model.Convention, file, text), Kind: model.Convention, Extractor: "rules",
		Title: text, Scope: model.RepoWide(), Trust: model.Stated, Status: model.Active,
		Sources: []model.Source{{Path: file, Start: n, End: n}},
		Attrs:   model.Attrs{Convention: &model.ConventionAttrs{Files: []string{file}}},
	}
}

// lines builds file content whose line n (1-based) holds text.
func lines(n int, text string) string {
	return strings.Repeat("\n", n-1) + text + "\n"
}

// run applies the checks to facts and returns every finding as
// "code path:line message".
func run(t *testing.T, files map[string]string, h *repo.History, cfg config.Config, facts ...model.Fact) []string {
	t.Helper()
	ix := &model.Index{Facts: facts}
	if cfg.Checks == nil {
		cfg = config.Default()
	}
	check.Apply(ix, extract.Input{Snapshot: &repo.MemSnapshot{FileMap: files}, History: h, Config: cfg})
	return findings(ix)
}

func findings(ix *model.Index) []string {
	var out []string
	for _, f := range ix.Facts {
		for _, c := range f.Checks {
			out = append(out, fmt.Sprintf("%s %s:%d %s", c.Code, c.Path, c.Line, c.Message))
		}
	}
	slices.Sort(out)
	return out
}

func history() *repo.History {
	return &repo.History{
		Renames:   map[string]string{"src/legacy/money/money.ts": "packages/money/money.ts"},
		RenamedIn: map[string]string{"src/legacy/money/money.ts": "c838c88aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		Deleted:   map[string]bool{"services/legacy-billing/index.ts": true, "docs/old.md": true, "text/plain/a.txt": true},
		Commits: []repo.Commit{
			{SHA: "9999999bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Removed: []string{"services/legacy-billing/index.ts", "docs/old.md"}},
		},
	}
}

func baseFiles() map[string]string {
	return map[string]string{
		"packages/money/money.ts":        "",
		"packages/api-client/index.ts":   "",
		"services/payments/src/a.ts":     "",
		"services/payments/package.json": `{"scripts":{"test":"vitest"}}`,
	}
}

func with(m map[string]string, kv ...string) map[string]string {
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return m
}

func expect(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(want) == 0 {
		want = nil
	}
	if !slices.Equal(got, want) {
		t.Errorf("findings:\n  got  %q\n  want %q", got, want)
	}
}

func TestDeadPath(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{"deleted file", "Read `docs/old.md` first.", []string{`dead_path CONTRIBUTING.md:3 "docs/old.md" is gone; removed in 9999999`}},
		{"deleted dir bare", "Billing lives in services/legacy-billing/ now.", []string{`dead_path CONTRIBUTING.md:3 "services/legacy-billing/" is gone; removed in 9999999`}},
		{"existing dir", "Generated clients live in `packages/api-client/`.", nil},
		{"existing file", "See `services/payments/src/a.ts`.", nil},
		{"never existed", "Put overrides in `config/local.yaml`.", nil},
		{"gitignored and never tracked", "Local overrides go in `local.settings.json`, which git ignores.", nil},
		{"url", "See https://example.com/docs/old.md for details.", nil},
		{"url without scheme in backticks", "See `example.com/services/legacy-billing/` maybe.", nil},
		{"mime type", "Responses use `application/json` and text/plain.", nil},
		{"glob", "Tests match `services/legacy-billing/**/*.ts`.", nil},
		{"npm scope", "Import from @services/legacy-billing please.", nil},
		{"prose slash", "Use and/or carefully.", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := with(baseFiles(), "CONTRIBUTING.md", lines(3, "- "+tt.text))
			got := run(t, files, history(), config.Config{}, conv("CONTRIBUTING.md", 3, tt.text))
			expect(t, got, tt.want...)
		})
	}
}

func TestDeadPathRename(t *testing.T) {
	text := "Use the helpers in `src/legacy/money` for currency math."
	files := with(baseFiles(), "CONTRIBUTING.md", lines(2, "- Intro.")+"- "+text+"\n")
	f := conv("CONTRIBUTING.md", 2, text)
	f.Sources[0].End = 3 // the token is on line 3 of the range
	got := run(t, files, history(), config.Config{}, f)
	expect(t, got, `dead_path CONTRIBUTING.md:3 "src/legacy/money" is gone; moved to packages/money in c838c88`)

	// Look-alike: the new location is fine.
	text = "Use the helpers in `packages/money` for currency math."
	files = with(baseFiles(), "CONTRIBUTING.md", lines(1, "- "+text))
	expect(t, run(t, files, history(), config.Config{}, conv("CONTRIBUTING.md", 1, text)))

	// A path relative to a nested rules file resolves against its directory.
	text = "Keep handlers in `src/a.ts`."
	files = with(baseFiles(), "services/payments/AGENTS.md", lines(1, "- "+text))
	expect(t, run(t, files, history(), config.Config{}, conv("services/payments/AGENTS.md", 1, text)))
}

func TestDeadPathRelativeToAnotherDirectory(t *testing.T) {
	// The directory moved under bindings/go, and the line names it relative
	// to that directory. It may well mean the current one: never flag it.
	h := history()
	h.Renames["kubernetes/controller/main.go"] = "bindings/go/kubernetes/controller/main.go"
	h.RenamedIn["kubernetes/controller/main.go"] = "2d980e5aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	text := "Windows lint runs exclude `kubernetes/controller`."
	files := with(baseFiles(), "AGENTS.md", lines(1, "- "+text), "bindings/go/kubernetes/controller/main.go", "")
	expect(t, run(t, files, h, config.Config{}, conv("AGENTS.md", 1, text)))

	// Look-alike that must still fire: only a partial segment matches.
	text = "Read `docs/old.md` first."
	files = with(baseFiles(), "CONTRIBUTING.md", lines(1, "- "+text), "site/olddocs/old.md", "")
	expect(t, run(t, files, history(), config.Config{}, conv("CONTRIBUTING.md", 1, text)),
		`dead_path CONTRIBUTING.md:1 "docs/old.md" is gone; removed in 9999999`)
}

func TestDeadPathIgnoredButPresent(t *testing.T) {
	// The path was deleted from git but is gitignored: it may well be on
	// disk, outside the snapshot. Never flag it.
	h := history()
	h.Deleted["config/local.json"] = true
	text := "Overrides go in `config/local.json`."
	files := with(baseFiles(), "CONTRIBUTING.md", lines(1, "- "+text), ".gitignore", "config/local.json\n")
	expect(t, run(t, files, h, config.Config{}, conv("CONTRIBUTING.md", 1, text)))

	h.Deleted["vendor/lib/x.go"] = true
	text = "Patched copy in `vendor/lib/x.go`."
	files = with(baseFiles(), "CONTRIBUTING.md", lines(1, "- "+text))
	expect(t, run(t, files, h, config.Config{}, conv("CONTRIBUTING.md", 1, text)))
}

func TestShallowSkipsDeadPath(t *testing.T) {
	text := "Read `docs/old.md` first."
	files := with(baseFiles(), "CONTRIBUTING.md", lines(1, "- "+text))
	expect(t, run(t, files, history(), config.Config{}, conv("CONTRIBUTING.md", 1, text)),
		`dead_path CONTRIBUTING.md:1 "docs/old.md" is gone; removed in 9999999`)
	h := history()
	h.Shallow = true
	expect(t, run(t, files, h, config.Config{}, conv("CONTRIBUTING.md", 1, text)))
	expect(t, run(t, files, nil, config.Config{}, conv("CONTRIBUTING.md", 1, text)))
}

const makefile = `.PHONY: test build lint lint-legacy

test:
	pnpm test

build lint: deps
	pnpm $@

VERSION := 1.0
deps::
	pnpm install
`

func TestDeadCommandMake(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		file  string
		text  string
		want  []string
	}{
		{"missing target", map[string]string{"Makefile": makefile}, "AGENTS.md", "Run `make lint-legacy` before a release.",
			[]string{`dead_command AGENTS.md:1 "make lint-legacy": no target lint-legacy in Makefile`}},
		{"run make without backticks", map[string]string{"Makefile": makefile}, "AGENTS.md", "Always run make release first.",
			[]string{`dead_command AGENTS.md:1 "make release": no target release in Makefile`}},
		{"defined target", map[string]string{"Makefile": makefile}, "AGENTS.md", "Run `make test` before pushing.", nil},
		{"several targets on one line", map[string]string{"Makefile": makefile}, "AGENTS.md", "Run `make lint` and `make build`.", nil},
		{"double colon rule", map[string]string{"Makefile": makefile}, "AGENTS.md", "Run `make deps`.", nil},
		{"phony only is not a definition", map[string]string{"Makefile": ".PHONY: gone\n"}, "AGENTS.md", "Run `make gone`.",
			[]string{`dead_command AGENTS.md:1 "make gone": no target gone in Makefile`}},
		{"variable is not a target", map[string]string{"Makefile": makefile}, "AGENTS.md", "Run `make VERSION`.",
			[]string{`dead_command AGENTS.md:1 "make VERSION": no target VERSION in Makefile`}},
		{"no makefile", map[string]string{}, "AGENTS.md", "Run `make lint-legacy`.", nil},
		{"english make", map[string]string{"Makefile": makefile}, "AGENTS.md", "Make sure to make tests pass.", nil},
		{"pattern rule", map[string]string{"Makefile": "%:\n\techo $@\n"}, "AGENTS.md", "Run `make anything`.", nil},
		{"include makes it uncertain", map[string]string{"Makefile": "include $(ROOT)/common.mk\n"}, "AGENTS.md", "Run `make anything`.", nil},
		{"literal include followed", map[string]string{"Makefile": "include tools.mk\n", "tools.mk": "fmt:\n\tgofmt\n"}, "AGENTS.md", "Run `make fmt`.", nil},
		{"make -C elsewhere", map[string]string{"Makefile": makefile}, "AGENTS.md", "Run `make -C sub thing`.", nil},
		{"variable override", map[string]string{"Makefile": makefile}, "AGENTS.md", "Run `make test V=1`.", nil},
		{"nested makefile", map[string]string{"Makefile": makefile, "svc/Makefile": "migrate:\n\ttrue\n"}, "svc/AGENTS.md", "Run `make migrate`.", nil},
		{"nested makefile missing in both", map[string]string{"Makefile": makefile, "svc/Makefile": "migrate:\n\ttrue\n"}, "svc/AGENTS.md", "Run `make seed`.",
			[]string{`dead_command svc/AGENTS.md:1 "make seed": no target seed in svc/Makefile or Makefile`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := with(tt.files, tt.file, lines(1, "- "+tt.text))
			expect(t, run(t, files, nil, config.Config{}, conv(tt.file, 1, tt.text)), tt.want...)
		})
	}
}

func TestDeadCommandScripts(t *testing.T) {
	root := `{"name":"acme","scripts":{"build":"turbo build","test":"turbo test","test:unit":"vitest"},"devDependencies":{"eslint":"9"}}`
	tests := []struct {
		name string
		file string
		text string
		want []string
	}{
		{"npm run missing", "AGENTS.md", "Run `npm run lint` first.", []string{`dead_command AGENTS.md:1 "npm run lint": no script lint in package.json`}},
		{"pnpm run missing plain text", "AGENTS.md", "Then pnpm run deploy:prod.", []string{`dead_command AGENTS.md:1 "pnpm run deploy:prod": no script deploy:prod in package.json`}},
		{"yarn shorthand missing", "AGENTS.md", "Run `yarn typecheck`.", []string{`dead_command AGENTS.md:1 "yarn typecheck": no script typecheck in package.json`}},
		{"npm run present", "AGENTS.md", "Run `npm run build`.", nil},
		{"script with colon present", "AGENTS.md", "Run `pnpm run test:unit`.", nil},
		{"npm test maps to test", "AGENTS.md", "Run `npm test`.", nil},
		{"pnpm builtin", "AGENTS.md", "Run `pnpm install` then `pnpm add -D x`.", nil},
		{"yarn dependency binary", "AGENTS.md", "Run `yarn eslint .`.", nil},
		{"workspace flag", "AGENTS.md", "Run `pnpm --filter web run lint`.", nil},
		{"npm install", "AGENTS.md", "Install with `npm install`.", nil},
		{"prose", "AGENTS.md", "Use pnpm for all package scripts.", nil},
		{"nearest package.json", "services/payments/AGENTS.md", "Run `pnpm run build` here.", []string{`dead_command services/payments/AGENTS.md:1 "pnpm run build": no script build in services/payments/package.json`}},
		{"nearest package.json has it", "services/payments/AGENTS.md", "Run `pnpm test` here.", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := with(baseFiles(), "package.json", root, tt.file, lines(1, "- "+tt.text))
			expect(t, run(t, files, nil, config.Config{}, conv(tt.file, 1, tt.text)), tt.want...)
		})
	}
}

func owner(n int, expr string) model.Fact {
	return model.Fact{
		ID: model.NewID(model.Ownership, expr), Kind: model.Ownership, Extractor: "ownership",
		Title: expr, Trust: model.Stated, Status: model.Active,
		Scope:   model.Scope{Patterns: []model.Pattern{{Dialect: "github", Expr: expr}}},
		Sources: []model.Source{{Path: ".github/CODEOWNERS", Start: n, End: n}},
		Attrs:   model.Attrs{Ownership: &model.OwnershipAttrs{Owners: []string{"@acme/x"}, Order: n}},
	}
}

func TestDeadPattern(t *testing.T) {
	tests := []struct {
		expr string
		want []string
	}{
		{"/services/legacy-billing/", []string{`dead_pattern .github/CODEOWNERS:4 pattern "/services/legacy-billing/" matches no file`}},
		{"/old/*.psd", []string{`dead_pattern .github/CODEOWNERS:4 pattern "/old/*.psd" matches no file`}},
		{"/docs/*.psd", nil}, // docs/ exists: the files may be too big to index
		{"/services/payments/", nil},
		{"/packages/api-client/", nil},
		{"/services/*/src/", nil},
		{"*", nil},
		{"*.psd", nil},    // no literal prefix: big files and ignored files are invisible
		{"/vendor/", nil}, // skipped by the snapshot, not missing
		{"/node_modules/", nil},
		{"money.ts", nil},
	}
	for _, tt := range tests {
		t.Run(tt.expr, func(t *testing.T) {
			files := with(baseFiles(), "docs/a.md", "")
			expect(t, run(t, files, nil, config.Config{}, owner(4, tt.expr)), tt.want...)
		})
	}
}

func adr(path, number string, supersededBy ...string) model.Fact {
	return model.Fact{
		ID: model.NewID(model.Decision, path), Kind: model.Decision, Extractor: "decisions",
		Title: "t " + number, Scope: model.RepoWide(), Trust: model.Stated, Status: model.Superseded,
		Sources: []model.Source{{Path: path, Start: 1, End: 9}},
		Attrs:   model.Attrs{Decision: &model.DecisionAttrs{Number: number, SupersededBy: supersededBy}},
	}
}

func TestBrokenLink(t *testing.T) {
	adrText := "# 2. Floats\n\n## Status\n\nSuperseded by [9. Cents](0009-cents.md)\n"
	files := with(baseFiles(),
		"docs/adr/0002-floats.md", adrText,
		"docs/adr/0005-cents.md", "# 5. Cents\n",
		"docs/adr/20240115-dated.md", "# Dated\n",
		"docs/style.md", "",
		"CLAUDE.md", "@AGENTS.md\n\n- Follow @docs/style.md and @docs/gone.md always.\n",
	)
	facts := []model.Fact{
		adr("docs/adr/0002-floats.md", "0002", "0009"),
		adr("docs/adr/0003-x.md", "0003", "0005"),
		adr("docs/adr/0004-y.md", "0004", "20240115-dated"),
		adr("docs/adr/0005-cents.md", "0005"),
		adr("docs/adr/20240115-dated.md", ""),
		conv("CLAUDE.md", 3, "Follow @docs/style.md and @docs/gone.md always."),
		conv("AGENTS.md", 1, "Email me @ home or @someone; see @docs/gone.md."), // not an import file
	}
	expect(t, run(t, files, nil, config.Config{}, facts...),
		`broken_link CLAUDE.md:3 @import docs/gone.md points to no file`,
		`broken_link docs/adr/0002-floats.md:5 superseded by ADR 0009, which is not in the index`,
	)
}

func TestConflict(t *testing.T) {
	tests := []struct {
		name  string
		locks []string
		text  string
		want  []string
	}{
		{"npm with pnpm lock", []string{"pnpm-lock.yaml"}, "Install dependencies with `npm install`.",
			[]string{`conflict CONTRIBUTING.md:1 rule says npm, but the lockfile is pnpm-lock.yaml (pnpm)`}},
		{"use yarn with npm lock", []string{"package-lock.json"}, "Use yarn for everything.",
			[]string{`conflict CONTRIBUTING.md:1 rule says yarn, but the lockfile is package-lock.json (npm)`}},
		{"matching manager", []string{"pnpm-lock.yaml"}, "Use pnpm for all package scripts.", nil},
		{"pnpm install is not npm install", []string{"pnpm-lock.yaml"}, "Run `pnpm install`.", nil},
		{"negated", []string{"pnpm-lock.yaml"}, "Never run `npm install`; it breaks the lockfile.", nil},
		{"contrast names both", []string{"pnpm-lock.yaml"}, "Run `pnpm install`, not `npm install`.", nil},
		{"no lockfile", nil, "Install dependencies with `npm install`.", nil},
		{"several lockfiles", []string{"pnpm-lock.yaml", "yarn.lock"}, "Install dependencies with `npm install`.", nil},
		{"npx is not a conflict", []string{"pnpm-lock.yaml"}, "Run `npx prettier --check .`.", nil},
		{"bun lock", []string{"bun.lock"}, "Run `npm ci` in CI.",
			[]string{`conflict CONTRIBUTING.md:1 rule says npm, but the lockfile is bun.lock (bun)`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := with(baseFiles(), "CONTRIBUTING.md", lines(1, "- "+tt.text))
			for _, l := range tt.locks {
				files[l] = ""
			}
			expect(t, run(t, files, nil, config.Config{}, conv("CONTRIBUTING.md", 1, tt.text)), tt.want...)
		})
	}
}

func TestDisabledByConfig(t *testing.T) {
	text := "Use `src/legacy/money`, run `make lint-legacy` and `npm install`."
	files := with(baseFiles(), "CONTRIBUTING.md", lines(1, "- "+text), "Makefile", makefile, "pnpm-lock.yaml", "")
	facts := func() []model.Fact {
		return []model.Fact{conv("CONTRIBUTING.md", 1, text), owner(2, "/services/legacy-billing/"), adr("docs/adr/0002-x.md", "0002", "0009")}
	}
	all := run(t, files, history(), config.Config{}, facts()...)
	codes := map[string]bool{}
	for _, f := range all {
		codes[strings.Fields(f)[0]] = true
	}
	for _, c := range []string{model.DeadPath, model.DeadCommand, model.DeadPattern, model.BrokenLink, model.Conflict} {
		if !codes[c] {
			t.Errorf("enabled: no %s finding in %q", c, all)
		}
		cfg := config.Default()
		cfg.Checks[c] = false
		for _, f := range run(t, files, history(), cfg, facts()...) {
			if strings.HasPrefix(f, c+" ") {
				t.Errorf("%s disabled but found %q", c, f)
			}
		}
	}
	cfg := config.Default()
	for _, c := range []string{model.DeadPath, model.DeadCommand, model.DeadPattern, model.BrokenLink, model.Conflict} {
		cfg.Checks[c] = false
	}
	expect(t, run(t, files, history(), cfg, facts()...))
}

func TestDeterministicAndDeduped(t *testing.T) {
	text := "Use `src/legacy/money` and src/legacy/money again."
	files := with(baseFiles(), "CONTRIBUTING.md", lines(1, "- "+text))
	f := conv("CONTRIBUTING.md", 1, text)
	got := run(t, files, history(), config.Config{}, f)
	expect(t, got, `dead_path CONTRIBUTING.md:1 "src/legacy/money" is gone; moved to packages/money in c838c88`)
	ix := &model.Index{Facts: []model.Fact{f}}
	in := extract.Input{Snapshot: &repo.MemSnapshot{FileMap: files}, History: history(), Config: config.Default()}
	check.Apply(ix, in)
	check.Apply(ix, in) // running twice does not duplicate
	expect(t, findings(ix), got...)
}

func TestInputs(t *testing.T) {
	in := check.Inputs()
	for _, p := range []string{"Makefile", "svc/Makefile", "package.json", "services/payments/package.json", ".gitignore", "tools.mk"} {
		ok := false
		for _, g := range in {
			ok = ok || repo.MatchGlob(g, p)
		}
		if !ok {
			t.Errorf("Inputs() %q does not cover %s", in, p)
		}
	}
}

func TestAcmeFixture(t *testing.T) {
	dir := fixture.Build(t)
	r, err := repo.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := index.Build(context.Background(), r, index.Options{Extractors: registry.All()})
	if err != nil {
		t.Fatal(err)
	}
	got := findings(res.Index)
	want := []string{
		`conflict CONTRIBUTING.md:5 rule says npm, but the lockfile is pnpm-lock.yaml (pnpm)`,
		`dead_command CONTRIBUTING.md:12 "make lint-legacy": no target lint-legacy in Makefile`,
		`dead_path CONTRIBUTING.md:10 "src/legacy/money" is gone; moved to packages/money in c838c88`,
		`dead_pattern .github/CODEOWNERS:8 pattern "/services/legacy-billing/" matches no file; removed in b715b53`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("fixture findings:\n  got  %q\n  want %q", got, want)
	}
	for _, f := range got {
		for _, bad := range []string{"make test", "application/json", "example.com", "api-client", "local.settings.json"} {
			if strings.Contains(f, bad) {
				t.Errorf("look-alike flagged: %s", f)
			}
		}
	}
}
