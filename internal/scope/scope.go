// Package scope decides which paths a fact applies to.
//
// Each pattern dialect has its own translator to a regular expression:
// CODEOWNERS (GitHub and GitLab share gitignore-style rules), the glob
// family used by agent rule files, and plain directory subtrees. A Matcher
// also reports its specificity, which ranks facts in briefings, and its
// literal prefix, which the dead-pattern check uses.
package scope

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/ravistakumar/charthouse/internal/model"
)

// Matcher is a compiled pattern.
type Matcher struct {
	re      *regexp.Regexp
	base    string
	literal string
	spec    int
}

// Compile translates p into a Matcher.
func Compile(p model.Pattern) (*Matcher, error) {
	base := strings.Trim(p.Base, "/")
	prefix := ""
	if base != "" {
		prefix = base + "/"
	}
	switch p.Dialect {
	case "dir":
		lit := prefix
		var re *regexp.Regexp
		if base == "" {
			re = regexp.MustCompile(`^.*$`)
		} else {
			re = regexp.MustCompile(`^` + regexp.QuoteMeta(base) + `(/.*)?$`)
		}
		return &Matcher{re: re, base: base, literal: lit, spec: len(lit)}, nil
	case "github", "gitlab":
		return compileGitignore(p.Expr, prefix, base)
	case "glob":
		return compileGlob(p.Expr, prefix, base)
	}
	return nil, fmt.Errorf("scope: unknown dialect %q", p.Dialect)
}

// Match reports whether a repo-relative path matches.
func (m *Matcher) Match(path string) bool { return m.re.MatchString(strings.TrimSuffix(path, "/")) }

// Specificity ranks how narrow the pattern is: the length of its literal
// prefix, plus a bonus for patterns that name a file exactly.
func (m *Matcher) Specificity() int { return m.spec }

// Literal is the pattern's fixed directory or file prefix, relative to the
// repository root ("" when the pattern can match anywhere).
func (m *Matcher) Literal() string { return m.literal }

// MatchAny reports whether path matches any pattern in s, and the best
// specificity among those that do. Invalid patterns never match.
func MatchAny(s model.Scope, path string) (bool, int) {
	ok, best := false, -1
	for _, p := range s.Patterns {
		m, err := Compile(p)
		if err != nil || !m.Match(path) {
			continue
		}
		ok = true
		if m.Specificity() > best {
			best = m.Specificity()
		}
	}
	return ok, best
}

// compileGitignore handles CODEOWNERS patterns: a leading or inner slash
// anchors to base; otherwise the pattern matches at any depth; a trailing
// slash means a directory and its subtree; a pattern also matches everything under
// a directory it names.
func compileGitignore(expr, prefix, base string) (*Matcher, error) {
	e := strings.TrimSpace(expr)
	if e == "" {
		return nil, fmt.Errorf("scope: empty pattern")
	}
	e = strings.TrimSuffix(e, "/")
	anchored := strings.HasPrefix(e, "/") || strings.Contains(strings.TrimPrefix(e, "/"), "/")
	e = strings.TrimPrefix(e, "/")
	if e == "*" || e == "**" {
		return &Matcher{re: regexp.MustCompile(`^` + regexp.QuoteMeta(prefix) + `.*$`), base: base, literal: prefix, spec: len(prefix)}, nil
	}
	body := globToRegex(e)
	var re string
	lit := prefix
	if anchored {
		re = `^` + regexp.QuoteMeta(prefix) + body
		lit = prefix + literalPrefix(e)
	} else {
		re = `^` + regexp.QuoteMeta(prefix) + `(?:.*/)?` + body
	}
	// A trailing slash means "this directory": everything under it, and the
	// directory itself, so that asking for the owners of packages/money
	// finds "/packages/money/". Paths carry no trailing slash, so a file
	// with the same name as the directory would match too; that is rare
	// enough to accept.
	re += `(?:/.*)?$`
	r, err := regexp.Compile(re)
	if err != nil {
		return nil, err
	}
	spec := len(lit)
	if !strings.ContainsAny(e, "*?[") && anchored {
		spec += 1000
	}
	return &Matcher{re: r, base: base, literal: lit, spec: spec}, nil
}

// compileGlob handles agent rule globs: relative to base; a pattern without
// a slash matches the file name at any depth.
func compileGlob(expr, prefix, base string) (*Matcher, error) {
	e := strings.TrimPrefix(strings.TrimSpace(expr), "./")
	e = strings.TrimPrefix(e, "/")
	if e == "" {
		return nil, fmt.Errorf("scope: empty glob")
	}
	if strings.HasSuffix(e, "/") {
		e += "**"
	}
	var re string
	lit := prefix
	if !strings.Contains(e, "/") {
		re = `^` + regexp.QuoteMeta(prefix) + `(?:.*/)?` + globToRegex(e) + `$`
	} else {
		re = `^` + regexp.QuoteMeta(prefix) + globToRegex(e) + `$`
		lit = prefix + literalPrefix(e)
	}
	r, err := regexp.Compile(re)
	if err != nil {
		return nil, err
	}
	spec := len(lit)
	if !strings.ContainsAny(e, "*?[{") {
		spec += 1000
	}
	return &Matcher{re: r, base: base, literal: lit, spec: spec}, nil
}

// globToRegex translates *, **, ?, [...] and {a,b}.
func globToRegex(g string) string {
	var b strings.Builder
	for i := 0; i < len(g); i++ {
		c := g[i]
		switch {
		case c == '*' && i+1 < len(g) && g[i+1] == '*':
			// "**/" matches zero or more directories; a trailing "**" anything.
			if i+2 < len(g) && g[i+2] == '/' {
				b.WriteString(`(?:.*/)?`)
				i += 2
			} else {
				b.WriteString(`.*`)
				i++
			}
		case c == '*':
			b.WriteString(`[^/]*`)
		case c == '?':
			b.WriteString(`[^/]`)
		case c == '[':
			j := strings.IndexByte(g[i:], ']')
			if j < 0 {
				b.WriteString(`\[`)
				continue
			}
			class := g[i+1 : i+j]
			class = strings.Replace(class, "!", "^", 1)
			b.WriteString("[" + strings.ReplaceAll(class, `\`, `\\`) + "]")
			i += j
		case c == '{':
			j := strings.IndexByte(g[i:], '}')
			if j < 0 {
				b.WriteString(`\{`)
				continue
			}
			alts := strings.Split(g[i+1:i+j], ",")
			for k, a := range alts {
				alts[k] = globToRegex(a)
			}
			b.WriteString("(?:" + strings.Join(alts, "|") + ")")
			i += j
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return b.String()
}

// literalPrefix is the part of a glob before its first wildcard, cut back
// to a whole path segment unless the glob has no wildcard at all.
func literalPrefix(g string) string {
	i := strings.IndexAny(g, "*?[{")
	if i < 0 {
		return g
	}
	j := strings.LastIndexByte(g[:i], '/')
	if j < 0 {
		return ""
	}
	return g[:j+1]
}
