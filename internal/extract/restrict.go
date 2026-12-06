package extract

import (
	"errors"
	"fmt"

	"github.com/ravistakumar/charthouse/internal/repo"
)

// ErrUndeclared is returned when an extractor reads a file outside its
// declared inputs.
var ErrUndeclared = errors.New("read outside declared inputs")

// Restrict returns a view of s that lists and reads only files matching
// globs. Reading any other file fails with ErrUndeclared.
func Restrict(s repo.Snapshot, globs []string) repo.Snapshot {
	return &restricted{s: s, globs: globs}
}

type restricted struct {
	s     repo.Snapshot
	globs []string
}

func (r *restricted) ok(p string) bool {
	for _, g := range r.globs {
		if repo.MatchGlob(g, p) {
			return true
		}
	}
	return false
}

func (r *restricted) Files() []string {
	var out []string
	for _, f := range r.s.Files() {
		if r.ok(f) {
			out = append(out, f)
		}
	}
	return out
}

func (r *restricted) ReadFile(p string) ([]byte, error) {
	if !r.ok(p) {
		return nil, fmt.Errorf("%s: %w", p, ErrUndeclared)
	}
	return r.s.ReadFile(p)
}

func (r *restricted) Has(p string) bool { return r.s.Has(p) }

func (r *restricted) LastCommit(p string) (string, string) { return r.s.LastCommit(p) }
