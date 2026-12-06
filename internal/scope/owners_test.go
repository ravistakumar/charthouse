package scope

import (
	"slices"
	"testing"

	"github.com/ravistakumar/charthouse/internal/model"
)

func rule(dialect, expr, section string, order int, owners ...string) OwnerRule {
	return OwnerRule{Pattern: model.Pattern{Dialect: dialect, Expr: expr}, Owners: owners, Section: section, Order: order}
}

func TestResolveOwnersGithubLastWins(t *testing.T) {
	rules := []OwnerRule{
		rule("github", "*", "", 1, "@acme/core"),
		rule("github", "/services/payments/", "", 2, "@acme/payments"),
		rule("github", "/services/payments/vendor/", "", 3),
	}
	if got := ResolveOwners(rules, "services/payments/src/refund.ts"); !slices.Equal(got, []string{"@acme/payments"}) {
		t.Fatalf("got %v", got)
	}
	if got := ResolveOwners(rules, "services/payments/vendor/x"); got != nil {
		t.Fatalf("empty owners should unown: %v", got)
	}
	if got := ResolveOwners(rules, "README.md"); !slices.Equal(got, []string{"@acme/core"}) {
		t.Fatalf("got %v", got)
	}
}

func TestResolveOwnersGitlabSections(t *testing.T) {
	ex := rule("gitlab", "/docs/internal/", "Docs", 3)
	ex.Exclude = true
	rules := []OwnerRule{
		rule("gitlab", "*", "", 1, "@core"),
		rule("gitlab", "/docs/", "Docs", 2, "@writers"),
		ex,
	}
	if got := ResolveOwners(rules, "docs/guide.md"); !slices.Equal(got, []string{"@core", "@writers"}) {
		t.Fatalf("union: %v", got)
	}
	if got := ResolveOwners(rules, "docs/internal/x.md"); !slices.Equal(got, []string{"@core"}) {
		t.Fatalf("exclusion: %v", got)
	}
}
