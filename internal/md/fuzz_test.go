package md

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"", "# T\n\n- a\n- b\n", "\xef\xbb\xbf---\nglobs: *.ts\n---\n- x\r\n", "<!-- open\n- hidden",
		"```\ncode\n```\n", "> quote\n\n1. one\n   - nested\n", "---\n: [\n---\n", "\x00\xff\xfe",
		"| a | b |\n|---|---|\n| 1 | 2 |\n", "- item\u202e\u200b\n",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		doc := Parse(src)
		lines := strings.Count(string(src), "\n") + 1
		for _, u := range doc.Units {
			if u.Start < 1 || u.End < u.Start || u.End > lines {
				t.Fatalf("unit lines %d-%d outside 1-%d", u.Start, u.End, lines)
			}
		}
		ParseFront(src)
	})
}

func FuzzSanitize(f *testing.F) {
	for _, s := range []string{"", "a<!-- b -->c", "x\u202ey", "\x1b[31mred", "e\ufe0f", "<!--"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := Sanitize(s)
		if utf8.ValidString(s) && !utf8.ValidString(out) {
			t.Fatalf("invalid UTF-8 out of valid input")
		}
		if strings.Contains(out, "<!--") {
			t.Fatalf("comment opener survived: %q", out)
		}
		for _, r := range out {
			if r == '\u202e' || r == '\u200b' || r == 0x1b {
				t.Fatalf("invisible or control rune %U survived", r)
			}
		}
		if again := Sanitize(out); again != out {
			t.Fatalf("not idempotent: %q -> %q", out, again)
		}
	})
}

func TestSanitizeNestedOpeners(t *testing.T) {
	// Linear time on this input is checked in linear_test.go.
	if out := Sanitize(nestedOpeners(1000)); strings.Contains(out, "<!--") {
		t.Fatal("opener survived")
	}
	for in, want := range map[string]string{
		"a<!-- b -->c":     "ac",
		"a<!-- b":          "a",
		"<!<!-- x -->-- y": "",
		"0<!-\x0f-":        "0",
		"x <!-- -->-->":    "x -->",
	} {
		if got := Sanitize(in); got != want {
			t.Errorf("Sanitize(%q) = %q, want %q", in, got, want)
		}
	}
}

// nestedOpeners is n "<!" before one comment and n "--" after it: input on
// which a naive comment stripper rescans the same text for every opener.
func nestedOpeners(n int) string {
	return strings.Repeat("<!", n) + "<!-- x -->" + strings.Repeat("--", n)
}
