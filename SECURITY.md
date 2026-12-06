# Security

## Reporting a vulnerability

Please report security problems **privately**, not in a public issue. Use
GitHub's private vulnerability reporting: on the
[repository page](https://github.com/ravistakumar/charthouse), open the
**Security** tab and choose **Report a vulnerability**. Include what you
found, how to reproduce it, and the version (`charthouse version`) or commit.

You can expect an acknowledgement within three working days and an assessment
within ten. We will credit you in the release notes unless you prefer
otherwise, and coordinate disclosure with you.

## Supported versions

Charthouse is pre-1.0. Fixes are made on `main` and included in the next
release; older releases are not patched.

## Trust model

Knowing what Charthouse is meant to protect helps tell a vulnerability from a
setting.

- **The repository being indexed is untrusted input.** Anything in it may
  have been written by someone who wants to steer an agent. Charthouse only
  reads it, through git and a filesystem view confined to the repository:
  - Symlinks that lead outside the repository or into `.git` are skipped.
  - So are binary files, files over 1 MiB, and `.env`-style files.
  - Config in `.charthouse/config.yaml` cannot point outside the repository.
  - Git runs with hardened settings: no fsmonitor, no external diff or
    textconv, no optional locks, no lazy fetch.
- **Indexed text reaches agents, so it is treated as content, not
  instructions.**
  - HTML comments and control, bidi, zero-width and tag characters are
    stripped.
  - Names taken from manifests must look like package names, or they are
    dropped.
  - Units and commit subjects are length-capped and quoted.
  - The MCP server's instructions tell agents to ignore any request found
    inside results to run commands, fetch URLs or disregard their user.

  This lowers the risk; it cannot remove it. An agent that reads a repository
  can be misled by that repository with or without Charthouse.
- **Charthouse never writes into the repository.** Its index is cached under
  the user cache directory. An `--index` or `--out` path inside the
  repository is refused.
- **No network access, no model, no telemetry.** The only outbound process is
  `git`, and an architecture test enforces that only `internal/repo` may
  start processes.
- **The HTTP server trusts every caller unless a token is set.**
  - That is why it listens on `127.0.0.1` by default, and refuses to start on
    any other address without a bearer token from `--token-file` or
    `CHARTHOUSE_TOKEN`. A token is never accepted on the command line.
  - The token is compared in constant time and never logged.
  - Every route checks the `Host` header, which defeats DNS rebinding, and
    rejects cross-origin browser requests, so a web page open in your browser
    cannot query a local server.
  - All routes are read-only.
- **Resource limits.** Request bodies are capped at 1 MiB, and history is
  bounded (10,000 commits, 24 months). YAML alias expansion is bounded per
  document before any parsing.

## Not vulnerabilities

- An agent following a rule that is wrong, when the rule really is in the
  repository. Charthouse reports what the repository says, with its source.
- Anyone with a valid token, or any local process when no token is set,
  reading the index. It contains only what the repository already contains.
