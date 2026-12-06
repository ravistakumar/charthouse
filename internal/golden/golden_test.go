package golden

import (
	"path/filepath"
	"testing"
)

type recorder struct {
	testing.TB
	failed bool
}

func (r *recorder) Helper()                        {}
func (r *recorder) Errorf(string, ...any)          { r.failed = true }
func (r *recorder) Fatalf(format string, a ...any) { r.failed = true }

func TestAssertUpdateAndCompare(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x", "out.golden")
	assert(t, path, []byte("hello\n"), true)
	assert(t, path, []byte("hello\n"), false)

	r := &recorder{TB: t}
	assert(r, path, []byte("other\n"), false)
	if !r.failed {
		t.Fatal("differing output did not fail")
	}
}
