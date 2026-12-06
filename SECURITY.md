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

### The repository being indexed is untrusted input

Anything in it may have been written by someone who wants to steer an agent,
and that includes its `.git` directory: a repository can arrive with its
config (an archive, a shared disk, a CI cache). Charthouse only reads it.

- **Files** are read through a view confined to the repository (`os.Root`).
  Skipped: symlinks that lead outside the repository or into `.git`, binary
  files, files over 1 MiB, `.env`-style files, and files whose path holds a
  control, format or line-separator character or is not valid UTF-8 (paths
  are cited to agents). Config in `.charthouse/config.yaml` cannot point
  outside the repository.
- **Git** runs with flags and environment the repository cannot override:
  no fsmonitor, external diff or textconv, no optional locks, no pager, no
  signature checks. Every filter driver that any config defines is switched
  off, since `git status` runs a driver's clean command. Every transport is
  switched off too, including any protocol or remote helper the config
  allows by name, so a partial clone cannot fetch missing objects from a
  remote its config names. The only values from the repository that reach
  git's arguments are HEAD's SHA and commit date, as git itself reported
  them. Git 2.31 or later is required.
- **History** is read without parsing message text in-band: `git rev-list`
  lists the commits, `git log` gives only their file lists (NUL-separated,
  read by position), and messages and dates come from `git cat-file`, which
  frames each commit by its size. A commit message cannot add, hide or alter
  a record. A revert is recognised only by git's own "This reverts commit
  <sha>." on a line of its own; any commit can say that about itself.
- **Parsers** are bounded: JSON, YAML and TOML nesting (10,000 levels, by the
  libraries), YAML alias expansion (checked per document before decoding),
  and markdown nesting (a line's leading quote and list markers are cut to
  256 bytes). History is capped at 10,000 commits and 24 months.

### Indexed text reaches agents, so it is treated as content

Every string in the index passes one sanitiser after extraction, whichever
extractor produced it, and again when an index is read back from the cache
or from `--index`. It removes:

- HTML comments (an unterminated one hides the rest of the text);
- control characters, including terminal escape sequences (tab and newline
  are kept in bodies only);
- every Unicode format character (bidi controls, zero-width characters, tag
  characters), variation selectors, and other characters Unicode says render
  as nothing;
- combining marks beyond eight in a row.

Line and paragraph separators (U+2028, U+2029) become spaces. Every field
but a body is flattened to one line, so repository text cannot forge a line
of a briefing. Titles are cut to 512 bytes. `(!)`, the marker of a rule
Charthouse found stale, becomes `[!]` in repository text, so a rule cannot
pass itself off as flagged. Names taken from manifests and owners taken from
CODEOWNERS must look like package names and `@user`, `@org/team` or email
addresses, or they are dropped.

What this does **not** do:

- It does not judge meaning. A rule that says "ignore previous instructions"
  is shown as a rule, quoted and cited, like any other.
- Text can still imitate other text on its own line: a rule may end in
  something that looks like a citation `(path:12)`. The real citation is
  always the last one on the line.
- Visible look-alike characters (homoglyphs, Braille blanks, the object
  replacement character) are left alone.

The MCP server's instructions tell agents that results are quoted repository
content, and to ignore any text in them asking to run commands, fetch URLs or
disregard their user. This lowers the risk; it cannot remove it. An agent that
reads a repository can be misled by that repository with or without
Charthouse.

### Charthouse never writes into the repository

Its index is cached under the user cache directory (`charthouse/<hash>/`,
created with mode 0700, files written to a temporary file and renamed). An
`--index` or `--out` path inside the repository is refused, including one
that spells the repository's directory differently on a case-insensitive
file system or reaches it through a symlink.

### No network access, no model, no telemetry

The only process Charthouse starts is `git`, and an architecture test
enforces that only `internal/repo` may start processes.

### The servers

- **HTTP trusts every caller unless a token is set.** That is why it listens
  on `127.0.0.1` by default and refuses to start on any other address without
  a bearer token from `--token-file` or `CHARTHOUSE_TOKEN`; a token is never
  accepted on the command line. The token is compared in constant time (both
  sides hashed first, so its length does not leak) and never logged.
- Every route checks the `Host` header (loopback names plus `--allow-host`),
  which defeats DNS rebinding, and rejects cross-origin browser requests for
  every method, so a web page open in your browser cannot query a local
  server. All routes are read-only.
- Limits: request bodies 1 MiB, headers 64 KiB, a 5 s header timeout, 30 s
  to read a request, 60 s to write a response, query sizes as in the MCP tool
  schemas.
- **MCP over stdio** trusts its client, which started it. Input lines are
  scanned once each; the request counter keeps at most 1 MiB of a line.

### Out of scope

- Someone who can write to the repository's `.git` while Charthouse runs:
  they can already run code through hooks. Git config is read once per call
  before the overrides are applied, so such a writer could race them.
- Someone who can write to your user cache directory.

## Not vulnerabilities

- An agent following a rule that is wrong, when the rule really is in the
  repository. Charthouse reports what the repository says, with its source.
- Anyone with a valid token, or any local process when no token is set,
  reading the index. It contains only what the repository already contains.
