# Indexing coverage: findings and plan

2026-12-08. Round 2 of the benchmark showed that most of its hidden rules
were never indexed: 7 of the 11 rules in the new tasks. This note looks for
the general causes, using 30 public repositories and not the benchmark
tasks. It proposes a plan; nothing here is built yet.

The round 2 tasks are now seen (see `docs/benchmark.md`). They are used
below only to show which general cause each miss belongs to, never to
choose a rule. Any later measurement of this work needs new tasks.

## Method

- **Corpus:** 30 repositories, cloned at their default branch on
  2026-12-08:
  - Go: arrow-go, caddy, containerd, etcd, golangci-lint, hugo, loki,
    prometheus, terraform, k6, cli, open-component-model,
    opentelemetry-go, the MCP Go SDK.
  - TypeScript and JavaScript: astro, biome, playwright, react, svelte,
    vite.
  - Python: django, fastapi, mypy, pydantic, ruff.
  - Rust: bevy, deno, rust-analyzer, tokio.
  - Ruby: rails.
- **Indexing:** each repository was indexed with Charthouse at `eeba7ad`'s
  code.
- **Candidates:** every paragraph, list item and table row in the
  repository's markdown that looks like a rule: a modal or directive word,
  an imperative opening, or a conditional opening. The candidate set is
  deliberately broad. Translations, changelogs, release notes, vendored
  and test-fixture trees are left out.
- **Coverage:** a candidate counts as indexed when a convention fact cites
  its lines.
- **Precision:** random samples were labelled *rule* (a convention for
  people changing this repository), *user* (instructions for users of the
  product) or *other*.
  - The labelling was done by a small model. A spot check found it slightly
    lenient: some agent task steps were labelled *rule*.
  - The same labeller and definition were used for every bucket, so the
    buckets compare with each other.
  - Labelled in all: 563 units.

## Findings

**1. Inside the files Charthouse already reads, coverage is high.**
- 1,557 of 1,810 candidates in those files (86%) are indexed.
- About 81% of what is indexed is a real rule: 41 of 50 sampled paragraphs
  and 40 of 50 list items. Call this the baseline: new sources should not
  fall much below it.

**2. Most rule text lives in files Charthouse does not read.** Precision
here is measured after today's rule filter:

| Location (not read today) | Candidates | Precision |
|---|---|---|
| Agent skill and reference files (`.agents/skills/**`, `.claude/skills/**`, `.github/skills/**`, `.github/agents/**`), in 14 of 30 repositories | 1,988 | 83% (91% for the linked ones) |
| Docs linked from an instruction file and named for a development topic (testing, coding, conventions, …) | 58 linked docs in 14 repositories, before the name test | 21 of 22 sampled, across two samples |
| Dev docs at the root or directly in `docs/`, named for a topic, not linked | 238 (whole bucket) | 9 of 28 (32%) |
| Other docs linked from an instruction file | | 11 of 38 (29%) |
| Contributor directories (`docs/contributing/**`, …) | 580 | 23% |
| Nested READMEs | 1,909 | 21% |
| Published documentation sites (`docs/content`, `guides/source`, …) | 12,633 | 8%, mostly user instructions |

- Agent skill files are written for agents changing the repository, so
  they hold rules about as reliably as `AGENTS.md` does.
- Linking is the signal that separates a contributor guide from other docs.
  `AGENTS.md` and `CONTRIBUTING.md` point at the guides that hold the
  detail: "Command wiring, flags … → docs/command-development.md".
  Name or directory alone is not enough.
- Reading documentation sites or READMEs would add mostly noise.

**3. Two sentence shapes are missed in files that are read.** 253
candidates were not indexed:

| Shape | Missed | Precision of all | Narrower test | Precision |
|---|---|---|---|---|
| Paragraph opening with a condition ("If there's a mixture of public and private items, put public items first.") | 131 | 53% | the main clause starts with an imperative verb, or the paragraph has a modal phrase ("needs to", "make sure", "required") | 19 of 26 (73%) |
| Paragraph without a directive word | 109 | 50% | modal phrase only | 12 of 25 (48%) |
| Table row | 5 | 4 of 5 | | |
| Item ending in ":" before nested items | 7 | 5 of 7 | | |

The narrower test was chosen on the same 60 labelled units it is scored
on. It needs a fresh sample before it is trusted.

**4. Where the round 2 misses fall.**
- cli's five unindexed rules are in `docs/command-development.md` and
  `docs/testing.md`. cli's `AGENTS.md` links both, in a table that says
  which change each one is for. One of the rules is a table row. That is
  finding 2 (linked, topic-named) and finding 3 (tables).
