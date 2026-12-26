# Changelog

All notable changes to Charthouse are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
uses [Semantic Versioning](https://semver.org/). Before 1.0, a minor version
may change formats and tools.

## [Unreleased]

Changes made after the first with/without benchmark found no measurable
effect (see `docs/benchmark.md`).

### Added

- `charthouse_context` takes an optional `task`: a sentence on what the
  agent is about to do. `charthouse context --task` and `/v1/context?task=`
  do the same. A call with paths only works as before.

### Changed

- The README is shorter: one sentence, the demo film with a sharper copy
  (`docs/demo.mp4`), the install and a first run. The details moved to
  pages in `docs/`.
- When more conventions apply than fit on a page, repository-wide ones are
  chosen by their match with the paths and the task, not listed in file
  order. Firm (MUST, NEVER, SHALL, REQUIRED) and `(!)` rules are kept; one
  line counts the rest. Briefings in large repositories get shorter.
- Repository-wide rules written under a section about process (releasing,
  publishing, triage, governance, environment setup, benchmarks and the
  like) are left to `charthouse_search` when conventions must be chosen,
  so they no longer take a briefing's slots from rules about the code. A
  firm rule in such a section ("never force-push the release branch") is
  still a rule. The index records this as `process` on the convention.
- ADRs link to the paths they name anywhere in their text, not only in the
  stored excerpt, so a decision reaches the code it is about. When the
  decision section is only subsections, the excerpt is taken from them.
- `dead_path` no longer flags a path that still exists under another
  directory; it may be named relative to that directory.
- Shorter tool descriptions and server instructions. They now say to call
  the tool before changing tests and documents too.

### Upgrading

- The decisions and rules extractors and the index stages changed version,
  so an index cached by an earlier build, including a file given with
  `--index`, no longer matches. It is rebuilt and rewritten the first time
  it is used; nothing needs to be done, and no old index is ever served.

## [0.1.0] - YYYY-MM-DD

The first version: a deterministic index of what a repository already says
about itself, served to coding agents. No model, no network, no telemetry.
Requires git 2.31 or later at run time; building from source requires Go 1.26
or later.

### Added

- Extractors for five kinds of knowledge, each fact cited to a file and line
  or a commit:
  - **conventions** from `AGENTS.md`, `CLAUDE.md`, `.claude/rules`,
    `.cursor/rules`, Copilot instructions, Kiro steering, `GEMINI.md`,
    `CONTRIBUTING.md` and style guides; a paragraph keeps its section
    heading, and a list item keeps the line that introduces its list (or
    else its section heading);
  - **decisions** from ADR directories (Nygard, adr-tools, MADR, log4brains),
    with status and supersession;
  - **ownership** from GitHub and GitLab `CODEOWNERS` and Backstage; a
    directory gets the `CODEOWNERS` line written for that directory;
  - **dependencies** from npm, Go, Python and Cargo manifests, Compose,
    Backstage, and co-change in git history;
  - **incidents** from postmortem directories and reverted commits.
- Linking of decisions and incidents to the code they mention, including the
  files changed by commits that fix an incident.
- Self-checks: `dead_path`, `dead_command`, `dead_pattern`, `broken_link` and
  `conflict`, and `charthouse doctor --strict` (exit 3 on findings) for CI.
- Briefings scoped to the paths an agent names, within a token budget
  (`max_tokens` is a hard limit on the body), that skip rules the agent's own
  client already loads (`--client`). Stale rules, marked `(!)`, rank right
  after MUST rules. Decisions that apply to the whole repository appear only
  in the briefing for the repository root. A section the budget left out
  says how to ask for it.
- Keyword search (BM25) over every fact. It ignores common English words but
  keeps negations and modal verbs, folds plurals onto their singular, splits
  camelCase identifiers, and finds an incident by its ID (`INC-482`).
- MCP server with `charthouse_context` and `charthouse_search` (stdio and
  stateless Streamable HTTP), an HTTP API, and the commands `index`,
  `status`, `context`, `search`, `owners`, `doctor`, `serve`, `mcp` and
  `version`. Exit codes: 0 ok, 1 failure, 2 usage error, 3 doctor findings.
- A byte-identical index for the same repository state, cached outside the
  repository; the cache is rebuilt when the inputs, an extractor's version or
  the link and check stages change. An index built with `--no-history` is
  only reused by runs that also skip history.
- `charthouse version` reports the release version both for the prebuilt
  binaries and for `go install github.com/ravistakumar/charthouse/cmd/charthouse@v0.1.0`.
- Prebuilt binaries for Linux and macOS (amd64 and arm64) with SHA-256
  checksums and build provenance attestations, and an MCP Bundle (`.mcpb`)
  for one-click install in MCP clients that support bundles.

### Security

Repository content is treated as untrusted input throughout; the threat
model is in [`SECURITY.md`](SECURITY.md).

- Git cannot run commands from the indexed repository's own config: every
  git call switches off the filter drivers that config defines (which
  `git status` would otherwise run) and every transport, including remote
  helpers, so a partial clone cannot fetch missing objects through a
  `core.sshCommand` the repository sets. This is why git 2.31 or later is
  required (`GIT_CONFIG_COUNT`).
- Commit messages and dates are read with `git cat-file`, which frames each
  commit by its size, so a commit message cannot add history records of its
  own. A revert is recognised only by git's own "This reverts commit
  <sha>." on a line of its own.
- Every string in the index passes the sanitiser, whichever extractor
  produced it, and again when an index is read from the cache or from
  `--index`. It strips HTML comments, control characters (including terminal
  escape sequences), invalid UTF-8 and characters that render as nothing
  (variation selectors, Hangul fillers, the combining grapheme joiner); it
  turns U+2028 and U+2029 into spaces and keeps at most eight combining
  marks in a row. One-line fields lose any line break, so repository text
  cannot forge a line of a briefing, and repository text containing `(!)`
  shows it as `[!]`.
- Titles are cut to 512 bytes, and a reverted commit's subject to 200 in
  the revert's title.
- A markdown line's leading run of quote and list markers is cut to 256
  bytes, so one deeply nested file cannot stall indexing.
- Files whose path contains control, format or separator characters, or is
  not valid UTF-8, are not indexed.
- CODEOWNERS owners must look like `@user`, `@org/team` or an email
  address; other tokens are skipped with a warning.
- An `--index` or `--out` path inside the repository is refused (exit 2),
  also when it spells the directory in another case on a case-insensitive
  file system.
- `charthouse mcp` scans each byte of stdin once and keeps at most 1 MiB of
  an unfinished line.
- `charthouse serve` is read-only, refuses to listen beyond loopback without
  a bearer token (read from a file or `CHARTHOUSE_TOKEN`, never a flag), and
  refuses foreign `Host` headers and cross-site browser requests for every
  method.

[Unreleased]: https://github.com/ravistakumar/charthouse/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/ravistakumar/charthouse/releases/tag/v0.1.0
