package mcpserver

import (
	"bytes"
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// lockedBuffer is a WriteCloser that is safe to read while the server writes.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *lockedBuffer) Close() error { return nil }
func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// A whole session piped in at once (printf … | charthouse mcp) gets every
// answer before the server exits, although stdin ends at once.
func TestPipedSessionIsAnswered(t *testing.T) {
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"pipe","version":"0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":"three","method":"tools/call","params":{"name":"charthouse_search","arguments":{"query":"money"}}}`,
	}, "\n") + "\n"
	out := &lockedBuffer{}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	srv := New(newSource(t, rule("MUST use the Money type for amounts.", "AGENTS.md")), Options{Version: "test"})
	if err := srv.Run(ctx, Stdio(io.NopCloser(strings.NewReader(in)), out, 10*time.Second)); err != nil && ctx.Err() == nil {
		t.Logf("Run: %v", err)
	}
	got := out.String()
	for _, want := range []string{`"id":1,"result"`, `"id":2,"result"`, `"id":"three","result"`, "Money type"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %s:\n%s", want, got)
		}
	}
}

func TestPendingCounts(t *testing.T) {
	var p pending
	p.read([]byte(`{"jsonrpc":"2.0","id":1,"method":"a"}` + "\n" + `{"jsonrpc":"2.0","method":"note"}` + "\n" + `[{"jsonrpc":"2.0","id":2,"method":"b"},{"jsonrpc":"2.0","id":3,"method":"c"}]` + "\n" + `{"jsonrpc":"2.0","id":4,"me`))
	if n := p.open(); n != 3 {
		t.Fatalf("open after reads = %d, want 3 (notification and the partial line do not count)", n)
	}
	p.read([]byte(`thod":"d"}` + "\n"))
	p.wrote([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}` + "\n" + `{"jsonrpc":"2.0","method":"notifications/message"}` + "\n"))
	p.wrote([]byte(`[{"jsonrpc":"2.0","id":2,"result":{}},{"jsonrpc":"2.0","id":3,"error":{"code":1,"message":"x"}}]` + "\n"))
	if n := p.open(); n != 1 {
		t.Fatalf("open = %d, want 1", n)
	}
}

// A long line arriving in small reads must cost time linear in its length,
// and the counter must not keep more than maxLine bytes of it. A request on
// the next line still counts.
func TestPendingLongLineIsLinearAndBounded(t *testing.T) {
	p := &pending{}
	chunk := bytes.Repeat([]byte("a"), 4096)
	start := time.Now()
	for range (32 << 20) / len(chunk) {
		p.read(chunk)
		if len(p.in.buf) > maxLine {
			t.Fatalf("buffered %d bytes", len(p.in.buf))
		}
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("32 MiB in 4 KiB reads took %v", d)
	}
	p.read([]byte("\n{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"ping\"}\n"))
	if p.open() != 1 {
		t.Fatalf("open %d, want 1", p.open())
	}
}