- k6's "If you're writing a longer block of text to a terminal, wrap it at
  80 characters" is the conditional shape.
- k6's `no-os-globals` rule is a code comment in `cmd/state/state.go`.
  Rules in code comments are out of scope here.

**5. Indexing is only half; selection decides what the agent sees.**
- In round 2, two indexed k6 rules from `CONTRIBUTING.md` (gofmt
  simplification, comment wrapping) were never chosen for the test file
  the task touched.
- Across the corpus, a briefing for a random file shows a median of 5
  conventions, out of a cap of 6. A median of 35 repository-wide
  conventions are left out.
- More indexed rules therefore mean more competition for the same slots,
  not longer briefings. That only helps if relevance picks the right ones.

## Cost, as numbers to track

- **Tool definitions:** 2,912 bytes (`internal/mcpserver/testdata/tools.golden.json`).
- **Briefings in the corpus:** 300 random source files in 30 repositories
  give a median of 1,288 bytes, a 90th percentile of 2,361 and a maximum
  of 2,829. 59 of the 300 show no convention.
- **Briefings in round 2:** `charthouse_context` results had a median of
  1,825 bytes and a maximum of 2,912, about one call per run.
- **Where round 2's +25% input tokens came from:** extra turns (median 10
  → 13), not briefing text.
  - Input tokens per turn were about equal in both arms (17.5k without,
    16.9k with).
  - The briefing itself is about 450 tokens.

Every change below is measured against the same 300 files before and after:
median and 90th-percentile briefing bytes, conventions shown, and
tool-definition bytes. The caps (6 conventions, 800 tokens by default) do
not change.

## Plan

In order. Each step is general, with a look-alike test that must not fire.
Each is checked on the corpus, never on the benchmark tasks.

0. **Validate first.**
   - Label a fresh sample (new seed, at least 60 units each) for the
     linked-guide rule (step 2) and the conditional shape (step 3), with
     the rules frozen as written here.
   - Build a step only if its precision is at least 75%.
1. **Agent skill files as a source.**
   - Read `.agents/skills/**/*.md`, `.claude/skills/**/*.md`,
     `.github/skills/**/*.md`, `.github/agents/*.md` and `.agents/*.md`.
   - They apply repository-wide.
   - They are not "already loaded": Claude Code loads a skill's body only
     when the skill is invoked.
   - Bump the rules extractor's `Version`.
2. **Contributor guides that instruction files link to.**
   - One hop only. Read a markdown file in the repository when an
     instruction file links to it (a markdown link or a backticked path)
     and its file name names a development topic, from a fixed list of
     words.
   - Never read code-of-conduct, security, license, changelog, governance
     or README files, nor anything inside a documentation-site tree.
   - The link stage already reads every instruction file, so this adds no
     new kind of input.
3. **The conditional shape.**
   - Accept a paragraph that opens with "if / when / before / after / for /
     unless / once …," when its main clause starts with an imperative verb
     from a fixed list, or when it has a modal phrase.
   - Do not accept modal phrases in other paragraphs (48%).
4. **Table rows in instruction files** whose text has a directive word,
   with the header cells as context. Small: 5 candidates in 30
   repositories.
5. **An explicit escape hatch.**
   - `rule_files:` globs in `.charthouse/config.yaml`, for guides that fit
     none of the above.
   - Explicit, so precision is the user's call.
6. **Selection, measured before it is changed.**
   - Build a set of file and rule pairs from the corpus: a test file with a
     testing rule, a CLI command with a help-text rule, and so on.
   - Report how often today's ranking shows the rule.
   - Change ranking only if that number is low, and keep the caps.

Not planned:
- Reading documentation sites, nested READMEs or contributor directories
  wholesale (8–23% precision).
- Modal words alone (48%).
- Rules in code comments.
- Following links more than one hop.

Expected reach, estimated from the samples and to be confirmed on the
corpus after each step:
- Step 1 adds roughly 1,400 rules, in the 14 repositories that have skill
  files. Most of them are in 6 repositories.
- Step 2 adds a few hundred, in about 10 repositories.
- Step 3 adds about 60.
- Briefing size stays within the caps by design. Whether the right rules
  win the slots is step 6.

## Addendum: validation, selection and turns (2026-12-08, later)

The orchestrator asked for three things before building: measure selection
first, explain the extra turns, and say how skill-file procedure steps are
kept out.

### Step 0: the frozen rules, on a fresh sample

- **How it was labelled:** the rules were frozen in a script before sampling,
  with a new seed and no unit from the earlier samples.
- **Stricter labeller:** a stronger model, with a fourth label, *procedure*,
  for a step of one task as opposed to a standing rule.
- **Baseline relabelled:** today's indexed units were labelled again the same
  way, so the numbers compare.

