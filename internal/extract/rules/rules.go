// Package rules extracts conventions from the instruction files that coding
// agents and contributors read: AGENTS.md, CLAUDE.md, Claude, Cursor, Copilot
// and Kiro rule files, GEMINI.md, CONTRIBUTING and style guides.
//
// Contracts:
//
//   - One model.Convention fact per rule unit of md.Parse: every list item,
//     and every paragraph holding a directive word (must, never, always,
//     should, avoid, prefer, use, run, keep, do not, don't, ensure, only).
//     Headings, code, table rows, link-only and @import-only lines, items
//     ending in ":" that have nested items, and text under 3 bytes are not
//     rules.
//   - Scope: AGENTS.md, AGENTS.override.md, CLAUDE.md and GEMINI.md cover
//     their directory's subtree; Claude `paths`, Cursor `globs`, Copilot
//     `applyTo` and Kiro `fileMatchPattern` become repo-relative "glob"
//     patterns; everything else is repo-wide.
//   - ID: model.NewID(Convention, scopeKey, normalised text), where scopeKey
//     is the directory for directory-scoped files, the sorted "|"-joined
//     globs for glob-scoped rules and "" for repo-wide ones, and the text is
//     lowercased, whitespace-collapsed, without trailing ".;:". The same rule
//     in several files of one scope gets one ID, so the pipeline merges it.
//   - Title is the one-line text, cut at 300 bytes plus "…" when longer; the
//     full text then goes to Body (at most 4 KiB).
//   - Severity is model.Must when the text has MUST, ALWAYS or DO NOT in
//     upper case, or never, do not, don't in any case; otherwise empty.
//   - Attrs.Convention.Always is set when the rule's tool loads it
//     unconditionally; Imports lists the root CLAUDE.md files that pull the
//     rule's file in through "@path" imports (followed up to 5 levels deep,
//     cycles ignored, only into files that are themselves inputs). An import
//     of a file missing from the snapshot is a warning.
//   - Attrs.Convention.Section is what a rule needs to be read on its own
//     (cut at 80 bytes plus "…", trailing ":" removed). For a list item it
//     is the line that introduces it: the nearest enclosing item ending in
//     ":", else a paragraph ending in ":" just before its list, so "Adding
//     an exported identifier" under "The following are not breaking:" is
//     not read as an instruction. Otherwise, for items and paragraphs, it is
//     the nearest heading of level 2 or deeper they sit under, so prose like
//     "They are welcome…" keeps its subject. Text under only the document
//     title gets none. The ID ignores it.
//   - Attrs.Convention.Process is set when any heading the rule sits under
//     names a process rather than the code: releasing or publishing,
//     deployment, triage, governance, maintainers or roles, community or
//     getting help, licensing, environment setup or installation, benchmarks,
//     profiling, debugging, backports. A rule whose Severity is
//     model.Must ("never force-push the release branch") is never marked:
//     a firm prohibition holds for code changes wherever it is written.
package rules

import (
	"context"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/md"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/repo"
)

const (
	name        = "rules"
	maxTitle    = 300
	maxBody     = 4096
	maxDepth    = 5
	globDialect = "glob"
)

var inputs = []string{
	"**/AGENTS.md",
	"**/AGENTS.override.md",
	"**/CLAUDE.md",
	".claude/CLAUDE.md",
	".claude/rules/**/*.md",
	".cursor/rules/**/*.mdc",
	".cursor/rules/**/*.md",
	".github/copilot-instructions.md",
	".github/instructions/**/*.instructions.md",
	".kiro/steering/*.md",
	"**/GEMINI.md",
	"CONTRIBUTING.md",
	".github/CONTRIBUTING.md",
	"docs/CONTRIBUTING.md",
	"STYLE*.md",
	"STYLEGUIDE*.md",
	"docs/**/style*.md",
	"docs/**/*style-guide*.md",
	"docs/**/conventions*.md",
}

type rulesExtractor struct{}

// New returns the rules extractor.
func New() extract.Extractor { return rulesExtractor{} }

func (rulesExtractor) Name() string                  { return name }
func (rulesExtractor) Version() int                  { return 4 }
func (rulesExtractor) Phase() extract.Phase          { return extract.PhaseKnowledge }
func (rulesExtractor) Inputs(config.Config) []string { return slices.Clone(inputs) }
func (rulesExtractor) UsesHistory() bool             { return false }

