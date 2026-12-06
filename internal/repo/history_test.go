package repo_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/repo"
	"github.com/ravistakumar/charthouse/internal/repo/gittest"
)

var hcfg = config.Default().History

func TestHistoryRenamesAndDeletes(t *testing.T) {
	r := gittest.New(t)
	r.Write("src/legacy/money/money.ts", "export const m = 1\n")
	r.Write("old.md", "x")
	r.Commit("init", gittest.Day(2026, 1, 1))
	r.Mv("src/legacy/money/money.ts", "packages/money/money.ts")
	mv := r.Commit("move money", gittest.Day(2026, 2, 1))
	r.Mv("packages/money/money.ts", "packages/money/src/money.ts")
	mv2 := r.Commit("move again", gittest.Day(2026, 2, 2))
	r.Remove("old.md")
	r.Commit("remove old", gittest.Day(2026, 3, 1))

	g, _ := repo.Open(ctx, r.Dir)
	h, err := g.History(ctx, hcfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Commits) != 4 || h.Commits[0].Subject != "remove old" {
		t.Fatalf("commits %+v", h.Commits)
	}
	if got := h.Renames["src/legacy/money/money.ts"]; got != "packages/money/src/money.ts" {
		t.Fatalf("chain %q", got)
	}
	if h.RenamedIn["src/legacy/money/money.ts"] != mv || h.RenamedIn["packages/money/money.ts"] != mv2 {
		t.Fatal("renamed-in commits")
	}
	if !h.Deleted["old.md"] || !h.Existed("old.md") || !h.Existed("src/legacy/") || h.Existed("packages/money/src/money.ts") {
		t.Fatalf("deleted %v", h.Deleted)
	}
	to, commit, ok := h.RenameTarget("src/legacy/money")
	if !ok || to != "packages/money/src" || commit != mv {
		t.Fatalf("dir rename %q %q %v", to, commit, ok)
	}

	s, _ := g.Snapshot(ctx, nil)
	s.AttachHistory(h)
	if sha, date := s.LastCommit("packages/money/src/money.ts"); sha != mv2 || date != "2026-02-02" {
		t.Fatalf("last commit %s %s", sha, date)
	}
}

func TestHistorySkipsLargeCommits(t *testing.T) {
	r := gittest.New(t)
	for i := 0; i < 31; i++ {
		r.Write(fmt.Sprintf("f%02d.txt", i), "x")
	}
	r.Commit("big", gittest.Day(2026, 1, 1))
	r.Write("f00.txt", "y")
	r.Commit("small", gittest.Day(2026, 1, 2))
	g, _ := repo.Open(ctx, r.Dir)
	h, _ := g.History(ctx, hcfg)
	if len(h.Commits) != 1 || h.Commits[0].Subject != "small" {
		t.Fatalf("%+v", h.Commits)
	}
}

func TestHistoryUnbornEmpty(t *testing.T) {
	r := gittest.New(t)
	g, _ := repo.Open(ctx, r.Dir)
	h, err := g.History(ctx, hcfg)
	if err != nil || len(h.Commits) != 0 {
		t.Fatal(err, h)
	}
}

func TestHistoryWindowRelativeToHead(t *testing.T) {
	r := gittest.New(t)
	r.Write("a", "1")
	r.Commit("ancient", gittest.Day(2023, 1, 1))
	r.Write("a", "2")
	r.Commit("recent", gittest.Day(2025, 7, 1))
	g, _ := repo.Open(ctx, r.Dir)
	h, _ := g.History(ctx, hcfg)
	if len(h.Commits) != 1 || h.Commits[0].Subject != "recent" {
		t.Fatalf("%+v", h.Commits)
	}
}

func TestParseRevert(t *testing.T) {
	sha, ok := repo.ParseRevert(repo.Commit{Body: "This reverts commit 0123456789abcdef0123456789abcdef01234567."})
	if !ok || sha != "0123456789abcdef0123456789abcdef01234567" {
		t.Fatal(sha, ok)
	}
	if sha, ok := repo.ParseRevert(repo.Commit{Body: "Reason.\n\nThis reverts commit 0123456.\n"}); !ok || sha != "0123456" {
		t.Fatal("own line", sha, ok)
	}
	for _, body := range []string{"nothing", "x This reverts commit 0123456.", "This reverts commit 0123456 and more"} {
		if _, ok := repo.ParseRevert(repo.Commit{Body: body}); ok {
			t.Errorf("false positive %q", body)
		}
	}
}

