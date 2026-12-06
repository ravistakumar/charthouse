// Package md splits markdown into units with line ranges.
//
// A unit is one list item (its own text, not its nested items), paragraph,
// heading or code block, with 1-based line numbers in the original file
// (front matter included). Input is normalised first: a UTF-8 BOM is
// dropped, CRLF becomes LF, and HTML comments are blanked out with their
// newlines kept, so hidden comment text never becomes a unit and line
// numbers stay true.
package md

import (
	"bytes"
	"regexp"
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// Unit kinds.
const (
	Item    = "item"
	Para    = "para"
	Heading = "heading"
	Code    = "code"
)

// Unit is one block of a document.
type Unit struct {
	Kind     string
	Text     string
	Start    int
	End      int
	Headings []string // enclosing headings, outermost first
	Level    int      // heading level for headings; list depth for items
}

// Doc is a parsed document.
type Doc struct {
	Front    map[string]any
	BodyLine int // line where the body starts
	Units    []Unit
}

var parser = goldmark.New().Parser()

// Normalize drops a BOM, turns CRLF into LF and blanks HTML comments.
func Normalize(src []byte) []byte {
	src = bytes.TrimPrefix(src, []byte("\xef\xbb\xbf"))
	src = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
	return blankComments(src)
}

// An unterminated comment runs to the end, as renderers hide it.
var commentRe = regexp.MustCompile(`(?s)<!--(?:.*?-->|.*$)`)

func blankComments(src []byte) []byte {
	return commentRe.ReplaceAllFunc(src, func(m []byte) []byte {
		out := make([]byte, 0, bytes.Count(m, []byte("\n")))
		for _, c := range m {
			if c == '\n' {
				out = append(out, '\n')
			}
		}
		return out
	})
}

// maxPrefix is the longest run of block-quote and list markers, and the
// indentation between them, kept at the start of a line. Nesting deeper
// than that needs a longer run on the line itself, so it bounds the depth
// goldmark sees, whose time grows faster than linearly with depth.
const maxPrefix = 256

// capNesting cuts each line's leading run of markers and indentation to
// maxPrefix bytes, keeping the rest of the line and every line break.
func capNesting(src []byte) []byte {
	var out []byte // nil until a line needs cutting
	for i, start := 0, 0; i <= len(src); i++ {
		if i < len(src) && src[i] != '\n' {
			continue
		}
		line := src[start:i]
		n := 0
		for n < len(line) && strings.IndexByte(" \t>-*+.)0123456789", line[n]) >= 0 {
			n++
		}
		if n > maxPrefix && out == nil {
			out = append(make([]byte, 0, len(src)), src[:start]...)
		}
		if out != nil {
			if n > maxPrefix {
				out = append(out, line[:maxPrefix]...)
				out = append(out, ' ')
				out = append(out, line[n:]...)
			} else {
				out = append(out, line...)
			}
			if i < len(src) {
				out = append(out, '\n')
			}
		}
		start = i + 1
	}
	if out == nil {
		return src
	}
	return out
}

// Parse splits src into units.
func Parse(src []byte) Doc {
	src = Normalize(src)
	front, body, bodyLine := ParseFront(src)
	body = capNesting(body)
	doc := Doc{Front: front, BodyLine: bodyLine}
	starts := lineStarts(body)
	line := func(off int) int {
		return sort.Search(len(starts), func(i int) bool { return starts[i] > off }) - 1 + bodyLine
	}
	root := parser.Parse(text.NewReader(body))
	var headings []string
	var levels []int
	var walk func(n ast.Node, depth int)
	walk = func(n ast.Node, depth int) {
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			switch v := c.(type) {
			case *ast.Heading:
				t, s, e := blockText(v, body)
				if s < 0 {
					continue
				}
				for len(levels) > 0 && levels[len(levels)-1] >= v.Level {
					levels = levels[:len(levels)-1]
					headings = headings[:len(headings)-1]
				}
				doc.Units = append(doc.Units, Unit{Kind: Heading, Text: t, Start: line(s), End: line(e - 1), Headings: clone(headings), Level: v.Level})
				headings = append(headings, t)
				levels = append(levels, v.Level)
			case *ast.ListItem:
				var parts []string
				s, e := -1, -1
				for ic := v.FirstChild(); ic != nil; ic = ic.NextSibling() {
					if _, isList := ic.(*ast.List); isList {
						continue
					}
					t, bs, be := blockText(ic, body)
					if bs < 0 {
						continue
					}
					parts = append(parts, t)
					if s < 0 {
						s = bs
					}
					e = be
				}
				if s >= 0 {
					doc.Units = append(doc.Units, Unit{Kind: Item, Text: strings.Join(parts, " "), Start: line(s), End: line(e - 1), Headings: clone(headings), Level: depth})
				}
				for ic := v.FirstChild(); ic != nil; ic = ic.NextSibling() {
					if l, isList := ic.(*ast.List); isList {
						walk(l, depth+1)
					}
				}
			case *ast.List:
				walk(v, depth)
			case *ast.Paragraph, *ast.TextBlock:
				t, s, e := blockText(v, body)
				if s >= 0 {
					doc.Units = append(doc.Units, Unit{Kind: Para, Text: t, Start: line(s), End: line(e - 1), Headings: clone(headings)})
				}
			case *ast.FencedCodeBlock, *ast.CodeBlock:
				t, s, e := blockText(v, body)
				if s >= 0 {
					doc.Units = append(doc.Units, Unit{Kind: Code, Text: t, Start: line(s), End: line(e - 1), Headings: clone(headings)})
				}
			case *ast.Blockquote:
				walk(v, depth)
			}
		}
	}
	walk(root, 0)
	return doc
}

// blockText returns a block's raw source text with lines joined by spaces
// (newlines kept for code), and its byte range; s is -1 when empty.
func blockText(n ast.Node, src []byte) (string, int, int) {
	lines := n.Lines()
	if lines == nil || lines.Len() == 0 {
		return "", -1, -1
	}
	var parts []string
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		parts = append(parts, strings.TrimRight(string(seg.Value(src)), "\n"))
	}
	sep := " "
	switch n.(type) {
	case *ast.FencedCodeBlock, *ast.CodeBlock:
		sep = "\n"
	default:
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
	}
	t := Sanitize(strings.Join(parts, sep))
	if strings.TrimSpace(t) == "" {
		return "", -1, -1
	}
	return t, lines.At(0).Start, lines.At(lines.Len() - 1).Stop
}

func lineStarts(b []byte) []int {
	starts := []int{0}
	for i, c := range b {
		if c == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func clone(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	return append([]string(nil), s...)
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// Slug lowercases s and joins its words with hyphens.
func Slug(s string) string {
	return strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

var tokRe = regexp.MustCompile(`[\p{L}\p{N}]+`)

// Tokens returns the distinct lowercase words of s, sorted.
func Tokens(s string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range tokRe.FindAllString(strings.ToLower(s), -1) {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out
}
