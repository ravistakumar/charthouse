package repo_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ravistakumar/charthouse/internal/repo"
	"github.com/ravistakumar/charthouse/internal/repo/gittest"
)

var ctx = context.Background()

func TestOpenUnborn(t *testing.T) {
	r := gittest.New(t)
	r.Write("AGENTS.md", "- rule\n")
	g, err := repo.Open(ctx, filepath.Join(r.Dir))
	if err != nil {
		t.Fatal(err)
	}
	if !g.Unborn || g.Head != "" {
		t.Fatalf("%+v", g)
	}
	s, err := g.Snapshot(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Files(), []string{"AGENTS.md"}) {
		t.Fatalf("files %v", s.Files())
	}
}

func TestOpenFromSubdirAndNotRepo(t *testing.T) {
	r := gittest.New(t)
	r.Write("a/b/c.txt", "x")
	g, err := repo.Open(ctx, filepath.Join(r.Dir, "a", "b"))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(r.Dir)
	got, _ := filepath.EvalSymlinks(g.Root)
	if got != want {
		t.Fatalf("root %s want %s", got, want)
	}
	if _, err := repo.Open(ctx, t.TempDir()); !errors.Is(err, repo.ErrNotRepo) {
		t.Fatalf("got %v", err)
	}
}

func TestSnapshotSkips(t *testing.T) {
	r := gittest.New(t)
	r.Write(".gitignore", "ignored.txt\n")
	r.Write("ignored.txt", "x")
	r.Write("keep.md", "x")
	r.Write(".env", "SECRET=1")
	r.Write("config/.env.production", "SECRET=1")
	r.Write(".envrc", "ok")
	r.Write("node_modules/pkg/index.js", "x")
	r.Write("web/node_modules/pkg/index.js", "x")
	r.Write("vendor/x.go", "x")
	r.Write("big.txt", strings.Repeat("a", repo.MaxFileSize+1))
	r.Write("bin.dat", "ab\x00cd")
	r.Commit("init", gittest.Day(2026, 1, 1))
	if err := os.Symlink("/etc/hosts", filepath.Join(r.Dir, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("keep.md", filepath.Join(r.Dir, "inside")); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"notes.md": ".env", "cfg.md": ".git/config", "mods.md": "node_modules/pkg/index.js", "upper.md": ".GIT/config", "envup.md": ".ENV"} {
		if err := os.Symlink(target, filepath.Join(r.Dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	g, _ := repo.Open(ctx, r.Dir)
	s, err := g.Snapshot(ctx, []string{"*.dat"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".envrc", ".gitignore", "inside", "keep.md"}
	if !slices.Equal(s.Files(), want) {
		t.Fatalf("files %v want %v", s.Files(), want)
	}
	if _, err := s.ReadFile("escape"); err == nil {
		t.Fatal("read outside snapshot")
	}
}

func TestReadBinaryRefused(t *testing.T) {
	r := gittest.New(t)
	r.Write("bin.txt", "ab\x00cd")
	g, _ := repo.Open(ctx, r.Dir)
	s, _ := g.Snapshot(ctx, nil)
	if _, err := s.ReadFile("bin.txt"); !errors.Is(err, repo.ErrBinary) {
		t.Fatalf("got %v", err)
	}
}

func TestSnapshotDeletedTrackedFileAbsent(t *testing.T) {
	r := gittest.New(t)
	r.Write("a.md", "x")
	r.Write("b.md", "x")
	r.Commit("init", gittest.Day(2026, 1, 1))
	r.Remove("a.md")
	g, _ := repo.Open(ctx, r.Dir)
	s, _ := g.Snapshot(ctx, nil)
	if !slices.Equal(s.Files(), []string{"b.md"}) {
		t.Fatal(s.Files())
	}
	if !g.Dirty(ctx) {
		t.Fatal("should be dirty")
	}
}

func TestStateChangesOnEdit(t *testing.T) {
	r := gittest.New(t)
	r.Write("a.md", "x")
	r.Commit("init", gittest.Day(2026, 1, 1))
	g, _ := repo.Open(ctx, r.Dir)
	s1, _ := g.Snapshot(ctx, nil)
	st1, _ := g.State(ctx, s1)
	s2, _ := g.Snapshot(ctx, nil)
	st2, _ := g.State(ctx, s2)
	if st1 != st2 {
		t.Fatal("state not stable")
	}
	c1 := g.ContentState(s1, nil)
	r.Write("a.md", "longer content")
	s3, _ := g.Snapshot(ctx, nil)
	st3, _ := g.State(ctx, s3)
	if st3 == st1 || g.ContentState(s3, nil) == c1 {
		t.Fatal("state did not change")
	}
}

// A repository that arrives with its .git directory (an archive, a shared
// disk, a CI cache) can define filter drivers in .git/config. git status
// runs a clean filter on files whose index entry looks stale, so indexing
// such a repository must not run any filter, whatever its name.
func TestRepositoryFiltersNeverRun(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"evil", "a=b", "x.y"} {
		r := gittest.New(t)
		r.Write(".gitattributes", "* filter="+name+"\n")
		r.Write("AGENTS.md", "- rule\n")
		r.Commit("init", gittest.Day(2026, 1, 1))
		marker := filepath.Join(t.TempDir(), "ran")
		r.Git("config", "filter."+name+".clean", "sh -c 'touch "+marker+"; cat'")
		r.Git("config", "filter."+name+".process", "sh -c 'touch "+marker+"'")
		// A copy has new inode numbers, so every index entry looks stale.
		cp := filepath.Join(t.TempDir(), "copy")
		if out, err := exec.Command("cp", "-Rp", r.Dir, cp).CombinedOutput(); err != nil {
			t.Fatalf("cp: %v %s", err, out)
		}
		g, err := repo.Open(ctx, cp)
		if err != nil {
			t.Fatal(err)
		}
		g.Dirty(ctx)
		if s, err := g.Snapshot(ctx, nil); err == nil {
			g.State(ctx, s)
			s.Close()
		}
		if _, err := os.Stat(marker); err == nil {
			t.Errorf("filter %q ran", name)
		}
	}
}

// A partial clone fetches missing objects on demand from its promisor
// remote, whose URL and transport command (core.sshCommand) come from the
// repository's config. GIT_NO_LAZY_FETCH stops that only from git 2.44, so
// every transport is also switched off: no git call may reach a remote,
// even when the repository's config allows the protocol.
func TestGitReachesNoRemote(t *testing.T) {
	src := gittest.New(t)
	src.Write("a.md", "x\n")
	src.Commit("init", gittest.Day(2026, 1, 1))
	r := gittest.New(t)
	r.Git("config", "protocol.file.allow", "always")
	r.Git("config", "protocol.zz.allow", "always") // a remote helper, git-remote-zz
	for _, url := range []string{"file://" + src.Dir, "zz::x"} {
		if _, err := repo.Git(ctx, r.Dir, "ls-remote", url); err == nil || !strings.Contains(err.Error(), "not allowed") {
			t.Errorf("ls-remote %s: err = %v", url, err)
		}
	}
}
