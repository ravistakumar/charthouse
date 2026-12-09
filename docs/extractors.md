# What Charthouse reads

Every extractor is deterministic and uses no model. Each reads only the files
it declares, and every fact it emits cites its source.

Files that are always skipped:

- ignored files (`.gitignore`, plus `ignore` in `.charthouse/config.yaml`);
- `vendor/`, `third_party/`, `node_modules/`, `testdata/`, `dist/`, `build/`;
- binaries, files over 1 MiB, `.env*` files, and symlinks leading outside
  the repository.

## Components (`components`)

Components come from the following, and declarations sharing a root
directory merge into one component.

| Source | What it gives |
|---|---|
| `package.json` | name, and workspaces (npm, yarn, `pnpm-workspace.yaml`) |
| `go.mod` | module path |
| `pyproject.toml` | `[project].name`, or `[tool.poetry].name` |
| `Cargo.toml` | `[package].name` |
| Compose files (`docker-compose*.yml`, `compose*.yml`) | services; a service's root is its build context, when that is inside the repository |
| Backstage `catalog-info.yaml` | `kind: Component` entities |

Names that do not look like package names are dropped with a warning.

## Dependencies (`dependencies`, `history`)

| Type | Source |
|---|---|
| `manifest` | one component naming another in npm, Go, Cargo or Python dependencies |
| `compose` | `depends_on` |
| `backstage` | `dependsOn` and `consumesApis` |
| `cochange` | two directories changed together in at least 5 commits and at least 50% of the smaller side's commits |

Co-change ignores:

- commits touching more than 30 files, and bot authors;
- lockfiles, `CHANGELOG*` and `HISTORY*`;
- generated files (`*.pb.go`, `*_generated.*`, `*.gen.*`, `*.min.js`, `*.snap`).

## Ownership (`ownership`)

`CODEOWNERS` is read from `.github/`, the root, `docs/` or `.gitlab/`,
whichever comes first.

- **GitHub rules:** the last matching line wins.
- **GitLab rules:** sections and `!` exclusions; the last match in each
  section, unioned across sections.

Backstage `spec.owner` owns its file's directory, and is used only where no
`CODEOWNERS` line matches.

## Decisions (`decisions`)

ADR directories:

- `doc/adr`, `docs/adr`, `docs/decisions`, `docs/architecture/decisions`,
  `docs/architecture/adr`, `adr`, `decisions`, `architecture/decisions`;
- plus `adr_dirs` in config.

Files are named `NNNN-title.md`, or by date for log4brains. The styles read
are Nygard and adr-tools (a `## Status` section, including "Superseded by"),
MADR 2 and 4, and log4brains front matter. Supersession is filled in both
directions. Superseded decisions are left out of briefings but still appear,
labelled, in search. A decision that no front matter, path, or component name
ties to code applies to the whole repository, so it says nothing about any
one file. It is shown only in a briefing for the repository root, and it can
always be found with search.

## Conventions (`rules`)

| File | Applies to |
|---|---|
| `AGENTS.md`, `AGENTS.override.md`, `CLAUDE.md`, `GEMINI.md` (any depth) | their own directory and below |
| `.claude/CLAUDE.md`, `.claude/rules/**/*.md` | the `paths` front matter |
| `.cursor/rules/**/*.mdc` | `globs`, `alwaysApply` |
| `.github/copilot-instructions.md`, `.github/instructions/*.instructions.md` | `applyTo` |
| `.kiro/steering/*.md` | `inclusion`, `fileMatchPattern` |
| `CONTRIBUTING.md`, `STYLE*.md`, `docs/**/style*.md`, `docs/**/conventions*.md` | the whole repository |

How files are split and read:

- Each list item or paragraph is one fact. Code blocks, headings, tables and
  lines that are only a link are skipped.
- A rule is a `must` when it says MUST, NEVER or ALWAYS (in capitals), or
  "do not" or "don't".
- `@path` imports are followed, up to 5 deep and only inside the repository.
- Identical rules in several files become one fact with several sources.
- Each rule keeps the context it needs to be read on its own, and
  briefings show it as "Context: text":
  - a list item keeps the line that introduces its list: a parent item or
    a sentence just before the list ending in ":". So "Adding an exported
    identifier" under "The following are not breaking:" is not read as an
    instruction;
  - otherwise a list item or paragraph keeps the nearest heading above it,
    from level 2 down, so prose such as "They are welcome…" keeps its
    subject. Text under only the document title gets none.
- A rule under any heading about process rather than code (releasing,
  publishing, deployment, triage, governance, maintainers or roles,
  community, getting help, licensing, environment setup or installation,
  benchmarks, profiling, debugging, backports) is marked `process`. When a
  briefing must choose among repository-wide rules, it leaves these to
  `charthouse_search`. A `must` rule is never marked: "never force-push the
  release branch" still holds for code changes.

## Incidents (`postmortems`, `history`)

Postmortems are read from:

- `docs/postmortems`, `docs/post-mortems`, `docs/incidents`, `postmortems`,
  `post-mortems`, `incidents`;
- plus `postmortem_dirs` in config.

From each postmortem:

- the title comes from the H1;
- the incident ID comes from the title, file name or front matter, and
  matches the prefixes `INC`, `SEV`, `PM` or `CVE` (configurable);
- the date comes from the front matter or the file name;
- the severity comes from the front matter or the first `SEV1`/`P1`-style
  token;
- the summary is the first paragraph;
- the lesson is the first item under a heading about lessons, action items,
  follow-ups or prevention.

From history, a revert commit becomes an incident: *"this change was tried
and rolled back"*. It is scoped to the files the revert touched.

## Linking

Decisions and incidents are attached to code by:

- front-matter `paths` and `components`;
- paths mentioned in their text that exist in the repository;
- component names mentioned as whole words;
- for incidents, commits naming the incident ID or citing a commit SHA. The
  files those commits changed join the scope, so a briefing can say "this
  file changed in the fix".

## Checks

| Code | Fires when |
|---|---|
| `dead_path` | a rule mentions a path that existed in history and is gone; the rename target is named when there is one |
| `dead_command` | `make <target>` or a package script that does not exist |
| `dead_pattern` | a `CODEOWNERS` line that matches no file |
| `broken_link` | a "superseded by" naming no ADR, or an `@import` that does not resolve |
| `conflict` | a rule names one package manager and the root lockfile belongs to another |

Switch a check off in `.charthouse/config.yaml`:

```yaml
checks:
  dead_command: false
```

## Configuration

`.charthouse/config.yaml` is optional, and an unknown key is an error:

```yaml
ignore: ["generated/**"]
adr_dirs: ["design/adr"]
postmortem_dirs: ["ops/incidents"]
history: {max_commits: 10000, months: 24, min_commits: 5, min_percent: 50, max_files_per_commit: 30}
incident_prefixes: [INC, SEV, PM, CVE]
checks: {conflict: true}
caps: {conventions: 6, decisions: 3, dependencies: 4, incidents: 3}
```
