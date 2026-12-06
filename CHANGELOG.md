# Changelog

All notable changes to Charthouse are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
uses [Semantic Versioning](https://semver.org/). Before 1.0, a minor version
may change formats and tools.

## [Unreleased]

## [0.1.0] - not yet released

The first version: a deterministic index of what a repository already says
about itself, served to coding agents. No model, no network, no telemetry.

### Added

- Extractors for five kinds of knowledge, each fact cited to a file and line
  or a commit:
  - **conventions** from `AGENTS.md`, `CLAUDE.md`, `.claude/rules`,
    `.cursor/rules`, Copilot instructions, Kiro steering, `GEMINI.md`,
    `CONTRIBUTING.md` and style guides; a paragraph keeps its section heading;
  - **decisions** from ADR directories (Nygard, adr-tools, MADR, log4brains),
    with status and supersession;
  - **ownership** from GitHub and GitLab `CODEOWNERS` and Backstage;
  - **dependencies** from npm, Go, Python and Cargo manifests, Compose,
    Backstage, and co-change in git history;
  - **incidents** from postmortem directories and reverted commits.
- Linking of decisions and incidents to the code they mention, including the
  files changed by commits that fix an incident.
- Self-checks: `dead_path`, `dead_command`, `dead_pattern`, `broken_link` and
  `conflict`, and `charthouse doctor --strict` for CI.
- Briefings scoped to the paths an agent names, within a token budget, that
  skip rules the agent's own client already loads. Decisions that apply to the
  whole repository appear only in the briefing for the repository root.
- MCP server with `charthouse_context` and `charthouse_search` (stdio and
  stateless Streamable HTTP), an HTTP API, and the commands `index`,
  `status`, `context`, `search`, `owners`, `doctor`, `serve`, `mcp` and
  `version`.
- A byte-identical index for the same repository state, cached outside the
  repository; the cache is rebuilt when the inputs or an extractor's version
  change.
