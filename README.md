# Charthouse

**Your coding agent can read the code. Charthouse tells it what your team knows.** Before changing a file, the agent can ask for the rules, decisions, owners and past incidents that apply to it, each with its source.

<p align="center"><a href="docs/demo.mp4"><img src="docs/demo.gif" alt="The team's knowledge is scattered over rules files, decision records, owners, postmortems and git history. Charthouse answers one question before a file is changed, with its sources, and flags the rules that no longer match the repository." width="800"></a></p>

<p align="center"><sub>30 seconds, no sound. <a href="docs/demo.mp4">Sharper video</a>.</sub></p>

> **Early, and not proven to help yet.** In two tests with Claude Code it made **no measurable difference** to how well the
> agent followed the written rules, and used 17% and 25% more input tokens. [The numbers](docs/benchmark.md).
> The [check for stale rules](#catch-stale-rules-in-ci) needs no agent and works today.

## Start

You need git 2.31 or later and Go 1.26 or later. Try it on a sample project, in about a minute:

```bash
git clone https://github.com/ravistakumar/charthouse
cd charthouse
make demo
```

Then install it and ask about a file in your own repository:

```bash
go install github.com/ravistakumar/charthouse/cmd/charthouse@latest
cd /path/to/your/repo
charthouse context path/to/file.go   # what to know before changing this file
charthouse doctor                    # rules that no longer match the repository
```

There is nothing to set up, and it never writes into your repository. Check your spelling: a path that does not exist gets
the rules of where it would live. If `charthouse` is not found, add
`$(go env GOPATH)/bin` to your `PATH`. More in [docs/install.md](docs/install.md).

## Give it to your agent

For Claude Code:

```bash
claude mcp add charthouse -- "$(command -v charthouse)" mcp --repo /path/to/repo --client claude-code
```

The agent can now ask before it edits, but nothing forces it to. `--client` leaves out rules it has already loaded.
Other agents: [docs/agent-setup.md](docs/agent-setup.md).

## How it works

```mermaid
flowchart TD
    A[What your repository already says<br/>rules, decisions, owners, incidents, history] --> B[Charthouse indexes it<br/>no AI model, no network]
    B --> C[Which parts apply to this file?]
    C --> D[A short briefing<br/>with its sources]
    B --> E[Is each rule still true?]
    E --> D
```

- **What applies comes first.** Rules written for this folder or file lead. Some general ones still get through.
- **Every rule, decision and incident has a source**, a file and line or a commit.
- **Old rules are flagged.** A rule that names a deleted folder or a removed command is marked `(!)`.
- **It stays on your machine.** One program, no service, no telemetry.

## What an agent gets back

Real output from the sample project. The two `(!)` lines are rules that are still written down but no longer true.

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

A test keeps this equal to [the real output](cmd/charthouse/testdata/refund.golden).

## Why not just an `AGENTS.md`?

Keep it: Charthouse reads it. But a rules file is loaded whole every time, and nothing checks it against the code.
Charthouse picks the parts that look relevant to the file at hand, adds what no rules file holds (owners, who depends on this
code, past incidents), and tells you when a rule has gone stale.

## Catch stale rules in CI

This works with no agent at all. It exits with status 3 when a rule no longer matches the repository:

```bash
charthouse doctor --strict
```

## What it reads

| Kind | Sources |
|---|---|
| Conventions | `AGENTS.md` (at any depth), `CLAUDE.md`, `.claude/rules`, `.cursor/rules/*.mdc`, Copilot instructions, Kiro steering, `GEMINI.md`, `CONTRIBUTING.md`, style guides |
| Decisions | ADR directories (Nygard, MADR, adr-tools, log4brains): status, date, supersession |
| Ownership | `CODEOWNERS` (GitHub and GitLab, sections and exclusions), Backstage `spec.owner` |
| Dependencies | `package.json` workspaces, `go.mod`, `pyproject.toml`, `Cargo.toml`, Compose services, Backstage relations; directories that change together in git history |
| Incidents | postmortem directories (summary, severity, lesson); reverted commits |

It finds only what is written down. [docs/extractors.md](docs/extractors.md) has the details, and
[docs/usage.md](docs/usage.md) every command and the HTTP API.

## What is not there yet

- **Briefings rarely quote the rule that matters most** for the file at hand. That is the main thing to fix.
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

Charthouse is Ravi Subedi's idea: a coding agent can read the code but not the team's rules, decisions and past
incidents, so give it those, with a source for every line. The tests check the briefing above and the examples in
[docs/usage.md](docs/usage.md), and the benchmark results are published even though they are not flattering. [The decisions behind it](docs/how-it-was-built.md).

## More

[Every command](docs/usage.md) · [Install](docs/install.md) · [Agent setup](docs/agent-setup.md) ·
[What it reads](docs/extractors.md) · [Architecture](docs/architecture.md) · [Index format](docs/index-format.md) ·
[Benchmarks](docs/benchmark.md) · [Demo](examples/demo/README.md)

Contributions are welcome, from people and from coding agents: [CONTRIBUTING.md](CONTRIBUTING.md),
[AGENTS.md](AGENTS.md). [Changes](CHANGELOG.md) · [Security](SECURITY.md) · [Code of conduct](CODE_OF_CONDUCT.md)

[![CI](https://github.com/ravistakumar/charthouse/actions/workflows/ci.yml/badge.svg)](https://github.com/ravistakumar/charthouse/actions/workflows/ci.yml)
[![License: Apache 2.0](https://img.shields.io/badge/license-Apache%202.0-blue.svg)](LICENSE)
[![Go 1.26+](https://img.shields.io/badge/go-1.26%2B-00ADD8.svg)](go.mod)
[![M8ven Score](https://m8ven.ai/badge/mcp/ravistakumar-charthouse-9uu2y3?v=80e46ab2c5f13706f3715f69586048a7)](https://m8ven.ai/mcp/ravistakumar-charthouse-9uu2y3?s=readme)

[Apache License 2.0](LICENSE).
