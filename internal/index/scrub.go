package index

import (
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/ravistakumar/charthouse/internal/md"
	"github.com/ravistakumar/charthouse/internal/model"
)

// scrub cleans every string in ix with md.Clean, whichever extractor wrote
// it, so the guarantee that indexed text carries no HTML comments, control,
// format or line-separator characters does not depend on each extractor
// remembering to sanitise. Fields named Body keep their line breaks; every
// other string is one line, so a crafted value cannot forge a line of a
// briefing; Title fields are also cut to maxTitle bytes. "(!)", the marker
// of a stale rule, becomes "[!]". It walks
// the structs by reflection, so new fields are covered. It is idempotent.
func scrub(ix *model.Index) {
	scrubValue(reflect.ValueOf(ix).Elem(), line)
}

// Scrub applies the same cleaning to an index read from a file: a cache
// is only as trustworthy as whoever can write it.
func Scrub(ix *model.Index) { scrub(ix) }

var flatten = strings.NewReplacer("\n", " ", "\t", " ")

// marker is how briefings flag a rule that no longer matches the
// repository. Repository text may not borrow it.
var marker = strings.NewReplacer("(!)", "[!]")

// field says how a string field is cleaned.
type field int

const (
	line  field = iota // one line
	body               // keeps its line breaks
	title              // one line of at most maxTitle bytes
)

// maxTitle is the longest title kept, in bytes: a title is one line of a
// briefing, whatever heading or subject it came from.
const maxTitle = 512

func scrubString(s string, f field) string {
	s = marker.Replace(md.Clean(s))
	if f == body {
		return strings.TrimRight(s, " \t\n")
	}
	s = strings.TrimSpace(flatten.Replace(s))
	if f == title && len(s) > maxTitle {
		cut := maxTitle - len("…")
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + "…"
	}
	return s
}

func scrubValue(v reflect.Value, f field) {
	switch v.Kind() {
	case reflect.String:
		if v.CanSet() {
			if c := scrubString(v.String(), f); c != v.String() {
				v.SetString(c)
			}
		}
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			scrubValue(v.Elem(), f)
		}
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < v.NumField(); i++ {
			if t.Field(i).IsExported() {
				f := line
				switch t.Field(i).Name {
				case "Body":
					f = body
				case "Title":
					f = title
				}
				scrubValue(v.Field(i), f)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			scrubValue(v.Index(i), f)
		}
	case reflect.Map:
		if v.Type().Key().Kind() != reflect.String {
			return
		}
		for _, k := range v.MapKeys() {
			val := v.MapIndex(k)
			nv := reflect.New(val.Type()).Elem()
			nv.Set(val)
			scrubValue(nv, f)
			v.SetMapIndex(k, nv)
		}
	}
}
