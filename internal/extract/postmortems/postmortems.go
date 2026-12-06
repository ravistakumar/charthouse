// Package postmortems turns postmortem documents into incident facts.
//
// It reads "<dir>/**/*.md" under the default directories (docs/postmortems,
// docs/post-mortems, docs/incidents, postmortems, post-mortems, incidents)
// and config.PostmortemDirs, skipping README, index and template files. Each
// remaining file becomes one model.Incident fact:
//
//   - Title: the H1 with a leading incident ID and separator removed
//     ("INC-482: Double refunds" -> "Double refunds"); else front matter
//     `title`; else the file name.
//   - IncidentID: the first match of `\b(PREFIX)-?\d+\b` for the configured
//     IncidentPrefixes (case-insensitive, normalised to "PREFIX-N"; CVE in its
//     full "CVE-YYYY-N" form), looked for in front matter `id`/`incident`,
//     then the H1, then the file name. "PM 7" (a space) is not an ID.
//   - Date: front matter `date`, else a "Date: YYYY-MM-DD" line or list item,
//     else a YYYY-MM-DD in the file name.
//   - Severity: front matter `severity`, else the first SEV\d or P\d token in
//     the first 20 lines, upper-cased.
//   - Body: the summary section (heading matching summary, overview, what
//     happened or impact), else the first paragraph, plus "Root cause: " and
//     the first paragraph under a cause heading; sanitised, at most 4 KiB.
//   - Lesson: the first list item (else paragraph) under a heading matching
//     lesson, learn, action item, follow-up, prevent or takeaway.
//
// The ID is NewID(Incident, IncidentID), or NewID(Incident, date, slug(title))
// without one. Scope is repo-wide (the link stage narrows it). Sources are
// the whole file and, when there is a lesson, the lesson's lines. Front
// matter `paths`, `services` and `components` are kept comma-joined in
// Attrs.Extra["paths"]. Unreadable or empty files become warnings.
package postmortems

import (
	"context"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/md"
	"github.com/ravistakumar/charthouse/internal/model"
)

// Name is the extractor's name.
const Name = "postmortems"

// DefaultDirs are the directories searched besides config.PostmortemDirs.
var DefaultDirs = []string{"docs/postmortems", "docs/post-mortems", "docs/incidents", "postmortems", "post-mortems", "incidents"}

const maxBody = 4096

type extractor struct{}

// New returns the postmortems extractor.
func New() extract.Extractor { return extractor{} }

func (extractor) Name() string         { return Name }
func (extractor) Version() int         { return 1 }
func (extractor) Phase() extract.Phase { return extract.PhaseKnowledge }
func (extractor) UsesHistory() bool    { return false }
func (extractor) Inputs(cfg config.Config) []string {
	seen := map[string]bool{}
	var out []string
	for _, d := range append(append([]string(nil), DefaultDirs...), cfg.PostmortemDirs...) {
		d = strings.Trim(d, "/")
		g := "**/*.md"
		if d != "" && d != "." {
			g = d + "/" + g
		}
		if !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}
	return out
}

func (x extractor) Extract(ctx context.Context, in extract.Input, out extract.Emitter) error {
	ids := idMatcher(in.Config.IncidentPrefixes)
	for _, p := range in.Snapshot.Files() {
		if err := ctx.Err(); err != nil {
			return err
		}
		if skipFile(p) {
			continue
		}
		data, err := in.Snapshot.ReadFile(p)
		if err != nil {
			out.Warn(model.Warning{Path: p, Extractor: Name, Message: err.Error()})
			continue
		}
		f, ok := parse(in, p, data, ids)
		if !ok {
			out.Warn(model.Warning{Path: p, Extractor: Name, Message: "empty postmortem skipped"})
			continue
		}
		out.Fact(f)
	}
	return nil
}

func skipFile(p string) bool {
	base := strings.ToLower(strings.TrimSuffix(path.Base(p), path.Ext(p)))
	return base == "readme" || base == "index" || base == "_index" || strings.Contains(base, "template")
}

