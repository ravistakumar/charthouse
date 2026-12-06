package md

import (
	"strings"
	"unicode"
)

// Sanitize removes text an agent should never see as content: HTML
// comments (an unterminated one hides the rest), control characters
// (except tab and newline), every Unicode format character (bidi controls,
// zero-width characters, tag characters) and variation selectors. Line and
// paragraph separators (U+2028, U+2029) become spaces. Runs of spaces
// collapse to one.
//
// Characters are filtered first, then comments are removed in one linear
// pass that watches its own output, so neither step can assemble a new
// "<!--" from the pieces the other leaves behind.
func Sanitize(s string) string {
	return collapseSpaces(Clean(s))
}

// Clean is Sanitize without collapsing spaces: it keeps a text's layout
// (indentation, newlines) and removes the same comments and characters. The
// indexer applies it to every string in the index, whichever extractor
// produced it.
func Clean(s string) string {
	return stripComments(filterRunes(s))
}

// stripComments removes every "<!--" … "-->" span, and an unterminated one
// to the end. Whenever the output so far ends in "<!--" (including one
// formed by text on both sides of a removed comment), that opener is cut
// and the input is skipped past the next "-->". Linear in len(s).
func stripComments(s string) string {
	if !strings.Contains(s, "<!") {
		return s
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		out = append(out, s[i])
		i++
		if len(out) >= 4 && string(out[len(out)-4:]) == "<!--" {
			out = out[:len(out)-4]
			end := strings.Index(s[i:], "-->")
			if end < 0 {
				break
			}
			i += end + 3
		}
	}
	return string(out)
}

func filterRunes(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
		case r == '\u2028' || r == '\u2029':
			// Line and paragraph separators break lines in many viewers.
			r = ' '
		case unicode.Is(unicode.Cf, r), // format: bidi, zero-width, tags, soft hyphen
			r >= 0xFE00 && r <= 0xFE0F, r >= 0xE0100 && r <= 0xE01EF: // variation selectors
			continue
		case unicode.IsControl(r):
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func collapseSpaces(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if r == ' ' {
			if space {
				continue
			}
			space = true
		} else {
			space = false
		}
		b.WriteRune(r)
	}
	return b.String()
}
