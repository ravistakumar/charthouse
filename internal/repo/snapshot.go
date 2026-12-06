package repo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Repo is an opened git work tree.
type Repo struct {
	Root     string // absolute top-level directory
	Head     string // HEAD commit, "" when unborn
	HeadDate string // HEAD committer date (RFC 3339), "" when unborn
	Unborn   bool
	Shallow  bool
}

// Open finds the work tree containing dir.
func Open(ctx context.Context, dir string) (*Repo, error) {
	if err := checkVersion(ctx, dir); err != nil {
		return nil, err
	}
	out, err := Git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", dir, ErrNotRepo)
	}
	r := &Repo{Root: filepath.Clean(strings.TrimSpace(string(out)))}
	if err := r.refresh(ctx); err != nil {
		return nil, err
	}
	return r, nil
}

// refresh re-reads HEAD.
func (r *Repo) refresh(ctx context.Context) error {
	head, err := Git(ctx, r.Root, "rev-parse", "--verify", "-q", "HEAD^{commit}")
	if err != nil {
		r.Head, r.HeadDate, r.Unborn = "", "", true
	} else {
		r.Head = strings.TrimSpace(string(head))
		r.Unborn = false
		date, err := Git(ctx, r.Root, "log", "-1", "--format=%cI", r.Head)
		if err != nil {
			return err
		}
		r.HeadDate = strings.TrimSpace(string(date))
	}
	sh, err := Git(ctx, r.Root, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return err
	}
	r.Shallow = strings.TrimSpace(string(sh)) == "true"
	return nil
}

// Refresh re-reads HEAD and reports whether it moved.
func (r *Repo) Refresh(ctx context.Context) (moved bool, err error) {
	old := r.Head
	if err := r.refresh(ctx); err != nil {
		return false, err
	}
	return old != r.Head, nil
}

// MaxFileSize is the largest file Charthouse reads.
const MaxFileSize = 1 << 20

// ErrBinary is returned when reading a file that looks binary.
var ErrBinary = errors.New("binary file")

type fileInfo struct {
	size  int64
	mtime int64
}

// GitSnapshot is the working tree of a Repo.
type GitSnapshot struct {
	root   *os.Root
	files  []string
	info   map[string]fileInfo
	last   map[string][2]string
	ignore []string
}

// Snapshot lists the files to index: tracked plus untracked-not-ignored,
// that exist as regular files (symlinks must resolve inside the repo),
// minus ignored directories, .env files and files over MaxFileSize.
// Extra ignore globs from config are applied with Ignore.
func (r *Repo) Snapshot(ctx context.Context, ignore []string) (*GitSnapshot, error) {
	out, err := Git(ctx, r.Root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(r.Root)
	if err != nil {
		return nil, err
	}
	realRoot, err := filepath.EvalSymlinks(r.Root)
	if err != nil {
		root.Close()
		return nil, err
	}
	s := &GitSnapshot{root: root, info: map[string]fileInfo{}, last: map[string][2]string{}, ignore: ignore}
	seen := map[string]bool{}
	for _, p := range strings.Split(string(out), "\x00") {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		if skipPath(p, ignore) {
			continue
		}
		fi, err := root.Lstat(p)
		if err != nil {
			continue // deleted, or outside a sparse checkout
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			// The target must stay inside the repo, outside .git, and pass
			// the same filters as the link itself (no link to .env).
			target, err := filepath.EvalSymlinks(filepath.Join(realRoot, filepath.FromSlash(p)))
			if err != nil {
				continue
			}
			rel, err := filepath.Rel(realRoot, target)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			// Compare without case: macOS and Windows file systems ignore it.
			rel = filepath.ToSlash(rel)
			lower := strings.ToLower(rel)
			if lower == ".git" || strings.HasPrefix(lower, ".git/") || strings.Contains(lower, "/.git/") || skipPath(rel, ignore) {
				continue
			}
			if fi, err = root.Stat(p); err != nil {
				continue
			}
		}
		if !fi.Mode().IsRegular() || fi.Size() > MaxFileSize {
			continue
		}
		s.files = append(s.files, p)
		s.info[p] = fileInfo{size: fi.Size(), mtime: fi.ModTime().UnixNano()}
	}
	slices.Sort(s.files)
	return s, nil
}

// Close releases the snapshot's directory handle.
func (s *GitSnapshot) Close() error { return s.root.Close() }

func skipPath(p string, ignore []string) bool {
	// Paths are cited to agents: one that cannot be shown as plain text on
	// one line (control, format or separator characters, invalid UTF-8)
	// could forge a line of output or hide text, so it is not read.
	if !utf8.ValidString(p) || strings.IndexFunc(p, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.In(r, unicode.Zl, unicode.Zp)
	}) >= 0 {
		return true
	}
	base := path.Base(p)
	// Secrets: compare without case (case-insensitive file systems). The
	// ignore list below only cuts noise, so it keeps git's exact case.
	if lb := strings.ToLower(base); lb == ".env" || strings.HasPrefix(lb, ".env.") {
		return true
	}
	for _, ig := range append(slices.Clone(ignoreDirs), ignore...) {
		if strings.HasSuffix(ig, "/") {
			dir := strings.TrimSuffix(ig, "/")
			if strings.Contains(dir, "/") {
				if strings.HasPrefix(p, dir+"/") {
					return true
				}
				continue
			}
			if strings.HasPrefix(p, dir+"/") || strings.Contains(p, "/"+dir+"/") {
				return true
			}
			continue
		}
		if MatchGlob(ig, p) || (!strings.Contains(ig, "/") && MatchGlob(ig, base)) {
			return true
		}
	}
	return false
}

