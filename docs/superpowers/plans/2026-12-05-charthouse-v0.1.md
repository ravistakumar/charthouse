# Charthouse v0.1 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A single Go binary that indexes a git repository's decisions, conventions, ownership, dependencies and incidents into cited facts, checks them for staleness, and serves scoped briefings over MCP, HTTP and a CLI.

**Architecture:** `repo` reads the working tree and a bounded git history; extractors turn files into facts; `link` and `check` enrich them; `indexfile` writes deterministic JSONL; `store` holds an immutable in-memory index with BM25; `query` renders briefings; `service` keeps the index fresh; `mcpserver`, `httpapi` and `cmd` are thin surfaces over `service`.

**Tech Stack:** Go 1.26+, `github.com/modelcontextprotocol/go-sdk` v1.9.0, `go.yaml.in/yaml/v3` v3.0.6, `github.com/pelletier/go-toml/v2` v2.4.3, `github.com/yuin/goldmark` v1.8.7, git CLI ≥ 2.30.

**Spec:** `docs/superpowers/specs/2026-12-05-charthouse-design.md` (read it with this plan; appendices A–F are normative).

## Global Constraints

- Module `github.com/ravistakumar/charthouse`; `go 1.26`; Apache-2.0; `CGO_ENABLED=0` builds and tests pass.
- No network access, no model, no telemetry. Only `internal/repo` imports `os/exec`.
- Never write inside the indexed repo. Index cache: `os.UserCacheDir()/charthouse/<sha256(abs repo root)[:16]>/index.jsonl`; in memory if not writable.
- Determinism: same repo state → byte-identical index. No wall-clock; time relative to HEAD's commit date; sorted output; repo-relative slash paths only.
- Every fact has ≥1 source. Body ≤ 4 KiB. Files > 1 MiB, binaries, symlinks leaving the repo, `.env*` files are skipped.
- Default ignores: `vendor/`, `third_party/`, `node_modules/`, `testdata/`, `dist/`, `build/`.
- History: ≤ 10,000 non-merge commits within 24 months of HEAD's date; commits touching > 30 files skipped; shallow → history facts off with a warning.
- Briefing budget 800 tokens default (200–4000), token ≈ ceil(bytes/4). Section caps: conventions 6, decisions 3, dependencies 4, incidents 3.
- MCP tool names, schemas, descriptions and instructions are copied verbatim from spec Appendix C.
- Exit codes: 0 ok, 1 runtime failure, 2 usage / refused bind, 3 `doctor --strict` findings.
- Local sandbox: `export GOCACHE=$PWD/.cache/go-build GOMODCACHE=$PWD/.cache/mod GOFLAGS=-mod=mod` (Makefile does this).

## Review Focus

1. **A repo with no commits (unborn HEAD) or a fresh `git init`** — indexing succeeds with no history facts and sources without commits. Test: `repo` Task 5 `TestOpenUnborn`.
2. **Paths given with `./`, absolute paths inside the repo, trailing slashes, or paths that do not exist yet** — normalised to the same repo-relative path; nonexistent paths still get scope-matched facts. Test: `query` Task 11 `TestNormalisePath`.
3. **Indexed text that tries to instruct the agent** (HTML comments, zero-width / bidi characters, "ignore previous instructions") — HTML comments and invisible characters are stripped; text is quoted, never elevated. Test: `md` Task 4 `TestSanitize`.
4. **A repo with none of the known sources** — briefing says no facts apply, not an error; `doctor` prints nothing and exits 0. Test: Task 12 `TestContextEmptyRepo`.
5. **CRLF files and a UTF-8 BOM** — line numbers are the same as for LF files; BOM is not part of the first rule. Test: `md` Task 4 `TestParseCRLFAndBOM`.

---

### Task 1: Scaffold

**Files:** Create `go.mod`, `go.sum`, `Makefile`, `.github/workflows/ci.yml`, `LICENSE` (Apache-2.0 text), `internal/golden/golden.go`, `internal/golden/golden_test.go`.

**Interfaces — Produces:** `golden.Assert(t testing.TB, path string, got []byte)` — compares with file at `path`; when the `-update` flag is set, writes it. Flag registered once in package `golden`.