func isInput(p string) bool {
	for _, g := range inputs {
		if repo.MatchGlob(g, p) {
			return true
		}
	}
	return false
}

// file is one parsed instruction file and how its rules apply.
type file struct {
	path   string
	doc    md.Doc
	lines  []string // normalised source lines, for import line numbers
	scope  model.Scope
	key    string
	always bool
	extra  map[string]string
}

func (rulesExtractor) Extract(ctx context.Context, in extract.Input, out extract.Emitter) error {
	files := map[string]*file{}
	var order []string
	for _, p := range in.Snapshot.Files() {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !isInput(p) {
			continue
		}
		b, err := in.Snapshot.ReadFile(p)
		if err != nil {
			out.Warn(model.Warning{Path: p, Extractor: name, Message: err.Error()})
			continue
		}
		f := &file{path: p, doc: md.Parse(b), lines: strings.Split(string(md.Normalize(b)), "\n")}
		classify(f)
		files[p] = f
		order = append(order, p)
	}

	importedBy := resolveImports(files, in.Snapshot, out)

	for _, p := range order {
		f := files[p]
		units := f.doc.Units
		for i, u := range units {
			if !isRule(units, i) {
				continue
			}
			out.Fact(f.fact(in.Snapshot, u, section(units, i), importedBy[p]))
		}
	}
	return nil
}

// classify sets a file's scope, ID key, Always flag and extras from its path
// and front matter.
func classify(f *file) {
	p, fm := f.path, f.doc.Front
	f.scope, f.key = model.RepoWide(), ""
	base := path.Base(p)
	switch {
	case p == ".claude/CLAUDE.md", p == ".github/copilot-instructions.md":
		f.always = true
	case strings.HasPrefix(p, ".claude/rules/"):
		f.setGlobs(md.FrontStrings(fm, "paths"))
		f.always = len(f.scope.Patterns) == 1 && f.scope.Patterns[0].Dialect == "dir"
	case strings.HasPrefix(p, ".cursor/rules/"):
		if md.FrontBool(fm, "alwaysApply") {
			f.always = true
		} else {
			f.setGlobs(md.FrontStrings(fm, "globs"))
		}
	case strings.HasPrefix(p, ".github/instructions/"):
		globs := md.FrontStrings(fm, "applyTo")
		if !slices.Contains(globs, "**") {
			f.setGlobs(globs)
		}
	case strings.HasPrefix(p, ".kiro/steering/"):
		switch strings.ToLower(md.FrontString(fm, "inclusion")) {
		case "", "always":
			f.always = true
		case "filematch":
			f.setGlobs(md.FrontStrings(fm, "fileMatchPattern"))
		case "manual":
			f.extra = map[string]string{"inclusion": "manual"}
		}
	case base == "AGENTS.md" || base == "AGENTS.override.md" || base == "CLAUDE.md" || base == "GEMINI.md":
		dir := path.Dir(p)
		if dir == "." {
			dir = ""
		}
		f.scope, f.key, f.always = model.DirScope(dir), dir, dir == ""
	}
}

// setGlobs scopes f to repo-relative globs; none leaves it repo-wide.
func (f *file) setGlobs(globs []string) {
	var exprs []string
	for _, g := range globs {
		g = strings.TrimPrefix(strings.TrimPrefix(g, "./"), "/")
		if g != "" && !slices.Contains(exprs, g) {
			exprs = append(exprs, g)
		}
	}
	if len(exprs) == 0 {
		return
	}
	slices.Sort(exprs)
	f.scope = model.Scope{}
	for _, e := range exprs {
		f.scope.Patterns = append(f.scope.Patterns, model.Pattern{Dialect: globDialect, Expr: e})
	}
	f.key = strings.Join(exprs, "|")
}

