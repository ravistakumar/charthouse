package query

import (
	"strings"
	"testing"
)

func TestSearchOutput(t *testing.T) {
	st := sampleStore(t)
	got := Search(st, SearchRequest{Query: "floats money"})
	if !strings.Contains(got, "- [decision] ADR-0002 Use floats for money [superseded] (docs/adr/0002-use-floats-for-money.md:1)") {
		t.Fatalf("%s", got)
	}
	if got := Search(st, SearchRequest{Query: "INC-482"}); !strings.HasPrefix(got, "- [incident] INC-482 Double refunds") {
		t.Fatalf("%s", got)
	}
	if got := Search(st, SearchRequest{Query: "zebra"}); !strings.HasPrefix(got, "No recorded") {
		t.Fatalf("%s", got)
	}
	if got := Search(st, SearchRequest{Query: "money", Limit: 1}); strings.Count(got, "\n") != 1 {
		t.Fatalf("limit: %s", got)
	}
}