- [ ] Write `TestAssertUpdateAndCompare` (writes with update=true into `t.TempDir()`, then compares equal; a differing value fails a fake `testing.TB` recorder).
- [ ] Run `go test ./internal/golden/` → FAIL (undefined).
- [ ] Implement; pin all four dependencies in go.mod (`go mod tidy` outside the sandbox).
- [ ] Makefile targets: `test` (`go test -race -count=1 ./...`), `build` (`CGO_ENABLED=0 go build -trimpath -o bin/charthouse ./cmd/charthouse`), `check` (gofmt -l, vet, `go mod tidy -diff`, test, cross-build linux/windows). CI runs `make check`.
- [ ] Run → PASS. Commit `chore: scaffold module, Makefile, CI, golden helper`.

### Task 2: Contracts

**Files:** Create `internal/model/{model.go,id.go,index.go,model_test.go}`, `internal/config/{config.go,config_test.go}`, `internal/extract/{extract.go,restrict.go,extract_test.go}`, `internal/repo/{types.go,mem.go}`.

**Interfaces — Produces:**
- `model.Kind` consts `Decision="decision"`, `Convention="convention"`, `Ownership="ownership"`, `Dependency="dependency"`, `Incident="incident"`; `Trust` (`Stated`, `Derived`); `Status` (`Active`, `Proposed`, `Superseded`, `Deprecated`); `Severity` (`Must`, `Should`, `""`).
- `model.Source{Path string; Start, End int; Commit, Date string}`, `Pattern{Dialect, Base, Expr string}` (dialects `"github"`, `"gitlab"`, `"glob"`, `"dir"`), `Scope{Patterns []Pattern}`, `Anchor{Path string; Headings, Tokens []string}`.
- `model.Attrs{Decision *DecisionAttrs; Incident *IncidentAttrs; Ownership *OwnershipAttrs; Dependency *DependencyAttrs; Convention *ConventionAttrs; Extra map[string]string}` with `DecisionAttrs{Number string; Supersedes, SupersededBy []string}`, `IncidentAttrs{IncidentID, Severity, Lesson string; Refs []string; Revert bool}`, `OwnershipAttrs{Owners []string; Section string; Exclude bool; Order int}`, `DependencyAttrs{Type, From, To string; Count, Total int}`, `ConventionAttrs{File string; Imports []string}`.
- `model.Links{Paths, Commits, Components []string}`, `model.Check{Code, Message, Path, Detail string}` with codes `dead_path`, `dead_command`, `dead_pattern`, `broken_link`, `conflict`.
- `model.Fact{ID, Extractor string; Kind Kind; Title, Body, Date string; Scope Scope; Sources []Source; Trust Trust; Status Status; Severity Severity; Attrs Attrs; Anchor Anchor; Links Links; Checks []Check}`.
- `model.Component{ID, Name, Kind, Root string; Sources []Source}`, `model.Edge{Type, From, To, Fact string}`, `model.Warning{Path string; Line int; Extractor, Message string}`.
- `model.Header{Format int; Head string; Dirty, Shallow bool; State string; Counts map[string]int}`, `model.Index{Header Header; Components []Component; Facts []Fact; Edges []Edge; Warnings []Warning}`, `(*Index).Normalize()` (sorts per Appendix B, dedupes set-like slices), `const FormatVersion = 1`.
- `model.NewID(kind Kind, key ...string) string` → prefix (`dec_`, `cnv_`, `own_`, `dep_`, `inc_`) + 10 lowercase Crockford base32 chars of SHA-256(kind, 0x00-joined key); `model.ComponentID(key string) string` → `cmp_…`.
- `config.Config{Ignore []string; ADRDirs, PostmortemDirs []string; History HistoryConfig; IncidentPrefixes []string; Checks map[string]bool; Caps Caps}`; `HistoryConfig{MaxCommits, Months, MinCommits, MinPercent, MaxFilesPerCommit int}`; `Caps{Conventions, Decisions, Dependencies, Incidents int}`; `config.Default() Config`; `config.Load(snap repo.Snapshot) (Config, error)` reading `.charthouse/config.yaml` with `KnownFields(true)`; directories must be relative and inside the repo.
- `repo.Snapshot` interface: `Files() []string` (sorted), `ReadFile(path string) ([]byte, error)`, `Has(path string) bool`, `LastCommit(path string) (sha, date string)`; `repo.History{Commits []Commit; Renames map[string]string; Deleted map[string]bool; Shallow bool}`, `repo.Commit{SHA, Date, Subject, Body, Author string; Files []string}`; `repo.MemSnapshot{FileMap map[string]string; Commits map[string][2]string}` implementing Snapshot (test double).
- `extract.Phase` (`PhaseCatalog`, `PhaseKnowledge`); `extract.Input{Snapshot repo.Snapshot; History *repo.History; Catalog *Catalog; Config config.Config}`; `extract.Catalog{Components []model.Component}` with `ComponentFor(path string) *model.Component` (longest root prefix); `extract.Emitter` interface `Fact(model.Fact)`, `Component(model.Component)`, `Edge(model.Edge)`, `Warn(model.Warning)`; `extract.Collector` implementing it; `extract.Extractor` interface exactly as spec Appendix A; `extract.Restrict(s repo.Snapshot, globs []string) repo.Snapshot` that returns `ErrUndeclared` for reads outside globs and filters `Files()`.

