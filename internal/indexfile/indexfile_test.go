package indexfile

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/ravistakumar/charthouse/internal/model"
)

func sample() *model.Index {
	return &model.Index{
		Header:     model.Header{Head: "abc", State: "s"},
		Components: []model.Component{{ID: "cmp_1", Name: "payments", Kind: "service", Root: "services/payments", Sources: []model.Source{{Path: "services/payments/package.json", Start: 1, End: 1}}}},
		Facts: []model.Fact{
			{ID: "own_1", Kind: model.Ownership, Title: "a <b> & c", Scope: model.RepoWide(), Sources: []model.Source{{Path: "CODEOWNERS", Start: 3, End: 3}}, Trust: model.Stated, Status: model.Active,
				Attrs: model.Attrs{Ownership: &model.OwnershipAttrs{Owners: []string{"@b", "@a"}, Order: 1}, Extra: map[string]string{"z": "1", "a": "2"}}},
			{ID: "cnv_1", Kind: model.Convention, Title: "rule", Scope: model.RepoWide(), Sources: []model.Source{{Path: "AGENTS.md", Start: 1, End: 1}}, Trust: model.Stated, Status: model.Active},
		},
		Edges:    []model.Edge{{Type: "depends_on", From: "cmp_2", To: "cmp_1"}},
		Warnings: []model.Warning{{Path: "x", Message: "skipped"}},
	}
}

func TestRoundTripByteIdentical(t *testing.T) {
	var a, b bytes.Buffer
	if err := Write(&a, sample()); err != nil {
		t.Fatal(err)
	}
	ix, err := Read(bytes.NewReader(a.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(&b, ix); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatalf("not identical:\n%s\n%s", a.String(), b.String())
	}
	lines := strings.Split(strings.TrimSpace(a.String()), "\n")
	if len(lines) != 6 || !strings.HasPrefix(lines[0], `{"type":"header","format":1,`) {
		t.Fatalf("%s", a.String())
	}
	if !strings.Contains(a.String(), "a <b> & c") {
		t.Fatal("HTML escaped")
	}
	if !strings.HasPrefix(lines[2], `{"type":"fact","id":"cnv_1"`) {
		t.Fatalf("fact order: %s", lines[2])
	}
	if strings.Contains(a.String(), "\r") || strings.Contains(a.String(), "1.0") {
		t.Fatal("unexpected bytes")
	}
}

func TestReadRejectsNewerFormat(t *testing.T) {
	_, err := Read(strings.NewReader(`{"type":"header","format":99}` + "\n"))
	if !errors.Is(err, ErrFormat) {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "not json\n", `{"type":"fact","id":"x"}` + "\n"} {
		if _, err := Read(strings.NewReader(bad)); !errors.Is(err, ErrFormat) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestReadIgnoresUnknownFields(t *testing.T) {
	in := `{"type":"header","format":1,"future":true}` + "\n" + `{"type":"fact","id":"cnv_1","kind":"convention","later":[1]}` + "\n" + `{"type":"novel"}` + "\n"
	ix, err := Read(strings.NewReader(in))
	if err != nil || len(ix.Facts) != 1 {
		t.Fatal(err, ix)
	}
}
