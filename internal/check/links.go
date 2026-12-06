package check

import (
	"path"
	"regexp"
	"strings"

	"github.com/ravistakumar/charthouse/internal/model"
)

func (e *env) brokenLinks(f *model.Fact) []model.Check {
	switch f.Kind {
	case model.Decision:
		return e.brokenSupersession(f)
	case model.Convention:
		return e.brokenImports(f)
	}
	return nil
}

var supersededByRe = regexp.MustCompile(`(?i)superseded[\s_-]*by`)

func (e *env) brokenSupersession(f *model.Fact) []model.Check {
	a := f.Attrs.Decision
	if a == nil || len(a.SupersededBy) == 0 {
		return nil
	}
	var out []model.Check
	for _, ref := range a.SupersededBy {
		if e.adrExists(ref) {
			continue
		}
		msg := "superseded by ADR " + ref + ", which is not in the index"
		for _, s := range f.Sources {
			if s.Path == "" {
				continue
			}
			out = append(out, model.Check{Code: model.BrokenLink, Message: msg, Path: s.Path, Line: e.supersededLine(s, ref)})
		}
	}
	return out
}

// adrExists reports whether a decision in the index has ref as its number
// (leading zeros ignored) or as its file name stem.
func (e *env) adrExists(ref string) bool {
	num := strings.TrimLeft(ref, "0")
	for i := range e.ix.Facts {
		g := &e.ix.Facts[i]
		if g.Kind != model.Decision {
			continue
		}
		if d := g.Attrs.Decision; d != nil && d.Number != "" && (d.Number == ref || (num != "" && isNumber(ref) && strings.TrimLeft(d.Number, "0") == num)) {
			return true
		}
		for _, s := range g.Sources {
			if s.Path != "" && strings.TrimSuffix(path.Base(s.Path), ".md") == ref {
				return true
			}
		}
	}
	return false
}

// supersededLine is the line of s that says "superseded by", preferring
// one that also names ref.
func (e *env) supersededLine(s model.Source, ref string) int {
	lines := e.sourceLines(s.Path)
	end := s.End
	if end < s.Start || end > len(lines) {
		end = len(lines)
	}
	num := strings.TrimLeft(ref, "0")
	first := 0
	for n := max(s.Start, 1); n <= end; n++ {
		l := lines[n-1]
		if !supersededByRe.MatchString(l) {
			continue
		}
		if first == 0 {
			first = n
		}
		if strings.Contains(l, ref) || (num != "" && strings.Contains(l, num)) {
			return n
		}
	}
	if first > 0 {
		return first
	}
	return s.Start
}

// importsFollowed reports whether Claude Code follows @imports in f's text:
// it comes from a CLAUDE.md, a .claude/ file, or a file CLAUDE.md imports.
func importsFollowed(f *model.Fact) bool {
	if a := f.Attrs.Convention; a != nil && len(a.Imports) > 0 {
		return true
	}
	for _, s := range f.Sources {
		if b := path.Base(s.Path); b == "CLAUDE.md" || b == "CLAUDE.local.md" || strings.HasPrefix(s.Path, ".claude/") {
			return true
		}
	}
	return false
}

// importTarget returns the path of an "@path.md" word, or "" (the rules
// extractor's definition).
func importTarget(word string) string {
	word = strings.TrimLeft(word, "(")
	word = strings.TrimRight(word, ").,;:!?")
	if !strings.HasPrefix(word, "@") || !strings.HasSuffix(word, ".md") || len(word) <= len("@.md") {
		return ""
	}
	return word[1:]
}

func (e *env) brokenImports(f *model.Fact) []model.Check {
	if !importsFollowed(f) {
		return nil
	}
	var out []model.Check
	for _, w := range strings.Fields(withoutCode(conventionText(f))) {
		t := importTarget(w)
		if t == "" || strings.HasPrefix(t, "~") || strings.HasPrefix(t, "/") {
			continue
		}
		for _, s := range f.Sources {
			if s.Path == "" {
				continue
			}
			p := path.Clean(join(dirOf(s.Path), t))
			if p == ".." || strings.HasPrefix(p, "../") || e.snap.Has(p) || e.hidden(p) {
				continue
			}
			for _, c := range e.where(&model.Fact{Sources: []model.Source{s}}, "@"+t) {
				out = append(out, model.Check{Code: model.BrokenLink, Message: "@import " + p + " points to no file", Path: c.Path, Line: c.Start})
			}
		}
	}
	return out
}
