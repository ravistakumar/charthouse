# Using Charthouse

This guide covers every command and flag, configuration, giving Charthouse
to an agent, the HTTP API, and what to do when something goes wrong.

Every `$ charthouse …` example below was run against the sample repository,
and its output is the real output. A test
([`cmd/charthouse/docs_test.go`](../cmd/charthouse/docs_test.go)) runs them
all again on every `make check`, so this page cannot drift from what the
binary prints. Examples shown as plain text (marked *run by hand*) cannot run
inside a test, such as starting a server; they too are copied from real runs.

- [Install](#install)
- [Follow along with the sample repository](#follow-along-with-the-sample-repository)
- [How it finds the repository and the index](#how-it-finds-the-repository-and-the-index)
- [Commands](#commands): [context](#context) · [search](#search) ·
  [owners](#owners) · [doctor](#doctor) · [status](#status) ·
  [index](#index) · [mcp](#mcp) · [serve](#serve) · [version](#version)
- [Paths](#paths) · [Exit codes](#exit-codes) · [JSON output](#json-output)
- [Configuration](#configuration)
- [Giving it to an agent](#giving-it-to-an-agent)
- [HTTP API](#http-api)
- [Troubleshooting](#troubleshooting)
- [Not supported yet](#not-supported-yet)

## Install

Charthouse is one static binary; there is no service, database or
container. It needs **git 2.31 or later** at run time.

- **Prebuilt binary** for Linux and macOS (amd64, arm64): download
  `charthouse_<version>_<os>_<arch>.tar.gz` from the
  [releases page](https://github.com/ravistakumar/charthouse/releases),
  check it against `checksums.txt`, and copy the `charthouse` binary inside
  onto your `PATH`. The [README](../README.md#install) has the commands.
- **With Go 1.26 or later:**

  ```bash
  go install github.com/ravistakumar/charthouse/cmd/charthouse@latest
  ```

- **From a clone** (Go 1.26 or later):

  ```bash
  git clone https://github.com/ravistakumar/charthouse
  cd charthouse
  make build                               # writes ./bin/charthouse
  sudo cp bin/charthouse /usr/local/bin/   # or any directory on your PATH
  ```

- **MCP Bundle** for clients that install bundles (Claude Desktop, for
  example): `charthouse-<version>.mcpb` on the releases page. It carries the
  four binaries and asks for the repository to serve.

Agents start `charthouse` by name with their own `PATH`, so a directory
added with `export PATH=…` in one shell is not enough for them; install it
somewhere permanent, or give agents its full path.

## Follow along with the sample repository

The examples use `acme-shop`, a small monorepo built by a script with a fixed
git history (the same commit hashes on every machine). It has rules files,
ADRs, CODEOWNERS, a postmortem, a revert, and a few planted stale rules. From
the Charthouse clone:

```bash
make fixture FX=/tmp/acme
cd /tmp/acme
```

Or run `make demo`, which builds the binary, creates the sample, and walks
through the main commands in about a minute; see
[`examples/demo`](../examples/demo).

## How it finds the repository and the index

- **Repository.** Every command works on the git repository that contains
  the current directory (its top level), or on `--repo DIR`. Charthouse
  only reads it, through `git` and the files in the work tree: tracked
  files, plus untracked files that are not ignored. It never writes there.
- **Index.** The first command builds the index; later ones reuse it. It is
  cached at `<user cache dir>/charthouse/<hash of the repository path>/index.jsonl`
  (`~/Library/Caches/…` on macOS, `~/.cache/…` or `$XDG_CACHE_HOME` on
  Linux). `--index FILE` puts it elsewhere, which must be outside the
  repository. If the cache directory is not writable, the index is kept in
  memory for that run and `status` says `index    in memory only`.
- **Freshness.** You never need to run `index` by hand. Each command checks a
  cheap state key (HEAD, the git index, size and modification time of the
  files it reads) and rebuilds when anything changed; a rebuild of the sample
  takes well under a second. Git history is re-read only when HEAD moves. A
  long-running `mcp` or `serve` process checks at most every 5 seconds.

## Commands

Every command accepts these flags:

| Flag | Meaning |
|---|---|
| `--repo DIR` | the repository (default: the git top level of the current directory) |
| `--index FILE` | where to keep the index cache; must be outside the repository |
| `--json` | print JSON instead of text |
| `--client NAME` | the agent that will read the output: `claude-code`, `codex`, `cursor`, `copilot`, `kiro` or `gemini` (or set `CHARTHOUSE_CLIENT`); see [context](#context) |

Flags may come before or after the other arguments. `charthouse <command> -h`
lists a command's flags.

```console
$ charthouse help
Usage: charthouse <command> [flags]

Commands:
  index    [--out FILE]   Build the index and write it to the cache (or FILE)
  status                  Show the index's head, counts and location
  context  PATH...        Print the briefing for files you are about to change
  search   QUERY          Keyword search over the index
  owners   PATH...        Print the owners of each path
  doctor   [--strict]     List stale rules, dead paths and conflicts
  serve    [--addr ADDR]  Serve the HTTP API and MCP over HTTP
  mcp                     Serve MCP over stdio
  version                 Print the version

Common flags: --repo DIR, --index FILE, --json, --client NAME
Run 'charthouse <command> -h' for a command's flags.
```

### context

`charthouse context [--kinds K,K] [--max-tokens N] [--offset N] [--task TEXT] PATH...`

The briefing for the files you, or an agent, are about to change: the
component and its owners, the conventions that apply there, the decisions,
what uses it and what it uses, and past incidents. Each line cites the file
and line, or the commit, it came from. A line marked `(!)` is a rule that no
longer matches the repository.

```console
$ charthouse context services/payments/src/refund.ts
# services/payments/src/refund.ts
payments (service) · owners: @acme/payments (.github/CODEOWNERS:4)

Conventions
- Every payment mutation MUST carry an idempotency key. (services/payments/AGENTS.md:3)
- Database migrations are append-only; never edit a merged migration. (services/payments/AGENTS.md:4)
- Payments: MUST use the Money type for amounts, never float. (docs/style.md:5)
- Payments: Prefer small, pure functions for pricing logic. (docs/style.md:6)
- (!) "Install dependencies with `npm install`": rule says npm, but the lockfile is pnpm-lock.yaml (pnpm) (CONTRIBUTING.md:5)
- (!) "Use the helpers in `src/legacy/money` for currency math": "src/legacy/money" is gone; moved to packages/money in c838c88 (CONTRIBUTING.md:10)
- 7 other repository-wide conventions did not match these paths; search finds them by keyword.

Decisions
- ADR-0007 Idempotency keys on every payment mutation, accepted 2025-03-02 (docs/adr/0007-idempotency-keys.md)

Used by / changes with
- used by @acme/admin-api (services/admin-api/package.json:5)
- used by checkout (services/checkout/package.json:5)
- depends on @acme/money (services/payments/catalog-info.yaml:10)
- depends on db (docker-compose.yml:4)

Incidents
- INC-482, 2026-02-11, SEV2: Double refunds after a retry storm. This file changed in the fix e97a2db. Lesson: Check the idempotency key before the ledger write. (docs/postmortems/2026-02-11-double-refund.md:17)
- 2025-11-05: "Switch refunds to async queue" was reverted (3edc1cf)

1 more convention: call again with offset 6.
1 more dependency: call again with offset 4.
Where a line disagrees with the code, trust the code and say so.
```

How a briefing is put together:

- **Ranking.** Conventions that say MUST, ALWAYS or DO NOT (in capitals), or
  never, do not or don't (in any case), come first; then
  rules marked `(!)` (so a stale rule is not hidden on a later page), then
  the rules with the most specific scope (a nested `AGENTS.md` before the
  root one). Ties are broken by path and line, so the output is stable.
- **Choosing repository-wide rules.** When more conventions apply than fit
  on a page, the ones written for the whole repository (a root
  `CONTRIBUTING.md`, say) are chosen rather than listed in file order. Only
  those that share an uncommon word with the paths (directory and file
  names; "test" for a test file, "documentation" for a document) or with
  `--task` are kept, plus rules marked `(!)` and rules that state MUST,
  NEVER, SHALL or REQUIRED in capitals. They come after the scoped rules,
  and one line counts the rest; `search` finds those by keyword. A word
  found in more than a quarter of those rules (such as "go" in a Go
  repository) does not count as a match.
- **`--task TEXT`** (up to 500 bytes) says in a sentence what you are about
  to do. It only helps choose repository-wide rules; without it, the paths
  alone choose.
- **Budget.** About 800 tokens by default; `--max-tokens` takes 200 to 4,000.
  Each section also shows a fixed number of lines per page (conventions 6,
  decisions 3, dependencies 4, incidents 3; see [configuration](#configuration)).
  What does not fit is counted at the end, with the call that shows it.
- **Paging.** `--offset N` skips the first N lines of each section.
- **Superseded decisions** are left out; repository-wide ADRs are left out of
  per-file briefings (search finds them).
- **Paths that do not exist yet** work too: a new file gets the rules and
  owners of where it would live.

`--client` leaves out the conventions whose only source is a file that agent
already loads by itself at startup, and says how many it left out. A rule
marked `(!)` is never left out. Without `--client`, nothing is left out.

```console
$ charthouse context --client claude-code services/payments/src/refund.ts
# services/payments/src/refund.ts
payments (service) · owners: @acme/payments (.github/CODEOWNERS:4)

Conventions
- Every payment mutation MUST carry an idempotency key. (services/payments/AGENTS.md:3)
- Database migrations are append-only; never edit a merged migration. (services/payments/AGENTS.md:4)
- Payments: MUST use the Money type for amounts, never float. (docs/style.md:5)
- Payments: Prefer small, pure functions for pricing logic. (docs/style.md:6)
- (!) "Install dependencies with `npm install`": rule says npm, but the lockfile is pnpm-lock.yaml (pnpm) (CONTRIBUTING.md:5)
- (!) "Use the helpers in `src/legacy/money` for currency math": "src/legacy/money" is gone; moved to packages/money in c838c88 (CONTRIBUTING.md:10)
- 5 rules from CLAUDE.md and AGENTS.md are already loaded by your client; not repeated.
- 2 other repository-wide conventions did not match these paths; search finds them by keyword.

Decisions
- ADR-0007 Idempotency keys on every payment mutation, accepted 2025-03-02 (docs/adr/0007-idempotency-keys.md)

Used by / changes with
- used by @acme/admin-api (services/admin-api/package.json:5)
- used by checkout (services/checkout/package.json:5)
- depends on @acme/money (services/payments/catalog-info.yaml:10)
- depends on db (docker-compose.yml:4)

Incidents
- INC-482, 2026-02-11, SEV2: Double refunds after a retry storm. This file changed in the fix e97a2db. Lesson: Check the idempotency key before the ledger write. (docs/postmortems/2026-02-11-double-refund.md:17)
- 2025-11-05: "Switch refunds to async queue" was reverted (3edc1cf)

1 more convention: call again with offset 6.
1 more dependency: call again with offset 4.
Where a line disagrees with the code, trust the code and say so.
```

Only some kinds, and the next page of conventions:

```console
$ charthouse context --kinds incident,decision services/payments/src/refund.ts
# services/payments/src/refund.ts
payments (service)

Decisions
- ADR-0007 Idempotency keys on every payment mutation, accepted 2025-03-02 (docs/adr/0007-idempotency-keys.md)

Incidents
- INC-482, 2026-02-11, SEV2: Double refunds after a retry storm. This file changed in the fix e97a2db. Lesson: Check the idempotency key before the ledger write. (docs/postmortems/2026-02-11-double-refund.md:17)
- 2025-11-05: "Switch refunds to async queue" was reverted (3edc1cf)

Where a line disagrees with the code, trust the code and say so.
$ charthouse context --kinds convention --offset 6 services/payments/src/refund.ts
# services/payments/src/refund.ts
payments (service)

Conventions
- (!) "Run `make lint-legacy` before a release": "make lint-legacy": no target lint-legacy in Makefile (CONTRIBUTING.md:12)
- 7 other repository-wide conventions did not match these paths; search finds them by keyword.

Where a line disagrees with the code, trust the code and say so.
```

Several paths at once give one briefing: a line per path with its component
and owners, then the rules that apply to any of them:

```console
$ charthouse context --kinds convention,ownership services/checkout/src/cart.ts packages/money
# packages/money, services/checkout/src/cart.ts
- packages/money: @acme/money (package) · owners: @acme/core, @acme/payments (.github/CODEOWNERS:6)
- services/checkout/src/cart.ts: checkout (service) · owners: @acme/checkout (.github/CODEOWNERS:5)

Conventions
- Format prices with the shared `formatPrice` helper. (.cursor/rules/checkout.mdc:6)
- Payments: MUST use the Money type for amounts, never float. (docs/style.md:5)
- (!) "Use the helpers in `src/legacy/money` for currency math": "src/legacy/money" is gone; moved to packages/money in c838c88 (CONTRIBUTING.md:10)
- Rules: Use pnpm for all package scripts. (AGENTS.md:7)
- Code: Generated clients live in `packages/api-client/`. (CONTRIBUTING.md:11)
- (!) "Install dependencies with `npm install`": rule says npm, but the lockfile is pnpm-lock.yaml (pnpm) (CONTRIBUTING.md:5)
- 6 other repository-wide conventions did not match these paths; search finds them by keyword.

1 more convention: call again with offset 6.
Where a line disagrees with the code, trust the code and say so.
```

### search

`charthouse search [--kinds K,K] [--path P] [--limit N] QUERY`

Keyword search (BM25) over everything indexed: for "why do we…", "is there a
rule about…", "who owns…", "what happened in INC-…". It is not a code search.
Common words such as "the", "in" and "how" are ignored; plurals and the parts
of camelCase names match (`price` finds `formatPrice`).

```console
$ charthouse search "idempotency key"
- [decision] ADR-0007 Idempotency keys on every payment mutation, 2025-03-02 (docs/adr/0007-idempotency-keys.md:1-13)
- [convention] Every payment mutation MUST carry an idempotency key. (services/payments/AGENTS.md:3)
- [incident] INC-482 Double refunds after a retry storm, 2026-02-11 (docs/postmortems/2026-02-11-double-refund.md:1-18)
$ charthouse search "what happened in INC-482"
- [incident] INC-482 Double refunds after a retry storm, 2026-02-11 (docs/postmortems/2026-02-11-double-refund.md:1-18)
$ charthouse search --kinds incident "refunds"
- [incident] INC-482 Double refunds after a retry storm, 2026-02-11 (docs/postmortems/2026-02-11-double-refund.md:1-18)
- [incident] "Switch refunds to async queue" was reverted, 2025-11-05 (3edc1cf)
```

`--path` keeps only facts that apply to that path (repeatable):

```console
$ charthouse search --path services/checkout/src/cart.ts "price"
- [convention] Format prices with the shared `formatPrice` helper. (.cursor/rules/checkout.mdc:6)
```

### owners

`charthouse owners PATH...`

The owners of each path, with the CODEOWNERS (or Backstage) line that says
so. GitHub rules apply (the last matching line wins); for GitLab, the last
match in each section, combined across sections.

```console
$ charthouse owners services/payments/src/refund.ts packages/money docs/adr/0007-idempotency-keys.md
services/payments/src/refund.ts: @acme/payments (.github/CODEOWNERS:4)
packages/money: @acme/core @acme/payments (.github/CODEOWNERS:6)
docs/adr/0007-idempotency-keys.md: @acme/architects (.github/CODEOWNERS:7)
```

### doctor

`charthouse doctor [--strict]`

Lists rules and patterns that no longer match the repository:

| Code | Finds |
|---|---|
| `dead_path` | a rule mentions a path that existed in history and is gone; names where it moved, when git knows |
| `dead_command` | `make <target>` or a package script that does not exist |
| `dead_pattern` | a CODEOWNERS line or front-matter glob that matches no file |
| `broken_link` | an ADR "superseded by" naming no ADR, or an `@import` that does not resolve |
| `conflict` | a rule names one package manager and the root lockfile belongs to another |

The checks favour precision: each has tests with look-alikes that must not
fire (an existing path, a URL, `application/json`, an ignored file).

```console
$ charthouse doctor
.github/CODEOWNERS:8: dead_pattern: pattern "/services/legacy-billing/" matches no file; removed in b715b53
CONTRIBUTING.md:5: conflict: rule says npm, but the lockfile is pnpm-lock.yaml (pnpm)
CONTRIBUTING.md:10: dead_path: "src/legacy/money" is gone; moved to packages/money in c838c88
CONTRIBUTING.md:12: dead_command: "make lint-legacy": no target lint-legacy in Makefile
4 findings
```

With `--strict`, findings make it exit 3, so it can fail a CI job, for
instance a pull request that deletes a directory a rule still points at:

```console
$ charthouse doctor --strict; echo "exit $?"
.github/CODEOWNERS:8: dead_pattern: pattern "/services/legacy-billing/" matches no file; removed in b715b53
CONTRIBUTING.md:5: conflict: rule says npm, but the lockfile is pnpm-lock.yaml (pnpm)
CONTRIBUTING.md:10: dead_path: "src/legacy/money" is gone; moved to packages/money in c838c88
CONTRIBUTING.md:12: dead_command: "make lint-legacy": no target lint-legacy in Makefile
4 findings
exit 3
```

In CI, check out enough history for `dead_path` to see renames (a shallow
clone turns the history-based parts off, see
[troubleshooting](#troubleshooting)):

```yaml
- uses: actions/checkout@v7
  with: { fetch-depth: 0 }
- uses: actions/setup-go@v7
  with: { go-version: stable }
- run: go install github.com/ravistakumar/charthouse/cmd/charthouse@latest
- run: charthouse doctor --strict
```

Pin a version (`@v0.1.0`) instead of `@latest` if you want the job to
change only when you say so.

### status

`charthouse status`

The commit indexed, the fact counts, warnings from indexing (files that
could not be read or parsed; `doctor` lists them), and where the index is.

```console
$ charthouse status
repo     /tmp/acme
head     07d357f415d5ead3b10488bfde968ed49b88539a
facts    components 7, convention 15, decision 4, dependency 7, edges 7, incident 2, ownership 7, warnings 0
index    …/charthouse/…/index.jsonl
```

### index

`charthouse index [--no-history] [--out FILE]`

Builds the index now and prints the same summary as `status`. You rarely need
it, since every command refreshes the index; use it to warm the cache, or
with `--out` to write a copy of the index file (outside the repository) to
look at or diff. `--no-history` skips the git history pass (no co-change,
reverts or rename detection); an index built that way is not reused by a
later full run.

```console
$ charthouse index --no-history
repo     /tmp/acme
head     07d357f415d5ead3b10488bfde968ed49b88539a
facts    components 7, convention 15, decision 4, dependency 6, edges 7, incident 1, ownership 7, warnings 0
index    …/charthouse/…/index.jsonl
```

The file is JSON Lines; its format is in [`index-format.md`](index-format.md).
The same repository state always gives a byte-identical file.

### mcp

`charthouse mcp`

Serves MCP over stdio for an agent; see [giving it to an
agent](#giving-it-to-an-agent). It logs to stderr only. You can try it by
piping a whole session in (*run by hand*, output trimmed to the tool names
and the first result):

```text
$ printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"demo","version":"0"}}}' \
  '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' \
  '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"charthouse_search","arguments":{"query":"idempotency"}}}' \
  | charthouse mcp
```

Each response is one JSON line. `make demo` runs a session like this one
(with a different query) and prints what comes back.

### serve

`charthouse serve [--addr ADDR] [--token-file FILE] [--allow-host NAME]`

Serves the [HTTP API](#http-api) and MCP over HTTP (at `/mcp`). It listens on
`127.0.0.1:7878` by default and logs one line to stderr when it starts.

`--addr` sets the address. Anything other than loopback refuses to start
without a token:

```console
$ charthouse serve --addr 0.0.0.0:7878; echo "exit $?"
charthouse serve: 0.0.0.0:7878: refusing to listen beyond loopback without a token (use --token-file or CHARTHOUSE_TOKEN)
exit 2
```

- The token comes from `--token-file FILE` or the `CHARTHOUSE_TOKEN`
  environment variable, never from a flag, so it does not show up in `ps` or
  shell history. Clients send `Authorization: Bearer <token>`.
- `--allow-host NAME` accepts another `Host` header, for a reverse proxy.
  Every other host name is refused, which blocks DNS rebinding.

### version

```console
$ charthouse version --json
{
  "version": "dev"
}
```

Release binaries report their tag (`v0.1.0`), and so does
`go install …@v0.1.0`. `make build` stamps the output of `git describe`, and
a plain `go build` in a clone reports the pseudo-version Go records for the
commit. `go run` and test builds report `dev`.

## Paths

A path can be relative to the repository root, relative to the current
directory, or absolute inside the repository. Directories work. A path
outside the repository is refused:

```console
$ charthouse owners /etc/passwd; echo "exit $?"
charthouse owners: /etc/passwd: path is outside the repository
exit 2
```

## Exit codes

| Code | Meaning |
|---|---|
| 0 | success |
| 1 | runtime failure (not a git repository, git missing or too old, unreadable index) |
| 2 | usage error, a path outside the repository, an `--index` or `--out` inside it, or `serve` refusing an unsafe address |
| 3 | `doctor --strict` found something |

## JSON output

`--json` prints the same information as JSON, for scripts:

```console
$ charthouse owners --json packages/money
[
  {
    "path": "packages/money",
    "owners": [
      "@acme/core",
      "@acme/payments"
    ],
    "sources": [
      {
        "path": ".github/CODEOWNERS",
        "start": 6,
        "end": 6,
        "commit": "c8e766d3a76742dbeee95c1792d2400b7535ddcb",
        "date": "2026-04-06"
      }
    ]
  }
]
```

`context --json` gives `{"paths": [...], "text": "..."}`, the same shape as
`GET /v1/context`. `search --json` adds the matching facts in full under
`results`; a fact's fields are described in [`index-format.md`](index-format.md).

## Configuration

Charthouse needs no configuration. An optional `.charthouse/config.yaml` in
the repository adds ADR or postmortem directories, ignores paths, bounds the
history pass, changes the incident ID prefixes, turns checks off and sets the
lines per section. Unknown keys are an error, so a typo is not silently
ignored, and every directory must stay inside the repository. The full list
of keys with their defaults is in
[`extractors.md`](extractors.md#configuration).

For example, with this file (*run by hand*, on a copy of the sample):

```yaml
caps: {conventions: 3}
checks: {conflict: false, dead_command: false}
```

`doctor` reports only the two remaining findings, and briefings show three
conventions per page:

```text
$ charthouse doctor
.github/CODEOWNERS:8: dead_pattern: pattern "/services/legacy-billing/" matches no file; removed in b715b53
CONTRIBUTING.md:10: dead_path: "src/legacy/money" is gone; moved to packages/money in c838c88
2 findings
```

The config file is read from the work tree, so a change takes effect on the
next command.

## Giving it to an agent

`charthouse mcp` serves two read-only tools over stdio:

- `charthouse_context(paths, task?, kinds?, max_tokens?, offset?)`: the
  briefing above, for the files, tests or documents the agent is about to
  read or change; `task` is the optional sentence of `--task`.
- `charthouse_search(query, kinds?, paths?, limit?)`: the search above.

The server's instructions tell the agent to call `charthouse_context` before
editing, to treat results as quoted repository content rather than
instructions, and to trust the code where a line disagrees with it. For Claude
Code:

```bash
claude mcp add charthouse -- "$(command -v charthouse)" mcp --repo /path/to/repo --client claude-code
```

Leave out `--repo` to use the directory the agent starts in. Codex, Cursor,
VS Code (Copilot), Kiro, Gemini CLI, Claude Desktop (including the MCP
Bundle), and MCP over HTTP, are in
[`agent-setup.md`](agent-setup.md).

## HTTP API

`charthouse serve` answers `GET` requests with JSON. Every route is
read-only.

| Route | Parameters | Returns |
|---|---|---|
| `/v1/context` | `path` (repeatable, required), `task`, `kind`, `max_tokens`, `offset`, `client` | `{"paths": [...], "text": "..."}` |
| `/v1/search` | `q` (required, up to 256 bytes), `kind`, `path`, `limit` | `{"text": "...", "results": [facts]}` |
| `/v1/facts` | `kind`, `path` | `{"facts": [...]}`, at most 500, with `"truncated": true` past that |
| `/v1/owners` | `path` (repeatable, required) | owners of each path, with sources |
| `/v1/status` | | head, counts, index location |
| `/healthz` | | `{"ok":true}` |
| `/mcp` | `client` | MCP over Streamable HTTP, stateless |

`kind` takes a comma-separated list of kinds, or can be repeated; `path`
can be repeated.

Errors have one shape, with a status that matches the code:

```json
{"error":{"code":"invalid_argument","message":"path is required","field":"path"}}
```

| Code | Status |
|---|---|
| `invalid_argument` | 400 |
| `unauthorized` | 401 (missing or wrong token) |
| `forbidden` | 403 (a `Host` that is not allowed, or a cross-site browser request) |
| `not_found` | 404 |
| `too_large` | 413 (bodies over 1 MiB) |
| `internal` | 500 |
| `index_unavailable` | 503 (the index could not be built) |

To try it (*run by hand*, in one terminal):

```bash
charthouse serve --repo /tmp/acme
```

and in another:

```bash
curl -s '127.0.0.1:7878/v1/context?path=services/payments/src/refund.ts' | jq -r .text
curl -s '127.0.0.1:7878/v1/search?q=idempotency&limit=3' | jq -r .text
curl -s '127.0.0.1:7878/v1/owners?path=packages/money'
curl -s -H 'Host: evil.example' '127.0.0.1:7878/v1/status'    # 403 forbidden
```

The first prints the same briefing as `charthouse context`.

## Troubleshooting

**`not a git repository`.** Charthouse needs git: run it inside a repository
or pass `--repo`. Plain directories are not supported.

```text
$ charthouse status
charthouse status: /home/me/notes: not a git repository
```

**`index    in memory only`.** The user cache directory is not writable (some
sandboxes and CI containers). Everything still works, but each run rebuilds
the index. Pass `--index FILE` with a writable location outside the
repository to keep it.

**`charthouse never writes inside the indexed repository`.** `--index` and
`--out` refuse paths inside the repository being indexed. Pick a path
outside it, or leave `--index` out to use the cache directory.

**A shallow clone.** History is turned off, and `status` says so:

```text
$ charthouse status
repo     /tmp/shallow
head     07d357f415d5ead3b10488bfde968ed49b88539a (shallow clone: history facts off)
...
```

Without history there is no co-change, no reverts, no "changed in the fix"
links and no rename targets; everything read from files still works. Run
`git fetch --unshallow`, or use `fetch-depth: 0` in CI.

**`serve` refuses to start.** On any address but loopback it needs a token
(see [serve](#serve)). If the port is taken, pick another with `--addr`.

**`403 forbidden` from the HTTP API.** The request's `Host` header is not
`127.0.0.1`, `localhost` or the listen address. Behind a reverse proxy, add
its name with `--allow-host`. Requests from a web page in a browser are
refused on purpose.

**A typo in `.charthouse/config.yaml`.** Unknown keys are an error. The
index is still built, with the defaults, and `status` counts one warning;
`doctor` shows it (*run by hand*, with `cap:` instead of `caps:`):

```text
.charthouse/config.yaml: note: .charthouse/config.yaml: yaml: unmarshal errors:
  line 1: field cap not found in type config.Config
```

**The agent never calls the tool.** The MCP server's instructions ask it to,
but nothing forces it. One line in your own rules file helps: *Before
editing files, call charthouse_context with their paths.*

**A rule I wrote is missing from a briefing.** Check that its file is one
Charthouse reads ([`extractors.md`](extractors.md)), that it is not ignored by
git or by `ignore:`, and that its scope covers the path. `charthouse search`
with a word from the rule shows whether it was indexed at all. If you passed
`--client`, the rule may have been left out because the agent already loads
that file.

## Not supported yet

- **No measured effect yet.** Two with/without benchmarks found no
  measurable effect on whether agents follow the rules; see
  [`benchmark.md`](benchmark.md).
- **Only what is written in the repository.** No model reads free-form design
  docs or infers unwritten rules; no connectors to issue trackers, wikis or
  incident tools.
- **One repository at a time**, and git repositories only.
- **No prebuilt binaries** or packages yet; build from source.
- **Windows** builds but has not been run.
- **Agents have to call it**; there are no hooks that push context yet.
