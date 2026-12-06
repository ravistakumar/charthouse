# Contributing to Charthouse

Thank you for helping. This guide is for people; [`AGENTS.md`](AGENTS.md) is
the short version for coding agents. Everyone taking part follows the
[code of conduct](CODE_OF_CONDUCT.md).

## Your first contribution

1. Find or open an issue. For anything bigger than a small fix, say in the
   issue what you plan to do before you write it, so no work is wasted.
2. Fork, then `make check` on a clean checkout. It should pass before you
   change anything.
3. Write a failing test first, then the change. Run `make check` again.
4. Add a line under **Unreleased** in [`CHANGELOG.md`](CHANGELOG.md) if users
   will notice the change.
5. Open a pull request; the template asks for the rest.

Issues labelled `good first issue` are small and self-contained.

## Setup

You need Go 1.26 or later and git 2.30 or later. Nothing else: no service to
start, no network during tests.

```bash
make check    # gofmt, go vet, go mod tidy -diff, race tests, CGO-off and cross builds
make test     # tests only
make build    # ./bin/charthouse
make fixture FX=/tmp/somewhere   # build the sample repository to try commands on
```

The Makefile keeps Go's caches in `.cache/` inside the checkout, so it works
in sandboxed shells too.

## How the code is laid out

```
cmd/charthouse/      CLI (stdlib flag). Exit codes 0 ok, 1 failure, 2 usage, 3 doctor findings.
internal/model       Fact, Source, Scope, Component, Edge, IDs. The shared contract.
internal/repo        the only package that runs git (os/exec); snapshot and history
internal/extract/*   one package per source: components, ownership, decisions, rules, postmortems, history
internal/link        attaches decisions and incidents to code
internal/check       self-checks (dead_path, dead_command, dead_pattern, broken_link, conflict)
internal/index       the pipeline;  internal/indexfile  the JSONL format
internal/store       immutable in-memory index with BM25;  internal/query  briefings and search
internal/service     freshness and the out-of-repo cache
internal/mcpserver   MCP tools;  internal/httpapi  HTTP API
internal/fixture     the acme-shop sample repo: a txtar archive plus a scripted git history
```

## Rules that must hold

1. **Never write inside the indexed repository.**
2. **Determinism.** The same repository state must give a byte-identical
   index: no wall-clock time, no absolute paths, no map order in output.
   `TestIndexTwiceIdentical` checks it.
3. **Every fact has a source.** No source, no fact.
4. **Extractors read only the globs they declare** in `Inputs()`; the test
   harness fails any other read. Extractors never set `Links` or `Checks`.
5. **Only `internal/repo` imports `os/exec`.** `internal/arch` enforces it.
6. **Precision over recall in checks.** Every check has a look-alike test
   that must not fire. A check that warns wrongly gets fixed or removed.
7. **Text from the repository is untrusted.** Pass it through `md.Sanitize`
   and keep it quoted and cited.

## Adding an extractor

Create `internal/extract/<name>/`, implement `extract.Extractor`, and add
txtar mini-repositories under `testdata/`, tested with
`internal/extract/extracttest`. Register it in
`internal/extract/registry`. If it adds something to the sample repository,
extend `internal/fixture` and update the goldens with `go test ./... -update`,
reviewing the diff.

## Tests

- Table tests beside the code, standard library only.
- Hermetic: temporary directories, git run with a constructed environment
  (`internal/repo/gittest`), no sockets (`httptest.NewRecorder`).
- Always with `-race`. Goldens update with `-update`.
- Fuzz targets: `go test -run '^$' -fuzz FuzzSanitize ./internal/md/`.

## Working with a coding agent

Contributions written with an AI coding agent are welcome, and held to the
same standard as any other.

- The agent finds its instructions on its own: [`AGENTS.md`](AGENTS.md), which
  `CLAUDE.md` imports. Point it at the issue and let it run `make check`.
- You are the author. Read every line before you open the pull request, and
  be ready to explain it in review.
- Say in the pull request that an agent helped. It changes nothing about
  whether the change is accepted; it helps reviewers know where to look.
- Please do not open issues or pull requests that no person has read.

## Commits and pull requests

- One focused change per pull request. Small is easier to review and to
  revert.
- Commit messages start with a type and say what changed for users:
  `feat: …`, `fix: …`, `docs: …`, `test: …`, `refactor: …`.
- If an extractor's output changes, bump its `Version()`; if the link or
  check stages or `internal/scope` change what is indexed, bump
  `index.StagesVersion`. The index cache is keyed on both, so this is what
  makes existing caches rebuild.
- `make check` must pass; CI runs the same target on Linux and macOS.
- Report security issues privately ([`SECURITY.md`](SECURITY.md)), not in an
  issue or pull request.

## How changes are reviewed

- A maintainer reviews every pull request before it is merged; a green CI
  run is necessary, not sufficient.
- Reviews look first at the rules in [`AGENTS.md`](AGENTS.md#rules-that-must-hold):
  nothing written into the indexed repository, byte-identical indexes, a
  source for every fact, and untrusted repository text kept quoted.
- A new or changed check needs a look-alike test that must not fire. A false
  warning costs more than a missed one.
- Changes to the MCP tools, the index format or the HTTP API are discussed
  in an issue first, since agents and scripts depend on them.

## License

By contributing you agree that your contribution is licensed under the
[Apache License 2.0](LICENSE), the project's license (section 5 of the
license).
