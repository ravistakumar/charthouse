// Package query turns the index into what agents read: briefings for the
// paths they are about to touch, and search results.
//
// A briefing holds only what applies to the given paths, ranks it (must
// rules first, then rules marked "(!)" so a stale rule is not left on a
// later page, then the narrowest scope, ties by source position so output
// is stable), caps each section, fits a token budget, and cites every line.
//
// When more conventions apply than the section has room for, the
// repository-wide ones (scoped to the whole repository) are chosen, not
// listed in file order: only those that match the paths' words or the
// optional task description (store.Relevance), that state an upper-case
// MUST, NEVER, SHALL or REQUIRED rule, or that are marked "(!)", are kept,
// and of those, none about process (model.ConventionAttrs.Process) unless
// marked "(!)". They follow the scoped
// conventions, best match first, and one line counts the rest.
// Lines whose facts carry checks are marked "(!)". Superseded decisions are
// never shown in briefings, nor are repo-wide decisions that no link ties to
// the paths, unless the briefing is for the repository root.
package query

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/store"
)

// Budget limits.
const (
	DefaultTokens = 800
	MinTokens     = 200
	MaxTokens     = 4000
)

// ContextRequest asks for a briefing. Paths must already be normalised.
type ContextRequest struct {
	Paths     []string
	Kinds     []model.Kind
	MaxTokens int
	Offset    int
	// Task optionally describes what the agent is about to do, in its own
	// words. It only helps choose among repository-wide conventions.
	Task string
	Caps config.Caps
	// Native reports whether the client already loads a fact at launch,
	// and from which file. Nil means nothing is skipped.
	Native func(f *model.Fact) (file string, ok bool)
}

// TrustLine ends every briefing.
const TrustLine = "Where a line disagrees with the code, trust the code and say so."

type item struct {
	text    string
	must    bool
	wide    bool    // a convention scoped to the whole repository
	firm    bool    // states an upper-case MUST, NEVER, SHALL or REQUIRED
	process bool    // a rule about process, left to search when choosing
	rel     float64 // match with the paths and task; set only when choosing
	stale   bool    // the fact carries checks: shown "(!)"
	spec    int
	date    string
	src     model.Source
	id      string
	order   int
}

type section struct {
	name  string // plural noun for the paging footer
	one   string // singular, for "1 more …"
	title string
	cap   int
	items []item
	extra []string // lines shown after items, outside the budget
}

func (r ContextRequest) wants(k model.Kind) bool {
	return len(r.Kinds) == 0 || slices.Contains(r.Kinds, k)
}