// ignoreDirs mirrors config.DefaultIgnore; repo cannot import config.
var ignoreDirs = []string{"vendor/", "third_party/", "node_modules/", "testdata/", "dist/", "build/"}

// Files implements Snapshot.
func (s *GitSnapshot) Files() []string { return s.files }

// Has implements Snapshot.
func (s *GitSnapshot) Has(p string) bool { _, ok := s.info[p]; return ok }

// ReadFile implements Snapshot. It refuses files outside the snapshot and
// files that look binary (a NUL byte in the first 8 KiB).
func (s *GitSnapshot) ReadFile(p string) ([]byte, error) {
	if !s.Has(p) {
		return nil, &fs.PathError{Op: "read", Path: p, Err: fs.ErrNotExist}
	}
	f, err := s.root.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxFileSize {
		return nil, fmt.Errorf("%s: larger than %d bytes", p, MaxFileSize)
	}
	head := data
	if len(head) > 8192 {
		head = head[:8192]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return nil, fmt.Errorf("%s: %w", p, ErrBinary)
	}
	return data, nil
}

// LastCommit implements Snapshot.
func (s *GitSnapshot) LastCommit(p string) (string, string) {
	c := s.last[p]
	return c[0], c[1]
}

// AttachHistory records, for each current file, the newest commit in h
// that touched it.
func (s *GitSnapshot) AttachHistory(h *History) {
	if h == nil {
		return
	}
	for _, c := range h.Commits { // newest first
		for _, f := range c.Files {
			if _, done := s.last[f]; !done && s.Has(f) {
				s.last[f] = [2]string{c.SHA, c.Date[:min(10, len(c.Date))]}
			}
		}
	}
}

// State returns a cheap fingerprint of the repository state: HEAD, the git
// index file's size and mtime, and every snapshot file's size and mtime.
func (r *Repo) State(ctx context.Context, s *GitSnapshot) (string, error) {
	h := sha256.New()
	fmt.Fprintf(h, "head %s\n", r.Head)
	if out, err := Git(ctx, r.Root, "rev-parse", "--git-path", "index"); err == nil {
		p := strings.TrimSpace(string(out))
		if !filepath.IsAbs(p) {
			p = filepath.Join(r.Root, p)
		}
		if fi, err := os.Stat(p); err == nil {
			fmt.Fprintf(h, "index %d %d\n", fi.Size(), fi.ModTime().UnixNano())
		}
	}
	for _, f := range s.files {
		i := s.info[f]
		fmt.Fprintf(h, "%s\x00%d %d\n", f, i.size, i.mtime)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ContentState returns a fingerprint of HEAD, every file name, and the
// contents of the files for which relevant returns true (nil: all). Unlike
// State it does not depend on mtimes, so it is stable across checkouts; the
// index header uses it.
func (r *Repo) ContentState(s *GitSnapshot, relevant func(string) bool) string {
	h := sha256.New()
	fmt.Fprintf(h, "head %s\n", r.Head)
	for _, f := range s.files {
		if relevant != nil && !relevant(f) {
			fmt.Fprintf(h, "%s\n", f)
			continue
		}
		data, err := s.ReadFile(f)
		sum := sha256.Sum256(data)
		if err != nil {
			sum = [32]byte{}
		}
		fmt.Fprintf(h, "%s\x00%x\n", f, sum)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Dirty reports whether the work tree differs from HEAD (untracked files
// included).
func (r *Repo) Dirty(ctx context.Context) bool {
	out, err := Git(ctx, r.Root, "status", "--porcelain=v1", "-z", "--ignore-submodules")
	return err == nil && len(out) > 0
}
