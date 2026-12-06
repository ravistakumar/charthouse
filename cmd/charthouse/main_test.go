package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ravistakumar/charthouse/internal/fixture"
	"github.com/ravistakumar/charthouse/internal/golden"
	"github.com/ravistakumar/charthouse/internal/repo/gittest"
)

var fxDir string

// TestMain builds the sample repo once for the whole package.
func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "charthouse-cmd-")
	if err != nil {
		panic(err)
	}
	fxDir = filepath.Join(tmp, "acme")
	if err := fixture.BuildAt(fxDir); err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(tmp)
	os.Exit(code)
}

// acme is the sample repo; tests must not modify it.
func acme(t *testing.T) string { t.Helper(); return fxDir }

func charthouse(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var o, e bytes.Buffer
	code = run(args, &o, &e)
	return o.String(), e.String(), code
}

func TestUsage(t *testing.T) {
	if _, _, code := charthouse(t); code != exitUsage {
		t.Errorf("no args: exit %d, want 2", code)
	}
	if out, _, code := charthouse(t, "help"); code != exitOK || !strings.Contains(out, "doctor") {
		t.Errorf("help: exit %d, %q", code, out)
	}
	if _, errOut, code := charthouse(t, "frobnicate"); code != exitUsage || !strings.Contains(errOut, "unknown command") {
		t.Errorf("unknown: exit %d, %q", code, errOut)
	}
	if _, _, code := charthouse(t, "context", "--nope"); code != exitUsage {
		t.Errorf("bad flag: exit %d", code)
	}
	if _, _, code := charthouse(t, "version", "-h"); code != exitOK {
		t.Errorf("-h: exit %d", code)
	}
}

func TestVersionJSON(t *testing.T) {
	out, _, code := charthouse(t, "version", "--json")
	var v map[string]string
	if code != exitOK || json.Unmarshal([]byte(out), &v) != nil || v["version"] == "" {
		t.Fatalf("exit %d, %q", code, out)
	}
}

func TestIndexTwiceIdentical(t *testing.T) {
	dir := acme(t)
	tmp := t.TempDir()
	for i, name := range []string{"a.jsonl", "b.jsonl"} {
		// Separate caches, so the second run rebuilds from scratch.
		cache := filepath.Join(tmp, "cache"+name)
		if _, errOut, code := charthouse(t, "index", "--repo", dir, "--index", cache, "--out", filepath.Join(tmp, name)); code != exitOK {
			t.Fatalf("run %d: exit %d: %s", i, code, errOut)
		}
	}
	a, _ := os.ReadFile(filepath.Join(tmp, "a.jsonl"))
	b, _ := os.ReadFile(filepath.Join(tmp, "b.jsonl"))
	if len(a) == 0 || !bytes.Equal(a, b) {
		t.Fatalf("index not byte-identical (%d vs %d bytes)", len(a), len(b))
	}
	if _, err := os.Stat(filepath.Join(dir, ".charthouse")); !os.IsNotExist(err) {
		t.Fatal("wrote inside the repo")
	}
}

