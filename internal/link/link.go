// Package link attaches decisions and incidents to the code they concern.
//
// For every decision and incident fact (never conventions, and never their
// Checks) the link stage collects:
//
//   - front matter: Attrs.Extra "paths" and "components" (comma-joined), each
//     entry resolved as an existing file or directory, a catalog component
//     name or alias, or kept as a glob when it has wildcards;
//   - repo paths mentioned in the title, body or lesson: backticked tokens,
//     or bare tokens containing a "/", that exist in the snapshot as a file
//     or as a directory holding files. URLs and MIME types never count;
//   - catalog component names and aliases mentioned as whole words
//     (case-insensitive; names shorter than 3 bytes and generic words such as
//     "api" or "core" are skipped);
//   - for incidents, commits in the history window whose message mentions
//     the incident ID, or whose SHA has a prefix of 7 or more hex digits in
//     the fact's text. Their SHAs join Links.Commits and the files they
//     changed (followed through later renames, kept only when still in the
//     snapshot) join Links.Paths. A commit that only touched the fact's own
//     source files (the postmortem itself) is not a fix and is skipped.
//
// A fact that gains a linked file, directory, rooted component or front
// matter glob gets its scope replaced by those: exact-file patterns for
// files, "dir" patterns for directories and component roots. Revert facts
// keep the scope the history extractor gave them. Facts with no links keep
// their scope. Output is sorted, so the stage is deterministic.
package link

import (
	"cmp"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/repo"
)

// Inputs are the files the link stage reads besides the facts. It needs
// only the file list, never file contents.
func Inputs() []string { return nil }

// Apply fills Links on decisions and incidents and narrows their scope.
func Apply(ix *model.Index, in extract.Input) {
	if ix == nil || len(ix.Facts) == 0 {
		return
	}
	l := newLinker(in)
	for i := range ix.Facts {
		f := &ix.Facts[i]
		if f.Kind == model.Decision || f.Kind == model.Incident {
			l.link(f)
		}
	}
}

// generic are component names too common in prose to mean the component.
var generic = map[string]bool{
	"api": true, "apis": true, "app": true, "apps": true, "backend": true, "base": true, "bin": true,
	"build": true, "cli": true, "client": true, "cmd": true, "common": true, "config": true, "core": true,
	"data": true, "default": true, "demo": true, "dist": true, "doc": true, "docs": true, "example": true,
	"examples": true, "frontend": true, "infra": true, "internal": true, "lib": true, "libs": true,
	"main": true, "model": true, "models": true, "package": true, "packages": true, "pkg": true,
	"root": true, "scripts": true, "server": true, "service": true, "services": true, "shared": true,
	"site": true, "src": true, "test": true, "tests": true, "tools": true, "types": true, "util": true,
	"utils": true, "web": true, "www": true,
}

type component struct {
	c     *model.Component
	names []string // lower-case names and aliases worth matching
}

type linker struct {
	snap    repo.Snapshot
	files   map[string]bool
	dirs    map[string]bool
	cat     *extract.Catalog
	comps   []component
	hist    *repo.History
	shas    []string // lower-case, sorted
	byID    map[string]*repo.Commit
	idRegex map[string]*regexp.Regexp
}

func newLinker(in extract.Input) *linker {
	l := &linker{snap: in.Snapshot, files: map[string]bool{}, dirs: map[string]bool{}, cat: in.Catalog, hist: in.History,
		byID: map[string]*repo.Commit{}, idRegex: map[string]*regexp.Regexp{}}
	if in.Snapshot != nil {
		for _, p := range in.Snapshot.Files() {
			l.files[p] = true
			for d := p; ; {
				i := strings.LastIndexByte(d, '/')
				if i < 0 {
					break
				}
				d = d[:i]
				if l.dirs[d] {
					break
				}
				l.dirs[d] = true
			}
		}
	}
	if in.Catalog != nil {
		for i := range in.Catalog.Components {
			c := &in.Catalog.Components[i]
			var names []string
			for _, n := range append([]string{c.Name}, c.Aliases...) {
				n = strings.ToLower(strings.TrimSpace(n))
				if len(n) >= 3 && !generic[n] {
					names = append(names, n)
				}
			}
			if names = model.SortedSet(names); len(names) > 0 {
				l.comps = append(l.comps, component{c: c, names: names})
			}
		}
		slices.SortFunc(l.comps, func(a, b component) int {
			return cmp.Or(cmp.Compare(a.c.ID, b.c.ID), cmp.Compare(a.c.Root, b.c.Root))
		})
	}
	if in.History != nil {
		for i := range in.History.Commits {
			c := &in.History.Commits[i]
			s := strings.ToLower(c.SHA)
			if s == "" || l.byID[s] != nil {
				continue
			}
			l.byID[s] = c
			l.shas = append(l.shas, s)
		}
		slices.Sort(l.shas)
	}
	return l
}

// found collects one fact's links.
type found struct {
	files, dirs, globs, comps, commits, changed map[string]bool
}