// Context renders a briefing.
func Context(st *store.Store, req ContextRequest) string {
	if req.MaxTokens == 0 {
		req.MaxTokens = DefaultTokens
	}
	req.MaxTokens = min(max(req.MaxTokens, MinTokens), MaxTokens)
	if req.Caps == (config.Caps{}) {
		req.Caps = config.Default().Caps
	}
	paths := model.SortedSet(req.Paths)
	if len(paths) == 0 {
		paths = []string{""}
	}

	// Facts that apply to any path, with their best specificity.
	best := map[string]int{}
	var facts []*model.Fact
	for _, p := range paths {
		for _, m := range st.Applicable(p) {
			if s, seen := best[m.Fact.ID]; !seen || m.Specificity > s {
				if !seen {
					facts = append(facts, m.Fact)
				}
				best[m.Fact.ID] = m.Specificity
			}
		}
	}
	// Facts linked to the paths without matching their scope.
	for i := range st.Index().Facts {
		f := &st.Index().Facts[i]
		if _, seen := best[f.ID]; seen {
			continue
		}
		if linkedTo(f, paths) {
			facts = append(facts, f)
			best[f.ID] = 2000
		}
	}

	var b strings.Builder
	described := header(&b, st, paths, req)
	headingOnly := b.Len()

	conv := &section{name: "conventions", one: "convention", title: "Conventions", cap: req.Caps.Conventions}
	dec := &section{name: "decisions", one: "decision", title: "Decisions", cap: req.Caps.Decisions}
	dep := &section{name: "dependencies", one: "dependency", title: "Used by / changes with", cap: req.Caps.Dependencies}
	inc := &section{name: "incidents", one: "incident", title: "Incidents", cap: req.Caps.Incidents}
	native := map[string]int{}
	var nativeOrder []string
	depSeen := map[string]bool{}

	for _, f := range facts {
		if !req.wants(f.Kind) {
			continue
		}
		spec := best[f.ID]
		switch f.Kind {
		case model.Convention:
			if f.Status != model.Active {
				continue
			}
			if req.Native != nil && len(f.Checks) == 0 {
				if file, ok := req.Native(f); ok {
					if native[file] == 0 {
						nativeOrder = append(nativeOrder, file)
					}
					native[file]++
					continue
				}
			}
			conv.items = append(conv.items, item{text: convention(f), must: f.Severity == model.Must, stale: len(f.Checks) > 0, spec: spec, src: first(f), id: f.ID,
				wide: repoWide(f.Scope), firm: firmRule.MatchString(sectioned(f)), process: f.Attrs.Convention != nil && f.Attrs.Convention.Process})
		case model.Decision:
			if f.Status == model.Superseded || f.Status == model.Deprecated {
				continue
			}
			// A decision nothing ties to code applies everywhere, so it says
			// nothing about this file: show it only for the repository root.
			if repoWide(f.Scope) && !linkedTo(f, paths) && !slices.Contains(paths, "") {
				continue
			}
			dec.items = append(dec.items, item{text: decision(f), spec: spec, date: f.Date, src: first(f), id: f.ID})
		case model.Dependency:
			for _, line := range dependency(st, f, paths) {
				if depSeen[line.key] {
					continue
				}
				depSeen[line.key] = true
				dep.items = append(dep.items, item{text: line.text, spec: spec, src: first(f), id: f.ID, order: line.order})
			}
		case model.Incident:
			inc.items = append(inc.items, item{text: incident(f, paths), spec: spec, date: f.Date, src: first(f), id: f.ID})
		}
	}
	hidden := chooseRepoWide(st, conv, paths, req)
	slices.SortFunc(conv.items, func(a, b item) int {
		if hidden >= 0 {
			// Choosing: scoped rules first, then the best matches.
			if c := boolCmp(a.wide, b.wide); c != 0 {
				return c
			}
			if a.wide {
				// Matches before the rest; within each, must rules and
				// (!) rules first, as everywhere else, then the best match.
				return cmp.Or(boolCmp(b.rel > 0, a.rel > 0), boolCmp(b.must, a.must), boolCmp(b.stale, a.stale), cmp.Compare(b.rel, a.rel), cmp.Compare(a.src.Path, b.src.Path), cmp.Compare(a.src.Start, b.src.Start), cmp.Compare(a.id, b.id))
			}
		}
		return cmp.Or(boolCmp(b.must, a.must), boolCmp(b.stale, a.stale), cmp.Compare(b.spec, a.spec), cmp.Compare(a.src.Path, b.src.Path), cmp.Compare(a.src.Start, b.src.Start), cmp.Compare(a.id, b.id))
	})
	slices.SortFunc(dec.items, func(a, b item) int {
		return cmp.Or(cmp.Compare(b.spec, a.spec), cmp.Compare(b.date, a.date), cmp.Compare(a.id, b.id))
	})
	slices.SortFunc(dep.items, func(a, b item) int {
		return cmp.Or(cmp.Compare(a.order, b.order), cmp.Compare(a.text, b.text))
	})
	slices.SortFunc(inc.items, func(a, b item) int {
		return cmp.Or(cmp.Compare(b.spec, a.spec), cmp.Compare(b.date, a.date), cmp.Compare(a.id, b.id))
	})
	if len(nativeOrder) > 0 {
		// One line however many files: "5 rules from CLAUDE.md and AGENTS.md …".
		n := 0
		for _, file := range nativeOrder {
			n += native[file]
		}
		files := nativeOrder[0]
		if k := len(nativeOrder); k > 1 {
			files = strings.Join(nativeOrder[:k-1], ", ") + " and " + nativeOrder[k-1]
		}
		noun, verb := "rules", "are"
		if n == 1 {
			noun, verb = "rule", "is"
		}
		conv.extra = append(conv.extra, fmt.Sprintf("- %d %s from %s %s already loaded by your client; not repeated.", n, noun, files, verb))
	}
	if hidden > 0 {
		what := "these paths"
		if strings.TrimSpace(req.Task) != "" {
			what = "these paths or the task"
		}
		noun := "conventions"
		if hidden == 1 {
			noun = "convention"
		}
		conv.extra = append(conv.extra, fmt.Sprintf("- %d other repository-wide %s did not match %s; search finds them by keyword.", hidden, noun, what))
	}

	budget := req.MaxTokens * 4
	full := false
	var footers []string
	shownAny := false
	for _, s := range []*section{conv, dec, dep, inc} {
		items := s.items
		if req.Offset < len(items) {
			items = items[req.Offset:]
		} else {
			items = nil
		}
		if len(items) == 0 && len(s.extra) == 0 {
			continue
		}
		var lines []string
		shown := 0
		// used counts what this section would add, since its lines are
		// written only after the loop.
		used := b.Len() + len("\n"+s.title+"\n")
		for _, l := range s.extra {
			used += len(l) + 1
		}
		for _, it := range items {
			if shown >= s.cap || full {
				break
			}
			if used+len(it.text)+1 > budget {
				full = true
				break
			}
			lines = append(lines, it.text)
			used += len(it.text) + 1
			shown++
		}
		if len(lines) > 0 || len(s.extra) > 0 {
			b.WriteString("\n" + s.title + "\n")
			for _, l := range lines {
				b.WriteString(l + "\n")
			}
			for _, l := range s.extra {
				b.WriteString(l + "\n")
			}
			shownAny = shownAny || len(lines) > 0
		}
		if rest := len(items) - shown; rest > 0 {
			name := s.name
			if rest == 1 {
				name = s.one
			}
			if shown == 0 {
				// The budget ran out before this section: the same offset
				// would show the same thing.
				footers = append(footers, fmt.Sprintf("%d more %s: call again with a larger max_tokens, or with kinds %s.", rest, name, s.one))
			} else {
				footers = append(footers, fmt.Sprintf("%d more %s: call again with offset %d.", rest, name, req.Offset+shown))
			}
		}
	}
	if !shownAny && !described && b.Len() == headingOnly {
		return fmt.Sprintf("No recorded conventions, decisions, owners, dependencies or incidents apply to %s.\n", quoteList(paths))
	}
	b.WriteString("\n")
	for _, f := range footers {
		b.WriteString(f + "\n")
	}
	b.WriteString(TrustLine + "\n")
	return b.String()
}

