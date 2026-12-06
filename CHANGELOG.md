# Changelog

All notable changes to Charthouse are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
uses [Semantic Versioning](https://semver.org/). Before 1.0, a minor version
may change formats and tools.

## [Unreleased]

### Security

- **A repository's own git config could run a command during indexing.**
  `git status`, which Charthouse runs to tell whether the work tree has
  changes, runs the clean command of a filter driver on files whose index
  entry looks stale. A repository that arrives with its `.git` directory (an
  archive, a shared disk, a CI cache) could define one in `.git/config` and
  have it run by `charthouse index`, any other command, or every refresh of
  `serve`. Every git call now switches off all filter drivers that config
  defines. Git 2.31 or later is now required (for `GIT_CONFIG_COUNT`).
- Every string in the index now passes the sanitiser, whichever extractor
  produced it. CODEOWNERS patterns and owners did not, so an HTML comment, a
  control character (including terminal escape sequences) or invalid UTF-8
  in a CODEOWNERS file reached briefings, search results and `doctor`
  output as written. One-line fields also lose any line break, so repository
  text cannot forge a line of a briefing.
- Git calls cannot reach a remote. In a partial clone, git fetches missing
  objects on demand from the remote the repository's own config names,
  through the transport command that config may set (`core.sshCommand`);
  `GIT_NO_LAZY_FETCH` prevents this only from git 2.44. Every transport,
  including any remote helper the repository's config allows by name, is
  now switched off on each call.
- A markdown file could stall indexing: the parser's time grows faster
  than linearly with the depth of nested quotes and lists, and a 1 MiB line
  of `>` or `- ` took minutes (and `serve` re-indexes on every change). A
  line's leading run of quote and list markers is now cut to 256 bytes; the
  worst 1 MiB file parses in under a second.
- Titles are cut to 512 bytes, and a reverted commit's subject to 200 in
  the revert's title. An ADR or postmortem heading, or a commit subject, of
  any length used to become one line of a briefing whole.
- An index read from the cache or from `--index` passes the sanitiser
  again before it is served, so an edited or shared index file cannot carry
  control characters or HTML comments into briefings.
- A commit message could add history records of its own: the log is split
  on bytes a message may contain, so one message could invent a revert with
  a made-up SHA, date and author, and the briefing would cite it, or copy a
  real commit's SHA to change or hide that commit's record. Commit messages
  and dates are now read from `git cat-file`, which frames each commit by
  its size, so no message text is parsed in-band. A revert is recognised
  only by git's own "This reverts commit <sha>." standing on a line of its
  own.
- Repository text that contains `(!)`, the marker of a stale rule, shows it
  as `[!]`, so a rule cannot pass itself off as one Charthouse flagged.
- The sanitiser turns the line and paragraph separators U+2028 and U+2029
  into spaces; many viewers show them as line breaks. It also drops
  variation selectors and the other characters Unicode says render as
  nothing (Hangul fillers, the combining grapheme joiner), and keeps at most
  eight combining marks in a row, so text cannot be hidden or buried.
- On case-insensitive file systems (macOS, Windows), an `--index` or `--out`
  path that spells the repository's directory in another case (`/Code/Repo`
  for `/code/repo`) is now recognised as inside the repository and refused.
- Files whose path contains control, format or separator characters, or is
  not valid UTF-8, are not indexed (paths are cited to agents).
- `charthouse mcp` no longer rescans its whole input buffer on every read:
  one long line on stdin took quadratic time and unbounded memory (32 MiB
  took over 4 s). Each byte is now scanned once and at most 1 MiB of an
  unfinished line is kept.
- CODEOWNERS owners must look like `@user`, `@org/team` or an email
  address; other tokens are skipped with a warning.

### Fixed

- An `--index` or `--out` path inside the repository now exits 2 (usage
  error), like a path outside it, instead of 1.
- The sample repository (`make fixture`, `make demo`) no longer keeps the
  empty `src/legacy/money/` directory its history moved away from.
