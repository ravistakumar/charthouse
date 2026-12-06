// Package golden compares test output with checked-in files.
//
// Run tests with -update to rewrite the files from the current output:
//
//	go test ./internal/query/ -update
package golden

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files from current output")

// Assert fails t unless got equals the contents of path. With -update it
// writes got to path instead.
func Assert(t testing.TB, path string, got []byte) {
	t.Helper()
	assert(t, path, got, *update)
}

func assert(t testing.TB, path string, got []byte, write bool) {
	t.Helper()
	if write {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("golden: %v", err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatalf("golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden: %v (run with -update to create it)", err)
	}
	if !bytes.Equal(want, got) {
		t.Errorf("golden: %s differs (run with -update to accept)\n--- want\n%s\n--- got\n%s", path, want, got)
	}
}

// Updating reports whether the tests run with -update, for tests that keep
// their expected output somewhere other than a golden file.
func Updating() bool { return *update }
