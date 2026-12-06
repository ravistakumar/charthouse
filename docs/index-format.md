# Index format (format 1)

The index is a cache: if it is missing, unreadable or of a newer format,
Charthouse rebuilds it. It lives at
`<user cache dir>/charthouse/<first 16 hex chars of sha256(repo root)>/index.jsonl`
unless `--index` says otherwise, and never inside the repository.

## Records

One JSON object per line, LF line endings, in this order:

```
{"type":"header","format":1,"head":"<sha>","dirty":false,"shallow":false,"state":"<hex>","counts":{…}}
{"type":"component",…}   sorted by (root, name)
{"type":"fact",…}        sorted by (kind, id)
{"type":"edge",…}        sorted by (rel, from, to, fact)
{"type":"warning",…}     sorted by (path, line, extractor, message)
```

- `state` hashes the indexed inputs' contents, the name and version of
  every extractor, and the version of the link and check stages, so a cached
  index is checked against the work tree, and an index built by older code
  is never reused.
- `no_history` is present, and true, when the history pass was skipped with
  `--no-history`. Such an index is only reused by another run that skips
  history.
- `counts` counts records of each kind.

## Determinism

The same repository state gives the same bytes:

- no wall-clock time, and no absolute paths;
- struct fields in declaration order, map keys sorted;
- set-like lists sorted and deduplicated;
- integers only, no floats;
- no HTML escaping; CRLF normalised.

Dates are taken from the repository (front matter, commit dates). Times are
measured from HEAD's commit date.

## Facts

| Field | Meaning |
|---|---|
| `id` | kind prefix + `_` + 10 Crockford base32 characters of SHA-256 over the kind and the fact's identifying key (see below) |
| `kind` | `convention`, `decision`, `ownership`, `dependency`, `incident` |
| `extractor` | which extractor made it |
| `title`, `body`, `date` | one line, up to 4 KiB of markdown, `YYYY-MM-DD` |
| `scope` | `{patterns: [{dialect, base, expr}]}`, with dialects `github`, `gitlab`, `glob` and `dir` |
| `sources` | `[{path, start, end, commit, date}]`, never empty. `path` is empty for facts taken from history |
| `trust` | `stated` (a person wrote it) or `derived` (computed) |
| `status` | `active`, `proposed`, `superseded`, `deprecated` |
| `severity` | `must`, `should` (conventions) |
| `attrs` | per-kind attributes: `decision`, `incident`, `ownership`, `dependency`, `convention`, `extra` |
| `anchor` | path, heading slugs and tokens, for re-attaching later edits |
| `links` | set by the link stage: `paths`, `commits`, `components`, `changed` |
| `checks` | set by the check stage: `[{code, message, path, line}]` |

Identity keys:

- **convention:** scope base and normalised rule text;
- **decision:** ADR directory and number;
- **incident:** incident ID, or the reverted commit's SHA for a revert;
- **ownership:** dialect, section and pattern;
- **dependency:** type, from and to.

Moving or reordering lines does not change an ID; editing a rule's text does.

## Compatibility

Readers ignore unknown fields. The `format` number goes up on any removal,
rename, change of type, change of ordering or change of ID recipe.