- [ ] Tests: `TestNewIDStable` (same input → same 14-char id, prefix by kind, different keys differ), `TestIndexNormalizeSorts`, `TestConfigDefaults` (caps 6/3/4/3, MinCommits 5, MinPercent 50, MaxFilesPerCommit 30, MaxCommits 10000, Months 24, prefixes INC SEV PM CVE), `TestConfigUnknownKey` (error), `TestConfigRejectsOutsideDir` (`../x` error), `TestRestrictUndeclaredRead`.
- [ ] Run → FAIL; implement; run → PASS. Commit `feat: core model, config and extractor contracts`.

### Task 3: scope

**Files:** Create `internal/scope/{scope.go,owners.go,scope_test.go,owners_test.go}`.

**Interfaces — Produces:** `scope.Compile(p model.Pattern) (*Matcher, error)`; `(*Matcher).Match(path string) bool`; `(*Matcher).Specificity() int` (length of literal prefix + base); `scope.MatchAny(s model.Scope, path string) (bool, int)` (best specificity); `scope.Literal(p model.Pattern) string` (literal prefix for dead-pattern checks); `scope.OwnerRule{Pattern model.Pattern; Owners []string; Section string; Exclude bool; Order int}`; `scope.ResolveOwners(rules []OwnerRule, path string) []string` (github: last match wins, empty owners clears; gitlab: last match per section, union across sections, `!` excludes in its section).

Glob semantics: `*` matches within a segment, `**` any segments, `?` one char. GitHub/GitLab: leading `/` anchors at base; no slash → matches at any depth; trailing `/` → directory subtree; a pattern without wildcards also matches as directory prefix. `glob` dialect (Claude/Cursor/Copilot/Kiro) is relative to Base, no-slash patterns match basename at any depth. `dir` matches the subtree under Base (`**` when Base is empty).

- [ ] Table tests `TestGithubPatterns` (`*.js` matches `a/b.js`; `/build/` matches `build/x` not `src/build/x`; `docs/*` matches `docs/a` not `docs/a/b`; `apps/**` matches `apps/a/b`), `TestGlobDialectWithBase` (base `services/payments`, `**/*.ts` matches `services/payments/src/refund.ts` only), `TestSpecificityOrdering`, `TestResolveOwnersGithubLastWins`, `TestResolveOwnersGitlabSections` (union, exclusion).
- [ ] Run → FAIL; implement; PASS. Commit `feat: scope matching and owner resolution`.

### Task 4: md

**Files:** Create `internal/md/{md.go,frontmatter.go,sanitize.go,md_test.go,fuzz_test.go}`.

**Interfaces — Produces:** `md.Unit{Kind string /* "item","para","heading","code" */; Text string; Start, End int; Headings []string; Level int}`; `md.Doc{Front map[string]any; FrontEnd int; Units []Unit}`; `md.Parse(src []byte) Doc` (goldmark AST with line ranges; 1-based lines relative to the original file including front matter; CRLF and BOM normalised); `md.ParseFront(src []byte) (map[string]any, body []byte, bodyStartLine int)` lenient: YAML first, on error falls back to `key: value` lines; `md.Sanitize(s string) string` strips HTML comments, C0/C1 controls except `\n\t`, bidi (U+202A–202E, U+2066–2069), zero-width (U+200B–200D, U+FEFF), collapses runs of spaces; `md.Slug(s string) string`; `md.Tokens(s string) []string` (lowercase, alnum, deduped, sorted).

