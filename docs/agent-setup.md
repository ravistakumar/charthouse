# Giving Charthouse to an agent

Every command and flag, the HTTP API and troubleshooting are in
[`usage.md`](usage.md).

Charthouse speaks MCP over stdio (`charthouse mcp`) and over Streamable HTTP
(`charthouse serve`, at `/mcp`). It offers two read-only tools:

- `charthouse_context(paths, kinds?, max_tokens?, offset?)`: the briefing for
  the files the agent is about to read or change.
- `charthouse_search(query, kinds?, paths?, limit?)`: keyword search over
  conventions, decisions, owners, dependencies and incidents.

Pass `--client` so briefings leave out rules your agent already loads at
startup. Without it, nothing is left out. Known names: `claude-code`,
`codex`, `cursor`, `copilot`, `kiro`, `gemini`. You can also set
`CHARTHOUSE_CLIENT`.

## Claude Code

```bash
claude mcp add charthouse -- charthouse mcp --repo /path/to/repo --client claude-code
```

## Codex

In `~/.codex/config.toml`:

```toml
[mcp_servers.charthouse]
command = "charthouse"
args = ["mcp", "--repo", "/path/to/repo", "--client", "codex"]
```

## Cursor, VS Code (Copilot), Kiro, Gemini CLI

These take the usual `mcpServers` JSON. The file is `.cursor/mcp.json`,
`.vscode/mcp.json` (where the key is `servers`), `.kiro/settings/mcp.json`
or `.gemini/settings.json`:

```json
{
  "mcpServers": {
    "charthouse": {
      "command": "charthouse",
      "args": ["mcp", "--repo", "/path/to/repo", "--client", "cursor"]
    }
  }
}
```

Use the matching `--client` value for each agent.

## Over HTTP

```bash
charthouse serve --repo /path/to/repo      # 127.0.0.1:7878
```

Point an MCP client at `http://127.0.0.1:7878/mcp`; add `?client=NAME` for
dedupe. The server is stateless. To serve beyond loopback, give it a token:

```bash
CHARTHOUSE_TOKEN=$(openssl rand -hex 32) charthouse serve --addr 0.0.0.0:7878
```

Clients then send `Authorization: Bearer <token>`. Behind a reverse proxy,
add its host name with `--allow-host`.

## Prompting

The server's instructions already tell the agent to call
`charthouse_context` before editing. If your agent skips it, one line in your
own rules file helps: *Before editing files, call charthouse_context with
their paths.*
