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