func TestRefusesToWriteInsideRepo(t *testing.T) {
	dir := acme(t)
	_, errOut, code := charthouse(t, "index", "--repo", dir, "--index", filepath.Join(t.TempDir(), "c.jsonl"), "--out", filepath.Join(dir, "x.jsonl"))
	if code != exitFailure || !strings.Contains(errOut, "never writes inside") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	_, errOut, code = charthouse(t, "status", "--repo", dir, "--index", filepath.Join(dir, "idx.jsonl"))
	if code != exitFailure || !strings.Contains(errOut, "never writes inside") {
		t.Fatalf("status with in-repo index: exit %d: %s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "x.jsonl")); !os.IsNotExist(err) {
		t.Fatal("file written inside the repo")
	}
}

func TestContextAndOwners(t *testing.T) {
	dir := acme(t)
	cache := filepath.Join(t.TempDir(), "c.jsonl")
	out, errOut, code := charthouse(t, "context", "--repo", dir, "--index", cache, "services/payments/src/refund.ts")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{"# services/payments/src/refund.ts", "owners: @acme/payments", "INC-482", "trust the code"} {
		if !strings.Contains(out, want) {
			t.Errorf("briefing lacks %q:\n%s", want, out)
		}
	}
	// Absolute paths inside the repo work; paths outside it are usage errors.
	if _, _, code := charthouse(t, "context", "--repo", dir, "--index", cache, filepath.Join(dir, "services/payments/src/refund.ts")); code != exitOK {
		t.Errorf("absolute path: exit %d", code)
	}
	if _, _, code := charthouse(t, "context", "--repo", dir, "--index", cache, "/etc/passwd"); code != exitUsage {
		t.Errorf("outside path: exit %d", code)
	}
	if _, _, code := charthouse(t, "context", "--repo", dir, "--index", cache, "--kinds", "rumour", "x"); code != exitUsage {
		t.Errorf("bad kind: exit %d", code)
	}
	out, _, code = charthouse(t, "owners", "--repo", dir, "--index", cache, "--json", "services/payments/src/refund.ts")
	var rows []struct {
		Path   string   `json:"path"`
		Owners []string `json:"owners"`
	}
	if code != exitOK || json.Unmarshal([]byte(out), &rows) != nil || len(rows) != 1 || strings.Join(rows[0].Owners, ",") != "@acme/payments" {
		t.Fatalf("owners: exit %d, %s", code, out)
	}
}

func TestSearch(t *testing.T) {
	dir := acme(t)
	cache := filepath.Join(t.TempDir(), "c.jsonl")
	out, _, code := charthouse(t, "search", "--repo", dir, "--index", cache, "double", "refunds")
	if code != exitOK || !strings.Contains(out, "INC-482") {
		t.Fatalf("exit %d: %s", code, out)
	}
	if _, _, code := charthouse(t, "search", "--repo", dir, "--index", cache); code != exitUsage {
		t.Errorf("empty query: exit %d", code)
	}
}

func TestContextEmptyRepo(t *testing.T) {
	r := gittest.New(t)
	r.Write("main.go", "package main\n")
	r.Commit("init", gittest.Day(2026, 1, 5))
	cache := filepath.Join(t.TempDir(), "c.jsonl")
	out, errOut, code := charthouse(t, "context", "--repo", r.Dir, "--index", cache, "main.go")
	if code != exitOK || !strings.Contains(out, "No recorded conventions") {
		t.Fatalf("exit %d: %q %s", code, out, errOut)
	}
	out, _, code = charthouse(t, "doctor", "--strict", "--repo", r.Dir, "--index", cache)
	if code != exitOK || !strings.Contains(out, "no findings") {
		t.Fatalf("doctor: exit %d: %q", code, out)
	}
}

func TestUnbornRepo(t *testing.T) {
	r := gittest.New(t)
	r.Write("AGENTS.md", "- Never commit secrets.\n")
	cache := filepath.Join(t.TempDir(), "c.jsonl")
	out, errOut, code := charthouse(t, "status", "--repo", r.Dir, "--index", cache)
	if code != exitOK || !strings.Contains(out, "(no commits)") {
		t.Fatalf("exit %d: %q %s", code, out, errOut)
	}
}

func TestNotARepo(t *testing.T) {
	_, errOut, code := charthouse(t, "status", "--repo", t.TempDir())
	if code != exitFailure || errOut == "" {
		t.Fatalf("exit %d: %q", code, errOut)
	}
}

func TestServeRefusesPublicBind(t *testing.T) {
	t.Setenv("CHARTHOUSE_TOKEN", "")
	_, errOut, code := charthouse(t, "serve", "--repo", acme(t), "--addr", "0.0.0.0:7878")
	if code != exitUsage || !strings.Contains(errOut, "token") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	empty := filepath.Join(t.TempDir(), "tok")
	os.WriteFile(empty, []byte("\n"), 0o600)
	if _, _, code := charthouse(t, "serve", "--repo", acme(t), "--addr", "0.0.0.0:7878", "--token-file", empty); code != exitUsage {
		t.Fatalf("empty token file: exit %d", code)
	}
}

func TestRefundBriefingGolden(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "c.jsonl")
	out, errOut, code := charthouse(t, "context", "--repo", acme(t), "--index", cache, "--client", "claude-code", "services/payments/src/refund.ts")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	golden.Assert(t, "testdata/refund.golden", []byte(out))
}

func TestDoctorStrictOnFixture(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "c.jsonl")
	out, errOut, code := charthouse(t, "doctor", "--strict", "--repo", acme(t), "--index", cache)
	if code != exitFindings {
		t.Fatalf("exit %d, want 3: %s %s", code, out, errOut)
	}
	golden.Assert(t, "testdata/doctor.golden", []byte(out))
	for _, lookalike := range []string{"make test", "application/json", "example.com", "packages/api-client", "local.settings.json"} {
		if strings.Contains(out, lookalike) {
			t.Errorf("look-alike %q flagged:\n%s", lookalike, out)
		}
	}
	// Without --strict the same findings exit 0.
	if _, _, code := charthouse(t, "doctor", "--repo", acme(t), "--index", cache); code != exitOK {
		t.Errorf("doctor without --strict: exit %d", code)
	}
}

// The README shows the refund briefing; it must be the real output.
// TestReadmeShowsRealBriefing keeps the sample briefing shown in the README,
// the demo walkthrough and the demo transcript equal to the real one.
func TestReadmeShowsRealBriefing(t *testing.T) {
	golden, err := os.ReadFile("testdata/refund.golden")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"../../README.md", "../../examples/demo/README.md", "../../examples/demo/transcript.txt"} {
		doc, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(doc), string(golden)) {
			t.Errorf("%s: the sample briefing differs from testdata/refund.golden; copy the golden in (and rerun make demo for the transcript)", f)
		}
	}
}