- [ ] Tests `TestParseUnitsWithLines` (list items each a unit, paragraph unit, headings path), `TestParseCRLFAndBOM`, `TestFrontMatterLenient` (`globs: *.ts` → "*.ts"), `TestSanitize` (comment removed, U+200B removed, bidi removed), `FuzzParse` (no panic, Start ≤ End).
- [ ] FAIL → implement → PASS. Commit `feat: markdown units, lenient front matter, sanitising`.

### Task 5: repo snapshot and test helpers

**Files:** Create `internal/repo/{git.go,snapshot.go,repo_test.go}`, `internal/repo/gittest/gittest.go`, `internal/txtar/{txtar.go,txtar_test.go}`.

**Interfaces — Produces:**
- `repo.Open(ctx context.Context, dir string) (*Repo, error)` — resolves top level; `Repo{Root, Head, HeadDate string; Unborn, Shallow bool}`; error if git < 2.30 or not a repo.
- `(*Repo).Snapshot(ctx) (*GitSnapshot, error)` — `git ls-files -z --cached --others --exclude-standard`, minus deleted files, minus default ignores and config ignores; reads through `os.Root`; skips > 1 MiB, binary (NUL in first 8 KiB), `.env*`, symlinks resolving outside root.
- `(*Repo).State(ctx) (string, error)` — hex of sha256(HEAD, `.git/index` size+mtime, size+mtime of every snapshot file).
- `(*Repo).Dirty(ctx) bool`.
- `repo.Git(ctx, dir string, args ...string) ([]byte, error)` — the hardened runner: env `GIT_OPTIONAL_LOCKS=0 GIT_NO_LAZY_FETCH=1 GIT_TERMINAL_PROMPT=0 LC_ALL=C`, flags `-c core.fsmonitor=false -c core.quotepath=false`, 30 s timeout.
- `txtar.Parse(data []byte) Archive`, `Archive{Comment []byte; Files []File{Name string; Data []byte}}`.
- `gittest.New(t testing.TB) *R`; `R.Dir`; `R.Write(path, content string)`; `R.Remove(path)`; `R.Commit(msg string, when time.Time) string` (constructed env: `GIT_CONFIG_NOSYSTEM=1`, `GIT_CONFIG_GLOBAL=/dev/null`, `HOME=<tmp>`, `TZ=UTC`, fixed author/committer `Test <test@example.com>`, dates from `when`, `-c commit.gpgsign=false -c core.hooksPath=/dev/null`); `R.Mv(from, to)`; `gittest.FromTxtar(t, archive []byte) *R` (writes files, no commit).

- [ ] Tests `TestOpenUnborn` (no commits → Unborn, Snapshot lists untracked files), `TestSnapshotSkips` (binary, `.env`, `node_modules/x`, ignored file, > 1 MiB all absent), `TestSnapshotUntrackedIncluded`, `TestStateChangesOnEdit`, `TestTxtarParse`.
- [ ] FAIL → implement → PASS. Commit `feat: hardened git snapshot and test helpers`.

### Task 6: repo history

**Files:** Create `internal/repo/{history.go,history_test.go}`.

**Interfaces — Produces:** `(*Repo).History(ctx, cfg config.HistoryConfig) (*History, error)` — one `git log --no-merges -z --name-status -M --format=%x1e%H%x1f%cI%x1f%an%x1f%s%x1f%b --since=<HeadDate - Months>` capped at MaxCommits; skips commits over MaxFilesPerCommit files and authors containing `[bot]`; builds `Renames` (old → newest path, chains followed) and `Deleted`; fills last commit per current file (used by `Snapshot.LastCommit`). `(*GitSnapshot).AttachHistory(h *History)`. `repo.ParseRevert(c Commit) (sha string, ok bool)` (body "This reverts commit <sha>").

- [ ] Tests `TestHistoryRenamesAndDeletes`, `TestHistorySkipsLargeCommits`, `TestHistoryUnbornEmpty`, `TestHistoryWindowRelativeToHead` (commit 30 months before HEAD excluded), `TestParseRevert`, `TestHistoryHostileGlobalConfig` (global config with `log.showSignature=true`, `diff.external` set → still parses).
- [ ] FAIL → implement → PASS. Commit `feat: bounded git history pass`.

### Task 7: indexfile and store

**Files:** Create `internal/indexfile/{indexfile.go,indexfile_test.go}`, `internal/store/{store.go,bm25.go,store_test.go}`.

