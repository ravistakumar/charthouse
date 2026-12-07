package httpapi

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/ravistakumar/charthouse/internal/clients"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/query"
	"github.com/ravistakumar/charthouse/internal/store"
)

// Request limits, matching the MCP tool schemas.
const (
	maxPaths    = 20
	maxPathLen  = 512
	maxQueryLen = 256
	maxFacts    = 500
)

// argError is a bad request parameter.
type argError struct{ field, msg string }

func (e *argError) Error() string { return e.msg }

func badArg(field, format string, a ...any) *argError {
	return &argError{field: field, msg: fmt.Sprintf(format, a...)}
}

func writeArgError(w http.ResponseWriter, e *argError) {
	writeError(w, http.StatusBadRequest, CodeInvalidArgument, e.msg, e.field)
}

func (a *api) healthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *api) status(w http.ResponseWriter, r *http.Request) {
	st, err := a.src.Status(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, CodeIndexUnavailable, "index unavailable: "+err.Error(), "")
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// store returns the current index, writing a 503 on failure.
func (a *api) store(w http.ResponseWriter, r *http.Request) (*store.Store, bool) {
	st, err := a.src.Store(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, CodeIndexUnavailable, "index unavailable: "+err.Error(), "")
		return nil, false
	}
	return st, true
}

func (a *api) context(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	paths, aerr := a.paths(q, true)
	if aerr != nil {
		writeArgError(w, aerr)
		return
	}
	kinds, aerr := kinds(q)
	if aerr != nil {
		writeArgError(w, aerr)
		return
	}
	maxTokens, aerr := intParam(q, "max_tokens", query.DefaultTokens, query.MinTokens, query.MaxTokens)
	if aerr != nil {
		writeArgError(w, aerr)
		return
	}
	offset, aerr := intParam(q, "offset", 0, 0, -1)
	if aerr != nil {
		writeArgError(w, aerr)
		return
	}
	task := q.Get("task")
	if len(task) > 500 {
		writeArgError(w, badArg("task", "task is longer than 500 bytes"))
		return
	}
	st, ok := a.store(w, r)
	if !ok {
		return
	}
	client := a.opts.Client
	if client == "" {
		client = q.Get("client")
	}
	text := query.Context(st, query.ContextRequest{
		Paths:     paths,
		Task:      task,
		Kinds:     kinds,
		MaxTokens: maxTokens,
		Offset:    offset,
		Caps:      a.src.Caps(),
		Native:    clients.Native(clients.Normalize(client), st.Index().Facts),
	})
	writeJSON(w, http.StatusOK, struct {
		Paths []string `json:"paths"`
		Text  string   `json:"text"`
	}{paths, text})
}

func (a *api) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	text := q.Get("q")
	switch {
	case strings.TrimSpace(text) == "":
		writeArgError(w, badArg("q", "q is required"))
		return
	case len(text) > maxQueryLen:
		writeArgError(w, badArg("q", "q is over %d bytes", maxQueryLen))
		return
	}
	paths, aerr := a.paths(q, false)
	if aerr != nil {
		writeArgError(w, aerr)
		return
	}
	kinds, aerr := kinds(q)
	if aerr != nil {
		writeArgError(w, aerr)
		return
	}
	limit, aerr := intParam(q, "limit", query.DefaultLimit, 1, query.MaxLimit)
	if aerr != nil {
		writeArgError(w, aerr)
		return
	}
	st, ok := a.store(w, r)
	if !ok {
		return
	}
	hits := st.Search(text, kinds, paths, limit)
	results := make([]*model.Fact, 0, len(hits))
	for _, h := range hits {
		results = append(results, h.Fact)
	}
	writeJSON(w, http.StatusOK, struct {
		Text    string        `json:"text"`
		Results []*model.Fact `json:"results"`
	}{query.Search(st, query.SearchRequest{Query: text, Kinds: kinds, Paths: paths, Limit: limit}), results})
}

