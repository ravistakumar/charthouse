package fixture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ravistakumar/charthouse/internal/repo/gittest"
)

// HeadSHA pins the fixture's HEAD. If it changes, the history script or
// git's object format changed; update it together with the goldens.
const HeadSHA = "07d357f415d5ead3b10488bfde968ed49b88539a"

func TestFixtureSHAsStable(t *testing.T) {
	dir := Build(t)
	out, err := gittest.Run(dir, t.TempDir(), day(2026, 6, 1), "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out); got != HeadSHA {
		t.Fatalf("HEAD %s, pinned %s", got, HeadSHA)
	}
	log, _ := gittest.Run(dir, t.TempDir(), day(2026, 6, 1), "log", "--format=%s")
	if n := len(strings.Split(strings.TrimSpace(log), "\n")); n != 20 {
		t.Fatalf("%d commits", n)
	}
}

func TestFixtureHasPlants(t *testing.T) {
	dir := Build(t)
	read := func(p string) string {
		b, err := os.ReadFile(filepath.Join(dir, p))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	c := read("CONTRIBUTING.md")
	for _, s := range []string{"src/legacy/money", "make lint-legacy", "npm install", "packages/api-client/"} {
		if !strings.Contains(c, s) {
			t.Errorf("CONTRIBUTING.md lacks %q", s)
		}
	}
	if strings.Contains(read("Makefile"), "lint-legacy") {
		t.Error("Makefile still has lint-legacy")
	}
	for _, gone := range []string{"src/legacy/money/money.ts", "src/legacy", "services/legacy-billing/index.ts"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); err == nil {
			t.Errorf("%s should be gone", gone)
		}
	}
}
