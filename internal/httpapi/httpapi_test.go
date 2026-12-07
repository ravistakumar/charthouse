package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/fixture"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/service"
	"github.com/ravistakumar/charthouse/internal/store"
)

// fakeSource serves a fixed in-memory index rooted at a temp directory.
type fakeSource struct {
	root string
	st   *store.Store
	err  error
}

func (f fakeSource) Store(context.Context) (*store.Store, error) { return f.st, f.err }
func (f fakeSource) Root() string                                { return f.root }
func (f fakeSource) Caps() config.Caps                           { return config.Default().Caps }
func (f fakeSource) Status(context.Context) (service.Status, error) {
	if f.err != nil {
		return service.Status{}, f.err
	}
	return service.Status{Root: f.root, Head: "abc", Counts: map[string]int{"convention": 1}}, nil
}

func newFake(t *testing.T) fakeSource {
	t.Helper()
	text := "Use integer cents for money."
	f := model.Fact{ID: model.NewID(model.Convention, "", text), Kind: model.Convention, Title: text, Scope: model.RepoWide(),
		Sources: []model.Source{{Path: "AGENTS.md", Start: 3, End: 3}}, Status: model.Active,
		Attrs: model.Attrs{Convention: &model.ConventionAttrs{Files: []string{"AGENTS.md"}, Always: true}}}
	ix := &model.Index{Facts: []model.Fact{f}}
	ix.Normalize()
	st, err := store.New(ix)
	if err != nil {
		t.Fatal(err)
	}
	return fakeSource{root: t.TempDir(), st: st}
}

// acme is the fixture repository's service, built once per test binary.
var acme struct {
	once sync.Once
	dir  string
	svc  *service.Service
	err  error
}

func TestMain(m *testing.M) {
	code := m.Run()
	if acme.dir != "" {
		os.RemoveAll(acme.dir)
	}
	os.Exit(code)
}

func acmeService(t *testing.T) *service.Service {
	t.Helper()
	acme.once.Do(func() {
		acme.dir, acme.err = os.MkdirTemp("", "httpapi-acme")
		if acme.err != nil {
			return
		}
		repo := filepath.Join(acme.dir, "acme")
		if acme.err = fixture.BuildAt(repo); acme.err != nil {
			return
		}
		acme.svc, acme.err = service.New(context.Background(), repo, service.Options{NoCache: true, NoHistory: true})
	})
	if acme.err != nil {
		t.Fatal(acme.err)
	}
	return acme.svc
}

const localHost = "127.0.0.1:7878"

func do(t *testing.T, h http.Handler, method, target string, body string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, target, strings.NewReader(body))
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	r.Host = localHost
	for k, v := range hdr {
		if k == "Host" {
			r.Host = v
			continue
		}
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func get(t *testing.T, h http.Handler, target string) *httptest.ResponseRecorder {
	t.Helper()
	return do(t, h, http.MethodGet, target, "", nil)
}

type wireError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Field   string `json:"field"`
	} `json:"error"`
}

func wantError(t *testing.T, w *httptest.ResponseRecorder, status int, code, field string) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status = %d, want %d; body %s", w.Code, status, w.Body)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q", ct)
	}
	var e wireError
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil {
		t.Fatalf("error body %q: %v", w.Body, err)
	}
	if e.Error.Code != code || e.Error.Field != field || e.Error.Message == "" {
		t.Fatalf("error = %+v, want code %q field %q", e.Error, code, field)
	}
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d; body %s", w.Code, w.Body)
	}
	var v T
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("body %q: %v", w.Body, err)
	}
	return v
}