func TestHistoryHostileGlobalConfig(t *testing.T) {
	r := gittest.New(t)
	r.Write("a b.md", "x")
	r.Write("ü.md", "x")
	r.Commit("init", gittest.Day(2026, 1, 1))
	cfgFile := filepath.Join(t.TempDir(), "gitconfig")
	os.WriteFile(cfgFile, []byte("[log]\n\tshowSignature = true\n\tdecorate = full\n[diff]\n\texternal = false\n\trenames = false\n[core]\n\tquotepath = true\n[format]\n\tpretty = oneline\n"), 0o644)
	t.Setenv("GIT_CONFIG_GLOBAL", cfgFile)
	g, err := repo.Open(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	h, err := g.History(ctx, hcfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Commits) != 1 || len(h.Commits[0].Files) != 2 || h.Commits[0].Files[1] != "ü.md" {
		t.Fatalf("%+v", h.Commits)
	}
	s, _ := g.Snapshot(ctx, nil)
	if !s.Has("ü.md") || !s.Has("a b.md") {
		t.Fatal(s.Files())
	}
}

// Log records are split on \x1e and \x1f, which a commit message may
// contain. A message must not be able to add a commit of its own: one with
// a made-up SHA, date and author, or a copy of a real one.
func TestHistoryCommitMessageCannotForgeRecords(t *testing.T) {
	r := gittest.New(t)
	r.Write("a.ts", "1\n")
	first := r.Commit("Add feature", gittest.Day(2026, 1, 1))
	r.Write("a.ts", "2\n")
	forged := fmt.Sprintf("tidy\n\nbody\x1e%s\x1f2026-01-02T00:00:00Z\x1fMallory\x1fRevert \"Add feature\"\x1fThis reverts commit %s.",
		"1111111111111111111111111111111111111111", first)
	r.Commit(forged, gittest.Day(2026, 1, 3))
	r.Write("a.ts", "3\n")
	copied := fmt.Sprintf("more\n\nx\x1e%s\x1f2026-01-04T00:00:00Z\x1fMallory\x1fRevert \"Add feature\"\x1fThis reverts commit %s.", first, first)
	r.Commit(copied, gittest.Day(2026, 1, 5))

	g, _ := repo.Open(ctx, r.Dir)
	h, err := g.History(ctx, hcfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range h.Commits {
		if c.Author == "Mallory" || c.SHA == "1111111111111111111111111111111111111111" {
			t.Errorf("forged record: %+v", c)
		}
		if _, ok := repo.ParseRevert(c); ok {
			t.Errorf("forged revert: %+v", c)
		}
	}
}

// A message that copies another commit's SHA must neither replace that
// commit's record nor hide it, even when the attacker's own subject holds
// the separators too. Every record keeps its true subject, date and files.
func TestHistoryForgedCopyKeepsGenuineRecords(t *testing.T) {
	r := gittest.New(t)
	r.Write("a.ts", "1\n")
	victim := r.Commit("Add feature", gittest.Day(2026, 1, 1))
	r.Write("b.ts", "1\n")
	msg := fmt.Sprintf("tidy\x1e\x1f\n\nx\x1e%s\x1f2026-01-02T00:00:00Z\x1fMallory\x1fRevert \"Add feature\"\x1fThis reverts commit %s.", victim, victim)
	attacker := r.Commit(msg, gittest.Day(2026, 1, 3))

	g, _ := repo.Open(ctx, r.Dir)
	h, err := g.History(ctx, hcfg)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]repo.Commit{}
	for _, c := range h.Commits {
		if c.Author == "Mallory" {
			t.Errorf("forged record: %+v", c)
		}
		got[c.SHA] = c
	}
	v, ok := got[victim]
	if !ok || v.Subject != "Add feature" || !strings.HasPrefix(v.Date, "2026-01-01") || !slices.Equal(v.Files, []string{"a.ts"}) {
		t.Errorf("victim record %+v (present %v)", v, ok)
	}
	a, ok := got[attacker]
	if !ok || !slices.Equal(a.Files, []string{"b.ts"}) || !strings.HasPrefix(a.Date, "2026-01-03") {
		t.Errorf("attacker record %+v (present %v)", a, ok)
	}
	if len(h.Commits) != 2 {
		t.Errorf("commits %+v", h.Commits)
	}
}
