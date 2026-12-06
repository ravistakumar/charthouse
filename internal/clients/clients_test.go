package clients

import (
	"testing"

	"github.com/ravistakumar/charthouse/internal/model"
)

func rule(files []string, imports []string, always bool) model.Fact {
	return model.Fact{Kind: model.Convention, Attrs: model.Attrs{Convention: &model.ConventionAttrs{Files: files, Imports: imports, Always: always}}}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{"claude-code": ClaudeCode, "Claude Code": ClaudeCode, "codex-mcp-client": Codex, "Visual Studio Code": Copilot, "cursor-vscode": Cursor, "Kiro": Kiro, "gemini-cli": Gemini, "something": ""} {
		if got := Normalize(in); got != want {
			t.Errorf("%q: %q want %q", in, got, want)
		}
	}
}

func TestNativeClaudeCode(t *testing.T) {
	agents := rule([]string{"AGENTS.md"}, nil, true)
	// Without CLAUDE.md, Claude Code reads AGENTS.md.
	n := Native("claude-code", []model.Fact{agents})
	if _, ok := n(&agents); !ok {
		t.Fatal("AGENTS.md should be native without CLAUDE.md")
	}
	// With a CLAUDE.md that does not import AGENTS.md, it does not.
	claude := rule([]string{"CLAUDE.md"}, nil, true)
	n = Native("claude-code", []model.Fact{agents, claude})
	if _, ok := n(&agents); ok {
		t.Fatal("AGENTS.md is not loaded when CLAUDE.md exists without importing it")
	}
	if file, ok := n(&claude); !ok || file != "CLAUDE.md" {
		t.Fatal("CLAUDE.md native")
	}
	imp := rule([]string{"AGENTS.md"}, []string{"CLAUDE.md"}, true)
	if _, ok := n(&imp); !ok {
		t.Fatal("imported AGENTS.md is native")
	}
	both := rule([]string{"AGENTS.md", "services/x/AGENTS.md"}, nil, true)
	if _, ok := Native("codex", nil)(&both); ok {
		t.Fatal("a rule also in a nested file is not native")
	}
	if Native("unknown", nil) != nil {
		t.Fatal("unknown client skips nothing")
	}
}

func TestNativeCursorAlways(t *testing.T) {
	n := Native("cursor", nil)
	scoped := rule([]string{".cursor/rules/a.mdc"}, nil, false)
	always := rule([]string{".cursor/rules/b.mdc"}, nil, true)
	if _, ok := n(&scoped); ok {
		t.Fatal("glob-scoped cursor rule is not loaded at launch")
	}
	if _, ok := n(&always); !ok {
		t.Fatal("alwaysApply rule is native")
	}
}