func TestForeignHost403(t *testing.T) {
	h := New(newFake(t), Options{AllowedHosts: []string{"charthouse.internal"}})
	for _, host := range []string{"evil.example", "evil.example:7878", "127.0.0.1.evil.example", "", "localhost.evil:80"} {
		w := do(t, h, http.MethodGet, "/healthz", "", map[string]string{"Host": host})
		wantError(t, w, http.StatusForbidden, "forbidden", "")
	}
	for _, host := range []string{"localhost", "localhost:7878", "LOCALHOST:1", "127.0.0.1", "127.0.0.1:7878", "[::1]:7878", "::1", "[::1]", "charthouse.internal", "charthouse.internal:443"} {
		w := do(t, h, http.MethodGet, "/healthz", "", map[string]string{"Host": host})
		if w.Code != http.StatusOK {
			t.Errorf("host %q: status %d", host, w.Code)
		}
	}
	// The MCP endpoint is behind the same check.
	w := do(t, h, http.MethodPost, "/mcp", `{}`, map[string]string{"Host": "evil.example", "Content-Type": "application/json"})
	wantError(t, w, http.StatusForbidden, "forbidden", "")
}

func TestTokenRequired(t *testing.T) {
	h := New(newFake(t), Options{Token: "s3cret-token"})
	for name, auth := range map[string]string{
		"missing": "",
		"wrong":   "Bearer nope",
		"prefix":  "Bearer s3cret",
		"basic":   "Basic s3cret-token",
	} {
		w := do(t, h, http.MethodGet, "/v1/status", "", map[string]string{"Authorization": auth})
		wantError(t, w, http.StatusUnauthorized, "unauthorized", "")
		if got := w.Header().Get("WWW-Authenticate"); got != "Bearer" {
			t.Errorf("%s: WWW-Authenticate = %q", name, got)
		}
		if strings.Contains(w.Body.String(), "s3cret") {
			t.Errorf("%s: token echoed in body", name)
		}
	}
	for _, path := range []string{"/v1/status", "/healthz", "/v1/facts", "/nope"} {
		w := do(t, h, http.MethodGet, path, "", nil)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s without token: status %d", path, w.Code)
		}
	}
	w := do(t, h, http.MethodGet, "/v1/status", "", map[string]string{"Authorization": "Bearer s3cret-token"})
	if w.Code != http.StatusOK {
		t.Fatalf("right token: status %d, body %s", w.Code, w.Body)
	}
	w = do(t, h, http.MethodGet, "/v1/status", "", map[string]string{"Authorization": "bearer s3cret-token"})
	if w.Code != http.StatusOK {
		t.Fatalf("lower-case scheme: status %d", w.Code)
	}
}

