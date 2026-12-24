# Charthouse

**Your coding agent can read the code. Charthouse tells it what the code
doesn't say:** the team rules, decisions, owners, dependents and past
incidents that apply to the files it is about to change. Every line is cited,
and rules that are no longer true are flagged.

[![CI](https://github.com/ravistakumar/charthouse/actions/workflows/ci.yml/badge.svg)](https://github.com/ravistakumar/charthouse/actions/workflows/ci.yml)
[![License: Apache 2.0](https://img.shields.io/badge/license-Apache%202.0-blue.svg)](LICENSE)
[![Go 1.26+](https://img.shields.io/badge/go-1.26%2B-00ADD8.svg)](go.mod)
[![M8ven Score](https://m8ven.ai/badge/mcp/ravistakumar-charthouse-9uu2y3?v=80e46ab2c5f13706f3715f69586048a7)](https://m8ven.ai/mcp/ravistakumar-charthouse-9uu2y3?s=readme)

<p align="center"><img src="docs/demo.gif" alt="Charthouse in 30 seconds" width="800"></p>

- **The problem.** Agents start every session knowing nothing about your
  team. The knowledge exists (`AGENTS.md`, `CLAUDE.md`, ADRs, `CODEOWNERS`,
  postmortems, git history) but it is scattered, and the rules files drift
  from the code without anyone noticing. Agents follow them anyway.
- **What Charthouse does.** It indexes what your repository already says
  about itself and answers one question for your agent (as an MCP tool) or
  for you (on the command line): *what should I know before changing these
  files?* The answer is a short briefing,
  about 800 tokens, scoped to those files.
- **Why it is different.** Every line names the `file:line` or commit it came
  from. A rule pointing at a deleted path, a removed `make` target or the
  wrong package manager is marked `(!)`. It is one local binary: no model, no
  network, no telemetry, and it never writes into your repository.

## What an agent gets back

```text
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

This is real output on the sample repository that `make demo` creates (a
test keeps it equal to
[`refund.golden`](cmd/charthouse/testdata/refund.golden)). The three `(!)`
lines are rules still written in `CONTRIBUTING.md` that no longer match the
repository. The briefing draws on ten files and the git history, and leaves
out five rules Claude Code already loads by itself.

## Try it in a minute

You need git and Go 1.26 or later. Nothing else: no service, database,
container or API key.

```bash
git clone https://github.com/ravistakumar/charthouse
cd charthouse
make demo
```

The demo builds Charthouse, creates the sample repository, and walks through a
briefing, search, owners, stale-rule checks, a fix, and the same question over
MCP. [`examples/demo`](examples/demo) explains each step and has a full
transcript.

## Install

> **v0.1.0 is not published yet.** Until it is, install with Go or from a
> clone, both below. The prebuilt binaries and the MCP Bundle arrive with
> that release.

Charthouse is one static binary. It needs **git 2.31 or later** at run time,
and nothing else.

**Prebuilt binary** (Linux and macOS, amd64 and arm64), from the
[releases page](https://github.com/ravistakumar/charthouse/releases):

```bash
VERSION=0.1.0
OS=$(uname -s | tr '[:upper:]' '[:lower:]')                 # linux or darwin
ARCH=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')  # amd64 or arm64
NAME=charthouse_${VERSION}_${OS}_${ARCH}
BASE=https://github.com/ravistakumar/charthouse/releases/download/v$VERSION
curl -fsSLO "$BASE/$NAME.tar.gz"
curl -fsSL "$BASE/checksums.txt" | grep " $NAME.tar.gz\$" | shasum -a 256 -c
tar -xzf "$NAME.tar.gz"
sudo install "$NAME/charthouse" /usr/local/bin/charthouse   # or any directory on your PATH
charthouse version
```

Each release also has a build provenance attestation:
`gh attestation verify "$NAME.tar.gz" --repo ravistakumar/charthouse`.
The macOS binaries are not signed or notarized; downloaded with `curl` as
above they run as they are, but one downloaded with a browser is blocked by
Gatekeeper until you run `xattr -d com.apple.quarantine` on it.

**With Go 1.26 or later:**

```bash
go install github.com/ravistakumar/charthouse/cmd/charthouse@latest
```

This puts `charthouse` in `$(go env GOPATH)/bin`.

**From a clone:** `make build` writes `./bin/charthouse`; copy it onto your
`PATH`.

Put the binary somewhere that lasts beyond this shell: agents launch it
later with their own `PATH`.

## Use it on your repository

Inside your own repository, with paths of files that exist there:

```bash
charthouse context path/to/file.go        # the briefing for a file you are about to change
charthouse search "database migrations"   # keyword search over rules, decisions, owners, incidents
charthouse owners path/to/file.go         # who owns it, and the CODEOWNERS line that says so
charthouse doctor                         # rules that no longer match the repository
```

There is no setup step: the first command builds the index (in your cache
directory, never in the repository), and later ones refresh it when the
repository changes. A path that does not exist yet is accepted on purpose
(a new file gets the rules of where it would live), so check the spelling if
a briefing looks generic.

What you get depends on what your repository writes down. With rules files
only, briefings carry the conventions that apply there and `doctor` checks
them; ADRs, `CODEOWNERS` and postmortems add decisions, owners and incidents.
`charthouse status` counts what was found. Every command, flag and output is in
**[`docs/usage.md`](docs/usage.md)**, whose examples are run by the tests.

> **Status: early (v0.1).** It works and is tested on a scripted sample
> repository and on real ones, but formats and tools may still change. Two
> with/without benchmarks of Claude Code found **no measurable effect yet**
> on whether the agent follows the repository's written rules. In the second
> (180 runs, four real repositories) it followed 92 of 105 hidden rules with
> Charthouse and 86 of 105 without, within noise, and used 25% more input
> tokens. See [`docs/benchmark.md`](docs/benchmark.md).

## Why not just an `AGENTS.md`?

Keep it: Charthouse reads it. A rules file is loaded whole into every
session, whatever the agent is working on, and nothing checks it against the
code. Charthouse adds three things on top:

- **Scope.** The rules in `services/payments/AGENTS.md`, the ADR about
  payments and the payments postmortem show up when the agent touches
  payments code, and not otherwise.
- **What no rules file holds.** Owners from `CODEOWNERS`, who depends on this
  code from the manifests, files that usually change together, past incidents
  and reverted changes from git history.
- **Checks.** Rules that point at deleted paths or removed commands are
  flagged in the briefing and by `charthouse doctor`, which can fail a pull
  request in CI.

The other common answer is a hosted context engine, which has to hold your
code. Charthouse runs where your code already is.

## Give it to an agent (MCP)

Charthouse exposes two read-only tools: `charthouse_context` (call it with the
paths you will touch) and `charthouse_search` (for "why do we…", "who owns…",
"what happened in INC-…"). For Claude Code:

```bash
claude mcp add charthouse -- "$(command -v charthouse)" mcp --repo /path/to/repo --client claude-code
```

`$(command -v charthouse)` stores the binary's full path, so the agent finds
it whatever its own `PATH` is. Other agents take the same command
(`charthouse mcp`, over stdio); for those configured in JSON, with the
binary installed as above:

```json
{
  "mcpServers": {
    "charthouse": {
      "command": "/usr/local/bin/charthouse",
      "args": ["mcp", "--repo", "/path/to/repo"]
    }
  }
}
```

Each release also has an MCP Bundle (`charthouse-<version>.mcpb`) for clients
that install bundles, such as Claude Desktop: open it, and pick the
repository when asked. Setup for each agent, and the HTTP transport, are in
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

`charthouse serve` answers the same questions as JSON on `127.0.0.1:7878`
(`/v1/context`, `/v1/search`, `/v1/facts`, `/v1/owners`, `/v1/status`), and
MCP over Streamable HTTP at `/mcp`. Every route is read-only. It refuses to
listen beyond loopback without a bearer token, and rejects foreign `Host`
headers and cross-site browser requests. Routes, parameters and errors are in
[`docs/usage.md`](docs/usage.md#http-api); the threat model is in
[`SECURITY.md`](SECURITY.md).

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
and the original design document, with the research and trade-offs behind
it, is
[`docs/superpowers/specs/2026-12-05-charthouse-design.md`](docs/superpowers/specs/2026-12-05-charthouse-design.md).

## What is not there yet

- **No measured benefit yet.** Two benchmarks
  ([`docs/benchmark.md`](docs/benchmark.md)) found no measurable effect on
  rule adherence, at 17% and then 25% more input tokens. After the fixes from
  the first, agents call the tool for tests and docs too, but briefings
  rarely quote the rule that matters for the file at hand.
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

## How this was built

Charthouse is Ravi Subedi's idea: a coding agent can read the code but not the
team's rules, decisions and past incidents, so give it those, with a source for
every line. The decisions that shaped it:

- **No model.** Facts are extracted by fixed rules, so the same repository
  state gives the same index, offline and with no model calls to pay for.
  Knowledge nobody wrote down is missed.
- **Short, scoped briefings.** A briefing covers only the files being changed,
  and rules the agent's client already loaded are not repeated.
- **Stale rules are flagged,** because agents often follow an outdated rules
  file even when the code disagrees.

The design document lists
[the alternatives](docs/superpowers/specs/2026-12-05-charthouse-design.md#approaches-considered)
and their trade-offs.

How it is tested:

- **A failing test before each change,** and no weakened test or golden
  file to make one pass ([`AGENTS.md`](AGENTS.md)).
- **Real output in the docs.** A test keeps the briefing shown above equal
  to a golden file, and the examples in [`docs/usage.md`](docs/usage.md) are
  run by the tests.
- **Measured, and reported either way.** Both with/without benchmarks
  found no measurable effect, and [`docs/benchmark.md`](docs/benchmark.md)
  says so.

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