// firmRule matches an upper-case requirement word, as RFC 2119 writes them.
var firmRule = regexp.MustCompile(`\b(MUST|NEVER|SHALL|REQUIRED)\b`)

// chooseRepoWide keeps, when the conventions do not all fit, only the
// repository-wide ones that match the paths or the task or state a firm
// rule, and sets their rel. It returns how many it dropped, or -1 when
// everything fits and nothing was chosen.
func chooseRepoWide(st *store.Store, s *section, paths []string, req ContextRequest) int {
	var ids []string
	for _, it := range s.items {
		if it.wide {
			ids = append(ids, it.id)
		}
	}
	if len(s.items) <= s.cap || len(ids) == 0 {
		return -1
	}
	rel := st.Relevance(pathWords(paths)+" "+req.Task, ids)
	kept := s.items[:0]
	hidden := 0
	for _, it := range s.items {
		if it.wide {
			it.rel = rel[it.id]
			// A rule marked (!) stays: a stale rule is worth seeing anywhere.
			// A rule about process (releases, setup, triage) is left to
			// search however well its words match.
			if !it.stale && (it.process || it.rel == 0 && !it.firm) {
				hidden++
				continue
			}
		}
		kept = append(kept, it)
	}
	s.items = kept
	return hidden
}

// genericWords are path segments that say nothing about a file's subject.
var genericWords = map[string]bool{
	"src": true, "lib": true, "pkg": true, "internal": true, "cmd": true, "app": true, "main": true,
	"index": true, "mod": true, "init": true, "util": true, "utils": true, "common": true,
}

