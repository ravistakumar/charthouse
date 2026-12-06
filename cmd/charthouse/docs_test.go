package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ravistakumar/charthouse/internal/golden"
)

// docFiles hold ```console blocks whose "$ charthouse …" lines are run
// against the sample repository and compared with the lines that follow
// them. Run with -update to rewrite the outputs from the real ones, then
// review the diff.
//
// Conventions inside a checked block:
//   - the sample repository is shown as /tmp/acme, the working directory;
//   - "…" in an expected line matches anything (cache paths, for instance);
//   - a command ending in `; echo "exit $?"` also prints its exit code;
//   - "$ cd …" and "$ make …" lines are skipped.
var docFiles = []string{"../../docs/usage.md"}

const docRepo = "/tmp/acme"

func TestDocExamples(t *testing.T) {
	for _, f := range docFiles {
		t.Run(filepath.Base(f), func(t *testing.T) {
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			out, n := checkDoc(t, string(src))
			if n == 0 {
				t.Fatal("no checked examples found")
			}
			if golden.Updating() && out != string(src) {
				if err := os.WriteFile(f, []byte(out), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// checkDoc runs every example in src and returns src with the real outputs
// written in, and the number of examples run.
func checkDoc(t *testing.T, src string) (string, int) {
	lines := strings.Split(src, "\n")
	var out []string
	n := 0
	for i := 0; i < len(lines); i++ {
		out = append(out, lines[i])
		if strings.TrimSpace(lines[i]) != "```console" {
			continue
		}
		// Collect the block.
		j := i + 1
		for j < len(lines) && strings.TrimSpace(lines[j]) != "```" {
			j++
		}
		block := lines[i+1 : j]
		for k := 0; k < len(block); {
			cmd := block[k]
			k++
			start := k
			for k < len(block) && !strings.HasPrefix(block[k], "$ ") {
				k++
			}
			want := block[start:k]
			out = append(out, cmd)
			if !strings.HasPrefix(cmd, "$ charthouse ") {
				out = append(out, want...)
				continue
			}
			n++
			got := runDocCommand(t, strings.TrimPrefix(cmd, "$ "))
			if !matchLines(want, got) {
				if !golden.Updating() {
					t.Errorf("line %d: %s\n--- doc\n%s\n--- real\n%s", i+1, cmd, strings.Join(want, "\n"), strings.Join(got, "\n"))
				}
				want = got
			}
			out = append(out, want...)
		}
		if j < len(lines) {
			out = append(out, lines[j])
		}
		i = j
	}
	return strings.Join(out, "\n"), n
}

func runDocCommand(t *testing.T, line string) []string {
	t.Helper()
	const echoExit = `; echo "exit $?"`
	showExit := strings.HasSuffix(line, echoExit)
	line = strings.TrimSuffix(line, echoExit)
	args, err := shellWords(line)
	if err != nil || len(args) < 2 || args[0] != "charthouse" {
		t.Fatalf("cannot run %q: %v", line, err)
	}
	args = args[1:]
	index := filepath.Join(t.TempDir(), "index.jsonl")
	// Common flags go right after the command name; the doc's own flags and
	// arguments follow unchanged.
	if args[0] != "help" && args[0] != "version" && !strings.HasPrefix(args[0], "-") {
		args = append([]string{args[0], "--repo", fxDir, "--index", index}, args[1:]...)
	}
	var o, e bytes.Buffer
	code := run(args, &o, &e)
	text := o.String() + e.String()
	if showExit {
		text += fmt.Sprintf("exit %d\n", code)
	}
	real, _ := filepath.EvalSymlinks(fxDir)
	for _, p := range []string{real, fxDir} {
		text = strings.ReplaceAll(text, p, docRepo)
	}
	text = strings.ReplaceAll(text, index, "…/charthouse/…/index.jsonl")
	return strings.Split(strings.TrimRight(text, "\n"), "\n")
}

// matchLines reports whether got matches want line by line, where "…" in a
// wanted line matches any text.
func matchLines(want, got []string) bool {
	if len(want) != len(got) {
		return false
	}
	for i := range want {
		w := strings.TrimRight(want[i], " ")
		g := strings.TrimRight(got[i], " ")
		if !strings.Contains(w, "…") {
			if w != g {
				return false
			}
			continue
		}
		parts := strings.Split(w, "…")
		for p := range parts {
			parts[p] = regexp.QuoteMeta(parts[p])
		}
		if !regexp.MustCompile("^" + strings.Join(parts, ".*") + "$").MatchString(g) {
			return false
		}
	}
	return true
}

// shellWords splits a command line on spaces, honouring single and double
// quotes. It is enough for the examples in the docs, not a shell.
func shellWords(s string) ([]string, error) {
	var words []string
	var cur strings.Builder
	in := false
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '"' || r == '\'':
			quote, in = r, true
		case r == ' ':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unclosed quote")
	}
	if in {
		words = append(words, cur.String())
	}
	return words, nil
}

func TestShellWords(t *testing.T) {
	got, err := shellWords(`charthouse search "who owns checkout" --limit 3 'a b'`)
	want := []string{"charthouse", "search", "who owns checkout", "--limit", "3", "a b"}
	if err != nil || strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q, %v", got, err)
	}
	if !matchLines([]string{"index    …/index.jsonl"}, []string{"index    /x/y/index.jsonl"}) {
		t.Error("wildcard did not match")
	}
	if matchLines([]string{"a"}, []string{"a", "b"}) {
		t.Error("extra line matched")
	}
}
