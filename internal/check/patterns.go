package check

import (
	"slices"
	"strings"

	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/scope"
)

func (e *env) deadPatterns(f *model.Fact) []model.Check {
	var dialects []string
	switch {
	case f.Kind == model.Ownership && f.Attrs.Ownership != nil:
		dialects = []string{"github", "gitlab"}
	case f.Kind == model.Convention:
		dialects = []string{"glob"}
	default:
		return nil
	}
	var out []model.Check
	for _, p := range f.Scope.Patterns {
		if !slices.Contains(dialects, p.Dialect) {
			continue
		}
		m, err := scope.Compile(p)
		if err != nil {
			continue
		}
		lit := m.Literal()
		if lit == "" || e.under(lit) || e.hidden(lit) || e.touchedInHistory(lit) {
			continue
		}
		label := "pattern"
		if p.Dialect == "glob" {
			label = "glob"
		}
		msg := label + ` "` + p.Expr + `" matches no file`
		if e.h != nil && !e.h.Shallow && e.h.Existed(lit) {
			msg += e.fate(lit)
		}
		if p.Dialect == "glob" {
			out = append(out, e.inFile(f, p.Expr, model.DeadPattern, msg)...)
		} else {
			out = append(out, e.at(f, p.Expr, model.DeadPattern, msg)...)
		}
	}
	return out
}

// under reports whether any snapshot file is lit or starts with it (lit is
// a literal path prefix: a directory with "/" or a whole path without).
func (e *env) under(lit string) bool {
	i, _ := slices.BinarySearch(e.files, lit)
	for ; i < len(e.files) && strings.HasPrefix(e.files[i], lit); i++ {
		f := e.files[i]
		if strings.HasSuffix(lit, "/") || f == lit || strings.HasPrefix(f[len(lit):], "/") {
			return true
		}
	}
	return false
}

// touchedInHistory reports whether a commit in the window left a file under
// lit that history does not say is gone: the file then likely still exists
// and the snapshot skips it (too big, say).
func (e *env) touchedInHistory(lit string) bool {
	if e.h == nil {
		return false
	}
	dir := strings.TrimSuffix(lit, "/")
	for _, c := range e.h.Commits {
		for _, p := range c.Files {
			if (p == dir || strings.HasPrefix(p, dir+"/")) && !e.h.Deleted[p] {
				if _, renamed := e.h.Renames[p]; !renamed {
					return true
				}
			}
		}
	}
	return false
}

// inFile points at the first line of f's source files holding needle
// anywhere in the file (front matter included), else at the source start.
func (e *env) inFile(f *model.Fact, needle, code, msg string) []model.Check {
	var out []model.Check
	for _, s := range f.Sources {
		if s.Path == "" {
			continue
		}
		line := s.Start
		for n, l := range e.sourceLines(s.Path) {
			if strings.Contains(l, needle) {
				line = n + 1
				break
			}
		}
		out = append(out, model.Check{Code: code, Message: msg, Path: s.Path, Line: line})
	}
	return out
}