| Source | n | Rule | Procedure | User | Other |
|---|---|---|---|---|---|
| Indexed today (baseline) | 100 | **57%** | 8 | 1 | 34 |
| Step 1: skill files, procedure filter kept | 80 | 18% | 53 | 6 | 7 |
| Step 1: skill files, procedure filter dropped | 80 | 16% | 65 | 0 | 2 |
| Step 2: linked, topic-named guides | 72 | 53% | 7 | 12 | 15 |
| Step 3: conditional shape | 34 | 59% | 2 | 0 | 12 |

- **The bar:** the lenient labeller put the baseline at 81%, so the 75% bar
  was set against it. Under the strict labeller the baseline itself is 57%,
  and no step reaches 75%.
- **Steps 2 and 3** are as precise as what is indexed today, no better.
- **Step 1 fails.**
  - Skill files are mostly task procedure.
  - The planned filter (drop ordered-list items and items under "steps",
    "workflow", "usage" and similar headings) does not separate procedure
    from rules: kept 18% against dropped 16%.
  - Nothing simple found here does. Step 1 is not built.

### Selection, measured first

- **The test set:**
  - 81 indexed units labelled *rule* earlier. For 50 of them a model named
    the files the rule applies to (a glob); the other 31 concern commits,
    pull requests or issues.
  - 43 of those rules have matching files. For each, up to three random
    matching files were briefed with `charthouse context`: 122 pairs.
- **The result:** the rule appears in **18 of 122** briefings (15%), and for
  10 of 43 rules on at least one of their files.
  - With `--client claude-code`, 8 of 122. The 10 left out are in files
    Claude Code already loads, which is intended.
- **Every miss is a full briefing.** In all 104 misses the conventions
  section was at its cap with others left out.
