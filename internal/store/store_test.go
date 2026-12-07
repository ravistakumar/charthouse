package store

import (
	"slices"
	"testing"

	"github.com/ravistakumar/charthouse/internal/model"
)

func fact(id string, k model.Kind, title string, sc model.Scope) model.Fact {
	return model.Fact{ID: id, Kind: k, Title: title, Scope: sc, Sources: []model.Source{{Path: "x.md", Start: 1, End: 1}}, Status: model.Active}
}

func own(id, expr string, order int, owners ...string) model.Fact {
	f := fact(id, model.Ownership, expr, model.Scope{Patterns: []model.Pattern{{Dialect: "github", Expr: expr}}})
	f.Extractor = "ownership"
	f.Attrs.Ownership = &model.OwnershipAttrs{Owners: owners, Order: order}
	f.Sources = []model.Source{{Path: "CODEOWNERS", Start: order, End: order}}
	return f
}

func TestApplicableBySpecificity(t *testing.T) {
	ix := &model.Index{Facts: []model.Fact{
		fact("cnv_a", model.Convention, "root rule", model.RepoWide()),
		fact("cnv_b", model.Convention, "payments rule", model.DirScope("services/payments")),
		fact("cnv_c", model.Convention, "checkout rule", model.DirScope("services/checkout")),
	}}
	s, err := New(ix)
	if err != nil {
		t.Fatal(err)
	}
	got := s.Applicable("services/payments/src/refund.ts")
	if len(got) != 2 || got[0].Fact.ID != "cnv_a" || got[1].Specificity <= got[0].Specificity {
		t.Fatalf("%+v", got)
	}
}

func TestOwnersUsesResolver(t *testing.T) {
	ix := &model.Index{Facts: []model.Fact{
		own("own_a", "*", 1, "@acme/core"),
		own("own_b", "/services/payments/", 2, "@acme/payments"),
	}}
	s, _ := New(ix)
	owners, srcs := s.Owners("services/payments/src/refund.ts")
	if !slices.Equal(owners, []string{"@acme/payments"}) || len(srcs) != 1 || srcs[0].Start != 2 {
		t.Fatalf("%v %v", owners, srcs)
	}
}

func TestSearchRanksTitleHits(t *testing.T) {
	ix := &model.Index{Facts: []model.Fact{
		fact("dec_a", model.Decision, "Use idempotency keys", model.RepoWide()),
		fact("cnv_b", model.Convention, "Format with prettier", model.RepoWide()),
		fact("inc_c", model.Incident, "Double refunds", model.RepoWide()),
	}}
	ix.Facts[2].Body = "Retries without idempotency caused double refunds."
	s, _ := New(ix)
	hits := s.Search("idempotency", nil, nil, 10)
	if len(hits) != 2 || hits[0].Fact.ID != "dec_a" {
		t.Fatalf("%+v", hits)
	}
	if hits := s.Search("idempotency", []model.Kind{model.Incident}, nil, 10); len(hits) != 1 {
		t.Fatal("kind filter")
	}
	if hits := s.Search("nothing matches", nil, nil, 10); len(hits) != 0 {
		t.Fatal("no hits expected")
	}
}

func TestDuplicateIDError(t *testing.T) {
	ix := &model.Index{Facts: []model.Fact{fact("cnv_a", model.Convention, "x", model.RepoWide()), fact("cnv_a", model.Convention, "y", model.RepoWide())}}
	if _, err := New(ix); err == nil {
		t.Fatal("duplicate accepted")
	}
}

func TestSearchFindsConventionSection(t *testing.T) {
	f := fact("cnv_s", model.Convention, "They are welcome, and held to the same standard.", model.RepoWide())
	f.Attrs.Convention = &model.ConventionAttrs{Section: "Contributions made with AI assistance"}
	s, _ := New(&model.Index{Facts: []model.Fact{f, fact("cnv_x", model.Convention, "Use tabs", model.RepoWide())}})
	if hits := s.Search("AI assistance", nil, nil, 10); len(hits) != 1 || hits[0].Fact.ID != "cnv_s" {
		t.Fatalf("%+v", hits)
	}
}

