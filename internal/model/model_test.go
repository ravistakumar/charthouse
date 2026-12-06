package model

import (
	"strings"
	"testing"
)

func TestNewIDStable(t *testing.T) {
	a := NewID(Convention, "", "use the money type")
	b := NewID(Convention, "", "use the money type")
	if a != b {
		t.Fatalf("not stable: %s %s", a, b)
	}
	if !strings.HasPrefix(a, "cnv_") || len(a) != 14 {
		t.Fatalf("bad shape %q", a)
	}
	if NewID(Convention, "", "other") == a {
		t.Fatal("different keys collide")
	}
	if NewID(Decision, "", "use the money type") == a {
		t.Fatal("kind not part of the hash")
	}
	// Key parts are separated, so ("a","bc") differs from ("ab","c").
	if NewID(Incident, "a", "bc") == NewID(Incident, "ab", "c") {
		t.Fatal("key parts not separated")
	}
	if c := ComponentID("services/payments"); !strings.HasPrefix(c, "cmp_") || len(c) != 14 {
		t.Fatalf("bad component id %q", c)
	}
	for _, ch := range a[4:] {
		if !strings.ContainsRune(crockford, ch) {
			t.Fatalf("non-crockford char %q", ch)
		}
	}
}

func TestIndexNormalizeSorts(t *testing.T) {
	ix := &Index{
		Facts: []Fact{
			{ID: "own_b", Kind: Ownership, Sources: []Source{{Path: "b"}, {Path: "a"}, {Path: "a"}}},
			{ID: "cnv_a", Kind: Convention, Links: Links{Paths: []string{"z", "a", "z", ""}}},
		},
		Edges:    []Edge{{Type: "owns", From: "b"}, {Type: "depends_on", From: "a"}, {Type: "owns", From: "b"}},
		Warnings: []Warning{{Path: "z", Message: "x"}, {Path: "a", Message: "y"}},
	}
	ix.Normalize()
	if ix.Facts[0].Kind != Convention {
		t.Fatalf("facts not sorted by kind: %v", ix.Facts[0].Kind)
	}
	if got := ix.Facts[0].Links.Paths; len(got) != 2 || got[0] != "a" {
		t.Fatalf("links not a sorted set: %v", got)
	}
	if got := ix.Facts[1].Sources; len(got) != 2 || got[0].Path != "a" {
		t.Fatalf("sources not deduped: %v", got)
	}
	if len(ix.Edges) != 2 || ix.Edges[0].Type != "depends_on" {
		t.Fatalf("edges: %v", ix.Edges)
	}
	if ix.Warnings[0].Path != "a" {
		t.Fatal("warnings not sorted")
	}
	if ix.Header.Format != FormatVersion || ix.Header.Counts["ownership"] != 1 || ix.Header.Counts["incident"] != 0 {
		t.Fatalf("header: %+v", ix.Header)
	}
}
