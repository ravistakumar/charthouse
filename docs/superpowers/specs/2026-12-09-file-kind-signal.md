# File-kind signal for choosing conventions: design draft

Status: draft for the user's decision. Nothing here is built.

## What it is

Today a briefing ranks repository-wide rules by how well a file's path
words and the agent's task match the rule's words. Rules about a kind of
file often share no word with the path:
- "Your description should be written from an end-user's perspective"
  applies to a file in `.changes/`;
- "Note that if the tests were intentionally exercising…" applies to a
  `.snap` file.

The signal gives each convention, at index time, the kinds of file it is
about. A briefing then prefers rules whose kinds match the file. It is
deterministic and uses no model. It comes from three sources, in order of
strength:

1. **Paths named in the rule.** A backticked or written directory or glob
   in the rule text or its headings (`hugolib/`, `crates/**/Cargo.toml`)
   that exists in the repository. The link stage already finds such paths.
2. **File-kind words.** A fixed table of words for kinds of file, matched in
   the rule text and its section heading. Each kind has a path test:

   | Kind | Words in the rule | Paths |
   |---|---|---|
   | test | test, testing | `_test.`, `.test.`, `.spec.`, `test/`, `tests/`, `__tests__/` |
   | docs | docs, documentation, markdown | `.md`, `docs/` |
   | changelog | changelog, changeset | changelog files, `.changes/`, `.changeset/` |
   | snapshot | snapshot | `.snap` |
   | migration | migration | `migrations/` |
   | manifest | Cargo.toml, package.json, go.mod, dependency | the manifest files |
   | generated | generated | `generated`, `_gen.`, `.pb.go`, `zz_` |
   | benchmark | benchmark | names containing `bench` |

3. **The rule's own nested instruction file.** A rule from
   `pkg/logline/AGENTS.md` already applies only to that subtree. Inside a
   large file (up to 93 rules), it would rank its rules by kind and
   relevance, instead of in file order.

How it would be used: when conventions must be chosen, a rule whose kind
or named path matches the file ranks with the path matches, above rules
with no match. The caps stay at 6 conventions and 800 tokens. Rules that
fit today are unaffected.

## What it can reach: the ceiling

The 389 pairs from addendum 2 of the coverage spec, classified by the same
word table and path tests (no task, current build):

| Pairs | Shown today | Missed, signal present | Missed, nested file | Missed, no signal |
|---|---|---|---|---|
| Specific rules (158) | 56 | 39 | 9 | 54 |
| General rules (231) | 6 | 13 | 0 | 212 |

- **The general rules (231 of 389, 59%) are beyond reach.** A signal cannot
  pick "use short variable names" for one Go file over dozens of other
  rules that apply to every Go file. Those reach agents through the
  instruction files the client loads at launch, or not at all.
- **The best case:** every missed pair with a signal or a nested file gets
  shown, 61 more pairs. That moves 62 of 389 (16%) to at most 123 of 389
  (32%).
- **Realistically less.** A matched rule still competes for six slots with
  other matched rules, and the word table will be wrong sometimes. The
  classification above is a heuristic and has not been labelled.

## How it would be checked before building

- **Offline only, on the existing 389 pairs.** No agent runs.
- **Same halves:** the development half (195 pairs) and the held-out half
  (194), split by rule.
- **Same measurement:** without and with the blind task descriptions,
  clustered bootstrap, labelling protocol unchanged.
- **Tuning:** the word table and the ranking may be tuned on the
  development half only. The held-out half is run once, at the end.
- **A prototype is needed for the check.** It would be the extractor change
  behind a temporary switch, as in the ranking experiments, and reverted if
  the check fails.

## Bars, stated now

- **Worth building:**
  - on the held-out half, rule-shown improves by an interval that excludes
    zero, both without and with a task;
  - the gain is at least 5 points without a task;
  - the median briefing on the same 300 files grows by no more than 100
    bytes, and the maximum stays under the token budget;
  - tool-definition bytes stay unchanged at 2,912.
- **Stop:** either held-out interval includes zero, or the size limit is
  broken. The prototype is then reverted and the result written up, as
  for the ranking variants.

## Cost

- **Code:** a `kinds` attribute on conventions, filled by the rules
  extractor (version 4 → 5) from its text and headings, plus the
  named-path check. The ranking change goes in `internal/query`.
- **Upgrade:** every cached index is rebuilt once, automatically, as in
  earlier upgrades, with a CHANGELOG note and the existing older-cache
  test.
- **Index size:** a few bytes per convention.
- **Briefing bytes:** zero by design, since the same caps apply; a different
  rule may be longer or shorter. Measured on the 300 files.
- **Tool definitions:** unchanged.
- **Effort:** about a day for the prototype and the offline check, and the
  same again to finish it if it passes.

## Recommendation

**I would not build it now.**
- **The ceiling is modest.** At best one pair in six more shows the right
  rule, and likely fewer.
- **Benefit to agents is unmeasured.** The two benchmark rounds found no
  measurable effect of briefings on agents, so a better rule-shown rate is
  not yet a better outcome.
- **The largest share is out of reach.** The general rules (59%) are
  untouched, and for most agents they are already in the files their
  client loads.

Selection as it is, plus the process filter, is a reasonable place to
stop. I would build this only if a future measurement shows that the rules
a briefing does carry change what agents do. The offline check above would
then be the first step.
