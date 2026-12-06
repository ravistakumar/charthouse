package repo

import "testing"

// A file name is cited to agents, so one with a newline or an invisible
// character could forge a line or hide text; such files are not read.
func TestSkipPathWithControlOrFormatCharacters(t *testing.T) {
	for _, p := range []string{"docs/a\nb.md", "x‮.md", "dir\x1b[31m/AGENTS.md", "a b.md", "bad\xffname.md"} {
		if !skipPath(p, nil) {
			t.Errorf("%q not skipped", p)
		}
	}
	for _, p := range []string{"docs/a b.md", "docs/ünïcödé.md", "日本/AGENTS.md"} {
		if skipPath(p, nil) {
			t.Errorf("%q skipped", p)
		}
	}
}
