# How this was built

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
[the alternatives](superpowers/specs/2026-12-05-charthouse-design.md#approaches-considered)
and their trade-offs.

How it is tested:

- **A failing test before each change,** and no weakened test or golden
  file to make one pass ([`AGENTS.md`](../AGENTS.md)).
- **Real output in the docs.** A test keeps the briefing shown in the README equal
  to a golden file, and the examples in [`docs/usage.md`](usage.md) are
  run by the tests.
- **Measured, and reported either way.** Both with/without benchmarks
  found no measurable effect, and [`docs/benchmark.md`](benchmark.md)
  says so.
