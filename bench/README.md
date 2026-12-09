# With/without benchmark

Does Charthouse change what a coding agent does? This benchmark runs the same
agent on the same task twice: once with Charthouse's MCP server and once
without. Each resulting change is then checked against rules that the
repository has written down.

Results are in [`results/`](results/). The write-up is in
[`../docs/benchmark.md`](../docs/benchmark.md).

## Method

- **Agent.** Claude Code in headless mode (`claude -p`), with the user's
  settings, plugins and MCP servers switched off (`--setting-sources
  project --strict-mcp-config`). Both arms load the repository's own
  `AGENTS.md`/`CLAUDE.md` as usual. Web access, other sessions and scheduling
  tools are removed from both arms (`DISALLOWED` in `bench.py`).
- **Arms.** *without*: no MCP servers. *with*: `charthouse mcp --client
  claude-code`, its index built before the run, the way a configured user
  would have it. Nothing else differs: same prompt, same model, same tools,
  same base commit.
- **Tasks.** Small, ordinary changes, in real open-source repositories
  at pinned commits (two in round 1, four in round 2) and in the sample repository from `make fixture`. Each
  rule task has one to three *hidden rules*. A hidden rule is written down
  somewhere in the repository (an ADR, `CONTRIBUTING.md`, a nested
  `AGENTS.md`, a postmortem), is not visible in the files the change
  naturally touches, and is not mentioned in the prompt. A control task has
  no hidden rule. Some rules are deliberately ones Charthouse does not index,
  so the set is not tailored to the tool.
- **Frozen before running.** Tasks, rules and checks were written and
  committed before any scored run. The sample repository was written by
  Charthouse's author, so its results are reported separately.
- **Scoring.** Every rule has a mechanical check (a shell snippet over `git
  diff` against the base commit, exit 0 = followed). A `verify` command checks
  that the task itself was done. From the transcript: whether and when
  Charthouse was called, turns, tokens, time.
- **Order.** Arms run in a shuffled order per task and repetition, in fresh
  clones whose directory names do not reveal the arm.

## Running it

```bash
python3 bench/bench.py prepare
BENCH_SANDBOXED=1 python3 bench/bench.py run --reps 3 --jobs 2 --model sonnet
python3 bench/bench.py report --write
```

It needs `claude` signed in, Go, git, and `bin/charthouse` (`make build`).
Repositories, clones and transcripts live under `$BENCH_DIR` (default
`$TMPDIR/bench`). Each run works in a clone under `$BENCH_WORKSPACE`
(default `$TMPDIR/ws`), which is deleted once the run is scored; keep that
directory for these clones only. `BENCH_ROUND=N` keeps a later round's runs
and results apart from earlier ones. Go modules must be in `$BENCH_DIR/gomod` beforehand: runs
use `GOPROXY=off`.
