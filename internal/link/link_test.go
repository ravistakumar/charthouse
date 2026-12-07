package link_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/extract/registry"
	"github.com/ravistakumar/charthouse/internal/fixture"
	"github.com/ravistakumar/charthouse/internal/index"
	"github.com/ravistakumar/charthouse/internal/link"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/repo"
	"github.com/ravistakumar/charthouse/internal/repo/gittest"
	"github.com/ravistakumar/charthouse/internal/scope"
)

func snap(files ...string) *repo.MemSnapshot {
	m := &repo.MemSnapshot{FileMap: map[string]string{}}
	for _, f := range files {
		m.FileMap[f] = ""
	}
	return m
}

func decision(title, body string) model.Fact {
	return model.Fact{
		ID: model.NewID(model.Decision, title), Kind: model.Decision, Extractor: "decisions",
		Title: title, Body: body, Scope: model.RepoWide(),
		Sources: []model.Source{{Path: "docs/adr/0001-x.md", Start: 1, End: 9}},
		Trust:   model.Stated, Status: model.Active, Attrs: model.Attrs{Decision: &model.DecisionAttrs{Number: "1"}},
	}
}

func incident(id, title, body string) model.Fact {
	return model.Fact{
		ID: model.NewID(model.Incident, id), Kind: model.Incident, Extractor: "postmortems",
		Title: title, Body: body, Scope: model.RepoWide(),
		Sources: []model.Source{{Path: "docs/postmortems/x.md", Start: 1, End: 20}},
		Trust:   model.Stated, Status: model.Active, Attrs: model.Attrs{Incident: &model.IncidentAttrs{IncidentID: id}},
	}
}

func apply(facts []model.Fact, in extract.Input) *model.Index {
	if in.Config.IncidentPrefixes == nil {
		in.Config = config.Default()
	}
	ix := &model.Index{Facts: facts}
	ix.Normalize()
	link.Apply(ix, in)
	return ix
}

func str(v any) string { return fmt.Sprint(v) }

