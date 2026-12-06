// Package clients knows which instruction files each coding agent loads
// at launch, so briefings can skip rules the agent already has.
//
// The table is dated 2026-12-05. Only repo-root files loaded
// unconditionally count; a rule that also appears in a file the client
// does not load is never skipped, and neither is a rule with a warning
// (the caller checks that). An unknown client skips nothing.
package clients

import (
	"strings"

	"github.com/ravistakumar/charthouse/internal/model"
)

// Known client identifiers.
const (
	ClaudeCode = "claude-code"
	Codex      = "codex"
	Cursor     = "cursor"
	Copilot    = "copilot"
	Kiro       = "kiro"
	Gemini     = "gemini"
)

// Normalize maps a client name (a flag value or an MCP clientInfo name) to
// a known identifier, or "".
func Normalize(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	switch {
	case n == "":
		return ""
	case strings.Contains(n, "claude-code"), strings.Contains(n, "claude code"), n == "claude":
		return ClaudeCode
	case strings.Contains(n, "codex"):
		return Codex
	case strings.Contains(n, "cursor"):
		return Cursor
	case strings.Contains(n, "copilot"), strings.Contains(n, "visual studio code"), strings.Contains(n, "vscode"):
		return Copilot
	case strings.Contains(n, "kiro"):
		return Kiro
	case strings.Contains(n, "gemini"):
		return Gemini
	}
	return ""
}

// Native returns a predicate reporting whether client already loads fact f
// at launch, and from which file. facts is the whole index, used to see
// whether a root CLAUDE.md exists. It returns nil for an unknown client.
func Native(client string, facts []model.Fact) func(f *model.Fact) (string, bool) {
	client = Normalize(client)
	if client == "" {
		return nil
	}
	hasClaude := false
	for i := range facts {
		a := facts[i].Attrs.Convention
		if a == nil {
			continue
		}
		for _, f := range append(append([]string{}, a.Files...), a.Imports...) {
			if f == "CLAUDE.md" || f == ".claude/CLAUDE.md" {
				hasClaude = true
			}
		}
	}
	loads := func(file string, a *model.ConventionAttrs) bool {
		switch client {
		case ClaudeCode:
			switch {
			case file == "CLAUDE.md", file == ".claude/CLAUDE.md":
				return true
			case strings.HasPrefix(file, ".claude/rules/"):
				return a.Always
			case file == "AGENTS.md":
				return !hasClaude || imported(a)
			}
			return imported(a)
		case Codex:
			return file == "AGENTS.md" || file == "AGENTS.override.md"
		case Cursor:
			return file == "AGENTS.md" || strings.HasPrefix(file, ".cursor/rules/") && a.Always
		case Copilot:
			return file == "AGENTS.md" || file == ".github/copilot-instructions.md"
		case Kiro:
			return file == "AGENTS.md" || strings.HasPrefix(file, ".kiro/steering/") && a.Always
		case Gemini:
			return file == "GEMINI.md"
		}
		return false
	}
	return func(f *model.Fact) (string, bool) {
		a := f.Attrs.Convention
		if f.Kind != model.Convention || a == nil || len(a.Files) == 0 {
			return "", false
		}
		for _, file := range a.Files {
			if !loads(file, a) {
				return "", false
			}
		}
		return strings.Join(a.Files, " and "), true
	}
}

func imported(a *model.ConventionAttrs) bool {
	for _, i := range a.Imports {
		if i == "CLAUDE.md" || i == ".claude/CLAUDE.md" {
			return true
		}
	}
	return false
}