- `owners` and briefings for a directory now use the CODEOWNERS line for that
  directory. `charthouse owners packages/money` gave the owner of `*`,
  because `/packages/money/` matched only the files under it. Cached indexes
  rebuild: the cache key now also covers the link and check stages.
- Rules marked `(!)` now rank right after MUST rules in a briefing. They
  used to sort with ordinary rules by scope, so a stale rule in a root file
  was often left for a later page that agents never ask for.
- A list item keeps the line that introduces its list, or else its section
  heading, so a rule such as "Adding an exported identifier" listed under
  "The following are not breaking:" is no longer shown as an instruction.
  Search also finds list items by that context. (The rules extractor is now
  version 3, so existing caches rebuild.)
- A briefing always starts with its path heading, also for files that have
  no component or owner.
- The HTTP server refuses cross-site browser requests for every method, not
  only for those that change state, as the security policy says.
- `max_tokens` is now a hard limit on a briefing's body. One section could
  overrun it by its whole length (950 bytes of body for a budget of 800).
  A section the budget left out entirely now suggests a larger `max_tokens`
  or `kinds`, instead of "call again with offset 0", which returned the same
  briefing.
- `charthouse index --no-history` no longer leaves a cached index that later
  runs reuse without the history facts (reverts, co-change). The index
  header records `no_history`, and only a run that also skips history reuses
  such an index.
- Search leaves common English words out of the query, so "what happened
  in INC-482" no longer ranks rules that merely contain "in". Negations and
  modal verbs (not, never, must, should, …) still count.
- Search folds plurals onto their singular and splits camelCase
  identifiers, so "price" finds "Format prices with the shared `formatPrice`
  helper" and "retries" finds "retry storm".
- Searching for an incident ID such as INC-482 no longer matches every
  incident through the "inc_" prefix of internal fact IDs.
- A citation inside an earlier one from the same file is left out, so a
  postmortem is cited as `file.md:1-18` instead of `file.md:1-18; file.md:17`.
- `charthouse mcp` answers every request it has read before it exits, so a
  session piped in at once (`printf … | charthouse mcp`) is answered. Before,
  stdin ending dropped the answers still being computed.
- `charthouse serve` no longer prints "charthouse:" twice, and no longer
  says it is serving before the port is open.

## [0.1.0] - not yet released

The first version: a deterministic index of what a repository already says
about itself, served to coding agents. No model, no network, no telemetry.

### Added

- Extractors for five kinds of knowledge, each fact cited to a file and line
  or a commit:
  - **conventions** from `AGENTS.md`, `CLAUDE.md`, `.claude/rules`,
    `.cursor/rules`, Copilot instructions, Kiro steering, `GEMINI.md`,
    `CONTRIBUTING.md` and style guides; a paragraph keeps its section heading;
  - **decisions** from ADR directories (Nygard, adr-tools, MADR, log4brains),
    with status and supersession;
  - **ownership** from GitHub and GitLab `CODEOWNERS` and Backstage;
  - **dependencies** from npm, Go, Python and Cargo manifests, Compose,
    Backstage, and co-change in git history;
  - **incidents** from postmortem directories and reverted commits.
- Linking of decisions and incidents to the code they mention, including the
  files changed by commits that fix an incident.
- Self-checks: `dead_path`, `dead_command`, `dead_pattern`, `broken_link` and
  `conflict`, and `charthouse doctor --strict` for CI.
- Briefings scoped to the paths an agent names, within a token budget, that
  skip rules the agent's own client already loads. Decisions that apply to the
  whole repository appear only in the briefing for the repository root.
- MCP server with `charthouse_context` and `charthouse_search` (stdio and
  stateless Streamable HTTP), an HTTP API, and the commands `index`,
  `status`, `context`, `search`, `owners`, `doctor`, `serve`, `mcp` and
  `version`.
- A byte-identical index for the same repository state, cached outside the
  repository; the cache is rebuilt when the inputs or an extractor's version
  change.