// pathWords turns paths into query words: their directory and file names
// without extensions or generic segments, plus "test" for test files and
// "documentation" for documents.
func pathWords(paths []string) string {
	var out []string
	for _, p := range paths {
		segs := strings.Split(p, "/")
		for i, seg := range segs {
			if i == len(segs)-1 {
				lower := strings.ToLower(seg)
				switch {
				case strings.Contains(lower, "_test.") || strings.Contains(lower, ".test.") || strings.Contains(lower, ".spec.") || strings.HasPrefix(lower, "test_"):
					out = append(out, "test")
				case strings.HasSuffix(lower, ".md") || strings.HasSuffix(lower, ".rst") || strings.HasSuffix(lower, ".adoc"):
					out = append(out, "documentation")
				}
				if dot := strings.Index(seg, "."); dot > 0 {
					seg = seg[:dot]
				}
			}
			for _, w := range strings.FieldsFunc(seg, func(r rune) bool { return r == '_' || r == '-' || r == '.' }) {
				if !genericWords[strings.ToLower(w)] {
					out = append(out, w)
				}
			}
		}
	}
	return strings.Join(out, " ")
}

func boolCmp(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// header writes the path heading, then each path's component and owners.
// It reports whether any path had either.
func header(b *strings.Builder, st *store.Store, paths []string, req ContextRequest) bool {
	type row struct{ path, text string }
	var rows []row
	for _, p := range paths {
		var parts []string
		if c := st.Component(p); c != nil {
			parts = append(parts, fmt.Sprintf("%s (%s)", c.Name, c.Kind))
		}
		if req.wants(model.Ownership) {
			if owners, srcs := st.Owners(p); len(owners) > 0 {
				cite := ""
				if len(srcs) > 0 {
					cite = " (" + Cite(srcs[0]) + ")"
				}
				parts = append(parts, "owners: "+strings.Join(owners, ", ")+cite)
			}
		}
		if len(parts) > 0 {
			rows = append(rows, row{p, strings.Join(parts, " · ")})
		}
	}
	b.WriteString("# " + strings.Join(displayPaths(paths), ", ") + "\n")
	if len(rows) == 0 {
		return false
	}
	if len(paths) == 1 {
		b.WriteString(rows[0].text + "\n")
		return true
	}
	for _, r := range rows {
		b.WriteString("- " + display(r.path) + ": " + r.text + "\n")
	}
	return true
}

func display(p string) string {
	if p == "" {
		return "(repository root)"
	}
	return p
}

func displayPaths(ps []string) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = display(p)
	}
	return out
}

func quoteList(ps []string) string { return strings.Join(displayPaths(ps), ", ") }

func first(f *model.Fact) model.Source {
	if len(f.Sources) == 0 {
		return model.Source{}
	}
	return f.Sources[0]
}

// Cite formats a source as path:line, path:start-end, path, or a short
// commit for history facts.
func Cite(s model.Source) string {
	switch {
	case s.Path == "" && s.Commit != "":
		return Short(s.Commit)
	case s.Start > 0 && s.End > s.Start:
		return fmt.Sprintf("%s:%d-%d", s.Path, s.Start, s.End)
	case s.Start > 0:
		return fmt.Sprintf("%s:%d", s.Path, s.Start)
	}
	return s.Path
}

// Short abbreviates a commit SHA.
func Short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// cites lists up to two of a fact's sources, then "+N more". A source whose
// lines lie inside an earlier source of the same file adds nothing and is
// left out (a postmortem cites its whole file and then its lesson line).
func cites(f *model.Fact) string {
	var srcs []model.Source
	for _, s := range f.Sources {
		if !slices.ContainsFunc(srcs, func(e model.Source) bool { return within(s, e) }) {
			srcs = append(srcs, s)
		}
	}
	var out []string
	for i, s := range srcs {
		if i == 2 {
			out = append(out, fmt.Sprintf("+%d more", len(srcs)-2))
			break
		}
		out = append(out, Cite(s))
	}
	return strings.Join(out, "; ")
}

// within reports whether s points at lines that e already covers.
func within(s, e model.Source) bool {
	return s.Path != "" && s.Path == e.Path && s.Commit == e.Commit &&
		e.Start <= s.Start && s.End <= e.End && s.Start > 0
}

