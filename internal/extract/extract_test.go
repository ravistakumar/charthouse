package extract

import (
	"errors"
	"testing"

	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/repo"
)

func TestRestrictUndeclaredRead(t *testing.T) {
	s := &repo.MemSnapshot{FileMap: map[string]string{"CODEOWNERS": "x", "secret.txt": "y", "a/b/catalog-info.yaml": "z"}}
	r := Restrict(s, []string{"CODEOWNERS", "**/catalog-info.yaml"})
	if got := r.Files(); len(got) != 2 {
		t.Fatalf("files %v", got)
	}
	if _, err := r.ReadFile("CODEOWNERS"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReadFile("secret.txt"); !errors.Is(err, ErrUndeclared) {
		t.Fatalf("got %v", err)
	}
}

func TestMatchGlob(t *testing.T) {
	cases := []struct {
		g, p string
		want bool
	}{
		{"**/*.md", "README.md", true},
		{"**/*.md", "a/b/c.md", true},
		{"docs/adr/*.md", "docs/adr/0001-x.md", true},
		{"docs/adr/*.md", "docs/adr/x/0001.md", false},
		{"a/**", "a/b/c", true},
		{"a/**/z", "a/z", true},
	}
	for _, c := range cases {
		if got := repo.MatchGlob(c.g, c.p); got != c.want {
			t.Errorf("MatchGlob(%q,%q)=%v", c.g, c.p, got)
		}
	}
}

func TestComponentFor(t *testing.T) {
	c := &Catalog{Components: []model.Component{{Name: "root", Root: ""}, {Name: "pay", Root: "services/payments"}, {Name: "src", Root: "services/payments/src"}}}
	if got := c.ComponentFor("services/payments/src/a.ts"); got.Name != "src" {
		t.Fatal(got.Name)
	}
	if got := c.ComponentFor("services/paymentsx/a"); got.Name != "root" {
		t.Fatal(got.Name)
	}
}