func js(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func matches(t *testing.T, s model.Scope, path string) bool {
	t.Helper()
	for _, p := range s.Patterns {
		if _, err := scope.Compile(p); err != nil {
			t.Errorf("pattern %+v does not compile: %v", p, err)
		}
	}
	ok, _ := scope.MatchAny(s, path)
	return ok
}

func TestInputs(t *testing.T) {
	if link.Inputs() != nil {
		t.Errorf("Inputs = %v, want nil", link.Inputs())
	}
}

func TestLinkPathMentions(t *testing.T) {
	s := snap("services/payments/src/refund.ts", "services/payments/package.json", "Makefile", "docs/style.md", "packages/money/money.ts")
	cases := []struct {
		name, body string
		want       []string
	}{
		{"backticked dir", "Require a key in `services/payments/`.", []string{"services/payments"}},
		{"backticked file", "See `services/payments/src/refund.ts`.", []string{"services/payments/src/refund.ts"}},
		{"backticked root file", "Run targets from `Makefile`.", []string{"Makefile"}},
		{"bare with punctuation", "Money lives in packages/money, see (./docs/style.md).", []string{"docs/style.md", "packages/money"}},
		{"bare with line suffix", "As docs/style.md:41 says.", []string{"docs/style.md"}},
		{"bare without slash", "Edit the Makefile.", nil},
		{"nonexistent", "Moved from `src/legacy/money` and services/billing/.", nil},
		{"partial segment", "Not services/pay or packages/mon.", nil},
		{"url", "See https://example.com/services/payments and http://x/docs/style.md.", nil},
		{"mime", "Responses are application/json or text/plain; `application/json`.", nil},
		{"backticked command", "Run `make test services/payments` first.", []string{"services/payments"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ix := apply([]model.Fact{decision("Decide", tc.body)}, extract.Input{Snapshot: s})
			f := ix.Facts[0]
			if str(f.Links.Paths) != str(tc.want) && !(len(f.Links.Paths) == 0 && len(tc.want) == 0) {
				t.Errorf("paths = %v, want %v", f.Links.Paths, tc.want)
			}
			if len(tc.want) == 0 && str(f.Scope) != str(model.RepoWide()) {
				t.Errorf("scope changed without links: %+v", f.Scope)
			}
		})
	}
}

func TestLinkDecisionMentions(t *testing.T) {
	// Paths the whole ADR names, beyond its stored excerpt, link it too.
	s := snap("bindings/go/http/client.go", "bindings/go/oci/repo.go")
	f := decision("HTTP client", "Clients are built in many places.")
	f.Attrs.Decision.Mentions = []string{"bindings/go/http", "bindings/go/gone", "https://example.com/x/y"}
	ix := apply([]model.Fact{f}, extract.Input{Snapshot: s})
	got := ix.Facts[0]
	if str(got.Links.Paths) != "[bindings/go/http]" {
		t.Errorf("paths = %v", got.Links.Paths)
	}
	if str(got.Scope) == str(model.RepoWide()) {
		t.Errorf("scope not narrowed: %+v", got.Scope)
	}
}

func TestLinkFrontMatter(t *testing.T) {
	s := snap("services/payments/src/refund.ts", "services/checkout/src/cart.ts")
	cat := &extract.Catalog{Components: []model.Component{
		{ID: model.ComponentID("services/checkout"), Name: "checkout", Root: "services/checkout"},
	}}
	f := decision("Decide", "Nothing here.")
	f.Attrs.Extra = map[string]string{"paths": "services/payments/, nowhere/x", "components": "checkout"}
	ix := apply([]model.Fact{f}, extract.Input{Snapshot: s, Catalog: cat})
	got := ix.Facts[0]
	if str(got.Links.Paths) != "[services/checkout services/payments]" {
		t.Errorf("paths = %v", got.Links.Paths)
	}
	if str(got.Links.Components) != str([]string{model.ComponentID("services/checkout")}) {
		t.Errorf("components = %v", got.Links.Components)
	}
}

func TestLinkComponentName(t *testing.T) {
	s := snap("services/payments/src/refund.ts", "services/admin-api/src/index.ts", "src/app.ts")
	pay := model.Component{ID: model.ComponentID("services/payments"), Name: "payments", Root: "services/payments", Aliases: []string{"@acme/payments"}}
	admin := model.Component{ID: model.ComponentID("services/admin-api"), Name: "admin-api", Root: "services/admin-api"}
	redis := model.Component{ID: model.ComponentID("name:redis"), Name: "redis", Rootless: true}
	api := model.Component{ID: model.ComponentID("src"), Name: "api", Root: "src"}
	db := model.Component{ID: model.ComponentID("name:db"), Name: "db", Rootless: true}
	cat := &extract.Catalog{Components: []model.Component{pay, admin, redis, api, db}}
	cases := []struct {
		name, body string
		comps      []string
		paths      []string
	}{
		{"name", "The Payments service retries.", []string{pay.ID}, []string{"services/payments"}},
		{"alias", "Import @acme/payments here.", []string{pay.ID}, []string{"services/payments"}},
		{"hyphenated", "The admin-api calls it.", []string{admin.ID}, []string{"services/admin-api"}},
		{"not a whole word", "Prepayments and payments_v2 and admin-apis are other things.", nil, nil},
		{"rootless", "Cache in redis.", []string{redis.ID}, nil},
		{"generic and short", "The api talks to the db.", nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ix := apply([]model.Fact{decision("Decide", tc.body)}, extract.Input{Snapshot: s, Catalog: cat})
			f := ix.Facts[0]
			if str(f.Links.Components) != str(tc.comps) && !(len(f.Links.Components) == 0 && len(tc.comps) == 0) {
				t.Errorf("components = %v, want %v", f.Links.Components, tc.comps)
			}
			if str(f.Links.Paths) != str(tc.paths) && !(len(f.Links.Paths) == 0 && len(tc.paths) == 0) {
				t.Errorf("paths = %v, want %v", f.Links.Paths, tc.paths)
			}
			if len(tc.paths) == 0 && str(f.Scope) != str(model.RepoWide()) {
				t.Errorf("scope changed without a rooted link: %+v", f.Scope)
			}
		})
	}
}