var (
	summaryRe = regexp.MustCompile(`(?i)summary|overview|what happened|impact`)
	causeRe   = regexp.MustCompile(`(?i)\b(root )?causes?\b`)
	lessonRe  = regexp.MustCompile(`(?i)lesson|learn|action item|follow.?up|prevent|takeaway`)
	dateRe    = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
	dateLine  = regexp.MustCompile(`(?i)^[*_]*date[*_]*\s*:[*_]*\s*(\d{4}-\d{2}-\d{2})`)
	sevRe     = regexp.MustCompile(`(?i)\b(SEV\d|P\d)\b`)
	// sevShape is the only front-matter severity shape kept: it reaches
	// agents verbatim, so anything longer or stranger is dropped.
	sevShape = regexp.MustCompile(`^[A-Z][A-Z0-9-]{0,15}$`)
)

// idMatcher compiles the incident-ID pattern for the configured prefixes,
// or returns nil when there are none.
func idMatcher(prefixes []string) *regexp.Regexp {
	var alts []string
	cve := false
	for _, p := range prefixes {
		p = strings.TrimSpace(p)
		switch {
		case p == "":
		case strings.EqualFold(p, "CVE"):
			cve = true
		default:
			alts = append(alts, regexp.QuoteMeta(p))
		}
	}
	var parts []string
	if cve {
		parts = append(parts, `(CVE)-(\d{4}-\d+)`)
	}
	if len(alts) > 0 {
		parts = append(parts, `(`+strings.Join(alts, "|")+`)-?(\d+)`)
	}
	if len(parts) == 0 {
		return nil
	}
	return regexp.MustCompile(`(?i)\b(?:` + strings.Join(parts, "|") + `)\b`)
}

// findID returns the normalised incident ID in s and the byte range of the
// match, or "" when there is none.
func findID(re *regexp.Regexp, s string) (string, []int) {
	if re == nil {
		return "", nil
	}
	m := re.FindStringSubmatchIndex(s)
	if m == nil {
		return "", nil
	}
	for g := 1; 2*g+1 < len(m); g += 2 {
		if m[2*g] >= 0 {
			return strings.ToUpper(s[m[2*g]:m[2*g+1]]) + "-" + s[m[2*g+2]:m[2*g+3]], m[:2]
		}
	}
	return "", nil
}

var leadSep = regexp.MustCompile(`^[\]\)]?[\s:|.\-–—]*`)

