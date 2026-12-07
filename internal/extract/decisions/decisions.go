// Package decisions extracts architecture decision records (ADRs).
//
// Inputs are "<dir>/*.md" for each default ADR directory (doc/adr, docs/adr,
// docs/decisions, docs/architecture/decisions, docs/architecture/adr, adr,
// decisions, architecture/decisions) and each config ADRDirs entry (a
// trailing slash is dropped; "." is the repository root). Subdirectories
// are not read.
//
// A file is an ADR when its name starts with a number ("0007-title.md",
// "12-title.md", "adr-0007-title.md", "ADR-0007-title.md") or with a date
// as log4brains writes it ("20240115-title.md", "2024-01-15-title.md").
// README, index and template files ("template*.md", "*-template.md") are
// skipped.
//
// Formats understood: Nygard / adr-tools ("# 1. Title", a "Date:" line, a
// "## Status" section whose first paragraph is the status and whose
// "Superseded by" / "Supersedes" paragraphs name other ADRs; "Amended by" /
// "Amends" are ignored), MADR 4 (front matter status, date), MADR 2/3
// ("* Status:" / "* Date:" list items or plain "Status:" lines before the
// first section), and log4brains (front matter date, "- Status:" lines).
// A "## Date" section is also read.
//
// One fact per ADR:
//
//   - Kind decision, Extractor "decisions", Trust stated, Scope repo-wide
//     (the link stage narrows it).
//   - ID: model.NewID(model.Decision, dir, number), or dir + md.Slug(title)
//     when the file has no number (date-named) or repeats a number already
//     used in the directory.
//   - Title: the H1 without an "N." / "ADR-N:" prefix (else front matter
//     title, else the first heading, else the file name, with a warning).
//   - Body: the "Decision" or "Decision Outcome" section (its own units, not
//     subsections, joined with newlines; when it has no text of its own, its
//     subsections with their headings), else the first paragraph after the
//     title outside Status and Date; sanitized, at most 4096 bytes.
//   - Attrs.Decision.Mentions: path-like words with a "/" from the whole ADR
//     outside code blocks (extract.PathCandidates, cleaned with extract.CleanPath),
//     deduplicated, sorted, at most 64. The link stage keeps those that exist.
//   - Date: YYYY-MM-DD from front matter, a "Date:" line or list item, a
//     "## Date" section, or a date-named file.
//   - Status: accepted/approved/done/decided → active; proposed/draft/
//     open/in review → proposed; superseded (or any "superseded by") →
//     superseded; deprecated/rejected/obsolete → deprecated; else active.
//   - Attrs.Decision: Number (4 digits, "" when date-named), Supersedes and
//     SupersededBy (target numbers; for a date-named target in the same
//     directory, its file name without ".md"). Supersession is cross-filled
//     inside a directory: when only the old ADR says "Superseded by", the
//     new one gets Supersedes, and when only the new one says "Supersedes",
//     the old one gets SupersededBy and, if the new one is active, the
//     superseded status.
//   - Attrs.Extra "paths" / "components": front matter lists, comma-joined.
//   - Sources: the whole file; Anchor: path and title tokens.
//
// Each supersession between two ADRs that both exist also yields an edge
// {supersedes, newer, older, Fact: newer}. Malformed files produce warnings,
// never errors.
package decisions

import (
	"context"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/md"
	"github.com/ravistakumar/charthouse/internal/model"
)

// Name is the extractor's name.
const Name = "decisions"

// DefaultDirs are the directories searched for ADRs without configuration.
var DefaultDirs = []string{
	"doc/adr", "docs/adr", "docs/decisions", "docs/architecture/decisions",
	"docs/architecture/adr", "adr", "decisions", "architecture/decisions",
}

const maxBody = 4096

// maxMentions caps the paths kept from one ADR's text for the link stage.
const maxMentions = 64

// cleanMentions keeps the path-like tokens of an ADR that have a "/" (not
// its own file; a bare word like `http` is more often a package name),
// cleaned, deduplicated, sorted and capped.
func cleanMentions(raw []string, self string) []string {
	var out []string
	for _, r := range raw {
		if c, ok := extract.CleanPath(md.Sanitize(r)); ok && strings.Contains(c, "/") && c != self && len(c) <= 200 {
			out = append(out, c)
		}
	}
	out = model.SortedSet(out)
	if len(out) > maxMentions {
		out = out[:maxMentions]
	}
	return out
}

