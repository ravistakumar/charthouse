package md

import (
	"strings"
	"unicode"
)

// Sanitize removes text an agent should never see as content: HTML
// comments (an unterminated one hides the rest), control characters
// (except tab and newline), every Unicode format character (bidi controls,
// zero-width characters, tag characters), variation selectors and the other
// characters Unicode says render as nothing (Hangul fillers, the combining
// grapheme joiner). More than eight combining marks in a row are cut. Line and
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
	return capMarks(stripComments(filterRunes(s)))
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

// maxMarks is the most combining marks kept in a row: enough for any
// script's real text, not enough to bury the text around them.
const maxMarks = 8

// capMarks cuts runs of combining marks to maxMarks. It runs last, after
// removals that could join two runs, so Clean stays idempotent.
func capMarks(s string) string {
	var b strings.Builder
	marks := 0
	for _, r := range s {
		if unicode.In(r, unicode.Mn, unicode.Me) {
			if marks++; marks > maxMarks {
				continue
			}
		} else {
			marks = 0
		}
		b.WriteRune(r)
	}
	return b.String()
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
			unicode.Is(unicode.Variation_Selector, r),
			unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r): // fillers that render as nothing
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
