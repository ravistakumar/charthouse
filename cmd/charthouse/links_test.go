package main

import (
	"bytes"
	"context"
	"os"
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/ravistakumar/charthouse/internal/repo"
)

// mdLink matches the target of an inline markdown link or image.
var mdLink = regexp.MustCompile(`\]\(([^)\s]+)\)`)

// TestDocLinksResolve checks that every relative link in the repository's
// markdown points at a file git would publish: tracked, or new and not
// ignored. A link to an ignored file works on the author's machine and is
// broken for everyone else.
func TestDocLinksResolve(t *testing.T) {
	ctx := context.Background()
	r, err := repo.Open(ctx, ".")
	if err != nil {
		t.Skip("not in a git work tree:", err)
	}
	out, err := repo.Git(ctx, r.Root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]bool{}
	dirs := map[string]bool{}
	for _, f := range bytes.Split(out, []byte{0}) {
		if len(f) == 0 {
			continue
		}
		p := string(f)
		if _, err := os.Stat(path.Join(r.Root, p)); err != nil {
			continue // deleted in the work tree
		}
		files[p] = true
		for d := path.Dir(p); d != "."; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	checked := 0
	for f := range files {
		if !strings.HasSuffix(f, ".md") || strings.Contains(f, "/testdata/") {
			continue
		}
		src, err := os.ReadFile(path.Join(r.Root, f))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			for _, m := range mdLink.FindAllStringSubmatch(line, -1) {
				target := m[1]
				if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") ||
					strings.HasPrefix(target, "#") || strings.HasPrefix(target, "/") {
					continue
				}
				target, _, _ = strings.Cut(target, "#")
				target, _, _ = strings.Cut(target, "?")
				p := path.Clean(path.Join(path.Dir(f), target))
				checked++
				if !files[p] && !dirs[p] {
					t.Errorf("%s:%d: link %q points at %s, which git does not publish", f, i+1, m[1], p)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no relative links found")
	}
}
