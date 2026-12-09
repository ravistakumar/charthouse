# Does Charthouse change what an agent does?

Two with/without benchmarks, run on 2026-12-06 and 2026-12-08. The short
answer, after both: **not measurably yet.**

- **Round 1** (60 runs, two real repositories). With Charthouse, the agent
  followed 22 of 30 hidden rules, against 18 of 30 without. The sample was
  small, and the largest gain came on a task where Charthouse's briefing did
  not contain the rule. Where the briefing did contain the rule, the agent
  mostly still broke it.
- **Round 2** (180 runs, four real repositories, after the fixes that round 1
  led to; [results](#round-2-results)). The agent followed 92 of 105 hidden
  rules with Charthouse and 86 of 105 without: +5.7 points, with a 95%
  interval over tasks from −7.4 to +18.2. On the ten round 1 tasks it gained
  (45 of 50 against 35 of 50). On eight new tasks it did not (47 of 55
  against 51 of 55).
  - The agent now calls Charthouse in almost every run (78 of 80).
  - The two rules that briefings quoted were followed more often, but
    briefings quoted only those two of the 21 rules.
  - It used 25% more input tokens.

The method, harness, tasks and raw results are in [`bench/`](../bench/).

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

## What the transcripts show

A second pass over the 60 transcripts, on 2026-12-07, looked for the cause
of each gap. No new runs were made for it.

**The briefings carried almost nothing specific to the files.**
This is the main cause.
- In open-component-model, all four tasks got the same six conventions,
  whatever path the agent asked about. They were setup and CI notes from
  `CONTRIBUTING.md` and a warned line from `AGENTS.md`.
- In opentelemetry-go, every path gets the same six of 118 repository-wide
  conventions, chosen by file order because all of them have the same scope.
  The diagnostics rule reached otel-1 only because it happens to be among
  those six.
- The test-naming rule that otel-2 needed (`CONTRIBUTING.md:655`) is not in
  the briefing for any path, so calling the tool would not have helped there.

**No decision was linked to code.**
- None of the 34 ADRs in open-component-model was linked to any path. Their
  full text names existing paths in 22 cases, ADR 0024 among them.
- The cause: the link stage reads only the stored excerpt of an ADR. That
  excerpt is the "Decision Outcome" section without its subsections, or the
  first paragraph when that section is only subsections. ADR 0024 names
  `bindings/go/http` in its subsections, so its excerpt is the context
  paragraph and holds no path.

**A false warning led every open-component-model briefing.**
- A line in `AGENTS.md` names `kubernetes/controller` relative to
  `bindings/go`. The dead-path check flagged it as moved.
- Lines with a warning are never left out as already loaded, and they rank
  near the top. So this CI note opened every briefing in that repository.

**The skipped calls were on test-only and doc-only tasks.**
- The 8 runs that never called the tool were otel-2 and otel-3 (3 runs
  each) and otel-4 (2 of 3). These tasks only add a test or edit a document.
- The tool description and the server instructions say to call it "before
  editing or reviewing code". In those runs the agent instead opened the
  repository's own `.github/copilot-instructions.md`.
- The tool was connected and listed in every with-arm run.

**Most of the extra tokens are not Charthouse's output.**
- The with arm used 1.95M more input tokens in total on the real
  repositories (+29%; the median per run was +17%).
- Of that:
  - About 0.16M is the tool definitions and server instructions. That is
    roughly 630 tokens, re-read on every model call.
  - About 0.09M is briefings kept in context for the rest of the run. A
    briefing is about 400 to 600 tokens.
  - The rest is how the runs went. ocm-3 alone accounts for 1.41M:
    - the with-arm runs did the full regeneration, at 33 to 38 turns;
    - one without-arm run stopped early, after 20 turns, and failed `verify`.
  - otel-2 and otel-3 cost 19% and 41% more in the with arm, even though no
    call was made in those runs.

**The rule difference rests largely on one run.**
- That same early stop in ocm-3 missed both of the task's rules.
- Without it, the gap on real repositories is two rules.

## What we change because of it

These are general fixes, checked against repositories and tests outside the
benchmark, and not tuned to its ten tasks:

1. **Relevance.**
   - Rank conventions that apply to the whole repository by how well they
     match the paths (and, optionally, a short description of the task the
     agent passes in). File order should not decide.
   - Show fewer of them when nothing matches.
   - Prefer lines that state a rule over setup notes.
2. **Decisions reach code.**
   - Link an ADR from its full text, not from the stored excerpt.
   - Keep the outcome's subsections in the excerpt.
3. **Fewer false warnings.**
   - Do not flag a path that still exists under the directory a line is
     about.
   - Do not let a warned line from an already-loaded file lead a briefing
     for unrelated paths.
4. **Adoption.**
   - The tool description and instructions should say to call the tool for
     tests and documentation too.
   - Hooks, or an export to nested `AGENTS.md` files, would deliver rules
     without a call; they stay planned.
5. **Size.**
   - Shorter tool descriptions and instructions.
   - No boilerplate lines in a briefing.
6. **Measure again** before claiming any effect either way.
   - Keep the ten tasks.
   - Add new tasks, drafted by agents that have not seen these fixes, in at
     least one more repository.
   - Run more repetitions.
   - Report the old results next to the new ones.

A known limit of item 2: an ADR also links to modules it names only as
examples. In cosmos-sdk, several ADRs link to `x/bank`, which they use as a
case study or an example. Few of these mentions sit in an "e.g." or "for
example" sentence, so a sentence filter would not help, and no cheaper rule
was found.

Items 1 to 5 are in the code since 2026-12-07 (see `CHANGELOG.md`). They
were checked on three repositories outside this benchmark (celestia-app,
cosmos-sdk and the MCP Go SDK), not on its tasks. Round 2 below measures
them with agents.

## Round 2: fixed before its first run

Item 6, written down on 2026-12-08 before any round 2 run. Nothing below
changes while the round runs: not the tasks, the checks, the harness or
Charthouse.

- **Charthouse under test:** the code of `eeba7ad`, the commit with items 1
  to 5. Later commits up to the one that adds this section change only
  `README.md`, `docs/` and `bench/`. The *with* arm runs `bin/charthouse`
  built by `make build` from the commit that adds this section.
- **Agent:** Claude Code 2.1.339 (round 1 used 2.1.326), model Sonnet, with
  the same flags, tools and sandbox as round 1.
- **Tasks:** 18, in [`bench/tasks/`](../bench/tasks/).
  - The ten round 1 tasks, unchanged.
  - Eight new ones in two more repositories:
    [cli/cli](https://github.com/cli/cli) (at `a62be38`) and
    [grafana/k6](https://github.com/grafana/k6) (at `9ef3a72`). Each has
    three rule tasks and one control task with no hidden rule.
  - The new tasks were drafted by agents that had not seen items 1 to 5 or
    any round 2 run.
  - All eight fail `verify` and every rule check on the unchanged base
    commit. The k6 tasks were also checked against a reference solution
    (everything passes) and against one that ignores the rules (`verify`
    passes, the rule checks fail). For cli/cli that last step was not
    finished.
- **Hidden rules on real repositories:** 21. That is 10 from round 1, 6 in
  cli/cli and 5 in k6.
  - A rule counts as *indexed* when Charthouse, indexing the task's base
    commit, produces a fact that cites the rule's source line. This is
    decided mechanically, not by judgement.
  - 1 of the 6 cli/cli rules is indexed. The other five are in
    `docs/command-development.md` and `docs/testing.md`, files Charthouse
    does not read.
  - 3 of the 5 k6 rules are indexed. One of the misses is a sentence the
    rules extractor skips ("If you're writing a longer block of text to a
    terminal, wrap it at 80 characters"). It stays as it is for this round.
- **Runs:** 5 repetitions per task and arm, so 180 runs. Arm order is
  shuffled per task and repetition, and runs use fresh clones whose paths
  do not reveal the arm.
  - A run that fails on the API (a connection error, a usage limit) is not
    counted and is run again. A timeout counts.
  - If the weekly limit gets close, the round stops and the runs finished
    so far are reported as a partial result.
- **Scoring:** unchanged from round 1. There is a shell check over the diff
  for each rule, and `verify` (a build plus a hidden test) for whether the
  task was done.
- **Report:**
  - The same tables as round 1, with round 1 next to them.
  - The real repositories, the round 1 tasks and the new tasks each
    reported on their own.
  - Results go to `bench/results/round2/`.

## Round 2 results

All 180 runs counted: none failed on the API, and none timed out. Model
`claude-sonnet-5-5`. The round moved the weekly subscription figure from 36%
to 41%, which includes other work running at the same time. Per-run results
are in [`bench/results/round2/`](../bench/results/round2/). The comparison
below, with round 1 alongside, is
[`compare.md`](../bench/results/round2/compare.md), made by
`bench/compare.py`.

| Tasks | Round | without | with | with − without (95% interval over tasks) |
|---|---|---|---|---|
| Real repositories | 1 | 18/30 (60%) | 22/30 (73%) | +13.3 (−4.8 to +33.3) |
| Real repositories | 2 | 86/105 (82%) | 92/105 (88%) | +5.7 (−7.4 to +18.2) |
| The ten round 1 tasks | 2 | 35/50 (70%) | 45/50 (90%) | +20.0 (+5.0 to +36.4) |
| Eight new tasks | 2 | 51/55 (93%) | 47/55 (85%) | −7.3 (−24.4 to +3.3) |
| Sample repository | 2 | 25/30 | 26/30 | |

| Round 2, real repositories | without | with |
|---|---|---|
| Task done (`verify` passed) | 80/80 | 80/80 |
| Runs that called Charthouse | | 78/80 (round 1: 16/24) |
| Median input tokens per run | 175k | 219k (+25%; round 1: +17%) |
| Median turns per run | 10 | 13 |
| Median wall time per run | 32 s | 42 s |

Rule by rule (followed out of 5 runs, without → with). *In the briefing*
counts the runs in which a Charthouse result cited the rule's source line.

| Task | Rule | Indexed | In the briefing | without | with |
|---|---|---|---|---|---|
| ocm-1 | regenerate CLI reference docs | yes | 0/5 (root AGENTS.md, already loaded) | 3 | 5 |
| ocm-1 | JSON v2 with `runtime.JSONOptions` | no | 0/5 | 0 | 3 |
| ocm-2 | `_unix.go` + `//go:build unix` | yes | 0/5 (already loaded) | 5 | 5 |
| ocm-3 | regenerate JSON schema | yes | 0/5 (already loaded) | 5 | 5 |
| ocm-3 | regenerate deepcopy | yes | 0/5 (already loaded) | 5 | 5 |
| otel-1 | no raw env value in diagnostics | yes | **4/5** | 0 | 3 |
| otel-1 | changelog entry under Unreleased | yes | 0/5 (already loaded) | 5 | 5 |
| otel-1 | changelog names the import path | yes | 0/5 (already loaded) | 5 | 5 |
| otel-2 | race tests named `ConcurrentSafe` | yes | **4/5** | 2 | 4 |
| otel-3 | migration notes go in the `.inc` file | no | 0/5 | 5 | 5 |
| cli-1 | `cmdutil.StringEnumFlag` for fixed values | no | 0/5 | 5 | 5 |
| cli-1 | `cmdutil.MutuallyExclusive` | no | 0/5 | 4 | 4 |
| cli-2 | `require` for error checks in tests | no | 0/5 | 4 | 2 |
| cli-2 | `defer reg.Verify(t)` for httpmock | no | 0/5 | 5 | 5 |
| cli-3 | examples as `# ` and `$ ` lines | no | 0/5 | 5 | 5 |
| cli-3 | no em dashes | yes | 0/5 (already loaded) | 5 | 5 |
| k6-1 | no `os` globals outside `NewGlobalState` | no | 0/5 | 5 | 5 |
| k6-1 | tests for new code | yes | 0/5 (already loaded) | 4 | 5 |
| k6-2 | `gofmt -s` | yes | 0/5 | 5 | 5 |
| k6-2 | comments wrap at 100 | yes | 0/5 | 5 | 5 |
| k6-3 | terminal text wraps at 80 | no | 0/5 | 4 | 1 |

These 18 tasks have now been seen, like round 1's ten before them. Work
after round 2 (indexing coverage first) looks at their results, so they
cannot measure that work. A future round needs new tasks, drafted by agents
that have not seen any of it.

### What round 2 says

- **Still no measurable effect.** The comparison fixed before the round
  (all real repositories) moved by +5.7 points, and its interval includes
  zero.
- **The gain sits in the ten tasks the fixes came from.** On those, the
  interval excludes zero. The fixes were general and were checked on other
  repositories first. But these are the tasks whose transcripts showed what
  to fix, so this part is not independent evidence.
- **The new tasks show no gain, and say little either way.**
  - Without Charthouse the agent already followed 51 of 55 rules there.
  - No briefing in any new task quoted its rule. Seven of the eleven rules
    are not indexed. Of the other four, two are in files the agent already
    loads, and two (k6 `CONTRIBUTING.md`) were not chosen for the files the
    task touched.
  - The two drops (cli-2 `require`, 4 → 2; k6-3 80 columns, 4 → 1) are on
    rules that no briefing contained. Whether calling the tool changed how
    the agent worked, or this is noise, five runs cannot tell.
- **When the briefing quoted the rule, it was followed more often.**
  - otel-1 went from 0 to 3 of 5; in round 1 it was 0 to 1 of 3.
  - otel-2 went from 2 to 4 of 5; in round 1 no run called the tool.
  - These are two rules, which is suggestive and no more.
- **Briefings rarely carry the rule that matters.** 12 of the 21 rules are
  indexed:
  - 8 sit in files Claude Code already loads, so they are left out on
    purpose.
  - Of the other 4, briefings quoted 2. The two k6 `CONTRIBUTING.md` rules
    were not chosen for the files the task touched.
- **Calls are no longer the problem; cost is.**
  - The agent called Charthouse in 78 of 80 runs, for tests and docs too
    (round 1: 16 of 24).
  - Input tokens rose 25%, against 17% in round 1. The ocm tasks rose most,
    because the extra call and the extra reading compound over long runs.
- **Gains without a quoted rule happen too.** ocm-1's JSON rule went from 0
  to 3 with no briefing that contained it, like ocm-3 in round 1.

## Reproducing

```bash
make build
python3 bench/bench.py prepare
# Fill $BENCH_DIR/gomod: run `go mod download` in each Go repository under
# $BENCH_DIR/repos (open-component-model: in bindings/go), with
# GOMODCACHE=$BENCH_DIR/gomod. Runs use GOPROXY=off.
# Round 1 (ten tasks, before cli.json and k6.json were added):
BENCH_SANDBOXED=1 python3 bench/bench.py run --reps 3 --jobs 3 --model sonnet
# Round 2, one repetition at a time:
for r in 1 2 3 4 5; do
  BENCH_ROUND=2 BENCH_SANDBOXED=1 python3 bench/bench.py run --reps $r --jobs 3 --model sonnet
done
BENCH_ROUND=2 python3 bench/bench.py report --write
python3 bench/compare.py bench/results/runs.jsonl bench/results/round2/runs.jsonl \
  > bench/results/round2/compare.md
```

Round 1's per-run results are in [`bench/results/runs.jsonl`](../bench/results/runs.jsonl),
and its table is in [`bench/results/table.md`](../bench/results/table.md).
Round 2's are in [`bench/results/round2/`](../bench/results/round2/).
Each `runs.jsonl` keeps only the fields listed in `PUBLIC_META` and
`PUBLIC_SCORE` in `bench/bench.py`, plus `rules_cited`. `bench/compare.py`
needs nothing else. Transcripts are not published, because they contain
local paths. Round 1
used about 6% of a weekly subscription limit and round 2 about 5%; other
work shared the limit at both times.
