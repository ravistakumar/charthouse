// Package gittest builds throwaway git repositories for tests with a fully
// constructed environment: no system or global config, a temporary HOME,
// UTC, fixed identities and dates, no signing, no hooks. The same script
// gives the same commit SHAs on every machine.
package gittest

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ravistakumar/charthouse/internal/txtar"
)

// R is a test repository.
type R struct {
	t    testing.TB
	Dir  string
	home string
}

// New creates an empty repository with branch main.
func New(t testing.TB) *R {
	t.Helper()
	base := t.TempDir()
	r := &R{t: t, Dir: filepath.Join(base, "repo"), home: filepath.Join(base, "home")}
	if err := os.MkdirAll(r.home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Init(r.Dir, r.home); err != nil {
		t.Fatal(err)
	}
	return r
}

// FromTxtar creates a repository holding the archive's files, uncommitted.
func FromTxtar(t testing.TB, archive []byte) *R {
	r := New(t)
	for _, f := range txtar.Parse(archive).Files {
		r.Write(f.Name, string(f.Data))
	}
	return r
}

// Init creates a repository at dir using home as HOME.
func Init(dir, home string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	_, err := Run(dir, home, time.Time{}, "init", "-q", "--template=", "-b", "main")
	return err
}

// Env is the constructed environment for git at time when.
func Env(home string, when time.Time) []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"TZ=UTC",
		"LC_ALL=C",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_TERMINAL_PROMPT=0",
	}
	if !when.IsZero() {
		d := when.UTC().Format(time.RFC3339)
		env = append(env, "GIT_AUTHOR_DATE="+d, "GIT_COMMITTER_DATE="+d)
	}
	if tmp := os.Getenv("TMPDIR"); tmp != "" {
		env = append(env, "TMPDIR="+tmp)
	}
	return env
}

// Run runs git in dir with the constructed environment.
func Run(dir, home string, when time.Time, args ...string) (string, error) {
	full := append([]string{"-c", "commit.gpgsign=false", "-c", "core.hooksPath=" + os.DevNull, "-c", "init.defaultBranch=main"}, args...)
	cmd := exec.Command("git", full...)
	cmd.Dir = dir
	cmd.Env = Env(home, when)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return out.String(), &Error{Args: args, Err: err, Stderr: errb.String()}
	}
	return out.String(), nil
}

// Error is a failed git command.
type Error struct {
	Args   []string
	Err    error
	Stderr string
}

func (e *Error) Error() string {
	return "git " + strings.Join(e.Args, " ") + ": " + e.Err.Error() + ": " + e.Stderr
}

// Git runs git and fails the test on error.
func (r *R) Git(args ...string) string {
	r.t.Helper()
	out, err := Run(r.Dir, r.home, time.Time{}, args...)
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

// Write writes a file, creating directories.
func (r *R) Write(path, content string) {
	r.t.Helper()
	full := filepath.Join(r.Dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// Remove deletes a file from the work tree.
func (r *R) Remove(path string) {
	r.t.Helper()
	if err := os.RemoveAll(filepath.Join(r.Dir, filepath.FromSlash(path))); err != nil {
		r.t.Fatal(err)
	}
}

// Mv renames a tracked path with git mv.
func (r *R) Mv(from, to string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(r.Dir, filepath.FromSlash(to))), 0o755); err != nil {
		r.t.Fatal(err)
	}
	r.Git("mv", from, to)
}

// Commit stages everything and commits at time when, returning the SHA.
func (r *R) Commit(msg string, when time.Time) string {
	r.t.Helper()
	if _, err := Run(r.Dir, r.home, when, "add", "-A"); err != nil {
		r.t.Fatal(err)
	}
	if _, err := Run(r.Dir, r.home, when, "commit", "-q", "--allow-empty", "-m", msg); err != nil {
		r.t.Fatal(err)
	}
	return strings.TrimSpace(r.Git("rev-parse", "HEAD"))
}

// Day returns midnight UTC of the given date, for readable test scripts.
func Day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 12, 0, 0, 0, time.UTC) }
