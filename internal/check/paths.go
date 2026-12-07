package check

import (
	"path"
	"regexp"
	"strings"

	"github.com/ravistakumar/charthouse/internal/model"
)

// knownExt are the extensions that make a slash-less word a path.
var knownExt = map[string]bool{
	".go": true, ".ts": true, ".tsx": true, ".js": true, ".jsx": true, ".mjs": true, ".cjs": true,
	".py": true, ".rb": true, ".rs": true, ".java": true, ".kt": true, ".swift": true, ".c": true,
	".h": true, ".cc": true, ".cpp": true, ".hpp": true, ".cs": true, ".php": true, ".scala": true,
	".sql": true, ".md": true, ".mdc": true, ".json": true, ".yaml": true, ".yml": true, ".toml": true,
	".sh": true, ".proto": true, ".graphql": true, ".css": true, ".scss": true, ".html": true,
	".vue": true, ".svelte": true, ".tf": true, ".ex": true, ".exs": true, ".lua": true, ".dart": true,
}

var (
	urlRe    = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://\S*|\bwww\.\S*|\bmailto:\S*`)
	mdLinkRe = regexp.MustCompile(`\[([^\]]*)\]\(([^)\s]*)[^)]*\)`)
	mimeRe   = regexp.MustCompile(`(?i)^(application|text|image|audio|video|multipart|font|model|message)/[a-z0-9][\w.+-]*$`)
	lineRe   = regexp.MustCompile(`(:\d+)+$`)
	splitter = func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', '`', '(', ')', '<', '>', '"', '\'', ',', ';', '|':
			return true
		}
		return false
	}
)

// pathTokens returns the path-looking words of text, cleaned, in order.
func pathTokens(text string) []string {
	text = urlRe.ReplaceAllString(text, " ")
	text = mdLinkRe.ReplaceAllString(text, " $1 $2 ")
	var out []string
	seen := map[string]bool{}
	for _, w := range strings.FieldsFunc(text, splitter) {
		if t, ok := cleanPath(w); ok && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// cleanPath trims punctuation and emphasis from a word and reports whether
// what is left looks like a repository path.
func cleanPath(w string) (string, bool) {
	for _, em := range []string{"**", "__", "*", "_"} {
		if len(w) > 2*len(em) && strings.HasPrefix(w, em) && strings.HasSuffix(w, em) {
			w = w[len(em) : len(w)-len(em)]
			break
		}
	}
	w = strings.TrimRight(w, ".,:;!?")
	if i := strings.IndexByte(w, '#'); i >= 0 {
		w = w[:i]
	}
	w = lineRe.ReplaceAllString(w, "")
	w = strings.TrimPrefix(w, "./")
	w = strings.TrimPrefix(w, "/")
	if w == "" || len(w) > 200 || strings.HasPrefix(w, "/") {
		return "", false
	}
	switch w[0] {
	case '@', '~', '$', '-', '+', '=', '%', '&':
		return "", false
	}
	if strings.Contains(w, "..") || strings.Contains(w, "//") || strings.ContainsAny(w, "*?{}[]$<>=%\\^!&:") {
		return "", false
	}
	if mimeRe.MatchString(w) {
		return "", false
	}
	if strings.Contains(w, "/") {
		// A host path (example.com/x, github.com/org/repo) is not a repo path.
		if first, _, _ := strings.Cut(w, "/"); strings.Contains(first, ".") && !strings.HasPrefix(first, ".") {
			return "", false
		}
		return w, true
	}
	if knownExt[strings.ToLower(path.Ext(w))] && len(w) > len(path.Ext(w)) {
		return w, true
	}
	return "", false
}

// deadPathText is the text of f that dead_path reads, or "".
func deadPathText(f *model.Fact) string {
	if f.Trust != model.Stated {
		return ""
	}
	switch f.Kind {
	case model.Convention:
		return conventionText(f)
	case model.Decision:
		if f.Status == model.Active || f.Status == model.Proposed {
			return f.Title + "\n" + f.Body
		}
	case model.Incident:
		if f.Attrs.Incident != nil {
			return f.Attrs.Incident.Lesson
		}
	}
	return ""
}

func (e *env) deadPaths(f *model.Fact) []model.Check {
	text := deadPathText(f)
	if text == "" {
		return nil
	}
	dirs := sourceDirs(f)
	var out []model.Check
	for _, tok := range pathTokens(text) {
		forms := []string{tok}
		for _, d := range dirs {
			if d != "" {
				forms = append(forms, join(d, tok))
			}
		}
		alive := false
		for _, p := range forms {
			if e.present(p) || e.hidden(p) {
				alive = true
				break
			}
		}
		// A path that still exists under another directory may be named
		// relative to it ("kubernetes/controller" for
		// bindings/go/kubernetes/controller): precision first, keep quiet.
		if alive || e.tails[strings.TrimSuffix(tok, "/")] {
			continue
		}
		for _, p := range forms {
			if !e.h.Existed(p) {
				continue
			}
			name := p
			if p == strings.TrimSuffix(tok, "/") || p == tok {
				name = tok
			}
			out = append(out, e.at(f, strings.TrimSuffix(tok, "/"), model.DeadPath, `"`+name+`" is gone`+e.fate(p))...)
			break
		}
	}
	return out
}

// fate says where a path that existed went: "; moved to X in abc1234",
// "; removed in abc1234", or "" when history does not say.
func (e *env) fate(p string) string {
	if to, commit, ok := e.h.RenameTarget(p); ok && e.present(to) {
		s := "; moved to " + to
		if commit != "" {
			s += " in " + short(commit)
		}
		return s
	}
	p = strings.TrimSuffix(p, "/")
	for _, c := range e.h.Commits { // newest first
		for _, r := range c.Removed {
			if r == p || strings.HasPrefix(r, p+"/") {
				return "; removed in " + short(c.SHA)
			}
		}
	}
	return ""
}
