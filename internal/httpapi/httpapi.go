// Package httpapi serves Charthouse over HTTP: a small JSON API under /v1,
// a health check, and MCP over stateless Streamable HTTP at /mcp.
//
// Every route sits behind the same guards, outermost first: a Host header
// check (loopback names plus Options.AllowedHosts, against DNS rebinding),
// security headers, Go's cross-origin protection, one constant-time bearer
// token check when a token is set, and a 1 MiB request body limit. Errors
// are JSON: {"error":{"code":"…","message":"…","field":"…"}}.
//
// Error codes and statuses: invalid_argument 400, unauthorized 401,
// forbidden 403, not_found 404, method_not_allowed 405, too_large 413,
// internal 500, index_unavailable 503.
//
// Routes:
//
//	GET /healthz                                  {"ok":true}
//	GET /v1/status                                service.Status
//	GET /v1/context?path=&kind=&max_tokens=&offset=&client=   {"paths":[…],"text":"…"}
//	GET /v1/search?q=&kind=&path=&limit=          {"text":"…","results":[facts]}
//	GET /v1/facts?kind=&path=                     {"facts":[…],"truncated":true?}
//	GET /v1/owners?path=                          {"owners":[{"path","owners","sources"}]}
//	    /mcp                                      MCP (stateless, JSON responses)
//
// path and kind may repeat; kind also takes a comma-separated list.
package httpapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ravistakumar/charthouse/internal/mcpserver"
	"github.com/ravistakumar/charthouse/internal/service"
)

// Source is what the API serves; *service.Service satisfies it.
type Source interface {
	mcpserver.Source
	Status(ctx context.Context) (service.Status, error)
}

// Options configure the handler.
type Options struct {
	// Token is the bearer token every request must carry; "" means none
	// (allowed only on loopback binds, which CheckBind enforces).
	Token string
	// AllowedHosts are Host header names accepted besides the loopback
	// names, with or without a port.
	AllowedHosts []string
	// Client forces the client used for native-file dedupe; "" takes it
	// from the request's ?client= parameter, if any.
	Client  string
	Version string
}

// MaxBodyBytes is the largest request body accepted.
const MaxBodyBytes = 1 << 20

// Error codes.
const (
	CodeInvalidArgument  = "invalid_argument"
	CodeUnauthorized     = "unauthorized"
	CodeForbidden        = "forbidden"
	CodeNotFound         = "not_found"
	CodeMethodNotAllowed = "method_not_allowed"
	CodeTooLarge         = "too_large"
	CodeInternal         = "internal"
	CodeIndexUnavailable = "index_unavailable"
)

// New returns the HTTP handler for src.
func New(src Source, opts Options) http.Handler {
	a := &api{src: src, opts: opts}
	mux := http.NewServeMux()
	mux.Handle("/healthz", getOnly(a.healthz))
	mux.Handle("/v1/status", getOnly(a.status))
	mux.Handle("/v1/context", getOnly(a.context))
	mux.Handle("/v1/search", getOnly(a.search))
	mux.Handle("/v1/facts", getOnly(a.facts))
	mux.Handle("/v1/owners", getOnly(a.owners))
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		client := opts.Client
		if client == "" {
			client = r.URL.Query().Get("client")
		}
		return mcpserver.New(src, mcpserver.Options{Client: client, Version: opts.Version})
	}, &mcp.StreamableHTTPOptions{
		Stateless:           true,
		JSONResponse:        true,
		MaxRequestBodyBytes: MaxBodyBytes,
		// The SDK's own rebinding guard accepts loopback Host names only;
		// ours runs first and also admits AllowedHosts, so defer to it then.
		DisableLocalhostProtection: len(opts.AllowedHosts) > 0,
	}))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, CodeNotFound, "no such endpoint: "+r.URL.Path, "")
	})

	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusForbidden, CodeForbidden, "cross-origin request refused", "")
	}))

	var h http.Handler = mux
	h = limitBody(h)
	if opts.Token != "" {
		h = bearer(opts.Token, h)
	}
	h = cop.Handler(h)
	h = sameOriginReads(h)
	h = securityHeaders(h)
	h = hostCheck(opts.AllowedHosts, h)
	return h
}

type api struct {
	src  Source
	opts Options
}

// getOnly admits GET and HEAD, answering anything else with a JSON 405.
func getOnly(f http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeError(w, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method "+r.Method+" not allowed; use GET", "")
			return
		}
		f(w, r)
	})
}

// sameOriginReads refuses requests a browser marks as coming from another
// site, whatever the method. http.CrossOriginProtection already covers
// unsafe methods; this also stops a web page from sending GET queries.
// Clients that send neither Sec-Fetch-Site nor Origin, such as curl and MCP
// clients, are not browsers and pass.
func sameOriginReads(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if crossSite(r) {
			writeError(w, http.StatusForbidden, CodeForbidden, "cross-origin request refused", "")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func crossSite(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "cross-site", "same-site":
		return true
	case "same-origin", "none":
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	return err != nil || u.Host != r.Host
}

// hostCheck refuses requests whose Host header is not a loopback name or
// one of allowed.
func hostCheck(allowed []string, next http.Handler) http.Handler {
	ok := map[string]bool{"localhost": true, "127.0.0.1": true, "::1": true}
	for _, h := range allowed {
		if h = hostOnly(h); h != "" {
			ok[h] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ok[hostOnly(r.Host)] {
			writeSecurityHeaders(w)
			writeError(w, http.StatusForbidden, CodeForbidden, "host not allowed", "")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// hostOnly lower-cases a Host value and strips any port and IPv6 brackets.
func hostOnly(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeSecurityHeaders(w)
		next.ServeHTTP(w, r)
	})
}

func writeSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

// bearer requires "Authorization: Bearer <token>". Both sides are hashed
// before the constant-time compare so the token's length does not leak.
func bearer(token string, next http.Handler) http.Handler {
	want := sha256.Sum256([]byte(token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme, got, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		sum := sha256.Sum256([]byte(strings.TrimSpace(got)))
		if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(sum[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, http.StatusUnauthorized, CodeUnauthorized, "missing or wrong bearer token", "")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > MaxBodyBytes {
			writeError(w, http.StatusRequestEntityTooLarge, CodeTooLarge, "request body over 1 MiB", "")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
		next.ServeHTTP(w, r)
	})
}

type errorBody struct {
	Error apiError `json:"error"`
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

func writeError(w http.ResponseWriter, status int, code, msg, field string) {
	writeJSON(w, status, errorBody{apiError{Code: code, Message: msg, Field: field}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}