func TestSearchIgnoresQueryStopwords(t *testing.T) {
	inc := fact("inc_1", model.Incident, "Double refunds after a retry storm", model.RepoWide())
	inc.Attrs.Incident = &model.IncidentAttrs{IncidentID: "INC-482"}
	gen := fact("cnv_g", model.Convention, "Generated clients live in packages/api-client; nobody does that by hand.", model.RepoWide())
	not := fact("cnv_n", model.Convention, "Do not edit generated files.", model.RepoWide())
	s, _ := New(&model.Index{Facts: []model.Fact{inc, gen, not}})
	ids := func(q string) []string {
		var out []string
		for _, h := range s.Search(q, nil, nil, 10) {
			out = append(out, h.Fact.ID)
		}
		return out
	}
	if got := ids("what does INC-482 say"); len(got) != 1 || got[0] != "inc_1" {
		t.Errorf("stemmed stopword matched: %v", got)
	}
	if got := ids("what happened in INC-482"); len(got) != 1 || got[0] != "inc_1" {
		t.Errorf("stopwords matched: %v", got)
	}
	// Negations carry meaning in rules, so they are not stopwords.
	if got := ids("not edit"); len(got) == 0 || got[0] != "cnv_n" {
		t.Errorf("negation query: %v", got)
	}
	// A query of stopwords only still searches.
	if got := ids("in"); len(got) != 1 || got[0] != "cnv_g" {
		t.Errorf("stopword-only query: %v", got)
	}
}

func TestSearchIncidentIDDoesNotMatchEveryIncident(t *testing.T) {
	a := fact("inc_a1b2c3d4e5", model.Incident, "Double refunds after a retry storm", model.RepoWide())
	a.Attrs.Incident = &model.IncidentAttrs{IncidentID: "INC-482"}
	r := fact("inc_q9r8s7t6u5", model.Incident, `"Switch refunds to async queue" was reverted`, model.RepoWide())
	r.Attrs.Incident = &model.IncidentAttrs{Revert: true}
	s, _ := New(&model.Index{Facts: []model.Fact{a, r}})
	if hits := s.Search("INC-482", nil, nil, 10); len(hits) != 1 || hits[0].Fact.ID != a.ID {
		t.Errorf("INC-482 matched %d facts", len(hits))
	}
	// A fact can still be found by its ID.
	if hits := s.Search("q9r8s7t6u5", nil, nil, 10); len(hits) != 1 || hits[0].Fact.ID != r.ID {
		t.Errorf("search by ID: %d hits", len(hits))
	}
}

func TestSearchMatchesPluralsAndCamelCase(t *testing.T) {
	f := fact("cnv_p", model.Convention, "Format prices with the shared `formatPrice` helper.", model.RepoWide())
	g := fact("cnv_d", model.Convention, "Policies live in docs/policies.", model.RepoWide())
	h := fact("cnv_c", model.Convention, "Run the process checker.", model.RepoWide())
	s, _ := New(&model.Index{Facts: []model.Fact{f, g, h}})
	for q, want := range map[string]string{
		"price":        "cnv_p", // plural in the rule
		"formatprice":  "cnv_p", // the identifier as written
		"format price": "cnv_p",
		"policy":       "cnv_d", // -ies
		"processes":    "cnv_c", // -ss is kept, -es of the query folds onto it
	} {
		hits := s.Search(q, nil, nil, 10)
		if len(hits) == 0 || hits[0].Fact.ID != want {
			var ids []string
			for _, h := range hits {
				ids = append(ids, h.Fact.ID)
			}
			t.Errorf("Search(%q) = %v, want %s first", q, ids, want)
		}
	}
}

func TestRelevanceComparesWithinTheSubset(t *testing.T) {
	var facts []model.Fact
	var ids []string
	for i, title := range []string{
		"Go code is formatted with gofmt.", "Go modules pin their toolchain.", "Go errors wrap with %w.",
		"Go tests use the standard library.", "Name race tests ConcurrentSafe.", "Go packages have a doc comment.",
		"Go code avoids init functions.", "Go builds are reproducible.",
	} {
		id := "cnv_" + string(rune('a'+i))
		facts = append(facts, fact(id, model.Convention, title, model.RepoWide()))
		ids = append(ids, id)
	}
	s, err := New(&model.Index{Facts: facts})
	if err != nil {
		t.Fatal(err)
	}
	// "go" is in nearly all of them: it ranks nothing.
	if got := s.Relevance("handler go", ids); len(got) != 0 {
		t.Errorf("common term scored: %v", got)
	}
	got := s.Relevance("add a race test for the handler", ids)
	if got["cnv_e"] == 0 || got["cnv_e"] <= got["cnv_d"] {
		t.Errorf("relevance %v", got)
	}
	if _, ok := got["cnv_a"]; ok {
		t.Errorf("unrelated fact scored: %v", got)
	}
	if got := s.Relevance("race", []string{"nope"}); len(got) != 0 {
		t.Errorf("unknown id scored: %v", got)
	}
}
