package md

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// ParseFront splits YAML front matter ("---" lines) from src. It is lenient:
// when the block is not valid YAML (an unquoted `globs: *.ts` is an alias
// error), it falls back to reading `key: value` lines and `- item` lists.
// It returns the front matter (nil if none), the body, and the 1-based line
// where the body starts. src must already be normalised.
func ParseFront(src []byte) (map[string]any, []byte, int) {
	if !bytes.HasPrefix(src, []byte("---\n")) {
		return nil, src, 1
	}
	rest := src[4:]
	end := -1
	off := 0
	for off <= len(rest) {
		nl := bytes.IndexByte(rest[off:], '\n')
		var line []byte
		if nl < 0 {
			line = rest[off:]
		} else {
			line = rest[off : off+nl]
		}
		if t := strings.TrimRight(string(line), " \t"); t == "---" || t == "..." {
			end = off
			break
		}
		if nl < 0 {
			break
		}
		off += nl + 1
	}
	if end < 0 {
		return nil, src, 1
	}
	block := rest[:end]
	bodyStart := 4 + end
	if nl := bytes.IndexByte(src[bodyStart:], '\n'); nl >= 0 {
		bodyStart += nl + 1
	} else {
		bodyStart = len(src)
	}
	bodyLine := bytes.Count(src[:bodyStart], []byte("\n")) + 1
	fm := map[string]any{}
	if err := yaml.Unmarshal(block, &fm); err != nil || fm == nil {
		fm = lenient(string(block))
	}
	return fm, src[bodyStart:], bodyLine
}

func lenient(block string) map[string]any {
	fm := map[string]any{}
	last := ""
	for _, line := range strings.Split(block, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") && last != "" {
			item := unquote(strings.TrimSpace(trimmed[2:]))
			switch v := fm[last].(type) {
			case []any:
				fm[last] = append(v, item)
			default:
				fm[last] = []any{item}
			}
			continue
		}
		k, v, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		last = k
		switch {
		case v == "":
			fm[k] = nil
		case strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]"):
			var items []any
			for _, it := range strings.Split(v[1:len(v)-1], ",") {
				if it = unquote(strings.TrimSpace(it)); it != "" {
					items = append(items, it)
				}
			}
			fm[k] = items
		case v == "true" || v == "false":
			fm[k] = v == "true"
		default:
			fm[k] = unquote(v)
		}
	}
	return fm
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		return s[1 : len(s)-1]
	}
	return s
}

// FrontStrings returns a front-matter value as a list of strings: a string
// is split on commas, a list is flattened, anything else is empty.
func FrontStrings(fm map[string]any, key string) []string {
	var out []string
	switch v := fm[key].(type) {
	case string:
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	case []any:
		for _, it := range v {
			if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
	}
	return out
}

// FrontString returns a front-matter value as one string ("" if absent).
// Dates come back as YYYY-MM-DD.
func FrontString(fm map[string]any, key string) string {
	switch v := fm[key].(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(v)
	case time.Time:
		return v.UTC().Format("2006-01-02")
	case []any, map[string]any:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

// FrontBool reports whether a front-matter value is true.
func FrontBool(fm map[string]any, key string) bool {
	switch v := fm[key].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(strings.TrimSpace(v), "true")
	}
	return false
}