func TestHealthz(t *testing.T) {
	h := New(newFake(t), Options{})
	w := get(t, h, "/healthz")
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"ok":true}` {
		t.Fatalf("healthz = %d %q", w.Code, w.Body)
	}
	for k, v := range map[string]string{"Cache-Control": "no-store", "X-Content-Type-Options": "nosniff"} {
		if got := w.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("CORS header set: %q", got)
	}
	wantError(t, get(t, h, "/nope"), http.StatusNotFound, "not_found", "")
	wantError(t, get(t, h, "/v1/context/extra"), http.StatusNotFound, "not_found", "")
	w = do(t, h, http.MethodDelete, "/healthz", "", nil)
	wantError(t, w, http.StatusMethodNotAllowed, "method_not_allowed", "")
	if got := w.Header().Get("Allow"); got != "GET, HEAD" {
		t.Errorf("Allow = %q", got)
	}
}

func TestStatusEndpoint(t *testing.T) {
	src := newFake(t)
	st := decode[service.Status](t, get(t, New(src, Options{}), "/v1/status"))
	if st.Head != "abc" || st.Counts["convention"] != 1 {
		t.Fatalf("status = %+v", st)
	}
	src.err = errors.New("boom")
	wantError(t, get(t, New(src, Options{}), "/v1/status"), http.StatusServiceUnavailable, "index_unavailable", "")
	wantError(t, get(t, New(src, Options{}), "/v1/context?path=a"), http.StatusServiceUnavailable, "index_unavailable", "")
}

func TestContextEndpoint(t *testing.T) {
	svc := acmeService(t)
	h := New(svc, Options{})
	abs := filepath.Join(svc.Root(), "services", "payments", "src", "refund.ts")
	q := url.Values{"path": {"./services/payments/src/refund.ts", abs}}
	got := decode[struct {
		Paths []string `json:"paths"`
		Text  string   `json:"text"`
	}](t, get(t, h, "/v1/context?"+q.Encode()))
	if len(got.Paths) != 2 || got.Paths[0] != "services/payments/src/refund.ts" || got.Paths[1] != got.Paths[0] {
		t.Fatalf("paths = %q", got.Paths)
	}
	for _, want := range []string{"@acme/payments", "Where a line disagrees with the code"} {
		if !strings.Contains(got.Text, want) {
			t.Errorf("briefing lacks %q:\n%s", want, got.Text)
		}
	}
	// Kinds filter and budget are passed through.
	only := decode[struct {
		Text string `json:"text"`
	}](t, get(t, h, "/v1/context?path=services/payments/src/refund.ts&kind=ownership&max_tokens=200"))
	if !strings.Contains(only.Text, "@acme/payments") {
		t.Errorf("ownership-only briefing lacks owner:\n%s", only.Text)
	}
	if len(only.Text) > len(got.Text) {
		t.Errorf("filtered briefing longer than full one")
	}
}

func TestSearchEndpoint(t *testing.T) {
	h := New(acmeService(t), Options{})
	got := decode[struct {
		Text    string       `json:"text"`
		Results []model.Fact `json:"results"`
	}](t, get(t, h, "/v1/search?q=idempotency&limit=3"))
	if len(got.Results) == 0 || len(got.Results) > 3 {
		t.Fatalf("results = %d; text %s", len(got.Results), got.Text)
	}
	if !strings.Contains(strings.ToLower(got.Text), "idempotency") {
		t.Errorf("text lacks query term:\n%s", got.Text)
	}
	dec := decode[struct {
		Results []model.Fact `json:"results"`
	}](t, get(t, h, "/v1/search?q=money&kind=decision"))
	for _, f := range dec.Results {
		if f.Kind != model.Decision {
			t.Errorf("kind filter leaked %s", f.Kind)
		}
	}
	none := get(t, h, "/v1/search?q=zzzqqqxx")
	if !strings.Contains(none.Body.String(), `"results":[]`) {
		t.Errorf("no-hit results not an empty array: %s", none.Body)
	}
}

func TestOwnersEndpoint(t *testing.T) {
	h := New(acmeService(t), Options{})
	type row struct {
		Path    string         `json:"path"`
		Owners  []string       `json:"owners"`
		Sources []model.Source `json:"sources"`
	}
	got := decode[struct {
		Owners []row `json:"owners"`
	}](t, get(t, h, "/v1/owners?path=services/payments/src/refund.ts&path=services/legacy-billing/index.ts"))
	if len(got.Owners) != 2 {
		t.Fatalf("owners = %+v", got.Owners)
	}
	if r := got.Owners[0]; r.Path != "services/payments/src/refund.ts" || strings.Join(r.Owners, " ") != "@acme/payments" || len(r.Sources) == 0 || r.Sources[0].Path != ".github/CODEOWNERS" {
		t.Errorf("payments row = %+v", r)
	}
	if r := got.Owners[1]; strings.Join(r.Owners, " ") != "@acme/billing" {
		t.Errorf("billing row = %+v", r)
	}
	wantError(t, get(t, h, "/v1/owners"), http.StatusBadRequest, "invalid_argument", "path")
}

func TestFactsEndpoint(t *testing.T) {
	svc := acmeService(t)
	h := New(svc, Options{})
	type resp struct {
		Facts     []model.Fact `json:"facts"`
		Truncated bool         `json:"truncated"`
	}
	all := decode[resp](t, get(t, h, "/v1/facts"))
	st, err := svc.Store(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n := len(st.Index().Facts); len(all.Facts) != min(n, maxFacts) || all.Truncated != (n > maxFacts) {
		t.Fatalf("all facts = %d (truncated %v), index has %d", len(all.Facts), all.Truncated, n)
	}
	dec := decode[resp](t, get(t, h, "/v1/facts?kind=decision"))
	if len(dec.Facts) == 0 {
		t.Fatal("no decisions")
	}
	for _, f := range dec.Facts {
		if f.Kind != model.Decision {
			t.Errorf("kind filter leaked %s", f.Kind)
		}
	}
	own := decode[resp](t, get(t, h, "/v1/facts?kind=ownership&path=services/payments/src/refund.ts"))
	found := false
	for _, f := range own.Facts {
		if f.Kind != model.Ownership {
			t.Errorf("kind filter leaked %s", f.Kind)
		}
		if f.Attrs.Ownership != nil && strings.Join(f.Attrs.Ownership.Owners, " ") == "@acme/payments" {
			found = true
		}
		if f.Attrs.Ownership != nil && strings.Join(f.Attrs.Ownership.Owners, " ") == "@acme/billing" {
			t.Errorf("billing rule applied to payments path")
		}
	}
	if !found {
		t.Errorf("payments owner rule missing: %+v", own.Facts)
	}
	empty := get(t, New(newFake(t), Options{}), "/v1/facts?path=no/such/dir/x.go&kind=incident")
	if !strings.Contains(empty.Body.String(), `"facts":[]`) {
		t.Errorf("empty facts not an array: %s", empty.Body)
	}
}

func TestErrorShape(t *testing.T) {
	h := New(newFake(t), Options{})
	many := strings.Repeat("path=a&", 21)
	long := strings.Repeat("a", 513)
	cases := []struct {
		target, field string
	}{
		{"/v1/context", "path"},
		{"/v1/context?path=", "path"},
		{"/v1/context?path=../outside", "path"},
		{"/v1/context?path=/etc/passwd", "path"},
		{"/v1/context?" + many, "path"},
		{"/v1/context?path=" + long, "path"},
		{"/v1/context?path=a&kind=bogus", "kind"},
		{"/v1/context?path=a&max_tokens=100", "max_tokens"},
		{"/v1/context?path=a&max_tokens=4001", "max_tokens"},
		{"/v1/context?path=a&max_tokens=x", "max_tokens"},
		{"/v1/context?path=a&offset=-1", "offset"},
		{"/v1/context?path=a&task=" + strings.Repeat("x", 501), "task"},
		{"/v1/search", "q"},
		{"/v1/search?q=%20", "q"},
		{"/v1/search?q=" + strings.Repeat("x", 257), "q"},
		{"/v1/search?q=a&limit=0", "limit"},
		{"/v1/search?q=a&limit=26", "limit"},
		{"/v1/search?q=a&kind=nope", "kind"},
		{"/v1/search?q=a&path=../x", "path"},
		{"/v1/facts?kind=nope", "kind"},
		{"/v1/facts?path=../x", "path"},
		{"/v1/owners?path=../x", "path"},
	}
	for _, c := range cases {
		t.Run(c.target[:min(len(c.target), 40)], func(t *testing.T) {
			wantError(t, get(t, h, c.target), http.StatusBadRequest, "invalid_argument", c.field)
		})
	}
	// The error body is plain JSON: no HTML escaping of the message.
	w := get(t, h, "/v1/context?path=a&kind=%3Cb%3E")
	if !strings.Contains(w.Body.String(), "<b>") {
		t.Errorf("message HTML-escaped: %s", w.Body)
	}
	// Oversized declared bodies are refused before any handler.
	r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("{}"))
	r.Host = localHost
	r.ContentLength = 2 << 20
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	wantError(t, rec, http.StatusRequestEntityTooLarge, "too_large", "")
}

func TestCrossOriginRejected(t *testing.T) {
	h := New(newFake(t), Options{})
	w := do(t, h, http.MethodPost, "/mcp", `{}`, map[string]string{"Sec-Fetch-Site": "cross-site", "Content-Type": "application/json"})
	wantError(t, w, http.StatusForbidden, "forbidden", "")
	w = do(t, h, http.MethodPost, "/v1/status", "", map[string]string{"Origin": "https://evil.example"})
	wantError(t, w, http.StatusForbidden, "forbidden", "")
	// Reads too: a page in the browser cannot even send a query.
	for _, hdr := range []map[string]string{
		{"Sec-Fetch-Site": "cross-site"},
		{"Sec-Fetch-Site": "same-site"},
		{"Origin": "https://evil.example"},
		{"Origin": "null"},
	} {
		w = do(t, h, http.MethodGet, "/v1/status", "", hdr)
		if w.Code != http.StatusForbidden {
			t.Errorf("GET with %v: status %d, want 403", hdr, w.Code)
		}
	}
	// Same-origin pages, typed URLs and non-browser clients still work.
	for _, hdr := range []map[string]string{
		nil,
		{"Sec-Fetch-Site": "none"},
		{"Sec-Fetch-Site": "same-origin"},
		{"Origin": "http://127.0.0.1:7878"},
	} {
		if w = do(t, h, http.MethodGet, "/healthz", "", hdr); w.Code != http.StatusOK {
			t.Errorf("GET with %v: status %d, want 200", hdr, w.Code)
		}
	}
}

func mcpPost(t *testing.T, h http.Handler, target, body string) map[string]any {
	t.Helper()
	w := do(t, h, http.MethodPost, target, body, map[string]string{
		"Accept":       "application/json, text/event-stream",
		"Content-Type": "application/json",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("POST %s: status %d, body %s", target, w.Code, w.Body)
	}
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("body %q: %v", w.Body, err)
	}
	if m["error"] != nil {
		t.Fatalf("JSON-RPC error: %v", m["error"])
	}
	return m
}

func TestMCPOverHTTP(t *testing.T) {
	h := New(newFake(t), Options{Version: "test"})
	init := mcpPost(t, h, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
	res := init["result"].(map[string]any)
	if info := res["serverInfo"].(map[string]any); info["name"] != "charthouse" || info["version"] != "test" {
		t.Errorf("serverInfo = %v", info)
	}
	list := mcpPost(t, h, "/mcp?client=claude-code", `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	var names []string
	for _, tool := range list["result"].(map[string]any)["tools"].([]any) {
		names = append(names, tool.(map[string]any)["name"].(string))
	}
	if fmt.Sprint(names) != "[charthouse_context charthouse_search]" {
		t.Fatalf("tools = %v", names)
	}
	call := mcpPost(t, h, "/mcp", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"charthouse_context","arguments":{"paths":["x.go"]}}}`)
	text := fmt.Sprint(call["result"])
	if !strings.Contains(text, "integer cents") {
		t.Errorf("tool call result = %s", text)
	}
}

func TestCheckBind(t *testing.T) {
	for _, c := range []struct {
		addr, token string
		ok          bool
	}{
		{"127.0.0.1:7878", "", true},
		{"127.0.0.2:7878", "", true},
		{"[::1]:1", "", true},
		{"localhost:1", "", true},
		{"0.0.0.0:7878", "", false},
		{"0.0.0.0:7878", "t", true},
		{":7878", "", false},
		{"[::]:7878", "", false},
		{"192.168.1.5:80", "", false},
		{"192.168.1.5:80", "t", true},
		{"example.com:80", "", false},
		{"no-port", "t", false},
	} {
		err := CheckBind(c.addr, c.token)
		if (err == nil) != c.ok {
			t.Errorf("CheckBind(%q, token=%v) = %v, want ok=%v", c.addr, c.token != "", err, c.ok)
		}
		if err != nil && c.token == "" && strings.Contains(c.addr, ":") && c.addr != "no-port" && !errors.Is(err, ErrTokenRequired) {
			t.Errorf("CheckBind(%q) error %v is not ErrTokenRequired", c.addr, err)
		}
	}
}
