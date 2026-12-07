# Giving Charthouse to an agent

Every command and flag, the HTTP API and troubleshooting are in
[`usage.md`](usage.md).

Charthouse speaks MCP over stdio (`charthouse mcp`) and over Streamable HTTP
(`charthouse serve`, at `/mcp`). It offers two read-only tools:

- `charthouse_context(paths, task?, kinds?, max_tokens?, offset?)`: the
  briefing for the files, tests or documents the agent is about to read or
  change; `task`, a sentence on what it is about to do, helps choose
  repository-wide rules.
- `charthouse_search(query, kinds?, paths?, limit?)`: keyword search over
  conventions, decisions, owners, dependencies and incidents.

Pass `--client` so briefings leave out rules your agent already loads at
startup. Without it, nothing is left out. Known names: `claude-code`,
`codex`, `cursor`, `copilot`, `kiro`, `gemini`. You can also set
`CHARTHOUSE_CLIENT`.

Agents start `charthouse` themselves, with their own `PATH`, which may not
include a directory you added in your shell. The examples below give the
full path of a prebuilt binary installed as the
[README](../README.md#install) shows, `/usr/local/bin/charthouse`. If yours
is elsewhere (`go install` puts it in `$(go env GOPATH)/bin`), run
`command -v charthouse` and use what it prints instead. Leave out `--repo`
to serve the directory the agent starts in; clients that start servers from
a fixed directory (Claude Desktop, for example) need `--repo`.

## Claude Code

```bash
claude mcp add charthouse -- "$(command -v charthouse)" mcp --repo /path/to/repo --client claude-code
```

`claude mcp list` then shows whether it connected.

## Codex

In `~/.codex/config.toml`:

```toml
[mcp_servers.charthouse]
command = "/usr/local/bin/charthouse"
args = ["mcp", "--repo", "/path/to/repo", "--client", "codex"]
```

## Cursor, Kiro, Gemini CLI

These take the usual `mcpServers` JSON, in `.cursor/mcp.json`,
`.kiro/settings/mcp.json` or `.gemini/settings.json`:

```json
{
  "mcpServers": {
    "charthouse": {
      "command": "/usr/local/bin/charthouse",
      "args": ["mcp", "--repo", "/path/to/repo", "--client", "cursor"]
    }
  }
}
```

Use the matching `--client` value: `cursor`, `kiro` or `gemini`.

## VS Code (GitHub Copilot)

VS Code uses the key `servers`, in `.vscode/mcp.json`:

```json
{
  "servers": {
    "charthouse": {
      "type": "stdio",
      "command": "/usr/local/bin/charthouse",
      "args": ["mcp", "--repo", "${workspaceFolder}", "--client", "copilot"]
    }
  }
}
```

`${workspaceFolder}` is filled in by VS Code with the open folder.

## Claude Desktop

Each release has an MCP Bundle, `charthouse-<version>.mcpb`, on the
[releases page](https://github.com/ravistakumar/charthouse/releases). Open
it with Claude Desktop and choose the repository to serve when asked. The
bundle carries the Linux and macOS binaries; git 2.31 or later must be
installed.

Or, with the binary installed, add it to `claude_desktop_config.json`
(Settings, Developer, Edit Config):

```json
{
  "mcpServers": {
    "charthouse": {
      "command": "/usr/local/bin/charthouse",
      "args": ["mcp", "--repo", "/path/to/repo"]
    }
  }
}
```

Claude Desktop loads no rules files of its own, so leave out `--client`.

## Over HTTP

```bash
charthouse serve --repo /path/to/repo      # 127.0.0.1:7878
```

Point an MCP client at `http://127.0.0.1:7878/mcp`; add `?client=NAME` for
dedupe. The server is stateless. To serve beyond loopback, give it a token:

```bash
openssl rand -hex 32 > ~/.charthouse-token && chmod 600 ~/.charthouse-token
charthouse serve --addr 0.0.0.0:7878 --token-file ~/.charthouse-token
```

Clients then send `Authorization: Bearer <token>`, with the token from that
file. Behind a reverse proxy,
add its host name with `--allow-host`.

## Prompting

The server's instructions already tell the agent to call
`charthouse_context` before editing. If your agent skips it, one line in your
own rules file helps: *Before editing files, call charthouse_context with
their paths.*