- **What takes the slots:**
  - process paragraphs ("Backends maintained by third-party maintainers are
    reviewed at the whim…", npm publish recovery, a benchmark recipe);
  - setup instructions;
  - rules whose headings share an incidental word with the path ("rules",
    "test", "playground").
- **The rest of the pairing:** the pairs are coarse (a glob can pair a
  testing rule with a `go.mod`), and these briefings had no task
  description, which agents pass in practice (78 of 78 calls in round 2).
- **What it means:** selection is the bottleneck. Adding sources now would
  only add competition, as the orchestrator expected. Two general causes:
  1. Process and procedure text is indexed as conventions. It is 42% of
     today's index under the strict labels (procedure plus other).
  2. Path words are matched against section headings, which name the
     process ("Backends", "Testing") rather than the rule.

### Where round 2's extra turns went

- **Totals:** with Charthouse, real-repository runs made 14.1 tool calls
  against 11.4 without (+2.7):
  - +1.0: the `charthouse_context` call itself. 78 of 80 runs called it
    exactly once, with one path in most calls and never a second page.
  - +0.4: build and test commands (`go test`, `go vet`, lint).
  - +0.6: edits and writes.
  - +0.6: reads, searches and listings.
- **Not from reading the briefing's sources:** 3 of 175 Read calls opened a
  file the briefing cited.
- **Concentration:** the extra calls fall in open-component-model's tasks
  (+3 to +8 calls a run) and otel-2. There the briefing named commands
  ("Run `task generate`…", "`task tools:lint` runs golangci-lint…") and the
  agents ran them, along with more `go test` and `go vet`.
  - That is the briefing working as written, not waste that can be shown.
    ocm-1's rules were kept in 8 of 10 runs with the briefing and 3 of 10
    without it, although those are seen round 1 tasks.
- **No general change found that removes turns:**
  - one call for several paths already exists and was not needed;
  - there were no re-calls with an offset.
- **The general lever is selection:** fewer process lines in the briefing
  gives fewer reasons to run procedures that do not apply to the change.

### Revised plan

1. **Precision before coverage.** Keep process and procedure text out of
   conventions.
   - A general test, frozen before it is validated, for example sections
     whose heading or text is about releases, publishing, triage,
     governance, review roles, environment setup or benchmarks.
   - Validated on a fresh labelled sample: it must remove procedure and
     other text while keeping 90% or more of the rules.
2. **Ranking.** Match path words against the rule's text rather than its
   section heading, and prefer rules whose text names the path's language,
   extension or directory.
   - The 43-rule set is split in half. Tune on one half, report on the
     other, with the caps unchanged.
3. **Only then,** steps 2 and 3, re-validated against the new baseline.
4. Step 1 (skill files) is dropped unless a procedure filter is found that
   works.
5. Step 5 (`rule_files:`) stays last, as an escape hatch.

The size numbers (briefing bytes on the same 300 files, tool-definition
bytes) are reported before and after each step.

## Addendum 2: process filter built, ranking not (2026-12-09)

All labels in this addendum follow the labelling protocol
(`2026-12-08-labelling-protocol.md`). In the hand check, the model and the
hand labels agree on rule against not-rule for 43 of 48 units.

### Selection set, grown

- **The rules:** 269 indexed units labelled *rule* under the protocol. A
  model gave each the files it applies to; 98 concern commits, pull
  requests or process and have no files.
- **The pairs:** 133 rules, up to three matching files each, give 389
  rule–file pairs.
- **The split:** by a hash of the rule into a development half (195 pairs)
  and a held-out half (194).
- **Task descriptions:** a model wrote one per file from its path alone,
  never seeing the rule.
- **Intervals:** 95% bootstrap, clustered by rule.

| Build | Rule shown, no task | Rule shown, with task |
|---|---|---|
| Before (`88aaae8`) | 62 / 389, 15.9% [10.3, 21.9] | 67 / 389, 17.2% [12.1, 22.8] |
| Process filter (`d43a7f1`) | 62 / 389 | 67 / 389 |

Split by the kind of rule (before = after):

| Rule kind | No task | With task |
|---|---|---|
| Specific: a directory or kind of file (tests, changesets, a package) | 56 / 158 (35%) | 53 / 158 |
| General: all code in the language | 6 / 231 (3%) | 14 / 231 |

Counting a rule as reaching Claude Code when it is either shown or in a
file that Claude Code loads at launch: 178 of 389 pairs without a task,
185 with one.

### Step 1: the process filter, built (`d43a7f1`)

- **What it marks:** 247 of 2,268 conventions in the 30 repositories.
- **Validation:** on a fresh sample (seed 41, 100 marked units and 100 that
  were not marked):
  - **What is marked:** 3 of the 100 marked units are rules, 97 are
    procedure or other. The bar was 85% noise.
  - **Rules kept:** an estimated 99% of rules stay unmarked. The bar was
    90%.
- **A caution on the unmarked units:** only 38 of 100 are rules in this
  run, against 57 and 66 in earlier samples of indexed units. The
  labeller's precision figures vary by about that much between runs and
  samples; the two bars above do not depend on them.
- **Effect on selection:** none. The filter removed lines from 58 of the
  300 size-check briefings, but no target rule gained a slot. A slot left
  free goes to the next rule that matches the path, or stays empty.
- **Size, on the same 300 files, before → after:**

| | Before | After |
|---|---|---|
| Median briefing bytes | 1,288 | 1,262 |
| 90th percentile bytes | 2,361 | 2,334 |
| Maximum bytes | 2,829 | 2,945 |
| Conventions shown, median | 5 | 4 |

  One briefing grew by 282 bytes, because a longer rule took a freed slot.
  The token budget still holds.
- **Tool definitions:** 2,912 bytes, unchanged.

### Step 2: ranking, measured and not built

Variants were tried on the development half only, without and with a task
description:

| Variant | No task | With task |
|---|---|---|
| Current ranking | 28 / 195 | 31 / 195 |
| Rule text only (no heading, source path or id) | 26 | 30 |
| Rule text plus heading | 28 | 31 |
| A word for the file's language (`go`, `rust`, …) added to the path words | 34 | 38 |
| Language word plus rule text only | 32 | 36 |
| Scoped rules also ranked by relevance within one scope depth | 28 | 31 |
| Scoped ranking plus language word | 34 | 38 |

- **Held-out check:** only the language word gained, so it alone was run on
  the held-out half.
  - Without a task: −2.1 points [−8.4, +4.0].
  - With a task: +2.1 points [0.0, +5.2].
  - The median briefing grows by 57 to 168 bytes.
- **Verdict:** neither interval excludes zero, so the gain is not supported
  and it is not built.

### What this says

- **General rules** are 59% of the pairs and are almost never shown. Rules
  such as "Use short variable names when the context is clear" or "Brevity
  is good" apply to every file. Nothing in a path or a task tells one of
  them apart from the other dozens, and a briefing has six slots. Where
  they reach an agent, it is through the instruction files the client loads
  at launch.
- **Specific rules** are shown about a third of the time. The misses are
  mostly:
  - rules about a kind of file whose path words do not appear in the rule,
    for example changeset wording or snapshot tests;
  - large nested instruction files, with up to 93 rules in one file.
- **Lexical ranking is near its limit here.** Matching on the heading or
  the text, and adding the language word, move the number by less than the
  interval.
- **So adding sources (steps 2 and 3) cannot pay off** until there is a way
  to tell which rules a file needs. What would move it is outside this
  plan: a signal for the kind of file each rule is about.