func parse(in extract.Input, p string, data []byte, ids *regexp.Regexp) (model.Fact, bool) {
	norm := md.Normalize(data)
	if strings.TrimSpace(string(norm)) == "" {
		return model.Fact{}, false
	}
	doc := md.Parse(data)
	base := strings.TrimSuffix(path.Base(p), path.Ext(p))

	h1 := ""
	for _, u := range doc.Units {
		if u.Kind == md.Heading && u.Level == 1 {
			h1 = u.Text
			break
		}
	}

	// Incident ID: front matter, then H1, then file name.
	id := ""
	for _, k := range []string{"id", "incident"} {
		if id == "" {
			id, _ = findID(ids, md.FrontString(doc.Front, k))
		}
	}
	title := h1
	if hid, loc := findID(ids, h1); hid != "" {
		if id == "" {
			id = hid
		}
		if strings.TrimLeft(h1[:loc[0]], "[( \t") == "" {
			if t := strings.TrimSpace(leadSep.ReplaceAllString(h1[loc[1]:], "")); t != "" {
				title = t
			}
		}
	}
	if id == "" {
		id, _ = findID(ids, base)
	}
	if strings.TrimSpace(title) == "" {
		title = md.FrontString(doc.Front, "title")
	}
	if strings.TrimSpace(title) == "" {
		title = base
	}
	title = strings.TrimSpace(md.Sanitize(title))

	date := validDate(md.FrontString(doc.Front, "date"))
	if date == "" {
		for _, u := range doc.Units {
			if u.Kind != md.Para && u.Kind != md.Item {
				continue
			}
			if m := dateLine.FindStringSubmatch(u.Text); m != nil {
				if date = validDate(m[1]); date != "" {
					break
				}
			}
		}
	}
	if date == "" {
		date = validDate(dateRe.FindString(base))
	}

	severity := strings.ToUpper(strings.TrimSpace(md.FrontString(doc.Front, "severity")))
	if !sevShape.MatchString(severity) {
		severity = ""
	}
	if severity == "" {
		lines := strings.SplitN(string(norm), "\n", 21)
		if len(lines) > 20 {
			lines = lines[:20]
		}
		severity = strings.ToUpper(sevRe.FindString(strings.Join(lines, "\n")))
	}

	body := ""
	if sec, ok := section(doc.Units, summaryRe); ok {
		var parts []string
		for _, u := range sec {
			if u.Kind == md.Para || u.Kind == md.Item {
				parts = append(parts, u.Text)
			}
		}
		body = strings.Join(parts, "\n")
	}
	if body == "" {
		for _, u := range doc.Units {
			if u.Kind == md.Para {
				body = u.Text
				break
			}
		}
	}
	if sec, ok := section(doc.Units, causeRe); ok {
		for _, u := range sec {
			if u.Kind == md.Para {
				if body != "" {
					body += "\n\n"
				}
				body += "Root cause: " + u.Text
				break
			}
		}
	}
	body = capBytes(strings.TrimSpace(md.Sanitize(body)), maxBody)

	lines := strings.Count(string(norm), "\n")
	if !strings.HasSuffix(string(norm), "\n") {
		lines++
	}
	sources := []model.Source{extract.Source(in.Snapshot, p, 1, lines)}
	lesson := ""
	if sec, ok := section(doc.Units, lessonRe); ok {
		var pick *md.Unit
		for i := range sec {
			if sec[i].Kind == md.Item {
				pick = &sec[i]
				break
			}
		}
		if pick == nil {
			for i := range sec {
				if sec[i].Kind == md.Para {
					pick = &sec[i]
					break
				}
			}
		}
		if pick != nil {
			lesson = capBytes(strings.TrimSpace(md.Sanitize(pick.Text)), maxBody)
			sources = append(sources, extract.Source(in.Snapshot, p, pick.Start, pick.End))
		}
	}

	key := []string{id}
	if id == "" {
		key = []string{date, md.Slug(title)}
	}
	f := model.Fact{
		ID:        model.NewID(model.Incident, key...),
		Kind:      model.Incident,
		Extractor: Name,
		Title:     title,
		Body:      body,
		Date:      date,
		Scope:     model.RepoWide(),
		Sources:   sources,
		Trust:     model.Stated,
		Status:    model.Active,
		Attrs:     model.Attrs{Incident: &model.IncidentAttrs{IncidentID: id, Severity: severity, Lesson: lesson}},
		Anchor:    model.Anchor{Path: p, Tokens: md.Tokens(title)},
	}
	var paths []string
	for _, k := range []string{"paths", "services", "components"} {
		paths = append(paths, md.FrontStrings(doc.Front, k)...)
	}
	if len(paths) > 0 {
		f.Attrs.Extra = map[string]string{"paths": strings.Join(paths, ",")}
	}
	return f, true
}

// section returns the units under the first heading (below the H1) whose
// text matches re, up to the next heading of the same or a higher level.
func section(units []md.Unit, re *regexp.Regexp) ([]md.Unit, bool) {
	for i, u := range units {
		if u.Kind != md.Heading || u.Level == 1 || !re.MatchString(u.Text) {
			continue
		}
		j := i + 1
		for j < len(units) && !(units[j].Kind == md.Heading && units[j].Level <= u.Level) {
			j++
		}
		return units[i+1 : j], true
	}
	return nil, false
}

func validDate(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 10 {
		return ""
	}
	if _, err := time.Parse("2006-01-02", s[:10]); err != nil {
		return ""
	}
	return s[:10]
}

// capBytes cuts s to at most n bytes on a rune boundary.
func capBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && cut < len(s) && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut]
}
