// Package repo reads a git repository: the working tree as a Snapshot and a
// bounded History. It is the only package that runs git (an architecture
// test enforces it), and it runs git with hardened flags so a hostile
// repository or user config cannot run programs or change output formats.
package repo

import (
	"errors"
	"io/fs"
	"slices"
	"strings"
)

// Snapshot is the set of files Charthouse indexes: tracked files plus
// untracked files that are not ignored, minus skipped ones. Paths are
// repo-relative with forward slashes.
type Snapshot interface {
	// Files returns every path, sorted.
	Files() []string
	// ReadFile reads one file. Paths outside the snapshot give fs.ErrNotExist.
	ReadFile(path string) ([]byte, error)
	// Has reports whether path is a file in the snapshot.
	Has(path string) bool
	// LastCommit returns the newest commit in the history window that touched
	// path, or empty strings.
	LastCommit(path string) (sha, date string)
}

// Commit is one non-merge commit in the history window. Date is the
// committer date in RFC 3339; Files are the paths the commit left behind
// (new names for renames).
type Commit struct {
	SHA     string
	Date    string
	Author  string
	Subject string
	Body    string
	Files   []string
	// Renamed maps old path to new path for renames in this commit.
	Renamed map[string]string
	// Removed lists paths this commit deleted.
	Removed []string
}

// History is the bounded history pass, newest commit first.
type History struct {
	Commits []Commit
	// Renames maps a path that no longer exists to where it lives now,
	// following chains of renames.
	Renames map[string]string
	// RenamedIn maps a renamed path to the commit that renamed it.
	RenamedIn map[string]string
	// Deleted holds paths that existed in the window and are gone now.
	Deleted map[string]bool
	// Shallow is true when the clone is shallow; history facts are off.
	Shallow bool
}

// Existed reports whether p was a file (or, with a trailing slash or as a
// prefix, a directory) somewhere in the history window but is not now.
func (h *History) Existed(p string) bool {
	if h == nil {
		return false
	}
	p = strings.TrimSuffix(p, "/")
	if h.Deleted[p] {
		return true
	}
	if _, ok := h.Renames[p]; ok {
		return true
	}
	prefix := p + "/"
	for d := range h.Deleted {
		if strings.HasPrefix(d, prefix) {
			return true
		}
	}
	for d := range h.Renames {
		if strings.HasPrefix(d, prefix) {
			return true
		}
	}
	return false
}

// RenameTarget returns where p (a file or directory) moved to, and the
// commit that moved it.
func (h *History) RenameTarget(p string) (to, commit string, ok bool) {
	if h == nil {
		return "", "", false
	}
	p = strings.TrimSuffix(p, "/")
	if to, ok := h.Renames[p]; ok {
		return to, h.RenamedIn[p], true
	}
	// A directory: find a renamed file under it and derive the new directory.
	prefix := p + "/"
	keys := make([]string, 0)
	for from := range h.Renames {
		if strings.HasPrefix(from, prefix) {
			keys = append(keys, from)
		}
	}
	slices.Sort(keys)
	for _, from := range keys {
		to := h.Renames[from]
		rest := strings.TrimPrefix(from, prefix)
		if strings.HasSuffix(to, "/"+rest) {
			return strings.TrimSuffix(to, "/"+rest), h.RenamedIn[from], true
		}
	}
	return "", "", false
}

// MemSnapshot is an in-memory Snapshot for tests.
type MemSnapshot struct {
	FileMap map[string]string
	// Commits maps path to {sha, date}.
	Commits map[string][2]string
}

// Files implements Snapshot.
func (m *MemSnapshot) Files() []string {
	out := make([]string, 0, len(m.FileMap))
	for p := range m.FileMap {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

// ReadFile implements Snapshot.
func (m *MemSnapshot) ReadFile(p string) ([]byte, error) {
	s, ok := m.FileMap[p]
	if !ok {
		return nil, &fs.PathError{Op: "read", Path: p, Err: fs.ErrNotExist}
	}
	return []byte(s), nil
}

// Has implements Snapshot.
func (m *MemSnapshot) Has(p string) bool { _, ok := m.FileMap[p]; return ok }

// LastCommit implements Snapshot.
func (m *MemSnapshot) LastCommit(p string) (string, string) {
	c := m.Commits[p]
	return c[0], c[1]
}

// ErrNotRepo is returned when a directory is not inside a git work tree.
var ErrNotRepo = errors.New("not a git repository")
