package decisions_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/extract/decisions"
	"github.com/ravistakumar/charthouse/internal/extract/extracttest"
	"github.com/ravistakumar/charthouse/internal/fixture"
	"github.com/ravistakumar/charthouse/internal/index"
	"github.com/ravistakumar/charthouse/internal/md"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/repo"
)

// want is the expected shape of one decision fact. Empty strings and nil
// slices are asserted as empty.
type want struct {
	path         string
	title        string
	number       string
	status       model.Status
	date         string
	body         string // substring of Body; "" skips the check
	supersedes   []string
	supersededBy []string
	extra        map[string]string
}

func run(t *testing.T, file string, cfg *config.Config) *extract.Collector {
	t.Helper()
	archive, err := os.ReadFile(filepath.Join("testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	return extracttest.Run(t, decisions.New(), archive, extracttest.Options{Config: cfg})
}

func byPath(c *extract.Collector) map[string]model.Fact {
	m := map[string]model.Fact{}
	for _, f := range c.Facts {
		m[f.Sources[0].Path] = f
	}
	return m
}

func check(t *testing.T, c *extract.Collector, wants []want) {
	t.Helper()
	got := byPath(c)
	if len(c.Facts) != len(wants) {
		var paths []string
		for p := range got {
			paths = append(paths, p)
		}
		slices.Sort(paths)
		t.Errorf("%d facts %v, want %d", len(c.Facts), paths, len(wants))
	}
	for _, w := range wants {
		f, ok := got[w.path]
		if !ok {
			t.Errorf("no fact for %s", w.path)
			continue
		}
		dir := filepath.ToSlash(filepath.Dir(w.path))
		key := w.number
		if key == "" {
			key = md.Slug(w.title)
		}
		if id := model.NewID(model.Decision, dir, key); f.ID != id {
			t.Errorf("%s: id %s, want %s", w.path, f.ID, id)
		}
		if f.Kind != model.Decision || f.Extractor != "decisions" || f.Trust != model.Stated {
			t.Errorf("%s: kind/extractor/trust %s/%s/%s", w.path, f.Kind, f.Extractor, f.Trust)
		}
		if f.Title != w.title {
			t.Errorf("%s: title %q, want %q", w.path, f.Title, w.title)
		}
		if f.Status != w.status {
			t.Errorf("%s: status %q, want %q", w.path, f.Status, w.status)
		}
		if f.Date != w.date {
			t.Errorf("%s: date %q, want %q", w.path, f.Date, w.date)
		}
		if w.body != "" && !strings.Contains(f.Body, w.body) {
			t.Errorf("%s: body %q does not contain %q", w.path, f.Body, w.body)
		}
		if f.Attrs.Decision == nil {
			t.Errorf("%s: no decision attrs", w.path)
			continue
		}
		d := f.Attrs.Decision
		if d.Number != w.number {
			t.Errorf("%s: number %q, want %q", w.path, d.Number, w.number)
		}
		if !slices.Equal(d.Supersedes, w.supersedes) {
			t.Errorf("%s: supersedes %v, want %v", w.path, d.Supersedes, w.supersedes)
		}
		if !slices.Equal(d.SupersededBy, w.supersededBy) {
			t.Errorf("%s: superseded by %v, want %v", w.path, d.SupersededBy, w.supersededBy)
		}
		if len(f.Attrs.Extra) != len(w.extra) {
			t.Errorf("%s: extra %v, want %v", w.path, f.Attrs.Extra, w.extra)
		}
		for k, v := range w.extra {
			if f.Attrs.Extra[k] != v {
				t.Errorf("%s: extra[%s] %q, want %q", w.path, k, f.Attrs.Extra[k], v)
			}
		}
		if len(f.Scope.Patterns) != 1 || f.Scope.Patterns[0] != model.RepoWide().Patterns[0] {
			t.Errorf("%s: scope %+v, want repo-wide", w.path, f.Scope)
		}
		if f.Anchor.Path != w.path || f.Anchor.Headings != nil || !slices.Equal(f.Anchor.Tokens, md.Tokens(w.title)) {
			t.Errorf("%s: anchor %+v", w.path, f.Anchor)
		}
		if s := f.Sources; len(s) != 1 || s[0].Start != 1 || s[0].End < 1 {
			t.Errorf("%s: sources %+v", w.path, s)
		}
	}
}

// edges returns the supersedes edges as "newer>older" path pairs.
func edges(t *testing.T, c *extract.Collector) []string {
	t.Helper()
	ids := map[string]string{}
	for _, f := range c.Facts {
		ids[f.ID] = f.Sources[0].Path
	}
	var out []string
	for _, e := range c.Edges {
		if e.Type != model.EdgeSupersedes || e.Fact != e.From {
			t.Errorf("bad edge %+v", e)
		}
		out = append(out, ids[e.From]+">"+ids[e.To])
	}
	slices.Sort(out)
	return out
}

func noWarnings(t *testing.T, c *extract.Collector) {
	t.Helper()
	for _, w := range c.Warnings {
		t.Errorf("unexpected warning %+v", w)
	}
}

func TestContract(t *testing.T) {
	x := decisions.New()
	if x.Name() != "decisions" || x.Phase() != extract.PhaseKnowledge || x.UsesHistory() || x.Version() < 1 {
		t.Fatalf("contract: %s %v %v %d", x.Name(), x.Phase(), x.UsesHistory(), x.Version())
	}
	cfg := config.Default()
	cfg.ADRDirs = []string{"records/", "docs/adr", "."}
	got := x.Inputs(cfg)
	for _, g := range []string{"doc/adr/*.md", "docs/adr/*.md", "docs/decisions/*.md", "docs/architecture/decisions/*.md",
		"docs/architecture/adr/*.md", "adr/*.md", "decisions/*.md", "architecture/decisions/*.md", "records/*.md", "*.md"} {
		if !slices.Contains(got, g) {
			t.Errorf("inputs %v lack %s", got, g)
		}
	}
	if n := len(got); n != 10 {
		t.Errorf("inputs %v: %d, want 10 (deduplicated)", got, n)
	}
}

func TestNygard(t *testing.T) {
	c := run(t, "nygard.txtar", nil)
	noWarnings(t, c)
	check(t, c, []want{
		{path: "docs/adr/0001-record-architecture-decisions.md", title: "Record architecture decisions", number: "0001", status: model.Active, date: "2025-01-20",
			body: "We will use Architecture Decision Records, as described by Michael Nygard.\nOne file per decision."},
		{path: "docs/adr/0002-use-graphql.md", title: "Use GraphQL", number: "0002", status: model.Proposed, date: "2025-02-01", body: "Expose a GraphQL gateway."},
		{path: "docs/adr/0003-use-soap.md", title: "Use SOAP", number: "0003", status: model.Deprecated, date: "2025-02-03", body: "Someone suggested it."},
		{path: "doc/adr/12-cache-everything.md", title: "Cache everything", number: "0012", status: model.Deprecated, date: "2025-03-04", body: "Put a cache in front"},
		{path: "docs/adr/0004-not-in-a-status.md", title: "Odd status", number: "0004", status: model.Active, body: "Wait."},
	})
	f := byPath(c)["docs/adr/0001-record-architecture-decisions.md"]
	if f.Body != "We will use Architecture Decision Records, as described by Michael Nygard.\nOne file per decision." {
		t.Errorf("body %q", f.Body)
	}
	if f.Sources[0].End != 21 {
		t.Errorf("source end %d, want 21", f.Sources[0].End)
	}
	if len(c.Edges) != 0 {
		t.Errorf("edges %v", c.Edges)
	}
}

func TestSourceCommit(t *testing.T) {
	archive, err := os.ReadFile(filepath.Join("testdata", "nygard.txtar"))
	if err != nil {
		t.Fatal(err)
	}
	p := "docs/adr/0002-use-graphql.md"
	c := extracttest.Run(t, decisions.New(), archive, extracttest.Options{Commits: map[string][2]string{p: {"abc1234", "2025-02-02"}}})
	s := byPath(c)[p].Sources[0]
	if s.Commit != "abc1234" || s.Date != "2025-02-02" || s.End != 15 {
		t.Errorf("source %+v", s)
	}
}

func TestMADR4(t *testing.T) {
	c := run(t, "madr4.txtar", nil)
	noWarnings(t, c)
	check(t, c, []want{
		{path: "docs/decisions/0001-use-markdown-adrs.md", title: "Use Markdown Architectural Decision Records", number: "0001", status: model.Active, date: "2024-05-10",
			body: `Chosen option: "MADR 4.0.0", because it is lean.`, extra: map[string]string{"paths": "services/payments/,packages/money", "components": "payments"}},
		{path: "docs/decisions/0002-use-rest.md", title: "Use REST", number: "0002", status: model.Superseded, date: "2024-06-01", body: "Chosen option: REST.", supersededBy: []string{"0003"}},
		{path: "docs/decisions/0003-use-grpc.md", title: "Use gRPC", number: "0003", status: model.Active, date: "2024-07-01", body: "gRPC between services", supersedes: []string{"0002"}},
		{path: "docs/decisions/0004-try-graphql.md", title: "Try GraphQL", number: "0004", status: model.Proposed, body: "Clients over-fetch on the mobile app."},
	})
	if b := byPath(c)["docs/decisions/0001-use-markdown-adrs.md"].Body; strings.Contains(b, "structured") {
		t.Errorf("body runs into a subsection: %q", b)
	}
	if got := edges(t, c); !slices.Equal(got, []string{"docs/decisions/0003-use-grpc.md>docs/decisions/0002-use-rest.md"}) {
		t.Errorf("edges %v", got)
	}
}

func TestOutcomeOnlySubsections(t *testing.T) {
	c := run(t, "outcome_subsections.txtar", nil)
	noWarnings(t, c)
	check(t, c, []want{
		{path: "docs/adr/0024_http_client.md", title: "HTTP Client Configuration", number: "0024", status: model.Proposed, date: "2026-05-25",
			body: "Construction code lives in `bindings/go/http`"},
	})
	f := byPath(c)["docs/adr/0024_http_client.md"]
	if strings.Contains(f.Body, "Callers import") || strings.Contains(f.Body, "Clients are built") {
		t.Errorf("body runs past the outcome: %q", f.Body)
	}
	if !strings.Contains(f.Body, "per host") {
		t.Errorf("body misses the second subsection: %q", f.Body)
	}
	got := f.Attrs.Decision.Mentions
	want := []string{"bindings/go/http", "bindings/go/http/spec/config/v1alpha1", "bindings/go/oci"}
	if !slices.Equal(got, want) {
		t.Errorf("mentions %q, want %q", got, want)
	}
}

func TestMADR2(t *testing.T) {
	c := run(t, "madr2.txtar", nil)
	noWarnings(t, c)
	check(t, c, []want{
		{path: "docs/adr/0001-use-postgres.md", title: "Use PostgreSQL", number: "0001", status: model.Active, date: "2018-03-01", body: "because the team knows it"},
		{path: "docs/adr/0002-use-kafka.md", title: "Use Kafka", number: "0002", status: model.Proposed, date: "2019-02-01", body: "Chosen option: Kafka."},
		{path: "docs/adr/0003-use-mongo.md", title: "Use MongoDB", number: "0003", status: model.Deprecated, date: "2017-01-15", body: "Chosen option: MongoDB."},
		{path: "docs/adr/0004-use-redis.md", title: "Use Redis", number: "0004", status: model.Superseded, date: "2018-05-01", body: "Technical Story: caching.", supersededBy: []string{"0005"}},
		{path: "docs/adr/0005-use-valkey.md", title: "Use Valkey", number: "0005", status: model.Active, date: "2024-05-01", supersedes: []string{"0004"}},
	})
	if got := edges(t, c); !slices.Equal(got, []string{"docs/adr/0005-use-valkey.md>docs/adr/0004-use-redis.md"}) {
		t.Errorf("edges %v", got)
	}
}

func TestAdrToolsSupersede(t *testing.T) {
	c := run(t, "adrtools_supersede.txtar", nil)
	noWarnings(t, c)
	check(t, c, []want{
		{path: "docs/adr/0002-use-floats-for-money.md", title: "Use floats for money", number: "0002", status: model.Superseded, date: "2025-01-20", supersededBy: []string{"0005"}},
		{path: "docs/adr/0005-money-as-integer-cents.md", title: "Money as integer cents", number: "0005", status: model.Active, date: "2025-06-16", supersedes: []string{"0002"}, body: "All amounts are integer cents."},
		{path: "docs/adr/0003-log-to-files.md", title: "Log to files", number: "0003", status: model.Superseded, date: "2025-01-22", supersededBy: []string{"0006"}},
		{path: "docs/adr/0006-log-to-stdout.md", title: "Log to stdout", number: "0006", status: model.Active, date: "2025-04-01", supersedes: []string{"0003"}},
		{path: "docs/adr/0007-use-jenkins.md", title: "Use Jenkins", number: "0007", status: model.Superseded, date: "2025-02-01", supersededBy: []string{"0008"}},
		{path: "docs/adr/0008-use-github-actions.md", title: "Use GitHub Actions", number: "0008", status: model.Active, date: "2025-07-01", supersedes: []string{"0007"}},
		{path: "docs/adr/0004-api-versioning.md", title: "API versioning", number: "0004", status: model.Active, date: "2025-01-25", body: "Version APIs in the URL."},
		{path: "docs/adr/0009-drop-xml.md", title: "Drop XML", number: "0009", status: model.Active, date: "2025-08-01", supersedes: []string{"0001"}},
	})
	want := []string{
		"docs/adr/0005-money-as-integer-cents.md>docs/adr/0002-use-floats-for-money.md",
		"docs/adr/0006-log-to-stdout.md>docs/adr/0003-log-to-files.md",
		"docs/adr/0008-use-github-actions.md>docs/adr/0007-use-jenkins.md",
	}
	if got := edges(t, c); !slices.Equal(got, want) {
		t.Errorf("edges %v, want %v", got, want)
	}
}

func TestLog4brains(t *testing.T) {
	c := run(t, "log4brains.txtar", nil)
	noWarnings(t, c)
	check(t, c, []want{
		{path: "docs/adr/20240115-use-log4brains.md", title: "Use Log4brains to manage the ADRs", status: model.Superseded, date: "2024-01-15",
			body: "because it publishes a static site", supersededBy: []string{"20240301-use-plain-madr"}},
		{path: "docs/adr/20240301-use-plain-madr.md", title: "Use plain MADR", status: model.Active, date: "2024-03-01",
			body: "Chosen option: plain MADR files.", supersedes: []string{"20240115-use-log4brains"}},
	})
	if got := edges(t, c); !slices.Equal(got, []string{"docs/adr/20240301-use-plain-madr.md>docs/adr/20240115-use-log4brains.md"}) {
		t.Errorf("edges %v", got)
	}
}

func TestCustomDir(t *testing.T) {
	cfg := config.Default()
	cfg.ADRDirs = []string{"architecture/records/"}
	c := run(t, "customdir.txtar", &cfg)
	noWarnings(t, c)
	check(t, c, []want{
		{path: "architecture/records/0003-use-nats.md", title: "Use NATS for events", number: "0003", status: model.Active, date: "2025-09-09", body: "Events go over NATS."},
	})
	// Without the config the directory is not read.
	if c := run(t, "customdir.txtar", nil); len(c.Facts) != 0 {
		t.Errorf("facts without config: %d", len(c.Facts))
	}
}

func TestSkipsNonADRFiles(t *testing.T) {
	c := run(t, "skips.txtar", nil)
	noWarnings(t, c)
	check(t, c, []want{
		{path: "docs/adr/adr-0003-use-make.md", title: "Use make", number: "0003", status: model.Active, body: "Build with make."},
	})
}

func TestMalformed(t *testing.T) {
	c := run(t, "malformed.txtar", nil)
	warned := map[string]bool{}
	for _, w := range c.Warnings {
		if w.Extractor != "decisions" || w.Message == "" {
			t.Errorf("bad warning %+v", w)
		}
		warned[w.Path] = true
	}
	for _, p := range []string{"docs/adr/0001-empty.md", "docs/adr/0002-binary.md", "docs/adr/0003-no-title.md", "docs/adr/0004-bad-date.md", "docs/adr/0005-second.md"} {
		if !warned[p] {
			t.Errorf("no warning for %s (got %+v)", p, c.Warnings)
		}
	}
	got := byPath(c)
	for _, p := range []string{"docs/adr/0001-empty.md", "docs/adr/0002-binary.md"} {
		if _, ok := got[p]; ok {
			t.Errorf("fact for %s", p)
		}
	}
	if f := got["docs/adr/0003-no-title.md"]; f.Title != "No title" || f.Status != model.Active || !strings.Contains(f.Body, "without a title") {
		t.Errorf("no-title fact %+v", f)
	}
	if f := got["docs/adr/0004-bad-date.md"]; f.Date != "" || f.Title != "Bad date" {
		t.Errorf("bad-date fact %+v", f)
	}
	first, second := got["docs/adr/0005-first.md"], got["docs/adr/0005-second.md"]
	if first.ID != model.NewID(model.Decision, "docs/adr", "0005") || second.ID == first.ID || second.ID == "" {
		t.Errorf("duplicate numbers: %s %s", first.ID, second.ID)
	}
	if f := got["docs/adr/0006-open-front.md"]; f.ID == "" {
		t.Errorf("open front matter dropped")
	}
	if f := got["docs/adr/0007-comment.md"]; f.Body != "Visible." {
		t.Errorf("comment body %q", f.Body)
	}
	ids := map[string]bool{}
	for _, f := range c.Facts {
		if ids[f.ID] {
			t.Errorf("duplicate id %s", f.ID)
		}
		ids[f.ID] = true
	}
}

func TestBodyCap(t *testing.T) {
	long := strings.Repeat("é", 3000) // 6000 bytes
	archive := "-- docs/adr/0001-long.md --\n# 1. Long\n\n## Decision\n\n" + long + "\n"
	c := extracttest.Run(t, decisions.New(), []byte(archive), extracttest.Options{})
	if len(c.Facts) != 1 {
		t.Fatalf("%d facts", len(c.Facts))
	}
	b := c.Facts[0].Body
	if len(b) > 4096 || !strings.HasSuffix(b, "…") || !strings.HasPrefix(b, "éé") || strings.ContainsRune(b, '�') {
		t.Errorf("body cap: %d bytes, suffix %q", len(b), b[len(b)-6:])
	}
}

func TestTitlePrefixes(t *testing.T) {
	cases := []struct{ h1, want string }{
		{"1. Record architecture decisions", "Record architecture decisions"},
		{"ADR-0007: Idempotency keys", "Idempotency keys"},
		{"ADR 7 - Idempotency keys", "Idempotency keys"},
		{"adr-12. Cache", "Cache"},
		{"0007 - Idempotency keys", "Idempotency keys"},
		{"7: Idempotency keys", "Idempotency keys"},
		{"Idempotency keys on every payment mutation", "Idempotency keys on every payment mutation"},
		{"2024 roadmap freeze", "2024 roadmap freeze"},
		{"3D rendering", "3D rendering"},
	}
	for _, tc := range cases {
		archive := "-- docs/adr/0001-x.md --\n# " + tc.h1 + "\n\n## Decision\n\nYes.\n"
		c := extracttest.Run(t, decisions.New(), []byte(archive), extracttest.Options{})
		if len(c.Facts) != 1 || c.Facts[0].Title != tc.want {
			t.Errorf("%q: got %+v, want title %q", tc.h1, c.Facts, tc.want)
		}
	}
}

func TestStatusMapping(t *testing.T) {
	cases := []struct {
		status string
		want   model.Status
	}{
		{"Accepted", model.Active}, {"approved", model.Active}, {"Done", model.Active}, {"decided", model.Active},
		{"Proposed", model.Proposed}, {"draft", model.Proposed}, {"Open", model.Proposed}, {"In Review", model.Proposed},
		{"Superseded", model.Superseded}, {"superseded by ADR-0009", model.Superseded},
		{"Deprecated", model.Deprecated}, {"Rejected", model.Deprecated}, {"obsolete", model.Deprecated},
		{"**Accepted** (2024-01-01)", model.Active}, {"whatever", model.Active},
	}
	for _, tc := range cases {
		archive := "-- docs/adr/0001-x.md --\n# 1. X\n\n## Status\n\n" + tc.status + "\n"
		c := extracttest.Run(t, decisions.New(), []byte(archive), extracttest.Options{})
		if len(c.Facts) != 1 || c.Facts[0].Status != tc.want {
			t.Errorf("%q: got %+v, want %s", tc.status, c.Facts, tc.want)
		}
	}
}

func TestAcmeFixture(t *testing.T) {
	dir := fixture.Build(t)
	ctx := context.Background()
	r, err := repo.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := index.Build(ctx, r, index.Options{Extractors: []extract.Extractor{decisions.New()}, NoHistory: true})
	if err != nil {
		t.Fatal(err)
	}
	byNum := map[string]model.Fact{}
	for _, f := range res.Index.Facts {
		if f.Kind != model.Decision {
			continue
		}
		byNum[f.Attrs.Decision.Number] = f
	}
	if len(byNum) != 4 {
		t.Fatalf("%d decision facts, want 4: %+v", len(byNum), res.Index.Facts)
	}
	for _, w := range res.Index.Warnings {
		if w.Extractor == "decisions" {
			t.Errorf("warning %+v", w)
		}
	}
	type exp struct {
		status       model.Status
		supersedes   []string
		supersededBy []string
	}
	for num, e := range map[string]exp{
		"0001": {status: model.Active},
		"0002": {status: model.Superseded, supersededBy: []string{"0005"}},
		"0005": {status: model.Active, supersedes: []string{"0002"}},
		"0007": {status: model.Active},
	} {
		f, ok := byNum[num]
		if !ok {
			t.Errorf("no ADR %s", num)
			continue
		}
		if f.ID != model.NewID(model.Decision, "docs/adr", num) || f.Status != e.status ||
			!slices.Equal(f.Attrs.Decision.Supersedes, e.supersedes) || !slices.Equal(f.Attrs.Decision.SupersededBy, e.supersededBy) {
			t.Errorf("ADR %s: %+v %+v", num, f, f.Attrs.Decision)
		}
		if len(f.Sources) != 1 || f.Sources[0].Path == "" || f.Sources[0].Start != 1 { // no commits: NoHistory
			t.Errorf("ADR %s sources %+v", num, f.Sources)
		}
	}
	f := byNum["0007"]
	if f.Date != "2025-03-02" || f.Title != "Idempotency keys on every payment mutation" || !strings.Contains(f.Body, "require an idempotency key") {
		t.Errorf("ADR 0007: %q %q %q", f.Date, f.Title, f.Body)
	}
	var sup []model.Edge
	for _, e := range res.Index.Edges {
		if e.Type == model.EdgeSupersedes {
			sup = append(sup, e)
		}
	}
	if len(sup) != 1 || sup[0].From != byNum["0005"].ID || sup[0].To != byNum["0002"].ID || sup[0].Fact != byNum["0005"].ID {
		t.Errorf("supersedes edges %+v", sup)
	}
}