func TestLinkScopeNarrowed(t *testing.T) {
	s := snap("services/payments/src/refund.ts", "Makefile", "app/[id].ts")
	cat := &extract.Catalog{Components: []model.Component{
		{ID: model.ComponentID("services/checkout"), Name: "checkout", Root: "services/checkout"},
	}}
	conv := model.Fact{ID: "c1", Kind: model.Convention, Title: "Use `services/payments/src/refund.ts`", Scope: model.RepoWide(),
		Sources: []model.Source{{Path: "AGENTS.md", Start: 1, End: 1}}}
	conv.Checks = []model.Check{{Code: model.DeadPath, Message: "kept"}}
	d := decision("Decide", "Touch `services/payments/src/refund.ts`, the Makefile at `Makefile`, `app/[id].ts` and the checkout code.")
	d.Checks = []model.Check{{Code: model.DeadPath, Message: "kept"}}
	ix := apply([]model.Fact{conv, d}, extract.Input{Snapshot: s, Catalog: cat})
	var gotD, gotC model.Fact
	for _, f := range ix.Facts {
		if f.Kind == model.Decision {
			gotD = f
		} else {
			gotC = f
		}
	}
	if str(gotC.Scope) != str(model.RepoWide()) || len(gotC.Links.Paths) != 0 || len(gotC.Checks) != 1 {
		t.Errorf("convention touched: %+v", gotC)
	}
	if len(gotD.Checks) != 1 {
		t.Errorf("checks changed: %+v", gotD.Checks)
	}
	want := []string{"Makefile", "app/[id].ts", "services/checkout", "services/payments/src/refund.ts"}
	if str(gotD.Links.Paths) != str(want) {
		t.Errorf("paths = %v, want %v", gotD.Links.Paths, want)
	}
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"services/payments/src/refund.ts", true},
		{"services/payments/src/charge.ts", false},
		{"Makefile", true},
		{"sub/Makefile", false},
		{"app/[id].ts", true},
		{"app/i.ts", false},
		{"services/checkout/src/cart.ts", true},
		{"services/checkoutx/a.ts", false},
		{"README.md", false},
	} {
		if got := matches(t, gotD.Scope, tc.path); got != tc.want {
			t.Errorf("scope %+v matches %s = %v, want %v", gotD.Scope.Patterns, tc.path, got, tc.want)
		}
	}
}