func (l *linker) link(f *model.Fact) {
	r := found{files: map[string]bool{}, dirs: map[string]bool{}, globs: map[string]bool{}, comps: map[string]bool{}, commits: map[string]bool{}, changed: map[string]bool{}}

	// Front matter.
	extra := f.Attrs.Extra
	for _, key := range []string{"components", "paths"} {
		for _, e := range strings.Split(extra[key], ",") {
			if e = strings.TrimSpace(e); e != "" {
				l.frontEntry(&r, e, key == "components")
			}
		}
	}

	text := f.Title + "\n" + f.Body
	if a := f.Attrs.Incident; a != nil && a.Lesson != "" {
		text += "\n" + a.Lesson
	}
	for _, c := range candidates(text) {
		l.addPath(&r, c)
	}
	l.mentionedComponents(&r, text)
	if f.Kind == model.Incident {
		l.commits(&r, f, text)
	}

	paths := slices.Clone(f.Links.Paths)
	for _, set := range []map[string]bool{r.files, r.dirs} {
		for p := range set {
			paths = append(paths, p)
		}
	}
	f.Links.Paths = model.SortedSet(paths)
	f.Links.Commits = model.SortedSet(append(slices.Clone(f.Links.Commits), keys(r.commits)...))
	f.Links.Components = model.SortedSet(append(slices.Clone(f.Links.Components), keys(r.comps)...))
	f.Links.Changed = model.SortedSet(append(slices.Clone(f.Links.Changed), keys(r.changed)...))

	if f.Attrs.Incident != nil && f.Attrs.Incident.Revert {
		return
	}
	if len(r.files)+len(r.dirs)+len(r.globs) == 0 {
		return
	}
	var pats []model.Pattern
	for _, p := range keys(r.files) {
		pats = append(pats, filePattern(p))
	}
	for _, d := range keys(r.dirs) {
		pats = append(pats, model.DirScope(d).Patterns...)
	}
	for _, g := range keys(r.globs) {
		pats = append(pats, model.Pattern{Dialect: "glob", Expr: g})
	}
	slices.SortFunc(pats, func(a, b model.Pattern) int {
		return cmp.Or(cmp.Compare(a.Dialect, b.Dialect), cmp.Compare(a.Base, b.Base), cmp.Compare(a.Expr, b.Expr))
	})
	f.Scope = model.Scope{Patterns: slices.Compact(pats)}
}

// frontEntry resolves one front matter entry: a path, a component or a glob.
func (l *linker) frontEntry(r *found, e string, componentFirst bool) {
	if componentFirst && l.addComponentByName(r, e) {
		return
	}
	if l.addPath(r, e) {
		return
	}
	if !componentFirst && l.addComponentByName(r, e) {
		return
	}
	if g := strings.TrimPrefix(strings.TrimPrefix(e, "./"), "/"); strings.ContainsAny(g, "*?[{") {
		r.globs[g] = true
	}
}

func (l *linker) addComponentByName(r *found, name string) bool {
	c := l.cat.ByName(name)
	if c == nil {
		return false
	}
	l.addComponent(r, c)
	return true
}

func (l *linker) addComponent(r *found, c *model.Component) {
	r.comps[c.ID] = true
	if !c.Rootless && c.Root != "" {
		r.dirs[c.Root] = true
	}
}

// addPath links raw when, cleaned, it names a file or a directory of files.
func (l *linker) addPath(r *found, raw string) bool {
	p, ok := clean(raw)
	if !ok {
		return false
	}
	switch {
	case l.files[p]:
		r.files[p] = true
	case l.dirs[p]:
		r.dirs[p] = true
	default:
		return false
	}
	return true
}

var (
	backticked = regexp.MustCompile("`([^`\n]+)`")
	lineSuffix = regexp.MustCompile(`(?::\d+(?:-\d+)?)+$|#L\d+(?:-L?\d+)?$`)
	mime       = regexp.MustCompile(`^(?:application|audio|font|image|message|model|multipart|text|video)/[A-Za-z0-9][A-Za-z0-9.+_-]*$`)
	hexToken   = regexp.MustCompile(`\b[0-9A-Fa-f]{7,40}\b`)
)

// candidates returns the path-like tokens in text: backticked tokens without
// spaces, and bare tokens containing a slash.
func candidates(text string) []string {
	var out []string
	for _, m := range backticked.FindAllStringSubmatch(text, -1) {
		if s := strings.TrimSpace(m[1]); s != "" && !strings.ContainsFunc(s, unicode.IsSpace) {
			out = append(out, s)
		}
	}
	for _, tok := range strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || r == '`' }) {
		if _, after, ok := strings.Cut(tok, "]("); ok {
			tok = after // a Markdown link target
		}
		if strings.Contains(tok, "/") {
			out = append(out, tok)
		}
	}
	return out
}