**Interfaces — Produces:** `indexfile.Write(w io.Writer, ix *model.Index) error` (Normalize, one `{"type":…}` object per line, `SetEscapeHTML(false)`); `indexfile.Read(r io.Reader) (*model.Index, error)` (`ErrFormat` on newer format or parse error); `store.New(ix *model.Index) (*Store, error)` (compiles all scopes; error on duplicate IDs); `(*Store).Index() *model.Index`; `(*Store).Applicable(path string) []Match` where `Match{Fact *model.Fact; Specificity int}`; `(*Store).Component(path string) *model.Component`; `(*Store).Owners(path string) (owners []string, src *model.Source)`; `(*Store).Search(q string, kinds []model.Kind, paths []string, limit int) []Hit` where `Hit{Fact *model.Fact; Score float64}` (BM25 k1=1.2, b=0.75 over title+body+ids; ties by kind,id); `(*Store).Fact(id string) *model.Fact`; `(*Store).EdgesTo(componentID string) []model.Edge`.

- [ ] Tests `TestRoundTripByteIdentical`, `TestReadRejectsNewerFormat`, `TestApplicableBySpecificity`, `TestOwnersUsesResolver`, `TestSearchRanksTitleHits`, `TestDuplicateIDError`.
- [ ] FAIL → implement → PASS. Commit `feat: JSONL index file and in-memory store`.

### Task 8: index pipeline

**Files:** Create `internal/index/{index.go,index_test.go}`, `internal/extract/registry/registry.go`.

**Interfaces — Produces:** `registry.All() []extract.Extractor` (every extractor, stable order); `index.Options{Extractors []extract.Extractor; NoHistory bool}`; `index.Build(ctx, r *repo.Repo, opts Options) (*model.Index, error)` — Snapshot → Config.Load → History (unless shallow/unborn/NoHistory; warning when shallow) → catalog-phase extractors → freeze catalog → knowledge-phase extractors with `extract.Restrict` → merge identical convention facts (same ID: union sources) → `link.Apply` → `check.Apply` → header (`Head`, `Dirty`, `Shallow`, `State`, `Counts`) → Normalize. Extractor errors become warnings, never abort. Until Tasks 18/19 land, `link` and `check` are no-op packages with `Apply(ix *model.Index, in LinkInput)` signatures defined there.

- [ ] Tests `TestBuildDeterministic` (two builds → identical bytes), `TestBuildExtractorErrorIsWarning`, `TestBuildMergesDuplicateConventions`.
- [ ] FAIL → implement → PASS. Commit `feat: four-stage index pipeline`.

### Task 9: fixture

**Files:** Create `internal/fixture/{acme.txtar,history.go,fixture.go,fixture_test.go}`, `internal/fixture/mkfixture/main.go`.

**Interfaces — Produces:** `fixture.Build(t testing.TB) string` (temp dir path, cached per test binary); `fixture.BuildAt(dir string) error` (used by `mkfixture -out DIR`). History script: ~20 commits at fixed dates from 2025-01-06 to 2026-06-01, one per step, with renames (`src/legacy/money` → `packages/money`), a revert of "Switch refunds to async queue", an INC-482 fix commit touching `services/payments/src/refund.ts`, and payments/migrations co-changes. Planted: dead path in CONTRIBUTING.md, dead command `make lint-legacy`, npm in a rule with pnpm lockfile; look-alikes: an existing path, `make test`, `application/json`, a URL, a gitignored file mention.

- [ ] Test `TestFixtureSHAsStable` (HEAD SHA equals a pinned constant), `TestFixtureHasPlants`.
- [ ] FAIL → implement → PASS. Commit `test: acme-shop fixture with scripted history`.

### Task 10: ownership extractor

**Files:** Create `internal/extract/ownership/{ownership.go,ownership_test.go,testdata/*.txtar}`.

**Interfaces — Produces:** `ownership.New() extract.Extractor` (name `ownership`, knowledge phase, inputs `CODEOWNERS`, `.github/CODEOWNERS`, `docs/CODEOWNERS`, `.gitlab/CODEOWNERS`, `**/catalog-info.yaml`). One fact per CODEOWNERS line (`Scope` = the pattern, `Attrs.Ownership` with order and section, title `"<pattern> owned by <owners>"`). First existing file wins in GitHub order. GitLab dialect when the file is under `.gitlab/` or has `[Section]` headers. Backstage `spec.owner` → one fact scoped to the component root (`dir` dialect).