func convention(f *model.Fact) string {
	if len(f.Checks) > 0 {
		quoted := strings.TrimRight(f.Title, ".;: ")
		return fmt.Sprintf("- (!) %q: %s (%s)", quoted, f.Checks[0].Message, cites(f))
	}
	return fmt.Sprintf("- %s (%s)", sectioned(f), cites(f))
}

// sectioned prefixes a convention's title with its section heading.
func sectioned(f *model.Fact) string {
	if a := f.Attrs.Convention; a != nil && a.Section != "" {
		return a.Section + ": " + f.Title
	}
	return f.Title
}

func repoWide(s model.Scope) bool {
	for _, p := range s.Patterns {
		if p.Dialect != "dir" || p.Base != "" {
			return false
		}
	}
	return len(s.Patterns) > 0
}

func decision(f *model.Fact) string {
	label := ""
	if a := f.Attrs.Decision; a != nil && a.Number != "" {
		label = "ADR-" + a.Number + " "
	}
	status := "accepted"
	if f.Status == model.Proposed {
		status = "proposed"
	}
	date := ""
	if f.Date != "" {
		date = " " + f.Date
	}
	mark := ""
	if len(f.Checks) > 0 {
		mark = "(!) "
		status += "; " + f.Checks[0].Message
	}
	return fmt.Sprintf("- %s%s%s, %s%s (%s)", mark, label, f.Title, status, date, first(f).Path)
}

type depLine struct {
	key   string
	text  string
	order int
}

func dependency(st *store.Store, f *model.Fact, paths []string) []depLine {
	a := f.Attrs.Dependency
	if a == nil {
		return nil
	}
	var out []depLine
	for _, p := range paths {
		if a.Type == "cochange" {
			other := ""
			switch {
			case extract.UnderDir(p, a.From):
				other = a.To
			case extract.UnderDir(p, a.To):
				other = a.From
			default:
				continue
			}
			out = append(out, depLine{key: "co:" + other, order: 2,
				text: fmt.Sprintf("- usually changes with %s/ (%d of %d commits; last %s)", other, a.Count, a.Total, Cite(first(f)))})
			continue
		}
		c := st.Component(p)
		if c == nil {
			continue
		}
		switch {
		case a.To == c.Name:
			out = append(out, depLine{key: "by:" + a.From, order: 0, text: fmt.Sprintf("- used by %s (%s)", a.From, Cite(first(f)))})
		case a.From == c.Name:
			out = append(out, depLine{key: "on:" + a.To, order: 1, text: fmt.Sprintf("- depends on %s (%s)", a.To, Cite(first(f)))})
		}
	}
	return out
}

func incident(f *model.Fact, paths []string) string {
	a := f.Attrs.Incident
	if a == nil {
		a = &model.IncidentAttrs{}
	}
	if a.Revert {
		return fmt.Sprintf("- %s: %s (%s)", f.Date, f.Title, Cite(first(f)))
	}
	var head []string
	for _, s := range []string{a.IncidentID, f.Date, a.Severity} {
		if s != "" {
			head = append(head, s)
		}
	}
	text := "- " + strings.Join(head, ", ")
	if len(head) > 0 {
		text += ": "
	}
	text += strings.TrimRight(f.Title, ".") + "."
	if len(f.Links.Commits) > 0 && touches(f.Links.Changed, paths) {
		text += " This file changed in the fix " + Short(f.Links.Commits[0]) + "."
	}
	src := first(f)
	if a.Lesson != "" {
		text += " Lesson: " + strings.TrimRight(a.Lesson, ".") + "."
		if len(f.Sources) > 1 {
			src = f.Sources[1]
		}
	}
	return text + " (" + Cite(src) + ")"
}

func touches(linked, paths []string) bool {
	for _, l := range linked {
		for _, p := range paths {
			if l == p || extract.UnderDir(l, p) {
				return true
			}
		}
	}
	return false
}

func linkedTo(f *model.Fact, paths []string) bool {
	if f.Kind != model.Decision && f.Kind != model.Incident {
		return false
	}
	return touches(f.Links.Paths, paths)
}