func (f *file) fact(s repo.Snapshot, u md.Unit, sec string, imports []string) model.Fact {
	text := collapse(u.Text)
	title, body := text, ""
	if len(text) > maxTitle {
		title, body = cut(text, maxTitle)+"…", cut(text, maxBody)
	}
	var headings []string
	for _, h := range u.Headings {
		if sl := md.Slug(h); sl != "" {
			headings = append(headings, sl)
		}
	}
	var extra map[string]string
	if f.extra != nil {
		extra = map[string]string{}
		for k, v := range f.extra {
			extra[k] = v
		}
	}
	return model.Fact{
		ID:        model.NewID(model.Convention, f.key, normalize(text)),
		Kind:      model.Convention,
		Extractor: name,
		Title:     title,
		Body:      body,
		Scope:     model.Scope{Patterns: slices.Clone(f.scope.Patterns)},
		Sources:   []model.Source{extract.Source(s, f.path, u.Start, u.End)},
		Trust:     model.Stated,
		Status:    model.Active,
		Severity:  severity(text),
		Attrs: model.Attrs{
			Convention: &model.ConventionAttrs{Files: []string{f.path}, Imports: slices.Clone(imports), Always: f.always, Section: sec,
				Process: severity(text) != model.Must && process(u.Headings)},
			Extra: extra,
		},
		Anchor: model.Anchor{Path: f.path, Headings: headings, Tokens: md.Tokens(text)},
	}
}

var (
	directiveRe = regexp.MustCompile(`(?i)\b(must|never|always|should|avoid|prefer|use|run|keep|do not|don['’]t|ensure|only)\b`)
	mustUpperRe = regexp.MustCompile(`\b(MUST|ALWAYS|DO NOT)\b`)
	mustAnyRe   = regexp.MustCompile(`(?i)\b(never|do not|don['’]t)\b`)
	linkOnlyRe  = regexp.MustCompile(`^(!?\[[^\]]*\]\([^)]*\)|<[a-zA-Z][a-zA-Z0-9+.-]*:[^>\s]*>|https?://\S+)[.,;:]?$`)
	codeSpanRe  = regexp.MustCompile("`+[^`]*`+")
	spaceRe     = regexp.MustCompile(`\s+`)
	processRe   = regexp.MustCompile(`(?i)\b(releas(e|es|ing)|publish(ing)?|deploy(ing|ment|ments)?|triag(e|ing)|governance|maintainers?|maintaining|roles?|community|(getting|asking for) (help|support)|licens(e|es|ing)|cla|sponsor(s|ship)?|funding|set ?up|setting up|install(ing|ation)?|prerequisites|(development|dev|local) environment|getting started|benchmark(s|ing)?|profiling|debugging|backport(s|ing)?)\b`)
)

// process reports whether any of the headings names a process rather than
// the code.
func process(headings []string) bool {
	for _, h := range headings {
		if processRe.MatchString(h) {
			return true
		}
	}
	return false
}

// isRule reports whether units[i] is a rule.
func isRule(units []md.Unit, i int) bool {
	u := units[i]
	text := collapse(u.Text)
	switch {
	case u.Kind != md.Item && u.Kind != md.Para,
		len(text) < 3,
		strings.HasPrefix(text, "|"),
		linkOnlyRe.MatchString(text),
		importOnly(text):
		return false
	case u.Kind == md.Para && !directiveRe.MatchString(text):
		return false
	case u.Kind == md.Item && strings.HasSuffix(text, ":") && i+1 < len(units):
		next := units[i+1]
		if next.Kind == md.Item && next.Level > u.Level {
			return false
		}
	}
	return true
}

const maxSection = 80

// section returns the context a rule needs to be read on its own, or "".
// A list item takes the line that introduces it: the nearest enclosing item
// ending in ":", else a paragraph ending in ":" right before its list. A
// paragraph, or an item with no such line, takes the nearest heading of
// level 2 or deeper; the nearest preceding heading is always the innermost
// enclosing one.
func section(units []md.Unit, i int) string {
	u := units[i]
	if u.Kind != md.Para && u.Kind != md.Item {
		return ""
	}
	j := i - 1
	if u.Kind == md.Item {
		level := u.Level
		for ; j >= 0 && units[j].Kind == md.Item; j-- {
			if units[j].Level >= level {
				continue
			}
			level = units[j].Level
			if t := collapse(units[j].Text); strings.HasSuffix(t, ":") {
				return label(t)
			}
		}
		if j >= 0 && units[j].Kind == md.Para {
			if t := collapse(units[j].Text); strings.HasSuffix(t, ":") {
				return label(t)
			}
		}
	}
	for ; j >= 0; j-- {
		if units[j].Kind != md.Heading {
			continue
		}
		if units[j].Level < 2 {
			return ""
		}
		return label(collapse(units[j].Text))
	}
	return ""
}

