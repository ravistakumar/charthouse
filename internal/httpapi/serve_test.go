package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// TestServeLogsOnce starts a real listener on a free loopback port. Sandboxes
// that forbid binding skip it; CI runs it.
func TestServeLogsOnce(t *testing.T) {
	var mu sync.Mutex
	var lines []string
	logf := func(format string, a ...any) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, fmt.Sprintf(format, a...))
	}
	ctx, cancel := context.WithCancel(t.Context())
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, "127.0.0.1:0", h, logf) }()

	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		n := len(lines)
		mu.Unlock()
		if n > 0 {
			break
		}
		select {
		case err := <-done:
			if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
				t.Skipf("binding is not permitted here: %v", err)
			}
			t.Fatalf("Serve returned before listening: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("Serve did not log that it is listening")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Serve: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "listening on http://127.0.0.1:") || lines[1] != "server stopped" {
		t.Errorf("log lines %q", lines)
	}
	for _, l := range lines {
		if strings.Contains(l, "charthouse:") {
			t.Errorf("Serve adds its own prefix; the caller's logger already does: %q", l)
		}
	}
}