- [ ] Tests `TestGithubCodeowners`, `TestGitlabSections`, `TestBackstageOwner`.
- [ ] FAIL → implement → PASS. Commit `feat: ownership extractor`.

### Task 11: query context

**Files:** Create `internal/query/{context.go,render.go,paths.go,context_test.go,testdata/}`.

**Interfaces — Produces:** `query.ContextRequest{Paths []string; Kinds []model.Kind; MaxTokens, Offset int; Client string; Native func(path string) bool}`; `query.Context(st *store.Store, req ContextRequest) string`; `query.NormalisePath(root, cwd, p string) (string, error)` (`./`, absolute inside root, trailing slash, backslashes; rejects paths outside root). Rendering exactly as the spec example: header line per path group, sections in order Conventions, Decisions, Used by / changes with, Incidents; `(!)` prefix and check message for facts with checks; superseded decisions omitted; `must` first then specificity then path/line; caps per section; paging footer `"N more <section>: call again with offset M."`; final sentence `"Where a line disagrees with the code, trust the code and say so."`; empty → `"No recorded conventions, decisions, owners, dependencies or incidents apply to <paths>."`.

- [ ] Tests `TestNormalisePath`, `TestContextGolden` (store from hand-built index → `testdata/context.golden`), `TestContextBudget` (200 tokens → output ≤ 800 bytes plus footer), `TestContextOffsetPages`, `TestContextOmitsSuperseded`.
- [ ] FAIL → implement → PASS. Commit `feat: context briefing assembly`.

### Task 12: MCP server and first CLI commands

**Files:** Create `internal/mcpserver/{server.go,server_test.go}`, `cmd/charthouse/{main.go,cmd_index.go,cmd_context.go,cmd_mcp.go,common.go,main_test.go}`, `internal/version/version.go`.

**Interfaces — Consumes:** `service` is not there yet: Task 12 uses a minimal `mcpserver.Source` interface `Store(ctx) (*store.Store, error)` and `Client() string`, which `service.Service` implements later. **Produces:** `mcpserver.New(src Source, opts Options) *mcp.Server` where `Options{Client string; Version string}`; tools per Appendix C with `mcp.AddTool[In, any]`, explicit `InputSchema` (`json.RawMessage`), `Annotations{ReadOnlyHint: true, IdempotentHint: ptr(true)}`, `Meta{"anthropic/alwaysLoad": true}` on context only, `Capabilities{Tools: &mcp.ToolCapabilities{}}`; bad input → `CallToolResult{IsError: true}`. CLI: `charthouse index [--repo] [--out FILE]`, `context PATH...`, `mcp`, `version`; global flags `--repo --index --json --client`.

- [ ] Tests `TestToolsListGolden` (in-memory transport, golden JSON of tools/list, size < 3 KiB), `TestProtocolMatrix` (every version from `mcp.SupportedProtocolVersions()`), `TestContextToolDefaults`, `TestBadInputIsToolError`, `TestContextEmptyRepo`, CLI `TestIndexAndContextOnFixture`.
- [ ] FAIL → implement → PASS. Commit `feat: MCP server and index/context/mcp commands` — thin slice complete.

### Tasks 13–17: extractors (parallel; each writes only its own package)

Each: `New() extract.Extractor`, txtar-driven table tests in `testdata/`, `FAIL → implement → PASS → commit`.

