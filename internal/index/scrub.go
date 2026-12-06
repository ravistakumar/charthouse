package index

import (
	"reflect"
	"strings"

	"github.com/ravistakumar/charthouse/internal/md"
	"github.com/ravistakumar/charthouse/internal/model"
)

// scrub cleans every string in ix with md.Clean, whichever extractor wrote
// it, so the guarantee that indexed text carries no HTML comments, control,
// format or line-separator characters does not depend on each extractor
// remembering to sanitise. Fields named Body keep their line breaks; every
// other string is one line, so a crafted value cannot forge a line of a
// briefing, and "(!)", the marker of a stale rule, becomes "[!]". It walks
// the structs by reflection, so new fields are covered. It is idempotent.
func scrub(ix *model.Index) {
	scrubValue(reflect.ValueOf(ix).Elem(), false)
}

// Scrub applies the same cleaning to an index read from a file: a cache
// is only as trustworthy as whoever can write it.
func Scrub(ix *model.Index) { scrub(ix) }

var flatten = strings.NewReplacer("\n", " ", "\t", " ")

// marker is how briefings flag a rule that no longer matches the
// repository. Repository text may not borrow it.
var marker = strings.NewReplacer("(!)", "[!]")

func scrubString(s string, multiline bool) string {
	s = marker.Replace(md.Clean(s))
	if multiline {
		return strings.TrimRight(s, " \t\n")
	}
	return strings.TrimSpace(flatten.Replace(s))
}

func scrubValue(v reflect.Value, multiline bool) {
	switch v.Kind() {
	case reflect.String:
		if v.CanSet() {
			if c := scrubString(v.String(), multiline); c != v.String() {
				v.SetString(c)
			}
		}
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			scrubValue(v.Elem(), multiline)
		}
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < v.NumField(); i++ {
			if t.Field(i).IsExported() {
				scrubValue(v.Field(i), t.Field(i).Name == "Body")
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			scrubValue(v.Index(i), multiline)
		}
	case reflect.Map:
		if v.Type().Key().Kind() != reflect.String {
			return
		}
		for _, k := range v.MapKeys() {
			val := v.MapIndex(k)
			nv := reflect.New(val.Type()).Elem()
			nv.Set(val)
			scrubValue(nv, multiline)
			v.SetMapIndex(k, nv)
		}
	}
}
