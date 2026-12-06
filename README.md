# Charthouse

**Cited, checked context for coding agents: the conventions, decisions,
owners, dependencies and past incidents that apply to the files an agent is
about to change.**

[![CI](https://github.com/ravistakumar/charthouse/actions/workflows/ci.yml/badge.svg)](https://github.com/ravistakumar/charthouse/actions/workflows/ci.yml)
[![License: Apache 2.0](https://img.shields.io/badge/license-Apache%202.0-blue.svg)](LICENSE)
[![Go 1.26+](https://img.shields.io/badge/go-1.26%2B-00ADD8.svg)](go.mod)

A coding agent starts every session knowing nothing about the organisation it
works in. Some of what it needs can be read off the code. Some cannot: why a
module is built the way it is, which team rules apply in this directory, who
owns it, what depends on it, and what went wrong here before. That knowledge
usually exists already, scattered across the repository: ADRs, CODEOWNERS,
AGENTS.md and other rules files, manifests, postmortems, and git history.

Today teams bridge that gap in one of two ways. They copy rules by hand into
each agent's prompt file (`AGENTS.md`, `CLAUDE.md`, `.cursor/rules`, …), where
the rules drift from the code and no one notices. Or they buy a closed, hosted
context engine that has to hold their code. **Charthouse is the open,
self-hosted alternative:** it reads what the repository already says about
itself and keeps checking that it is still true.

Charthouse indexes those sources and serves them to any agent over MCP, HTTP
or a CLI. It is built around three choices:

- **Less context, not more.** A briefing covers only the files the agent
  names, in about 800 tokens by default, and leaves out what the agent's own
  client already loads.
- **Every line is cited.** Each line names the `file:line` or commit it came
  from, so the agent can open the source instead of trusting a summary.
- **Stale lines are flagged.** A rule pointing at a deleted path, a `make`
  target that no longer exists, or a package manager that does not match the
  lockfile is marked `(!)`. Every briefing ends with: *where a line disagrees
  with the code, trust the code and say so.*

It is one static Go binary. It uses no model, makes no network connections,
sends no telemetry, and never writes into the repository it indexes.

> **Status: early (v0.1).** It works and is tested on a scripted sample
> repository and on real ones, but the formats and tools may still change.
> We have not yet measured whether it improves agents' work; that benchmark
> is the next milestone. See [what is not there yet](#what-is-not-there-yet).

## What an agent gets back

```text
$ charthouse context --client claude-code services/payments/src/refund.ts
# services/payments/src/refund.ts
payments (service) · owners: @acme/payments (.github/CODEOWNERS:4)

Conventions
- Every payment mutation MUST carry an idempotency key. (services/payments/AGENTS.md:3)
- Database migrations are append-only; never edit a merged migration. (services/payments/AGENTS.md:4)
- Payments: MUST use the Money type for amounts, never float. (docs/style.md:5)
- (!) "Install dependencies with `npm install`": rule says npm, but the lockfile is pnpm-lock.yaml (pnpm) (CONTRIBUTING.md:5)
- (!) "Use the helpers in `src/legacy/money` for currency math": "src/legacy/money" is gone; moved to packages/money in c838c88 (CONTRIBUTING.md:10)
- (!) "Run `make lint-legacy` before a release": "make lint-legacy": no target lint-legacy in Makefile (CONTRIBUTING.md:12)
- 5 rules from CLAUDE.md and AGENTS.md are already loaded by your client; not repeated.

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

3 more conventions: call again with offset 6.
1 more dependency: call again with offset 4.
Where a line disagrees with the code, trust the code and say so.
```

This is the sample repository in [`internal/fixture`](internal/fixture); the
output above is pinned by a golden test
([`cmd/charthouse/testdata/refund.golden`](cmd/charthouse/testdata/refund.golden)).
The three `(!)` lines are rules that no longer match the repository, and the
last-but-one convention line counts rules that Claude Code already loads by
itself.

## Quick start

You need Go 1.26 or later and git 2.30 or later. There is no service,
database or container to run: Charthouse is one binary.

```bash
git clone https://github.com/ravistakumar/charthouse
cd charthouse
make build                      # ./bin/charthouse
export PATH="$PWD/bin:$PATH"
```

Then, inside any git repository:

```bash
charthouse index                # build the index (cached outside the repo)
charthouse context src/app.ts   # the briefing for a file
charthouse search "why do we"   # keyword search over everything indexed
charthouse owners src/app.ts    # who owns it, and the CODEOWNERS line that says so
charthouse doctor               # stale rules, dead paths and conflicts
```

Every command takes `--repo DIR`, `--json` and `--index FILE`. You never need
to run `index` first; any command builds or refreshes the index as needed.

To try it on the sample repository:

```bash
make fixture FX=/tmp/acme       # a small monorepo with a scripted git history
charthouse context --repo /tmp/acme services/payments/src/refund.ts
charthouse doctor --repo /tmp/acme   # 4 findings: a dead pattern, a conflict, a dead path, a dead command
```

## Give it to an agent (MCP)

Charthouse exposes two read-only tools: `charthouse_context` (call it with the
paths you will touch) and `charthouse_search` (for "why do we…", "who owns…",
"what happened in INC-…"). For Claude Code:

```bash
claude mcp add charthouse -- charthouse mcp --repo /path/to/repo --client claude-code
```

Other agents take the same command (`charthouse mcp`, over stdio). Setup for
each agent, and the HTTP transport, are in
[`docs/agent-setup.md`](docs/agent-setup.md).

`--client` names the agent so Charthouse can leave out rules that agent
already loads by itself at startup (for example, the root `CLAUDE.md` for
Claude Code). A briefing says in one line how many it skipped. Without
`--client`, nothing is skipped.

## What it reads

| Kind | Sources |
|---|---|
| Conventions | `AGENTS.md` (at any depth), `CLAUDE.md`, `.claude/rules`, `.cursor/rules/*.mdc`, Copilot instructions, Kiro steering, `GEMINI.md`, `CONTRIBUTING.md`, style guides |
| Decisions | ADR directories (Nygard, MADR, adr-tools, log4brains): status, date, supersession |
| Ownership | `CODEOWNERS` (GitHub and GitLab, sections and exclusions), Backstage `spec.owner` |
| Dependencies | `package.json` workspaces, `go.mod`, `pyproject.toml`, `Cargo.toml`, Compose services, Backstage relations; directories that change together in git history |
| Incidents | postmortem directories (summary, severity, lesson); reverted commits |

Decisions and incidents are attached to the code they mention: paths in their
text, component names, and, for incidents, the files changed by commits that
name the incident. [`docs/extractors.md`](docs/extractors.md) has the details.

Conventions are split into one fact per list item or paragraph. Identical
rules in several files become one fact with several sources.

## Use it in CI

`doctor --strict` exits with status 3 when it finds anything, so it works with
no agent at all, for example to fail a pull request that deletes a directory a
rule still points at:

```bash
charthouse doctor --strict
```

Checks favour precision: a warning that is often wrong would teach people to
ignore all of them. Each check can be switched off in
`.charthouse/config.yaml`.

## HTTP API

`charthouse serve` listens on `127.0.0.1:7878`:

| Route | Returns |
|---|---|
| `GET /v1/context?path=P` | the briefing, as `{"paths": […], "text": "…"}` |
| `GET /v1/search?q=Q` | ranked results |
| `GET /v1/facts?kind=K&path=P` | the facts themselves, as JSON |
| `GET /v1/owners?path=P` | owners with their sources |
| `GET /v1/status` | head commit, counts, index location |
| `/mcp` | MCP over Streamable HTTP (stateless) |

It refuses to listen on anything but loopback unless a bearer token is set
with `--token-file` or `CHARTHOUSE_TOKEN`. See [`SECURITY.md`](SECURITY.md).

## Architecture

```
git work tree + bounded history
  │
  ▼  indexing: deterministic, no model
snapshot ──▶ catalog ──▶ extract ──▶ link ──▶ check
  │
  ▼
index.jsonl  (cached outside the repository)
  │
  ▼
in-memory store (BM25) ──▶ query: briefings, search
  │
  ▼
MCP (stdio, HTTP) · HTTP API · CLI
```

Everything in the index is a **fact**: one typed piece of knowledge with the
paths it applies to and the sources it came from. The packages follow the
diagram:

| Stage | Package | Does |
|---|---|---|
| snapshot | `internal/repo` | the only code that runs `git`; reads the work tree and bounded history |
| catalog, extract | `internal/extract/*` | one package per source; each reads only the files it declares |
| link | `internal/link` | attaches decisions and incidents to the paths, components and commits they mention |
| check | `internal/check` | marks facts that no longer match the repository |
| index | `internal/index`, `internal/indexfile` | runs the stages; writes the JSONL index |
| query | `internal/store`, `internal/query` | ranking, token budget, rendering |
| serve | `internal/service`, `internal/mcpserver`, `internal/httpapi`, `cmd/charthouse` | freshness, and the three surfaces |

How it behaves:

- **Deterministic.** The same repository state gives a byte-identical index:
  no wall-clock time, no absolute paths, sorted output.
- **Fresh without a daemon.** At most every 5 seconds a request compares a
  cheap state key (HEAD, the git index, size and mtime of the indexed files)
  and rebuilds when it changed. Git history is re-read only when HEAD moves.
- **Never writes into the repository.** The index is cached under your user
  cache directory, or kept in memory when that is not writable.
- **Indexed text is content, not instructions.** HTML comments and invisible
  characters are stripped, and the MCP server tells the agent to ignore any
  instructions found inside results.

The index format is documented in [`docs/index-format.md`](docs/index-format.md),
and the design in
[`docs/superpowers/specs/2026-12-05-charthouse-design.md`](docs/superpowers/specs/2026-12-05-charthouse-design.md).

## What is not there yet

- **No measurement yet.** Whether briefings change what agents do, and by how
  much, is the next milestone. Until then this README makes no such claim.
- **Only what is written down in the repository.** No model reads free-form
  design docs or infers unwritten conventions, and there are no connectors to
  issue trackers, wikis or incident tools.
- **One repository at a time.** No cross-repository graph.
- **Agents have to call it.** The server instructions ask agents to call
  `charthouse_context` before editing, but nothing forces them to.
- **Tested on macOS and Linux.** It builds for Windows but has not been run there.

## Open source, and the plan for a hosted version

Charthouse is Apache-2.0, and what is in this repository will stay that way:
self-hosting is not a trial. A hosted version is planned that adds managed
continuous indexing across an organisation's repositories and team sharing.
It is not available yet.

## Contributing

Contributions are welcome, from people and from coding agents.
[`CONTRIBUTING.md`](CONTRIBUTING.md) is the guide; [`AGENTS.md`](AGENTS.md) is
the short version for agents. The only tools you need are Go and git:

```bash
make check
```

Please report security issues privately, as described in [`SECURITY.md`](SECURITY.md).
Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md), and
changes are recorded in [`CHANGELOG.md`](CHANGELOG.md).

## License

[Apache License 2.0](LICENSE).