- **13 `components`** (catalog phase): components from `go.mod` (module path → name, kind `go`), `package.json` + workspaces (npm/yarn `workspaces`, `pnpm-workspace.yaml`), `pyproject.toml` (`[project].name` or `[tool.poetry].name`), `Cargo.toml` (`[package].name`, `[workspace].members`), `docker-compose*.yml`/`compose*.yml` services (kind `service`, root = build context if inside repo), Backstage `catalog-info.yaml` (kind from `spec.type`). Dependency facts (knowledge phase extractor `dependencies` in the same package): manifest references between known components (npm deps by package name, `workspace:` protocol, go `require` of an in-repo module, Cargo path deps, pyproject deps by name), compose `depends_on`, Backstage `dependsOn` / `consumesApis`; edges `depends_on`. Tests `TestNpmWorkspaces`, `TestGoModules`, `TestComposeServices`, `TestManifestDependencies`, `TestBackstageDeps`.
- **14 `decisions`**: ADR dirs `doc/adr`, `docs/adr`, `docs/decisions`, `docs/architecture/decisions`, `adr`, `decisions`, `architecture/decisions` + config. Filename `NNNN-title.md`. Status from `## Status` section (Nygard/adr-tools, including "Superseded by [N]"), MADR front matter `status`/`date`, log4brains front matter. Date from front matter, `Date:` line or `## Date`. Facts scoped `**` until `link` narrows. `supersedes` edges. Tests `TestNygard`, `TestMADR4`, `TestAdrToolsSupersede`, `TestLog4brains`.
- **15 `rules`**: AGENTS.md (any depth; base = its dir), CLAUDE.md, `.claude/CLAUDE.md`, `.claude/rules/**/*.md` (front matter `paths`), `.cursor/rules/**/*.mdc` (`globs`, `alwaysApply`), `.github/copilot-instructions.md`, `.github/instructions/*.instructions.md` (`applyTo`), `.kiro/steering/*.md` (`inclusion`, `fileMatchPattern`), GEMINI.md, CONTRIBUTING.md, `docs/**/style*.md`, `STYLE*.md`. One fact per list item or paragraph under 600 chars (skip code blocks, headings, tables, link-only lines). Severity `must` when text has MUST/NEVER/ALWAYS/"do not"/"don't" as a word (case-sensitive for MUST/NEVER/ALWAYS, insensitive for the rest). `@path` imports resolved (depth ≤ 5, inside repo) and recorded in `Attrs.Convention.Imports`. Tests `TestAgentsNested`, `TestCursorMdc`, `TestClaudeImports`, `TestSeverity`, `TestDuplicateRuleOneID`.
- **16 `postmortems`**: dirs `docs/postmortems`, `docs/incidents`, `postmortems`, `incidents`, `docs/post-mortems` + config. Title from H1; incident ID from title/filename/front matter matching config prefixes (`(INC|SEV|PM|CVE)-?\d+`, CVE full form); date from front matter or filename `YYYY-MM-DD`; severity `SEV\d`; summary = first paragraph; lesson = first item under a heading matching `lesson|action item|follow.?up|prevent`, with its line as an extra source. Tests `TestPostmortemFields`, `TestIncidentIDForms`.
- **17 `history`**: revert facts (`Attrs.Incident.Revert=true`, ID key = reverted SHA, scope = files of the revert commit, title `"<subject of reverted commit>" was reverted`), co-change dependency facts: for directory pairs (file's parent dir) with ≥ MinCommits joint commits and ≥ MinPercent of the smaller side's commits, type `cochange`, scope both dirs. Skips lockfiles, `CHANGELOG*`, generated files (`*.pb.go`, `*_generated.*`, `*.min.js`). Tests `TestRevertFacts`, `TestCoChangeThresholds`.

### Task 18: link

**Files:** `internal/link/{link.go,link_test.go}`.
**Interfaces:** `link.Apply(ix *model.Index, snap repo.Snapshot, h *repo.History, cfg config.Config)` — decisions/incidents: front-matter `paths`/`components`; repo paths mentioned in text (backticked or bare with a `/` and existing in snapshot); component names as words; incidents: commits whose subject/body mention the incident ID or whose SHA prefix (≥7) is in the text → their files join `Links.Paths` and `Links.Commits`; facts with links get their scope replaced by `dir`/exact patterns for linked paths. Tests `TestLinkPathMentions`, `TestLinkIncidentFixCommits`, `TestLinkComponentName`.

### Task 19: check

**Files:** `internal/check/{check.go,check_test.go}`.
**Interfaces:** `check.Apply(ix *model.Index, snap repo.Snapshot, h *repo.History, cfg config.Config)` adds `model.Check`s. `dead_path`: backticked or path-looking tokens with a `/` or a known extension, not URLs, not MIME types, not in snapshot, and either in `h.Deleted` or a rename source (message names the rename target and commit); `dead_command`: `make <target>` with Makefile present and no such target; `npm|pnpm|yarn run <s>` / `npm|pnpm|yarn <s>` with no such script in the nearest package.json; `dead_pattern`: CODEOWNERS / glob scope with literal prefix matching no file; `broken_link`: SupersededBy number with no ADR, unresolved `@import`; `conflict`: rule names npm/yarn/pnpm/bun install/run and the root lockfile belongs to a different one. Checks disabled per config. Tests one positive and one look-alike per code.

### Task 20: search and dedupe

**Files:** `internal/query/{search.go,search_test.go}`, `internal/clients/{clients.go,clients_test.go}`, add `charthouse_search` to `internal/mcpserver/server.go`.
**Interfaces:** `query.SearchRequest{Query string; Kinds []model.Kind; Paths []string; Limit int}`; `query.Search(st, req) string` — one line per hit: `- [kind] title (source) [superseded]`. `clients.Normalize(name string) string` (maps client info names like "claude-code", "Claude Code" → `claude-code`; `codex`, `cursor`, `copilot`/"Visual Studio Code" → `copilot`, `kiro`, `gemini`); `clients.Native(client string, files []string, front func(path string) map[string]any) func(path string) bool` per the Appendix C table. Tests `TestSearchOutput`, `TestNativeClaudeCode` (AGENTS.md native only without CLAUDE.md), `TestDedupeLine` ("N rules from CLAUDE.md are already loaded by your client; not repeated.") and warned facts never skipped.

### Task 21: service

**Files:** `internal/service/{service.go,cache.go,service_test.go}`.
**Interfaces:** `service.New(root string, opts Options) (*Service, error)`, `Options{IndexPath string; Client string; NoCache bool; Interval time.Duration /*5s*/}`; `(*Service).Store(ctx) (*store.Store, error)` — load cache if header state matches, else build; at most once per Interval compare `Repo.State`; rebuild without history reusing the last history if HEAD unchanged, history re-read in a goroutine when HEAD moved; `(*Service).Status(ctx) Status{Head string; Facts, Warnings int; Built string /* HEAD-relative */; IndexPath string}`; `service.CachePath(root string) string`. Tests `TestServiceRebuildsOnEdit`, `TestServiceUsesCache`, `TestServiceNeverWritesInRepo`.

### Task 22: httpapi

**Files:** `internal/httpapi/{httpapi.go,httpapi_test.go}`.
**Interfaces:** `httpapi.New(svc *service.Service, opts Options) http.Handler`, `Options{Token string; AllowedHosts []string; MCP http.Handler}`; routes from spec §Surfaces, JSON errors per Appendix D, `http.NewCrossOriginProtection()` wrapping all, Host check (loopback names + AllowedHosts), bearer via `subtle.ConstantTimeCompare` when Token set, `Cache-Control: no-store`, `http.MaxBytesReader` 1 MiB. `/v1/context?path=…&kind=…&max_tokens=…` returns `{"text":…}`; `/v1/search?q=…`; `/v1/facts?kind=&path=` JSON facts; `/v1/owners?path=`; `/v1/status`; `/healthz`. `httpapi.CheckBind(addr, token string) error`. Tests `TestForeignHost403`, `TestTokenRequired`, `TestContextEndpoint`, `TestErrorShape`, `TestCheckBindRefusesPublicWithoutToken`.

### Task 23: remaining commands

**Files:** `cmd/charthouse/{cmd_status.go,cmd_search.go,cmd_owners.go,cmd_doctor.go,cmd_serve.go}`, extend `main_test.go`.
Commands per spec; `doctor` prints `path:line: code: message` sorted, `--strict` → exit 3 when any; `serve --addr 127.0.0.1:7878 --token-file F` (env `CHARTHOUSE_TOKEN`), exit 2 on refused bind. Tests `TestDoctorStrictOnFixture` (exit 3, planted findings present, look-alikes absent), `TestOwnersCommand`, `TestServeRefusesPublicBind`.

### Task 24: proof and docs

**Files:** `internal/e2e/e2e_test.go`, `internal/arch/arch_test.go`, `README.md`, `CONTRIBUTING.md`, `SECURITY.md`, `AGENTS.md`, `docs/{extractors.md,index-format.md,agent-setup.md}`.
- [ ] `TestFixtureIndexTwiceIdentical`, `TestRefundBriefingGolden` (golden briefing for `services/payments/src/refund.ts`), `TestOnlyRepoExecs` (arch: only `internal/repo` imports `os/exec`), fuzz seeds for `scope`.
- [ ] Docs: README (what, quick start, agent setup, no outcome claims), extractor reference, index format, security notes.
- [ ] Run `make check`; dogfood on `../holdfast` (read-only) and on itself. Commit `docs: README and reference docs`.
