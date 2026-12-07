package extract

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	backticked = regexp.MustCompile("`([^`\n]+)`")
	lineSuffix = regexp.MustCompile(`(?::\d+(?:-\d+)?)+$|#L\d+(?:-L?\d+)?$`)
	mime       = regexp.MustCompile(`^(?:application|audio|font|image|message|model|multipart|text|video)/[A-Za-z0-9][A-Za-z0-9.+_-]*$`)
)

// PathCandidates returns the path-like tokens in text: backticked tokens
// without spaces, and bare tokens containing a slash.
func PathCandidates(text string) []string {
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

// CleanPath normalises a mentioned path to repo-relative form, rejecting URLs
// and MIME types.
func CleanPath(s string) (string, bool) {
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
