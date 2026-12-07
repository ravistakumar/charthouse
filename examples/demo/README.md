# Demo: from a fresh clone to a cited briefing

```bash
git clone https://github.com/ravistakumar/charthouse
cd charthouse
make demo
```

You need git and Go 1.26 or later. The first run downloads the Go modules it needs
and compiles; after that the demo takes a few seconds. It writes only into a
new temporary directory and `bin/charthouse`. To keep the sample somewhere you
choose, run `make demo DIR=/tmp/charthouse-demo`.

The demo builds Charthouse, creates **acme-shop**, a small sample monorepo with
a scripted git history (20 commits, the same hashes on every machine), and
then asks the questions an agent would ask before changing
`services/payments/src/refund.ts`. acme-shop has the files real teams keep:
`CODEOWNERS`, `AGENTS.md` and `CLAUDE.md`, a style guide, ADRs, a postmortem,
package manifests and a Compose file. Like many real repositories, a few of
its rules have gone stale: they point at a directory that moved, a `make`
target that was removed, and the wrong package manager.

The full output of one run is in [`transcript.txt`](transcript.txt), with the
temporary paths shortened. Below is what each step shows.

## 1. The briefing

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

What to notice:

- **Only what applies to this file**, gathered from ten different files and
  the git history, in one call that fits the default budget of about 800
  tokens.
- **Every line names its source**, so an agent (or you) can open
  `docs/postmortems/2026-02-11-double-refund.md:17` instead of trusting a
  summary.
- **Three `(!)` lines** are rules that are still written down but no longer
  true: `src/legacy/money` moved to `packages/money` in commit `c838c88`,
  `make lint-legacy` no longer exists, and the lockfile is pnpm's, not npm's.
  Without the flag, an agent reading `CONTRIBUTING.md` would follow them.
- **Things the code does not say**: who owns the file, which services call
  it, that a change to this file was part of the fix for a SEV2 incident, and
  that an attempt to make refunds asynchronous was reverted.
- **`--client claude-code`** leaves out the five rules Claude Code already
  reads from the root `CLAUDE.md` and `AGENTS.md` at startup, and says so in
  one line.

## 2–3. Search and owners

```text
$ charthouse search "idempotency key"
- [decision] ADR-0007 Idempotency keys on every payment mutation, 2025-03-02 (docs/adr/0007-idempotency-keys.md:1-13)
- [convention] Every payment mutation MUST carry an idempotency key. (services/payments/AGENTS.md:3)
- [incident] INC-482 Double refunds after a retry storm, 2026-02-11 (docs/postmortems/2026-02-11-double-refund.md:1-18)

$ charthouse owners services/payments/src/refund.ts
services/payments/src/refund.ts: @acme/payments (.github/CODEOWNERS:4)
```

The decision, the rule that came from it and the incident it was meant to
prevent, ranked by keyword relevance.

## 4–5. Stale rules, and fixing one

```text
$ charthouse doctor
.github/CODEOWNERS:8: dead_pattern: pattern "/services/legacy-billing/" matches no file; removed in b715b53
CONTRIBUTING.md:5: conflict: rule says npm, but the lockfile is pnpm-lock.yaml (pnpm)
CONTRIBUTING.md:10: dead_path: "src/legacy/money" is gone; moved to packages/money in c838c88
CONTRIBUTING.md:12: dead_command: "make lint-legacy": no target lint-legacy in Makefile
4 findings
```

`doctor --strict` exits 3 when it finds anything, so the same check can fail a
pull request in CI, with no agent involved. The demo then edits
`CONTRIBUTING.md` to point at `packages/money`, commits, and runs `doctor`
again: 3 findings. There is no re-index step; every command notices that the
repository changed.

## 6. The same question over MCP

Agents talk to Charthouse over MCP. The demo pipes a whole session into
`charthouse mcp` (the handshake, `tools/list`, and one `charthouse_search`
call) and prints the tool names and the result:

```text
$ charthouse mcp   (3 requests in, 3 replies out)
tools: charthouse_context charthouse_search
charthouse_search result:
- [incident] INC-482 Double refunds after a retry storm, 2026-02-11 (docs/postmortems/2026-02-11-double-refund.md:1-18)
```

## Next

- Try other files in the sample, for example
  `charthouse context services/checkout/src/cart.ts` from inside the sample
  directory the demo prints at the end. (The demo passes `--index` to keep
  its index in the demo directory; without it, the index goes to your user
  cache directory.)
- Run it on your own repository: `charthouse context <a file you are about to
  change>` from inside it.
- Give it to your agent: [`docs/agent-setup.md`](../../docs/agent-setup.md).
- Every command and flag: [`docs/usage.md`](../../docs/usage.md).
