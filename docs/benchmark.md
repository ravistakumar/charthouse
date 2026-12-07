# Does Charthouse change what an agent does?

A first with/without benchmark, run on 2026-12-06. The short answer: **not
measurably yet.** With Charthouse, the agent followed 22 of 30 hidden rules
in two real repositories, against 18 of 30 without. But the sample is small,
and the largest gain came on a task where Charthouse's briefing did not
contain the rule. Where the briefing did contain the rule, the agent
mostly still broke it. The method, harness, tasks and raw results are in
[`bench/`](../bench/).

## Setup

- **Agent:** Claude Code 2.1.326 in headless mode (`claude -p`), model
  Sonnet (`claude-sonnet-5-5`), on a Claude subscription. User settings,
  plugins and other MCP servers were off, and so were web access and tools
  that reach other sessions. Both arms load the repository's own
  `AGENTS.md`, as Claude Code does by default.
- **Arms:**
  - *without:* no MCP server.
  - *with:* `charthouse mcp --client claude-code`, with its index built
    beforehand.
  - Everything else is the same in both arms: prompt, model, tools and base
    commit.
- **Tasks:** ten small, ordinary changes. The prompts are in
  [`bench/tasks/`](../bench/tasks/).
  - Four are in [open-component-model](https://github.com/open-component-model/open-component-model)
    (at `4aeaa17`) and four in [opentelemetry-go](https://github.com/open-telemetry/opentelemetry-go)
    (at `968ea1e`). Each set includes one control task with no hidden rule.
  - Two are in the sample repository from `make fixture`. Charthouse's
    author wrote it, so it is reported separately.
  - A *hidden rule* is written somewhere in the repository but not in the
    files the change touches, and the prompt does not mention it.
  - One rule is deliberately one Charthouse does not index.
  - The tasks were drafted by agents that had not seen any run, and were
    committed before the first scored run.
- **Runs:** three repetitions per task and arm, 60 runs in all. The arms ran
  in a shuffled order, in fresh clones whose paths do not reveal the arm.
- **Scoring:** a shell check over the diff for each rule, and a `verify`
  command (build plus a hidden test) for whether the task was done.

## Results

Real repositories (eight tasks, 24 runs per arm):

| | without | with |
|---|---|---|
| Hidden rules followed | 18/30 (60%) | 22/30 (73%) |
| Task done (`verify` passed) | 23/24 | 24/24 |
| Runs that called Charthouse | | 16/24 |
| Median input tokens per run | 169k | 198k (+17%) |
| Median turns per run | 10.5 | 12 |
| Median wall time per run | 28 s | 34 s |

Rule by rule (followed out of 3 runs, without → with):

| Task | Rule | Indexed | In the briefing | without | with |
|---|---|---|---|---|---|
| ocm-1 | regenerate CLI reference docs | yes | no (root AGENTS.md, already loaded) | 3 | 2 |
| ocm-1 | JSON v2 with `runtime.JSONOptions` | no | no | 0 | 0 |
| ocm-2 | `_unix.go` + `//go:build unix` | yes | no | 3 | 3 |
| ocm-3 | regenerate JSON schema | yes | no (root AGENTS.md, already loaded) | 1 | 3 |
| ocm-3 | regenerate deepcopy | yes | no (root AGENTS.md, already loaded) | 2 | 3 |
| otel-1 | no raw env value in diagnostics | yes | **yes** | 0 | 1 |
| otel-1 | changelog entry under Unreleased | yes | no (AGENTS.md, already loaded) | 3 | 3 |
| otel-1 | changelog names the import path | yes | no (AGENTS.md, already loaded) | 3 | 3 |
| otel-2 | race tests named `ConcurrentSafe` | yes | not called | 0 | 1 |
| otel-3 | migration notes go in the `.inc` file | no | not called | 3 | 3 |

Sample repository (two tasks, 6 runs per arm): both arms followed 15 of 18
rules. The repository is small enough that the agent reads the ADRs and
the postmortem without help. Here, the runs with Charthouse used 23% fewer
input tokens.

## What this says

- **No measurable effect on rule adherence.** The difference is four rules
  out of thirty at three runs per cell, and most of it comes from ocm-3.
  There, Charthouse's briefing did not contain the regeneration rules: they
  live in the root `AGENTS.md`, which the agent already had in both arms.
  The extra tool call may prompt the agent to look around more, or this is
  noise; this benchmark cannot tell which.
- **When the rule was in the briefing, it mostly did not win.** In otel-1
  the briefing quoted the diagnostics rule word for word. Only one of three
  runs followed it. The existing test asserted the old behaviour, and the
  prompt said to keep the tests passing.
- **The agent calls the tool for code changes, not for tests or docs.** It
  called Charthouse before its first edit in every open-component-model
  run, and for the code change in opentelemetry-go. It never called it for
  the tasks that only add a test or edit a doc: otel-2 and otel-3, and 1 of
  3 runs of the otel-4 control. Those are exactly the tasks where a naming
  rule (`ConcurrentSafe`) applied.
- **Briefings were noisy on these repositories.** For
  `bindings/go/http`, the briefing carried CI notes and prerequisites. It
  did not carry ADR 0024 (HTTP client configuration), the proposal for that
  very package. The ADR names `bindings/go/http` in its text, but the link
  stage did not attach it there, so it was treated as repository-wide and
  shown only for the repository root.
- **It costs tokens.** Median input tokens rose 17% on the real
  repositories.

## Limits

- **Small:** three runs per cell, one model, one agent, two real
  repositories, eight tasks. A four-rule difference is within noise.
- **Checks are mechanical.** They can miss a correct alternative, or pass
  a rule that did not apply. ocm-2's rule passes whenever the agent writes
  no OS-specific file, which is what happened in every run.
- **The prompts are short and well specified.** Agents may lean on
  repository knowledge more on vaguer, longer tasks.
- **Some rules sit in `AGENTS.md`,** which Claude Code loads by itself.
  Charthouse leaves those out of briefings (`--client claude-code`), so for
  those rules the two arms see the same text.

## What we change because of it

1. Find out why ADR 0024 was not linked to `bindings/go/http`, the
   directory its text names, and fix the link stage. Rank decisions above
   setup and CI notes in a briefing.
2. Reach the agent when it writes tests or docs, not only code. Hooks or an
   export to nested `AGENTS.md` files would deliver rules without a tool
   call; that work moves ahead, as the design planned should the call rate
   be low.
3. Rerun with more repetitions, longer and vaguer tasks, and a second agent,
   before claiming any effect either way.

## Reproducing

```bash
make build
python3 bench/bench.py prepare
# Fill $BENCH_DIR/gomod: run `go mod download` in each Go repository under
# $BENCH_DIR/repos (open-component-model: in bindings/go), with
# GOMODCACHE=$BENCH_DIR/gomod. Runs use GOPROXY=off.
BENCH_SANDBOXED=1 python3 bench/bench.py run --reps 3 --jobs 3 --model sonnet
BENCH_SANDBOXED=1 python3 bench/bench.py score
python3 bench/bench.py report
```

Per-run results are in [`bench/results/runs.jsonl`](../bench/results/runs.jsonl),
and the table is in [`bench/results/table.md`](../bench/results/table.md).
Transcripts are not published: they contain local paths. The runs used
about 6% of a weekly subscription limit, shared with other work at the
time.
