// Package fixture builds acme-shop, the sample monorepo used by tests and
// demos, as a real git repository with a scripted history. The same script
// gives the same commit SHAs on every machine.
//
// The sources live in acme.txtar rather than as a real tree, so the
// sample's AGENTS.md and CLAUDE.md are never read as instructions by agents
// working on Charthouse, nor indexed when Charthouse indexes itself.
package fixture

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ravistakumar/charthouse/internal/repo/gittest"
	"github.com/ravistakumar/charthouse/internal/txtar"
)

//go:embed acme.txtar
var archive []byte

// Build creates acme-shop in a temporary directory and returns its path.
func Build(t testing.TB) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "acme")
	if err := BuildAt(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

// BuildAt creates acme-shop at dir, which must not exist or be empty.
func BuildAt(dir string) error {
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("fixture: %s is not empty", dir)
	}
	home, err := os.MkdirTemp("", "acme-home")
	if err != nil {
		return err
	}
	defer os.RemoveAll(home)
	if err := gittest.Init(dir, home); err != nil {
		return err
	}
	byStep := map[int][]txtar.File{}
	for _, f := range txtar.Parse(archive).Files {
		n, rest, ok := strings.Cut(f.Name, "/")
		i, err := strconv.Atoi(n)
		if !ok || err != nil {
			return fmt.Errorf("fixture: bad archive name %q", f.Name)
		}
		byStep[i] = append(byStep[i], txtar.File{Name: rest, Data: f.Data})
	}
	git := func(st step, args ...string) (string, error) { return gittest.Run(dir, home, st.date, args...) }
	shas := map[int]string{}
	for i := 1; i < len(steps); i++ {
		st := steps[i]
		for _, f := range byStep[i] {
			full := filepath.Join(dir, filepath.FromSlash(f.Name))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(full, f.Data, 0o644); err != nil {
				return err
			}
		}
		for _, mv := range st.moves {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, mv[1])), 0o755); err != nil {
				return err
			}
			if _, err := git(st, "mv", mv[0], mv[1]); err != nil {
				return err
			}
			// git leaves the emptied directories behind; a real checkout
			// would not have them, and they make "is gone" look wrong.
			for d := filepath.Dir(mv[0]); d != "." && os.Remove(filepath.Join(dir, d)) == nil; d = filepath.Dir(d) {
			}
		}
		for _, rm := range st.removes {
			if _, err := git(st, "rm", "-r", "-q", rm); err != nil {
				return err
			}
		}
		msg := st.msg
		if st.revertOf != 0 {
			first, _, _ := strings.Cut(steps[st.revertOf].msg, "\n")
			msg = fmt.Sprintf("Revert %q\n\nThis reverts commit %s.", first, shas[st.revertOf])
		}
		if _, err := git(st, "add", "-A"); err != nil {
			return err
		}
		if _, err := git(st, "commit", "-q", "-m", msg); err != nil {
			return err
		}
		out, err := git(st, "rev-parse", "HEAD")
		if err != nil {
			return err
		}
		shas[i] = strings.TrimSpace(out)
	}
	return nil
}