// clean normalises a mentioned path to repo-relative form, rejecting URLs
// and MIME types.
func clean(s string) (string, bool) {
	s = strings.TrimLeft(s, "'\"([{<*")
	s = strings.TrimRight(s, "'\".,;:!?)]}>*")
	if strings.Contains(s, "://") || strings.HasPrefix(strings.ToLower(s), "www.") || strings.HasPrefix(s, "@") {
		return "", false
	}
	if mime.MatchString(s) {
		return "", false
	}
	s = lineSuffix.ReplaceAllString(s, "")
	for strings.HasPrefix(s, "./") {
		s = s[2:]
	}
	s = strings.TrimLeft(s, "/")
	s = strings.TrimRight(s, "/")
	if s == "" || s == "." || strings.Contains(s, "..") || strings.Contains(s, "//") {
		return "", false
	}
	return s, true
}

// mentionedComponents links catalog components named as whole words.
func (l *linker) mentionedComponents(r *found, text string) {
	lower := strings.ToLower(text)
	for _, c := range l.comps {
		for _, n := range c.names {
			if containsWord(lower, n) {
				l.addComponent(r, c.c)
				break
			}
		}
	}
}

func isWordRune(r rune) bool {
	return r == '_' || r == '-' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// containsWord reports whether word occurs in s with no word rune on
// either side.
func containsWord(s, word string) bool {
	for from := 0; from <= len(s)-len(word); {
		i := strings.Index(s[from:], word)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(word)
		before, _ := utf8.DecodeLastRuneInString(s[:i])
		after, _ := utf8.DecodeRuneInString(s[end:])
		if (i == 0 || !isWordRune(before)) && (end == len(s) || !isWordRune(after)) {
			return true
		}
		from = i + 1
	}
	return false
}

// commits links the history commits an incident refers to.
func (l *linker) commits(r *found, f *model.Fact, text string) {
	if l.hist == nil || len(l.shas) == 0 {
		return
	}
	hit := map[string]bool{}
	for _, tok := range hexToken.FindAllString(text, -1) {
		tok = strings.ToLower(tok)
		if !strings.ContainsAny(tok, "0123456789") || !strings.ContainsAny(tok, "abcdef") {
			continue // a plain number or an English word, not a SHA
		}
		if s, ok := l.uniquePrefix(tok); ok {
			hit[s] = true
		}
	}
	if a := f.Attrs.Incident; a != nil && a.IncidentID != "" && !a.Revert {
		re := l.idPattern(a.IncidentID)
		for _, s := range l.shas {
			c := l.byID[s]
			if re.MatchString(c.Subject) || re.MatchString(c.Body) {
				hit[s] = true
			}
		}
	}
	own := map[string]bool{}
	for _, src := range f.Sources {
		if src.Path != "" {
			own[src.Path] = true
		}
	}
	for _, s := range keys(hit) {
		c := l.byID[s]
		var files []string
		onlyOwn := len(c.Files) > 0
		for _, p := range c.Files {
			if own[p] {
				continue
			}
			onlyOwn = false
			if p = l.current(p); p != "" && !own[p] {
				files = append(files, p)
			}
		}
		if onlyOwn {
			continue
		}
		r.commits[c.SHA] = true
		for _, p := range files {
			r.files[p] = true
			r.changed[p] = true
		}
	}
}

// current returns where p lives in the snapshot now, or "".
func (l *linker) current(p string) string {
	if l.files[p] {
		return p
	}
	if to, _, ok := l.hist.RenameTarget(p); ok && l.files[to] {
		return to
	}
	return ""
}

func (l *linker) uniquePrefix(tok string) (string, bool) {
	i := sort.SearchStrings(l.shas, tok)
	if i >= len(l.shas) || !strings.HasPrefix(l.shas[i], tok) {
		return "", false
	}
	if i+1 < len(l.shas) && strings.HasPrefix(l.shas[i+1], tok) {
		return "", false // ambiguous
	}
	return l.shas[i], true
}

// idPattern matches an incident ID as a word, case-insensitively, with the
// first hyphen optional ("INC-482" also matches "inc482").
func (l *linker) idPattern(id string) *regexp.Regexp {
	if re, ok := l.idRegex[id]; ok {
		return re
	}
	body := regexp.QuoteMeta(id)
	if pre, rest, ok := strings.Cut(id, "-"); ok && pre != "" && rest != "" {
		body = regexp.QuoteMeta(pre) + `-?` + regexp.QuoteMeta(rest)
	}
	re := regexp.MustCompile(`(?i)(?:^|[^\pL\pN_])` + body + `(?:$|[^\pL\pN_])`)
	l.idRegex[id] = re
	return re
}

// filePattern is a pattern matching exactly the file p. Globs anchor only
// paths with a slash and have no escapes, so root files and names with
// wildcard characters use a "dir" pattern based at the file itself.
func filePattern(p string) model.Pattern {
	if strings.Contains(p, "/") && !strings.ContainsAny(p, "*?[]{}\\") {
		return model.Pattern{Dialect: "glob", Expr: p}
	}
	return model.Pattern{Dialect: "dir", Base: p}
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