func (a *api) facts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	paths, aerr := a.paths(q, false)
	if aerr != nil {
		writeArgError(w, aerr)
		return
	}
	kinds, aerr := kinds(q)
	if aerr != nil {
		writeArgError(w, aerr)
		return
	}
	st, ok := a.store(w, r)
	if !ok {
		return
	}
	var applies map[string]bool
	if len(paths) > 0 {
		applies = map[string]bool{}
		for _, p := range paths {
			for _, m := range st.Applicable(p) {
				applies[m.Fact.ID] = true
			}
		}
	}
	out := make([]*model.Fact, 0)
	truncated := false
	all := st.Index().Facts
	for i := range all {
		f := &all[i]
		if applies != nil && !applies[f.ID] {
			continue
		}
		if len(kinds) > 0 && !hasKind(kinds, f.Kind) {
			continue
		}
		if len(out) == maxFacts {
			truncated = true
			break
		}
		out = append(out, f)
	}
	writeJSON(w, http.StatusOK, struct {
		Facts     []*model.Fact `json:"facts"`
		Truncated bool          `json:"truncated,omitempty"`
	}{out, truncated})
}

func (a *api) owners(w http.ResponseWriter, r *http.Request) {
	paths, aerr := a.paths(r.URL.Query(), true)
	if aerr != nil {
		writeArgError(w, aerr)
		return
	}
	st, ok := a.store(w, r)
	if !ok {
		return
	}
	type row struct {
		Path    string         `json:"path"`
		Owners  []string       `json:"owners"`
		Sources []model.Source `json:"sources"`
	}
	rows := make([]row, 0, len(paths))
	for _, p := range paths {
		o, src := st.Owners(p)
		if o == nil {
			o = []string{}
		}
		if src == nil {
			src = []model.Source{}
		}
		rows = append(rows, row{p, o, src})
	}
	writeJSON(w, http.StatusOK, struct {
		Owners []row `json:"owners"`
	}{rows})
}

// paths reads and normalises the repeatable path parameter.
func (a *api) paths(q url.Values, required bool) ([]string, *argError) {
	in := q["path"]
	switch {
	case len(in) == 0 && required:
		return nil, badArg("path", "at least one path is required")
	case len(in) > maxPaths:
		return nil, badArg("path", "at most %d paths", maxPaths)
	}
	root := a.src.Root()
	out := make([]string, 0, len(in))
	for _, p := range in {
		if len(p) > maxPathLen {
			return nil, badArg("path", "path is over %d bytes", maxPathLen)
		}
		n, err := query.NormalisePath(root, "", p)
		if err != nil {
			return nil, badArg("path", "path %q: %v", p, err)
		}
		out = append(out, n)
	}
	return out, nil
}

// kinds reads the repeatable, comma-separable kind parameter.
func kinds(q url.Values) ([]model.Kind, *argError) {
	var out []model.Kind
	for _, v := range q["kind"] {
		for _, k := range strings.Split(v, ",") {
			k = strings.TrimSpace(k)
			if k == "" {
				continue
			}
			if !model.ValidKind(model.Kind(k)) {
				return nil, badArg("kind", "unknown kind %q (want decision, convention, ownership, dependency or incident)", k)
			}
			if !hasKind(out, model.Kind(k)) {
				out = append(out, model.Kind(k))
			}
		}
	}
	return out, nil
}

func hasKind(ks []model.Kind, k model.Kind) bool {
	for _, v := range ks {
		if v == k {
			return true
		}
	}
	return false
}

// intParam reads an optional integer in [lo, hi] (hi < 0: no upper bound).
func intParam(q url.Values, name string, def, lo, hi int) (int, *argError) {
	s := q.Get(name)
	if s == "" {
		return def, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < lo || (hi >= 0 && n > hi) {
		if hi < 0 {
			return 0, badArg(name, "%s must be an integer of at least %d", name, lo)
		}
		return 0, badArg(name, "%s must be an integer from %d to %d", name, lo, hi)
	}
	return n, nil
}
