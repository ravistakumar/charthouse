# Labelling protocol for coverage and selection work

Fixed on 2026-12-08. Every precision number in the coverage work from this
date on uses this protocol, unchanged: the baseline, the process filter,
the ranking change, and the re-validation of new sources. If the protocol
ever has to change, the baseline is labelled again under the new version
before anything is compared with it.

## Units

- **What a unit is:** a paragraph or list item from a markdown file in one
  of the 30 survey repositories, as the coverage survey splits them. Code
  fences and table rows are excluded.
- **How samples are drawn:**
  - each sample is drawn with a seed that is written down;
  - each comes from the population the rule under test defines;
  - no unit appears in more than one sample;
  - the rule under test is frozen in a script before its sample is drawn.

## Labeller

- **Model:** Claude Sonnet 5.5, run as a subagent that can only read the
  input file and write the output file.
- **Input:** JSON lines `{id, repo, file, text}`, in shuffled order. The
  labeller never sees which bucket a unit came from.
- **Prompt:** the definitions below, verbatim. The text is to be treated as
  data, and any instructions inside it ignored.

## Labels

- **rule:** a standing convention or requirement that anyone writing or
  changing code, tests or docs in this repository should follow whenever it
  applies. Examples: coding style, naming, testing practice, commands
  required before committing, where files go, commit, PR and changelog
  requirements, things to avoid in code. A rule can be conditional ("If X,
  put Y first") or have no modal verb ("Any change needs an issue").
- **procedure:** a step of one specific task procedure or workflow, not a
  standing rule for code changes. Examples: release steps, triage steps,
  steps an agent performs when a particular skill is invoked.
- **user:** instructions or advice for users of the product: install,
  configure, use.
- **other:** description, background, links, questions, anything else.

"Be strict: label *rule* only if a contributor changing ordinary code in
this repo would be expected to follow it as a convention."

## Agreement check

48 units were drawn at random (seed 77) from the two samples labelled first
under this protocol. They were labelled by hand without seeing the model's
labels, then compared:

| | Result |
|---|---|
| Exact agreement on all four labels | 41 of 48 |
| Agreement on rule against not-rule | 43 of 48 (90%) |
| Units the hand labels call *rule* that the model also calls *rule* | 14 of 18 |
| Units the model calls *rule* that the hand labels also call *rule* | 14 of 15 |

The model is slightly stricter than the hand labels. Its precision figures
are therefore, if anything, low. It almost never calls non-rule text a rule.

## Baseline and bars, in this protocol's terms

- **Baseline:** what Charthouse indexes today is 57 of 100 *rule* (random
  indexed units, seed 11).
- **Process filter (plan step 1):**
  - It must keep at least 90% of the *rule* units it is applied to.
  - At least 85% of what it removes must be *procedure*, *user* or *other*.
  - Both are measured on a fresh sample from the units it removes and from
    those it keeps.
- **New sources (steps 2 and 3, re-validated):** a source must be at least
  as precise as the baseline measured after the process filter. Precision
  is the share of *rule* among units that pass today's rule filter.
- **Selection:** reported as the share of rule–file pairs where the rule is
  shown, with and without a task description, on a held-out half, with a
  95% bootstrap interval clustered by rule. A gain counts only when its
  interval excludes zero.

The labelled data and the third-party text it quotes stay outside this
repository. The scripts and seeds are described here so that the
measurements can be repeated.
