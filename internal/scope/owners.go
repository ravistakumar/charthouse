package scope

import (
	"cmp"
	"slices"

	"github.com/ravistakumar/charthouse/internal/model"
)

// OwnerRule is one CODEOWNERS line.
type OwnerRule struct {
	Pattern model.Pattern
	Owners  []string
	Section string
	Exclude bool
	Order   int
	Ref     string // ID of the fact that states the rule
}

// ResolveOwners returns the owners of path under the given rules, sorted.
//
// GitHub: the last matching rule wins, and a rule with no owners leaves the
// path unowned. GitLab: within each section the last matching rule wins, an
// exclusion ("!pattern") removes the section's match, and owners are the
// union across sections.
func ResolveOwners(rules []OwnerRule, path string) []string {
	var out []string
	for _, r := range WinningRules(rules, path) {
		out = append(out, r.Owners...)
	}
	return model.SortedSet(out)
}

// WinningRules returns the rules that decide path's owners under the
// resolution described at ResolveOwners, one per section, excluding
// exclusions and rules with no owners.
func WinningRules(rules []OwnerRule, path string) []OwnerRule {
	sorted := slices.Clone(rules)
	slices.SortStableFunc(sorted, func(a, b OwnerRule) int { return cmp.Compare(a.Order, b.Order) })
	last := map[string]*OwnerRule{}
	var sections []string
	for i := range sorted {
		r := &sorted[i]
		m, err := Compile(r.Pattern)
		if err != nil || !m.Match(path) {
			continue
		}
		if _, seen := last[r.Section]; !seen {
			sections = append(sections, r.Section)
		}
		last[r.Section] = r
	}
	var out []OwnerRule
	for _, s := range sections {
		r := last[s]
		if r.Exclude || len(r.Owners) == 0 {
			continue
		}
		out = append(out, *r)
	}
	return out
}
