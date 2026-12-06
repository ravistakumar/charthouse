package query

import (
	"fmt"
	"strings"

	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/store"
)

// Search limits.
const (
	DefaultLimit = 8
	MaxLimit     = 25
)

// SearchRequest asks for a keyword search. Paths must be normalised.
type SearchRequest struct {
	Query string
	Kinds []model.Kind
	Paths []string
	Limit int
}

// Search renders ranked one-line results with sources.
func Search(st *store.Store, req SearchRequest) string {
	if req.Limit <= 0 {
		req.Limit = DefaultLimit
	}
	req.Limit = min(req.Limit, MaxLimit)
	hits := st.Search(req.Query, req.Kinds, req.Paths, req.Limit)
	if len(hits) == 0 {
		return fmt.Sprintf("No recorded conventions, decisions, owners, dependencies or incidents match %q.\n", req.Query)
	}
	var b strings.Builder
	for _, h := range hits {
		b.WriteString(SearchLine(h.Fact) + "\n")
	}
	return b.String()
}

// SearchLine formats one fact as a search result.
func SearchLine(f *model.Fact) string {
	label := ""
	switch {
	case f.Attrs.Decision != nil && f.Attrs.Decision.Number != "":
		label = "ADR-" + f.Attrs.Decision.Number + " "
	case f.Attrs.Incident != nil && f.Attrs.Incident.IncidentID != "":
		label = f.Attrs.Incident.IncidentID + " "
	}
	line := fmt.Sprintf("- [%s] %s%s", f.Kind, label, sectioned(f))
	if f.Date != "" {
		line += ", " + f.Date
	}
	if f.Status != "" && f.Status != model.Active {
		line += " [" + string(f.Status) + "]"
	}
	if len(f.Checks) > 0 {
		line += " [may be stale: " + f.Checks[0].Message + "]"
	}
	return line + " (" + cites(f) + ")"
}
