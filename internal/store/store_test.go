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
