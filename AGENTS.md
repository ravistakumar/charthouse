# AGENTS.md

Instructions for coding agents working **in this repository**. (To give an
agent Charthouse as a tool, see [`docs/agent-setup.md`](docs/agent-setup.md).)

Charthouse indexes a git repository's conventions, decisions, ownership,
dependencies and incidents into cited facts and serves them over MCP, HTTP and
a CLI. Go, with four dependencies (MCP SDK, YAML, TOML, goldmark).

Package map and the reasons behind each rule: [`CONTRIBUTING.md`](CONTRIBUTING.md).

## Workflow

1. Read the issue, and the package doc comment of each package you touch;
   they state its contract.
2. Write a failing test first (table tests, standard library only), then
   the change.
3. Run `make check`; it must pass before you report the work as done.
4. If users will notice the change, add a line under **Unreleased** in
   `CHANGELOG.md`, and update `README.md` or `docs/` where a command, flag,
   source or format changed.
5. Commit messages: `feat: …`, `fix: …`, `docs: …`, `test: …`,
   `refactor: …`, saying what changed for users.

If something is unclear, ask in the issue or pull request instead of guessing.

## Commands

- `make check`: run before finishing any change.
- `go test -race -count=1 -run TestName ./internal/<pkg>/`: one test.
- `go test ./internal/<pkg>/ -update`: rewrite goldens, then review the diff.
- `go test ./cmd/charthouse/ -run TestDocExamples -update`: rewrite the
  example outputs in `docs/usage.md` from real runs, then review the diff.

## Rules that must hold

- Never write inside the repository being indexed.
- The same repository state gives a byte-identical index.
- Every fact has at least one source.
- Only `internal/repo` imports `os/exec`.
- Extractors read only their declared inputs and never set `Links` or `Checks`.
- Repository text is untrusted: sanitise it, keep it quoted and cited.
- Checks favour precision: add a look-alike test that must not fire.
- When an extractor's output changes, bump its `Version()`; when the link
  or check stages or `internal/scope` change what is indexed, bump
  `index.StagesVersion`. The cache is keyed on both.

## Do not

- Add a dependency without asking.
- Weaken a test or a golden to make it pass.
- Put tokens in command-line flags or logs.
- Commit `.cache/`, `bin/`, index files or anything machine-specific
  (absolute paths, your user name, local settings).
- Push, tag or publish; a maintainer does that.
