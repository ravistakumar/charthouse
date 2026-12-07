package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/repo/gittest"
	"github.com/ravistakumar/charthouse/internal/service"
)

func newRepo(t *testing.T) *gittest.R {
	r := gittest.New(t)
	r.Write(".github/CODEOWNERS", "/services/payments/ @acme/payments\n")
	r.Write("services/payments/a.ts", "x\n")
	r.Commit("init", gittest.Day(2026, 1, 5))
	return r
}

func owners(t *testing.T, s *service.Service, path string) string {
	t.Helper()
	st, err := s.Store(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	o, _ := st.Owners(path)
	return strings.Join(o, ",")
}

func TestRefusesIndexInsideRepo(t *testing.T) {
	r := newRepo(t)
	_, err := service.New(context.Background(), r.Dir, service.Options{IndexPath: filepath.Join(r.Dir, ".charthouse", "index.jsonl")})
	if !errors.Is(err, service.ErrInsideRepo) {
		t.Fatalf("got %v, want ErrInsideRepo", err)
	}
	if err := service.WriteIndex(r.Dir, filepath.Join(r.Dir, "x.jsonl"), &model.Index{}); !errors.Is(err, service.ErrInsideRepo) {
		t.Fatalf("WriteIndex: got %v", err)
	}
}

func TestCachesOutsideRepoAndReloads(t *testing.T) {
	r := newRepo(t)
	idx := filepath.Join(t.TempDir(), "c", "index.jsonl")
	ctx := context.Background()
	s, err := service.New(ctx, r.Dir, service.Options{IndexPath: idx})
	if err != nil {
		t.Fatal(err)
	}
	if got := owners(t, s, "services/payments/a.ts"); got != "@acme/payments" {
		t.Fatalf("owners = %q", got)
	}
	st, _ := s.Status(ctx)
	if st.IndexPath != idx {
		t.Fatalf("index path = %q, want %q", st.IndexPath, idx)
	}
	before, err := os.ReadFile(idx)
	if err != nil {
		t.Fatal(err)
	}
	// A second service reuses the cache and leaves it as it was.
	s2, err := service.New(ctx, r.Dir, service.Options{IndexPath: idx})
	if err != nil {
		t.Fatal(err)
	}
	if got := owners(t, s2, "services/payments/a.ts"); got != "@acme/payments" {
		t.Fatalf("reloaded owners = %q", got)
	}
	after, _ := os.ReadFile(idx)
	if string(before) != string(after) {
		t.Fatal("cache rewritten on reload")
	}
	if _, err := os.Stat(filepath.Join(r.Dir, ".charthouse")); !os.IsNotExist(err) {
		t.Fatal("wrote inside the repo")
	}
}

// An index cached by an older Charthouse (other extractor or stage
// versions, so another state hash) is rebuilt on upgrade, never served.
func TestCacheFromOlderVersionIsRebuilt(t *testing.T) {
	r := newRepo(t)
	idx := filepath.Join(t.TempDir(), "index.jsonl")
	ctx := context.Background()
	s0, err := service.New(ctx, r.Dir, service.Options{IndexPath: idx})
	if err != nil {
		t.Fatal(err)
	}
	owners(t, s0, "services/payments/a.ts")
	s0.Wait()
	cur, err := os.ReadFile(idx)
	if err != nil {
		t.Fatal(err)
	}
	header, rest, _ := strings.Cut(string(cur), "\n")
	var h map[string]any
	if err := json.Unmarshal([]byte(header), &h); err != nil {
		t.Fatal(err)
	}
	h["state"] = "0000000000000000000000000000000000000000000000000000000000000000"
	old, _ := json.Marshal(h)
	// The older index also says something the current code would not.
	stale := strings.ReplaceAll(rest, "@acme/payments", "@acme/old-team")
	if err := os.WriteFile(idx, []byte(string(old)+"\n"+stale), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := service.New(ctx, r.Dir, service.Options{IndexPath: idx})
	if err != nil {
		t.Fatal(err)
	}
	if got := owners(t, s, "services/payments/a.ts"); got != "@acme/payments" {
		t.Fatalf("served the old index: owners = %q", got)
	}
	after, _ := os.ReadFile(idx)
	if string(after) != string(cur) {
		t.Fatal("the cache was not rewritten by the current version")
	}
}

func TestRefreshesOnEdit(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()
	s, err := service.New(ctx, r.Dir, service.Options{NoCache: true, Interval: -1})
	if err != nil {
		t.Fatal(err)
	}
	if got := owners(t, s, "services/payments/a.ts"); got != "@acme/payments" {
		t.Fatalf("owners = %q", got)
	}
	// Uncommitted edit: picked up without a commit.
	r.Write(".github/CODEOWNERS", "/services/payments/ @acme/ledger\n")
	if got := owners(t, s, "services/payments/a.ts"); got != "@acme/ledger" {
		t.Fatalf("after edit owners = %q", got)
	}
	// HEAD moves: still current, and the background history pass settles.
	r.Commit("ledger owns payments", gittest.Day(2026, 1, 6))
	r.Write(".github/CODEOWNERS", "/services/payments/ @acme/core\n")
	if got := owners(t, s, "services/payments/a.ts"); got != "@acme/core" {
		t.Fatalf("after commit owners = %q", got)
	}
	s.Wait()
	st, err := s.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.IndexPath != "" {
		t.Fatalf("NoCache wrote %q", st.IndexPath)
	}
}

func TestInside(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Skip(err)
	}
	for _, tc := range []struct {
		p    string
		want bool
	}{
		{root, true},
		{filepath.Join(root, "a", "b"), true},
		{filepath.Join(link, "new", "x.jsonl"), true},
		{filepath.Join(filepath.Dir(root), "other"), false},
		{root + "-sibling", false},
	} {
		if got := service.Inside(root, tc.p); got != tc.want {
			t.Errorf("Inside(%q) = %v, want %v", tc.p, got, tc.want)
		}
	}
}

// An index built with --no-history must not stand in for a full one: the
// state hash covers content and extractors, not whether history was read.
func TestNoHistoryCacheIsNotReusedWithHistory(t *testing.T) {
	r := newRepo(t)
	idx := filepath.Join(t.TempDir(), "index.jsonl")
	ctx := context.Background()
	header := func() string {
		b, err := os.ReadFile(idx)
		if err != nil {
			t.Fatal(err)
		}
		line, _, _ := strings.Cut(string(b), "\n")
		return line
	}
	s, err := service.New(ctx, r.Dir, service.Options{IndexPath: idx, NoHistory: true})
	if err != nil {
		t.Fatal(err)
	}
	owners(t, s, "services/payments/a.ts")
	s.Wait()
	if h := header(); !strings.Contains(h, `"no_history":true`) {
		t.Fatalf("no-history index not marked: %s", h)
	}
	s2, err := service.New(ctx, r.Dir, service.Options{IndexPath: idx})
	if err != nil {
		t.Fatal(err)
	}
	owners(t, s2, "services/payments/a.ts")
	s2.Wait()
	if h := header(); strings.Contains(h, "no_history") {
		t.Fatalf("a run with history reused the no-history cache: %s", h)
	}
}

// On a case-insensitive file system (the macOS and Windows defaults) the
// same directory has many spellings; every one of them is inside.
func TestInsideOtherCaseSpelling(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	upper := filepath.Join(base, "REPO")
	a, err1 := os.Stat(root)
	b, err2 := os.Stat(upper)
	if err1 != nil || err2 != nil || !os.SameFile(a, b) {
		t.Skip("case-sensitive file system")
	}
	for _, p := range []string{upper, filepath.Join(upper, "x.jsonl"), filepath.Join(upper, ".GIT", "idx.jsonl"), filepath.Join(upper, "new", "dir", "x")} {
		if !service.Inside(root, p) {
			t.Errorf("Inside(%q) = false", p)
		}
	}
	if service.Inside(root, filepath.Join(base, "repo2", "x")) {
		t.Error("sibling counted as inside")
	}
}

// A cached index is a file anyone with write access to it could edit, and
// --index may name a shared one. Text loaded from it passes the same
// sanitiser as text read from the repository.
func TestCachedIndexIsSanitisedOnLoad(t *testing.T) {
	r := newRepo(t)
	idx := filepath.Join(t.TempDir(), "index.jsonl")
	ctx := context.Background()
	s0, err := service.New(ctx, r.Dir, service.Options{IndexPath: idx})
	if err != nil {
		t.Fatal(err)
	}
	owners(t, s0, "services/payments/a.ts")
	s0.Wait()
	b, err := os.ReadFile(idx)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.ReplaceAll(string(b), `"@acme/payments"`, `"@acme/payments\u001b[2J<!-- x -->"`)
	if tampered == string(b) {
		t.Fatal("owner not found in index file")
	}
	if err := os.WriteFile(idx, []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := service.New(ctx, r.Dir, service.Options{IndexPath: idx})
	if err != nil {
		t.Fatal(err)
	}
	if got := owners(t, s, "services/payments/a.ts"); strings.ContainsAny(got, "\x1b<") {
		t.Fatalf("owners = %q", got)
	}
}