func TestLinkIncidentFixCommits(t *testing.T) {
	r := gittest.New(t)
	r.Write("svc/pay/refund.go", "package pay\n")
	r.Write("svc/pay/old.go", "package pay\n")
	r.Write("svc/other/x.go", "package other\n")
	r.Commit("init", gittest.Day(2026, 1, 1))
	r.Write("svc/pay/refund.go", "package pay // fixed\n")
	r.Write("svc/pay/old.go", "package pay // fixed\n")
	fix := r.Commit("Fix INC-7: refund twice", gittest.Day(2026, 1, 2))
	r.Mv("svc/pay/old.go", "svc/pay/ledger.go")
	r.Commit("rename old", gittest.Day(2026, 1, 3))
	r.Write("svc/other/x.go", "package other // touched\n")
	body := r.Commit("cleanup\n\nfollow-up for inc7 and inc-70", gittest.Day(2026, 1, 4))
	r.Write("svc/other/x.go", "package other // again\n")
	byPrefix := r.Commit("tidy", gittest.Day(2026, 1, 5))
	r.Write("docs/postmortems/x.md", "# INC-7\n")
	r.Commit("Postmortem for INC-7", gittest.Day(2026, 1, 6))

	ctx := context.Background()
	g, err := repo.Open(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	gs, err := g.Snapshot(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer gs.Close()
	cfg := config.Default()
	h, err := g.History(ctx, cfg.History)
	if err != nil {
		t.Fatal(err)
	}

	inc := incident("INC-7", "Refunds issued twice", "Retry storm. Also see "+byPrefix[:9]+".")
	other := incident("INC-70", "Unrelated", "Nothing.")
	ix := apply([]model.Fact{inc, other}, extract.Input{Snapshot: gs, History: h, Config: cfg})
	var got, got70 model.Fact
	for _, f := range ix.Facts {
		switch f.Attrs.Incident.IncidentID {
		case "INC-7":
			got = f
		case "INC-70":
			got70 = f
		}
	}
	wantCommits := model.SortedSet([]string{fix, body, byPrefix})
	if str(got.Links.Commits) != str(wantCommits) {
		t.Errorf("commits = %v, want %v (fix %s body %s prefix %s)", got.Links.Commits, wantCommits, fix, body, byPrefix)
	}
	wantPaths := []string{"svc/other/x.go", "svc/pay/ledger.go", "svc/pay/refund.go"}
	if str(got.Links.Paths) != str(wantPaths) {
		t.Errorf("paths = %v, want %v", got.Links.Paths, wantPaths)
	}
	if !matches(t, got.Scope, "svc/pay/refund.go") || matches(t, got.Scope, "svc/pay/new.go") || matches(t, got.Scope, "docs/postmortems/x.md") {
		t.Errorf("scope = %+v", got.Scope.Patterns)
	}
	if str(got70.Links.Commits) != str([]string{body}) {
		t.Errorf("INC-70 commits = %v, want [%s]", got70.Links.Commits, body)
	}
}

func TestLinkRevertKeepsScope(t *testing.T) {
	h := &repo.History{Commits: []repo.Commit{
		{SHA: strings.Repeat("b2", 20), Subject: `Revert "x"`, Files: []string{"src/a.go"}},
		{SHA: strings.Repeat("a1", 20), Subject: "x", Files: []string{"src/a.go", "src/gone.go"}},
	}}
	f := incident("", `"x" was reverted`, "Commit a1a1a1a (2025-01-01) was reverted by b2b2b2b on 2025-01-02.")
	f.Attrs.Incident.Revert = true
	orig := model.Scope{Patterns: []model.Pattern{{Dialect: "glob", Expr: "src/a.go"}}}
	f.Scope = orig
	ix := apply([]model.Fact{f}, extract.Input{Snapshot: snap("src/a.go", "src/b.go"), History: h})
	got := ix.Facts[0]
	if str(got.Scope) != str(orig) {
		t.Errorf("revert scope changed: %+v", got.Scope)
	}
	if str(got.Links.Commits) != str([]string{strings.Repeat("a1", 20), strings.Repeat("b2", 20)}) || str(got.Links.Paths) != "[src/a.go]" {
		t.Errorf("links = %+v", got.Links)
	}
}

func TestNoHistory(t *testing.T) {
	s := snap("services/payments/src/refund.ts")
	inc := incident("INC-1", "Refunds", "Broke `services/payments/src/refund.ts` in deadbeef1.")
	plain := incident("INC-2", "Nothing", "No paths.")
	ix := apply([]model.Fact{inc, plain}, extract.Input{Snapshot: s})
	for _, f := range ix.Facts {
		if len(f.Links.Commits) != 0 {
			t.Errorf("%s commits without history: %v", f.Attrs.Incident.IncidentID, f.Links.Commits)
		}
		switch f.Attrs.Incident.IncidentID {
		case "INC-1":
			if str(f.Links.Paths) != "[services/payments/src/refund.ts]" {
				t.Errorf("paths = %v", f.Links.Paths)
			}
		case "INC-2":
			if len(f.Links.Paths) != 0 || str(f.Scope) != str(model.RepoWide()) {
				t.Errorf("INC-2 changed: %+v", f)
			}
		}
	}
	// A nil catalog, nil snapshot files and an empty index must not panic.
	apply(nil, extract.Input{Snapshot: snap()})
}

func TestDeterministic(t *testing.T) {
	s := snap("a/x.go", "b/y.go", "c/z.go")
	cat := &extract.Catalog{Components: []model.Component{
		{ID: "c-b", Name: "bravo", Root: "b"}, {ID: "c-a", Name: "alpha", Root: "a"},
	}}
	mk := func() []model.Fact {
		return []model.Fact{decision("D", "bravo alpha `c/z.go` c/ a/x.go")}
	}
	a := apply(mk(), extract.Input{Snapshot: s, Catalog: cat})
	for range 20 {
		b := apply(mk(), extract.Input{Snapshot: s, Catalog: cat})
		if js(a.Facts) != js(b.Facts) {
			t.Fatalf("nondeterministic:\n%+v\n%+v", a.Facts, b.Facts)
		}
	}
}

func TestAcmeFixture(t *testing.T) {
	ctx := context.Background()
	r, err := repo.Open(ctx, fixture.Build(t))
	if err != nil {
		t.Fatal(err)
	}
	res, err := index.Build(ctx, r, index.Options{Extractors: registry.All()})
	if err != nil {
		t.Fatal(err)
	}
	var inc, adr7 *model.Fact
	for i := range res.Index.Facts {
		f := &res.Index.Facts[i]
		if f.Attrs.Incident != nil && f.Attrs.Incident.IncidentID == "INC-482" {
			inc = f
		}
		if f.Kind == model.Decision && len(f.Sources) > 0 && f.Sources[0].Path == "docs/adr/0007-idempotency-keys.md" {
			adr7 = f
		}
	}
	if inc == nil || adr7 == nil {
		t.Fatalf("facts missing: inc %v adr7 %v", inc != nil, adr7 != nil)
	}
	t.Logf("INC-482 links %+v scope %+v", inc.Links, inc.Scope.Patterns)
	t.Logf("ADR-0007 links %+v scope %+v", adr7.Links, adr7.Scope.Patterns)
	if len(inc.Links.Commits) != 1 || !strings.HasPrefix(inc.Links.Commits[0], "e97a2db") {
		t.Errorf("INC-482 commits = %v, want the fix e97a2db…", inc.Links.Commits)
	}
	if got := strings.Join(inc.Links.Changed, ","); got != "services/payments/src/refund.ts" {
		t.Errorf("INC-482 changed = %q, want the fix's file", got)
	}
	if !slices.Contains(inc.Links.Paths, "services/payments/src/refund.ts") {
		t.Errorf("INC-482 paths = %v", inc.Links.Paths)
	}
	for _, p := range inc.Links.Paths {
		if !strings.HasPrefix(p, "services/payments/") {
			t.Errorf("INC-482 links outside payments: %s", p)
		}
	}
	if !matches(t, inc.Scope, "services/payments/src/refund.ts") || matches(t, inc.Scope, "services/checkout/src/cart.ts") {
		t.Errorf("INC-482 scope = %+v", inc.Scope.Patterns)
	}
	if !slices.Contains(adr7.Links.Paths, "services/payments") {
		t.Errorf("ADR-0007 paths = %v", adr7.Links.Paths)
	}
	if !matches(t, adr7.Scope, "services/payments/src/refund.ts") || matches(t, adr7.Scope, "services/checkout/src/cart.ts") {
		t.Errorf("ADR-0007 scope = %+v", adr7.Scope.Patterns)
	}
	for _, f := range res.Index.Facts {
		if f.Kind == model.Convention && (len(f.Links.Paths)+len(f.Links.Commits)+len(f.Links.Components)) > 0 {
			t.Errorf("convention linked: %s %+v", f.Title, f.Links)
		}
	}
}