// label trims a trailing ":" and cuts the text at maxSection bytes plus "…".
func label(t string) string {
	t = strings.TrimRight(t, ":")
	if len(t) > maxSection {
		t = cut(t, maxSection) + "…"
	}
	return t
}

func severity(text string) model.Severity {
	if mustUpperRe.MatchString(text) || mustAnyRe.MatchString(text) {
		return model.Must
	}
	return ""
}

func collapse(s string) string { return strings.TrimSpace(spaceRe.ReplaceAllString(s, " ")) }

func normalize(text string) string {
	return strings.TrimSpace(strings.TrimRight(strings.ToLower(collapse(text)), ".;:"))
}

// cut returns at most n bytes of s, ending on a rune boundary.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// importTarget returns the path of an "@path.md" word, or "".
func importTarget(word string) string {
	word = strings.TrimLeft(word, "(")
	word = strings.TrimRight(word, ").,;:!?")
	if !strings.HasPrefix(word, "@") || !strings.HasSuffix(word, ".md") || len(word) <= len("@.md") {
		return ""
	}
	return word[1:]
}

// importOnly reports whether every word of text is an @import.
func importOnly(text string) bool {
	words := strings.Fields(text)
	if len(words) == 0 {
		return false
	}
	for _, w := range words {
		if importTarget(w) == "" {
			return false
		}
	}
	return true
}

type importRef struct {
	target string // as written
	line   int
}

// importsOf lists the @imports in a document's non-code units, with the
// line each one is on.
func importsOf(doc md.Doc, src []string) []importRef {
	var out []importRef
	for _, u := range doc.Units {
		if u.Kind == md.Code {
			continue
		}
		for _, w := range strings.Fields(codeSpanRe.ReplaceAllString(u.Text, " ")) {
			t := importTarget(w)
			if t == "" {
				continue
			}
			line := u.Start
			for l := u.Start; l <= u.End && l-1 < len(src); l++ {
				if l >= 1 && strings.Contains(src[l-1], "@"+t) {
					line = l
					break
				}
			}
			out = append(out, importRef{target: t, line: line})
		}
	}
	return out
}

// resolve turns an import written in file from into a repo path; ok is false
// for home-relative, absolute or out-of-repo targets.
func resolve(from, target string) (string, bool) {
	if strings.HasPrefix(target, "~") || strings.HasPrefix(target, "/") {
		return "", false
	}
	p := path.Clean(path.Join(path.Dir(from), target))
	if p == ".." || strings.HasPrefix(p, "../") {
		return "", false
	}
	return p, true
}

// resolveImports follows @imports from every CLAUDE.md and returns, for each
// file reached from a root CLAUDE.md (CLAUDE.md or .claude/CLAUDE.md), the
// sorted root files that import it. Imports of files missing from the
// snapshot become warnings.
func resolveImports(files map[string]*file, s repo.Snapshot, out extract.Emitter) map[string][]string {
	var roots []string
	for p := range files {
		if path.Base(p) == "CLAUDE.md" {
			roots = append(roots, p)
		}
	}
	slices.Sort(roots)
	warned := map[string]bool{}
	importedBy := map[string][]string{}
	for _, root := range roots {
		isRoot := root == "CLAUDE.md" || root == ".claude/CLAUDE.md"
		seen := map[string]bool{root: true}
		frontier := []string{root}
		for depth := 1; depth <= maxDepth && len(frontier) > 0; depth++ {
			var next []string
			for _, from := range frontier {
				f := files[from]
				if f == nil {
					continue
				}
				for _, ref := range importsOf(f.doc, f.lines) {
					p, ok := resolve(from, ref.target)
					if !ok {
						continue
					}
					if !s.Has(p) {
						k := from + "\x00" + ref.target
						if !warned[k] {
							warned[k] = true
							out.Warn(model.Warning{Path: from, Line: ref.line, Extractor: name, Message: "@import " + ref.target + " not indexed"})
						}
						continue
					}
					if seen[p] || files[p] == nil {
						continue
					}
					seen[p] = true
					next = append(next, p)
					if isRoot {
						importedBy[p] = append(importedBy[p], root)
					}
				}
			}
			frontier = next
		}
	}
	for p := range importedBy {
		slices.Sort(importedBy[p])
	}
	return importedBy
}
