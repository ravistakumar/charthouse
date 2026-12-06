package scope

import (
	"testing"

	"github.com/ravistakumar/charthouse/internal/model"
)

func match(t *testing.T, p model.Pattern, path string) bool {
	t.Helper()
	m, err := Compile(p)
	if err != nil {
		t.Fatalf("compile %+v: %v", p, err)
	}
	return m.Match(path)
}

func TestGithubPatterns(t *testing.T) {
	cases := []struct {
		expr, path string
		want       bool
	}{
		{"*.js", "a/b.js", true},
		{"*.js", "b.js", true},
		{"*.js", "a/b.ts", false},
		{"/build/", "build/x", true},
		{"/build/", "src/build/x", false},
		{"/build/", "build", true}, // the directory itself, as in "owners build"
		{"/build/", "builder", false},
		{"/packages/money/", "packages/money", true},
		{"build/", "src/build/x", true}, // a trailing slash alone does not anchor
		{"docs/*", "docs/a", true},
		{"docs/*", "docs/a/b", true}, // matches docs/a, a directory, and everything under it
		{"apps/**", "apps/a/b", true},
		{"/services/payments/", "services/payments/src/refund.ts", true},
		{"services/payments", "services/payments/src/refund.ts", true},
		{"README.md", "sub/README.md", true},
		{"**/logs", "a/b/logs/x", true},
		{"*", "anything/at/all", true},
	}
	for _, c := range cases {
		if got := match(t, model.Pattern{Dialect: "github", Expr: c.expr}, c.path); got != c.want {
			t.Errorf("%q vs %q = %v, want %v", c.expr, c.path, got, c.want)
		}
	}
}

func TestGlobDialectWithBase(t *testing.T) {
	p := model.Pattern{Dialect: "glob", Base: "services/payments", Expr: "**/*.ts"}
	if !match(t, p, "services/payments/src/refund.ts") {
		t.Error("should match inside base")
	}
	if match(t, p, "services/checkout/src/a.ts") {
		t.Error("should not match outside base")
	}
	if !match(t, model.Pattern{Dialect: "glob", Expr: "*.{ts,tsx}"}, "web/a/b.tsx") {
		t.Error("brace alternation")
	}
	if !match(t, model.Pattern{Dialect: "glob", Expr: "src/**"}, "src/a/b.go") {
		t.Error("src/**")
	}
	if match(t, model.Pattern{Dialect: "glob", Expr: "src/*.go"}, "src/a/b.go") {
		t.Error("single star crossed a slash")
	}
}

func TestDirDialect(t *testing.T) {
	if !match(t, model.Pattern{Dialect: "dir"}, "x/y") {
		t.Error("root dir matches all")
	}
	p := model.Pattern{Dialect: "dir", Base: "services/payments"}
	if !match(t, p, "services/payments/a") || !match(t, p, "services/payments") || match(t, p, "services/paymentsx/a") {
		t.Error("dir subtree")
	}
}

func TestSpecificityOrdering(t *testing.T) {
	spec := func(p model.Pattern) int {
		m, err := Compile(p)
		if err != nil {
			t.Fatal(err)
		}
		return m.Specificity()
	}
	root := spec(model.Pattern{Dialect: "dir"})
	svc := spec(model.Pattern{Dialect: "dir", Base: "services/payments"})
	file := spec(model.Pattern{Dialect: "glob", Expr: "services/payments/src/refund.ts"})
	if !(root < svc && svc < file) {
		t.Fatalf("root %d svc %d file %d", root, svc, file)
	}
	if lit := mustLit(t, model.Pattern{Dialect: "github", Expr: "/services/pay*/x"}); lit != "services/" {
		t.Fatalf("literal %q", lit)
	}
}

func mustLit(t *testing.T, p model.Pattern) string {
	m, err := Compile(p)
	if err != nil {
		t.Fatal(err)
	}
	return m.Literal()
}

func FuzzCompile(f *testing.F) {
	for _, s := range []string{"*.js", "/a/**/b", "[a-", "{x,y}", "**", "a\\b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, expr string) {
		for _, d := range []string{"github", "glob"} {
			if m, err := Compile(model.Pattern{Dialect: d, Expr: expr}); err == nil {
				m.Match("a/b/c.txt")
			}
		}
	})
}
