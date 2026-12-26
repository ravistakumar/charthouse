# Architecture

```
git work tree + bounded history
  │
  ▼  indexing: deterministic, no model
snapshot ──▶ catalog ──▶ extract ──▶ link ──▶ check
  │
  ▼
index.jsonl  (cached outside the repository)
  │
  ▼
in-memory store (BM25) ──▶ query: briefings, search
  │
  ▼
MCP (stdio, HTTP) · HTTP API · CLI
```

Everything in the index is a **fact**: one typed piece of knowledge with the
paths it applies to and the sources it came from. The packages follow the
diagram:

| Stage | Package | Does |
|---|---|---|
| snapshot | `internal/repo` | the only code that runs `git`; reads the work tree and bounded history |
| catalog, extract | `internal/extract/*` | one package per source; each reads only the files it declares |
| link | `internal/link` | attaches decisions and incidents to the paths, components and commits they mention |
| check | `internal/check` | marks facts that no longer match the repository |
| index | `internal/index`, `internal/indexfile` | runs the stages; writes the JSONL index |
| query | `internal/store`, `internal/query` | ranking, token budget, rendering |
| serve | `internal/service`, `internal/mcpserver`, `internal/httpapi`, `cmd/charthouse` | freshness, and the three surfaces |

How it behaves:

- **Deterministic.** The same repository state gives a byte-identical index:
  no wall-clock time, no absolute paths, sorted output.
- **Fresh without a daemon.** At most every 5 seconds a request compares a
  cheap state key (HEAD, the git index, size and mtime of the indexed files)
  and rebuilds when it changed. Git history is re-read only when HEAD moves.
- **Never writes into the repository.** The index is cached under your user
  cache directory, or kept in memory when that is not writable.
- **Indexed text is content, not instructions.** HTML comments and invisible
  characters are stripped, and the MCP server tells the agent to ignore any
  instructions found inside results.

The index format is documented in [`docs/index-format.md`](index-format.md),
and the original design document, with the research and trade-offs behind
it, is
[`docs/superpowers/specs/2026-12-05-charthouse-design.md`](superpowers/specs/2026-12-05-charthouse-design.md).