type extractor struct{}

// New returns the decisions extractor.
func New() extract.Extractor { return extractor{} }

func (extractor) Name() string         { return Name }
func (extractor) Version() int         { return 2 }
func (extractor) Phase() extract.Phase { return extract.PhaseKnowledge }
func (extractor) UsesHistory() bool    { return false }

func (extractor) Inputs(cfg config.Config) []string {
	var out []string
	for _, d := range dirs(cfg) {
		if d == "" {
			out = append(out, "*.md")
		} else {
			out = append(out, d+"/*.md")
		}
	}
	return out
}

// dirs returns the ADR directories, cleaned and deduplicated, "" for the root.
func dirs(cfg config.Config) []string {
	var out []string
	for _, d := range append(slices.Clone(DefaultDirs), cfg.ADRDirs...) {
		d = strings.TrimRight(strings.TrimPrefix(d, "./"), "/")
		if d == "." {
			d = ""
		}
		if !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// adr is one parsed decision record.
type adr struct {
	path, dir, base, stem string
	number                string // "0007", or "" when date-named
	fileDate              string
	title                 string
	body                  string
	mentions              []string
	date                  string
	status                model.Status
	extra                 map[string]string
	lines                 int
	supersedes            []ref
	supersededBy          []ref
	id                    string
}

// ref names another ADR: a link target's file name and/or a number.
type ref struct {
	file string
	num  string
}

func (extractor) Extract(ctx context.Context, in extract.Input, out extract.Emitter) error {
	dirSet := map[string]bool{}
	for _, d := range dirs(in.Config) {
		dirSet[d] = true
	}
	warn := func(p, msg string) {
		out.Warn(model.Warning{Path: p, Extractor: Name, Message: msg})
	}
	byDir := map[string][]*adr{}
	var order []string
	for _, p := range in.Snapshot.Files() {
		if err := ctx.Err(); err != nil {
			return err
		}
		dir := path.Dir(p)
		if dir == "." {
			dir = ""
		}
		if !dirSet[dir] || !strings.HasSuffix(p, ".md") {
			continue
		}
		base := path.Base(p)
		stem := strings.TrimSuffix(base, ".md")
		num, fileDate, ok := parseName(stem)
		if !ok {
			continue
		}
		data, err := in.Snapshot.ReadFile(p)
		if err != nil {
			warn(p, "cannot read ADR: "+err.Error())
			continue
		}
		a := parse(p, dir, base, stem, num, fileDate, data, warn)
		if a == nil {
			continue
		}
		if _, seen := byDir[dir]; !seen {
			order = append(order, dir)
		}
		byDir[dir] = append(byDir[dir], a)
	}
	slices.Sort(order)
	for _, dir := range order {
		emitDir(byDir[dir], dir, in, out, warn)
	}
	return nil
}

var (
	numName  = regexp.MustCompile(`^(?:(?i:adr)[-_ ]?)?(\d+)(?:[-_. ](.*))?$`)
	dateName = regexp.MustCompile(`^(\d{4})-?(\d{2})-?(\d{2})(?:[-_ ](.*))?$`)
)

// parseName reads an ADR file name stem. It returns the 4-digit number (""
// for date-named files), the date for date-named files, and whether the
// file is an ADR at all.
func parseName(stem string) (num, date string, ok bool) {
	low := strings.ToLower(stem)
	if low == "readme" || low == "index" || strings.HasPrefix(low, "template") {
		return "", "", false
	}
	if m := dateName.FindStringSubmatch(stem); m != nil && (len(m[1])+len(m[2])+len(m[3]) == 8) {
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		d, _ := strconv.Atoi(m[3])
		if y >= 1970 && y <= 2999 && mo >= 1 && mo <= 12 && d >= 1 && d <= 31 {
			if isTemplate(m[4]) {
				return "", "", false
			}
			return "", m[1] + "-" + m[2] + "-" + m[3], true
		}
	}
	m := numName.FindStringSubmatch(stem)
	if m == nil || isTemplate(m[2]) {
		return "", "", false
	}
	return pad(m[1]), "", true
}

func isTemplate(rest string) bool {
	return strings.HasPrefix(strings.ToLower(rest), "template")
}

// pad zero-pads a number to 4 digits, dropping extra leading zeros.
func pad(digits string) string {
	d := strings.TrimLeft(digits, "0")
	for len(d) < 4 {
		d = "0" + d
	}
	return d
}

var (
	kvLine     = regexp.MustCompile(`(?i)^\s*(?:[-*+]\s+)?[*_]{0,2}(status|date)\s*(?::[*_]{0,2}|[*_]{0,2}:)\s*(.*?)\s*$`)
	titleNum   = regexp.MustCompile(`^(?:(?i:adr)[-\s_#]*\d+\s*(?:[:.)\-–—]\s*|\s+)|\d+\s*[.)]\s+|\d+\s*[:\-–—]\s+)`)
	isoDate    = regexp.MustCompile(`\b(\d{4})[-/.](\d{1,2})[-/.](\d{1,2})\b`)
	headingNum = regexp.MustCompile(`^\d+(?:\.\d+)*[.)]?\s+`)
)

// parse reads one ADR, or returns nil after a warning when it is unusable.
func parse(p, dir, base, stem, num, fileDate string, data []byte, warn func(string, string)) *adr {
	if strings.IndexByte(string(data), 0) >= 0 {
		warn(p, "ADR is not a text file")
		return nil
	}
	src := md.Normalize(data)
	if !utf8.Valid(src) {
		src = []byte(strings.ToValidUTF8(string(src), "\uFFFD"))
	}
	if strings.TrimSpace(string(src)) == "" {
		warn(p, "empty ADR")
		return nil
	}
	doc := md.Parse(src)
	lines := strings.Split(string(src), "\n")
	nLines := len(lines)
	if strings.HasSuffix(string(src), "\n") {
		nLines--
	}
	a := &adr{path: p, dir: dir, base: base, stem: stem, number: num, fileDate: fileDate, lines: nLines, status: model.Active}

	// Front matter.
	fmStatus := md.FrontString(doc.Front, "status")
	fmDate := md.FrontString(doc.Front, "date")
	for _, k := range []string{"paths", "components"} {
		if v := cleanRefs(md.FrontStrings(doc.Front, k)); len(v) > 0 {
			if a.extra == nil {
				a.extra = map[string]string{}
			}
			a.extra[k] = strings.Join(v, ",")
		}
	}
	for _, k := range []string{"superseded-by", "superseded_by"} {
		for _, v := range md.FrontStrings(doc.Front, k) {
			a.supersededBy = append(a.supersededBy, refsIn(v)...)
		}
	}
	for _, v := range md.FrontStrings(doc.Front, "supersedes") {
		a.supersedes = append(a.supersedes, refsIn(v)...)
	}

	// Walk the units once.
	var (
		titleIdx    = -1
		firstHead   = -1
		section     string // normalised heading of the current section; "" before any
		kvStatus    string
		kvDate      string
		secStatus   string
		secDate     string
		statusTexts []string
		decision    []string
		inDecision  bool // inside the first non-empty decision section
		decisionEnd bool
		decLevel    int      // heading level of the decision section
		sub         []string // its subsections, when it has no text of its own
		inSub       bool
		fallback    string
		mentions    []string
	)
	for i, u := range doc.Units {
		if u.Kind == md.Heading {
			if firstHead < 0 {
				firstHead = i
			}
			if u.Level == 1 && titleIdx < 0 {
				titleIdx = i
				section = ""
				continue
			}
			section = normHeading(u.Text)
			if (inDecision || inSub) && u.Level > decLevel {
				// A subsection of the decision: used only when the section
				// has no text of its own (the outcome is all subsections).
				inDecision = false
				if len(decision) > 0 {
					decisionEnd = true
				} else {
					inSub = true
					sub = append(sub, u.Text)
				}
				continue
			}
			if (inDecision && len(decision) > 0) || (inSub && len(sub) > 0) {
				decisionEnd = true
			}
			inSub = false
			inDecision = !decisionEnd && (section == "decision" || section == "decision outcome")
			if inDecision {
				decLevel = u.Level
			}
			continue
		}
		if u.Kind != md.Code {
			mentions = append(mentions, extract.PathCandidates(u.Text)...)
		}
		kv := false
		if section == "" && u.Kind != md.Code {
			for l := u.Start; l <= u.End && l <= len(lines); l++ {
				m := kvLine.FindStringSubmatch(lines[l-1])
				if m == nil {
					continue
				}
				kv = true
				switch strings.ToLower(m[1]) {
				case "status":
					if kvStatus == "" {
						kvStatus = m[2]
					}
				case "date":
					if kvDate == "" {
						kvDate = m[2]
					}
				}
			}
		}
		switch section {
		case "status":
			if u.Kind == md.Code {
				break
			}
			t := u.Text
			if m := kvLine.FindStringSubmatch(t); m != nil && strings.EqualFold(m[1], "status") {
				t = m[2]
			}
			if secStatus == "" {
				secStatus = t
			}
			statusTexts = append(statusTexts, t)
			continue
		case "date":
			if secDate == "" {
				secDate = u.Text
			}
			continue
		}
		if inDecision {
			decision = append(decision, u.Text)
			continue
		}
		if inSub {
			sub = append(sub, u.Text)
			continue
		}
		if fallback == "" && u.Kind == md.Para && !kv {
			fallback = u.Text
		}
	}

	// Title.
	switch {
	case titleIdx >= 0:
		a.title = doc.Units[titleIdx].Text
	case md.FrontString(doc.Front, "title") != "":
		a.title = md.FrontString(doc.Front, "title")
	case firstHead >= 0:
		a.title = doc.Units[firstHead].Text
	default:
		a.title = titleFromName(stem)
		warn(p, "ADR has no title; using the file name")
	}
	a.title = strings.TrimSpace(md.Sanitize(stripTitleNum(a.title)))
	if a.title == "" {
		a.title = titleFromName(stem)
	}

	// Body.
	body := strings.Join(decision, "\n")
	if strings.TrimSpace(body) == "" && len(sub) > 0 {
		body = strings.Join(sub, "\n")
	}
	if strings.TrimSpace(body) == "" {
		body = fallback
	}
	a.mentions = cleanMentions(mentions, p)
	a.body = capBody(md.Sanitize(body))

	// Date.
	rawDate := firstNonEmpty(fmDate, kvDate, secDate)
	if rawDate != "" {
		if d, ok := normDate(rawDate); ok {
			a.date = d
		} else {
			warn(p, "ADR date "+strconv.Quote(rawDate)+" is not YYYY-MM-DD")
		}
	}
	if a.date == "" && rawDate == "" {
		a.date = fileDate
	}

	// Status and supersession.
	statusLine := firstNonEmpty(fmStatus, secStatus, kvStatus)
	a.status = mapStatus(statusLine)
	texts := append([]string{fmStatus, kvStatus}, statusTexts...)
	for _, t := range texts {
		by, sup := relations(t)
		a.supersededBy = append(a.supersededBy, by...)
		a.supersedes = append(a.supersedes, sup...)
	}
	if len(a.supersededBy) > 0 {
		a.status = model.Superseded
	}
	return a
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func normHeading(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = headingNum.ReplaceAllString(s, "")
	return strings.TrimSpace(strings.TrimRight(s, ": "))
}

func stripTitleNum(t string) string {
	t = strings.TrimSpace(t)
	if loc := titleNum.FindStringIndex(t); loc != nil && loc[1] < len(t) {
		return t[loc[1]:]
	}
	return t
}

func titleFromName(stem string) string {
	rest := stem
	if m := dateName.FindStringSubmatch(stem); m != nil && m[4] != "" {
		rest = m[4]
	} else if m := numName.FindStringSubmatch(stem); m != nil && m[2] != "" {
		rest = m[2]
	}
	rest = strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(rest))
	if rest == "" {
		return stem
	}
	r, n := utf8.DecodeRuneInString(rest)
	return string(unicode.ToUpper(r)) + rest[n:]
}

// capBody cuts s to maxBody bytes on a rune boundary, ending with "…".
func capBody(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxBody {
		return s
	}
	const ell = "…"
	cut := maxBody - len(ell)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + ell
}

func normDate(s string) (string, bool) {
	m := isoDate.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	mo, _ := strconv.Atoi(m[2])
	d, _ := strconv.Atoi(m[3])
	if mo < 1 || mo > 12 || d < 1 || d > 31 {
		return "", false
	}
	return m[1] + "-" + two(mo) + "-" + two(d), true
}

func two(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

var statusWords = []struct {
	prefix string
	status model.Status
}{
	{"superseded", model.Superseded},
	{"accepted", model.Active}, {"approved", model.Active}, {"done", model.Active}, {"decided", model.Active}, {"active", model.Active},
	{"proposed", model.Proposed}, {"draft", model.Proposed}, {"open", model.Proposed}, {"in review", model.Proposed}, {"under review", model.Proposed},
	{"deprecated", model.Deprecated}, {"rejected", model.Deprecated}, {"obsolete", model.Deprecated}, {"withdrawn", model.Deprecated},
}

// mapStatus maps a status text to a Status; unknown text is active.
func mapStatus(s string) model.Status {
	s = strings.ToLower(strings.TrimLeft(s, "*_`[( \t\"'"))
	if strings.Contains(s, "superseded by") {
		return model.Superseded
	}
	for _, w := range statusWords {
		if strings.HasPrefix(s, w.prefix) {
			return w.status
		}
	}
	return model.Active
}

var (
	relPhrase = regexp.MustCompile(`(?i)\b(superseded[\s-]+by|supersedes|amended[\s-]+by|amends)\b`)
	mdLink    = regexp.MustCompile(`\[([^\]]*)\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"]*")?\s*\)`)
	adrRef    = regexp.MustCompile(`(?i)\badr[-\s_#]*(\d+)\b`)
	hashRef   = regexp.MustCompile(`#(\d+)\b`)
	leadNum   = regexp.MustCompile(`^[\s:\-–—\[]*(\d+)\b`)
)

// relations returns the ADRs a status text says supersede it and those it
// supersedes. Amendments are ignored.
func relations(text string) (by, sup []ref) {
	locs := relPhrase.FindAllStringSubmatchIndex(text, -1)
	for i, loc := range locs {
		end := len(text)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		phrase := strings.ToLower(text[loc[2]:loc[3]])
		refs := refsIn(text[loc[1]:end])
		switch {
		case strings.HasPrefix(phrase, "superseded"):
			by = append(by, refs...)
		case phrase == "supersedes":
			sup = append(sup, refs...)
		}
	}
	return by, sup
}

// refsIn finds the ADRs a clause names: link targets first, else "ADR-N",
// else "#N", else a leading number.
func refsIn(s string) []ref {
	var out []ref
	for _, m := range mdLink.FindAllStringSubmatch(s, -1) {
		target := m[2]
		if i := strings.IndexAny(target, "#?"); i >= 0 {
			target = target[:i]
		}
		base := path.Base(target)
		r := ref{file: base}
		if num, _, ok := parseName(strings.TrimSuffix(base, ".md")); ok && num != "" {
			r.num = num
		} else if n := leadNum.FindStringSubmatch(m[1]); n != nil && !strings.HasSuffix(base, ".md") {
			r.num = pad(n[1])
		} else if n := adrRef.FindStringSubmatch(m[1]); n != nil && !strings.HasSuffix(base, ".md") {
			r.num = pad(n[1])
		}
		if r.file == "." || r.file == "/" {
			r.file = ""
		}
		if r.file != "" || r.num != "" {
			out = append(out, r)
		}
	}
	if len(out) > 0 {
		return out
	}
	for _, re := range []*regexp.Regexp{adrRef, hashRef} {
		for _, m := range re.FindAllStringSubmatch(s, -1) {
			out = append(out, ref{num: pad(m[1])})
		}
		if len(out) > 0 {
			return out
		}
	}
	if m := leadNum.FindStringSubmatch(s); m != nil {
		out = append(out, ref{num: pad(m[1])})
	}
	return out
}

// emitDir assigns IDs, resolves and cross-fills supersession within one
// directory, and emits facts and edges.
func emitDir(adrs []*adr, dir string, in extract.Input, out extract.Emitter, warn func(string, string)) {
	byFile := map[string]*adr{}
	byNum := map[string]*adr{}
	ids := map[string]bool{}
	for _, a := range adrs {
		byFile[a.base] = a
		key := a.number
		if key != "" {
			if prev, dup := byNum[key]; dup {
				warn(a.path, "ADR number "+key+" is also used by "+prev.path+"; keyed by title")
				key = ""
			} else {
				byNum[key] = a
			}
		}
		if key == "" {
			key = md.Slug(a.title)
		}
		a.id = model.NewID(model.Decision, dir, key)
		if ids[a.id] {
			a.id = model.NewID(model.Decision, dir, a.stem)
		}
		ids[a.id] = true
	}
	resolve := func(r ref) *adr {
		if r.file != "" {
			if t, ok := byFile[r.file]; ok {
				return t
			}
			if !strings.HasSuffix(r.file, ".md") {
				if t, ok := byFile[r.file+".md"]; ok {
					return t
				}
			}
		}
		if r.num != "" {
			return byNum[r.num]
		}
		return nil
	}
	label := func(t *adr, r ref) string {
		switch {
		case t != nil && t.number != "":
			return t.number
		case t != nil:
			return t.stem
		default:
			return r.num
		}
	}

	type pair struct{ newer, older *adr }
	var pairs []pair
	sup := map[*adr][]string{}
	supBy := map[*adr][]string{}
	for _, a := range adrs {
		for _, r := range a.supersededBy {
			t := resolve(r)
			if t == a {
				continue
			}
			if l := label(t, r); l != "" {
				supBy[a] = append(supBy[a], l)
			}
			if t != nil {
				sup[t] = append(sup[t], label(a, ref{}))
				pairs = append(pairs, pair{t, a})
			}
		}
		for _, r := range a.supersedes {
			t := resolve(r)
			if t == a {
				continue
			}
			if l := label(t, r); l != "" {
				sup[a] = append(sup[a], l)
			}
			if t != nil {
				supBy[t] = append(supBy[t], label(a, ref{}))
				pairs = append(pairs, pair{a, t})
				if a.status == model.Active || a.status == model.Superseded {
					t.status = model.Superseded
				}
			}
		}
	}

	seen := map[[2]string]bool{}
	for _, a := range adrs {
		f := model.Fact{
			ID:        a.id,
			Kind:      model.Decision,
			Extractor: Name,
			Title:     a.title,
			Body:      a.body,
			Date:      a.date,
			Scope:     model.RepoWide(),
			Sources:   []model.Source{extract.Source(in.Snapshot, a.path, 1, max(a.lines, 1))},
			Trust:     model.Stated,
			Status:    a.status,
			Attrs: model.Attrs{
				Decision: &model.DecisionAttrs{
					Number:       a.number,
					Supersedes:   model.SortedSet(sup[a]),
					SupersededBy: model.SortedSet(supBy[a]),
					Mentions:     a.mentions,
				},
				Extra: a.extra,
			},
			Anchor: model.Anchor{Path: a.path, Tokens: md.Tokens(a.title)},
		}
		out.Fact(f)
	}
	for _, p := range pairs {
		k := [2]string{p.newer.id, p.older.id}
		if seen[k] {
			continue
		}
		seen[k] = true
		out.Edge(model.Edge{Type: model.EdgeSupersedes, From: p.newer.id, To: p.older.id, Fact: p.newer.id})
	}
}

// cleanRefs keeps front-matter path and component references that look
// like one: sanitised, one line, no commas, at most 256 bytes, 50 in all.
// They reach agents verbatim, so free text is dropped.
func cleanRefs(v []string) []string {
	var out []string
	for _, s := range v {
		s = strings.TrimSpace(md.Sanitize(s))
		if s == "" || len(s) > 256 || strings.ContainsAny(s, ",\n\r\t") {
			continue
		}
		out = append(out, s)
		if len(out) == 50 {
			break
		}
	}
	return out
}
