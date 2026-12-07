// Package check flags facts that may be stale. It runs after the link stage
// and only writes Fact.Checks.
//
// Precision comes first: a false warning costs more than a missed one, so
// every check skips whatever it cannot be sure of. Each check is off when
// the config turns its code off.
//
//   - dead_path: a stated convention, an active or proposed decision (title
//     and body) or an incident lesson names a path (a backticked or bare word
//     that has a "/" or ends in a known source extension; not a URL, a host
//     path, a MIME type, a glob, an @scope or an option) that is in neither
//     the snapshot (as a file or a directory) nor, for nested sources,
//     under the source's directory, and that history says existed and is
//     gone. The message names the rename target and commit, or the commit
//     that removed it. Paths the snapshot never shows (gitignored, the
//     default and configured ignores, .env files) are never flagged, and
//     neither is a path that still exists under another directory (it may be
//     named relative to that directory). Without
//     history, or with a shallow one, the check does not run.
//   - dead_command: a convention runs "make <target>" (in a code span, or as
//     "run make <target>") and no Makefile from the source's directory up to
//     the root, nor any other Makefile in the repository, defines the
//     target. Makefiles with pattern rules, computed targets, .DEFAULT or
//     includes that cannot be followed are treated as defining everything.
//     Likewise "npm|pnpm|yarn run <script>" anywhere, and in a code span
//     "npm test|start", "pnpm <script>" and "yarn <script>" when the word is
//     not a built-in command, a dependency or a common tool binary, with no
//     such script in the nearest package.json. Commands that pick another
//     directory or workspace (make -C/-f, any option before the script) are
//     skipped.
//   - dead_pattern: a CODEOWNERS pattern, or a glob that scopes a convention,
//     whose literal prefix is not empty and has no file under it, and that
//     the snapshot is not merely hiding (ignored directories).
//   - broken_link: a decision superseded by an ADR number or file stem that
//     no decision in the index has; a convention from a CLAUDE.md, a .claude/
//     file or a file CLAUDE.md imports whose text "@imports" a .md file that
//     is not in the snapshot. The rules extractor separately warns about
//     unresolved import-only lines, which are not facts.
//   - conflict: a convention tells you to use npm, yarn, pnpm or bun (install,
//     ci, add, run, exec, dlx, or "use <manager>") while the lockfiles in the
//     nearest directory that has any (normally the root) all belong to one
//     other manager. Rules that also name the lockfile's manager or contain a
//     negation are skipped.
//
// Check.Path and Check.Line point at the source line holding the problem
// text, one check per source that holds it. Results are deterministic,
// sorted and deduplicated; running Apply twice adds nothing.
package check

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/md"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/repo"
	"github.com/ravistakumar/charthouse/internal/scope"
)

// Inputs are the files the checks read besides the facts and their sources
// (which the extractors already declare). Lockfiles are only tested for
// presence, which the index state covers through file names.
func Inputs() []string {
	return []string{
		"**/GNUmakefile",
		"**/makefile",
		"**/Makefile",
		"**/*.mk",
		"**/package.json",
		"**/.gitignore",
	}
}

// Apply adds Checks to facts.
func Apply(ix *model.Index, in extract.Input) {
	if ix == nil || in.Snapshot == nil {
		return
	}
	e := newEnv(in, ix)
	on := in.Config.CheckEnabled
	for i := range ix.Facts {
		f := &ix.Facts[i]
		var cs []model.Check
		if on(model.DeadPath) && e.h != nil && !e.h.Shallow {
			cs = append(cs, e.deadPaths(f)...)
		}
		if on(model.DeadCommand) {
			cs = append(cs, e.deadCommands(f)...)
		}
		if on(model.DeadPattern) {
			cs = append(cs, e.deadPatterns(f)...)
		}
		if on(model.BrokenLink) {
			cs = append(cs, e.brokenLinks(f)...)
		}
		if on(model.Conflict) {
			cs = append(cs, e.conflicts(f)...)
		}
		if len(cs) > 0 || len(f.Checks) > 0 {
			f.Checks = sortChecks(append(f.Checks, cs...))
		}
	}
}

func sortChecks(cs []model.Check) []model.Check {
	slices.SortFunc(cs, func(a, b model.Check) int {
		return cmp.Or(cmp.Compare(a.Code, b.Code), cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Message, b.Message))
	})
	cs = slices.Compact(cs)
	if len(cs) == 0 {
		return nil
	}
	return cs
}

// env is what the checks share: the snapshot's files and directories, a
// cache of source lines, and the parsed Makefiles and package.json files.
type env struct {
	snap   repo.Snapshot
	h      *repo.History
	cfg    config.Config
	ix     *model.Index
	files  []string
	dirs   map[string]bool
	tails  map[string]bool // every present path with leading segments dropped
	lines  map[string][]string
	ignore []*scope.Matcher
	makes  map[string]*makefile
	pkgs   map[string]*pkgJSON
}

func newEnv(in extract.Input, ix *model.Index) *env {
	e := &env{
		snap: in.Snapshot, h: in.History, cfg: in.Config, ix: ix,
		files: in.Snapshot.Files(),
		dirs:  map[string]bool{},
		tails: map[string]bool{},
		lines: map[string][]string{},
		makes: map[string]*makefile{},
		pkgs:  map[string]*pkgJSON{},
	}
	for _, f := range e.files {
		for d := path.Dir(f); d != "." && !e.dirs[d]; d = path.Dir(d) {
			e.dirs[d] = true
		}
		for rest := f; ; {
			_, after, ok := strings.Cut(rest, "/")
			if !ok {
				break
			}
			e.tails[after] = true
			for d := path.Dir(after); d != "."; d = path.Dir(d) {
				e.tails[d] = true
			}
			rest = after
		}
		if path.Base(f) == ".gitignore" {
			e.loadGitignore(f)
		}
	}
	return e
}

// loadGitignore compiles the positive patterns of one .gitignore. Negations
// are dropped: a path any pattern matches counts as possibly ignored.
func (e *env) loadGitignore(p string) {
	b, err := e.snap.ReadFile(p)
	if err != nil {
		return
	}
	base := dirOf(p)
	for _, l := range strings.Split(string(md.Normalize(b)), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "!") {
			continue
		}
		if m, err := scope.Compile(model.Pattern{Dialect: "github", Base: base, Expr: l}); err == nil {
			e.ignore = append(e.ignore, m)
		}
	}
}

// present reports whether p is a file or directory in the snapshot.
func (e *env) present(p string) bool {
	p = strings.TrimSuffix(p, "/")
	return p == "" || e.snap.Has(p) || e.dirs[p]
}

// hidden reports whether the snapshot would leave p out even if it exists:
// .env files, default and configured ignores, and gitignored paths.
func (e *env) hidden(p string) bool {
	p = strings.TrimSuffix(p, "/")
	for _, seg := range strings.Split(p, "/") {
		if l := strings.ToLower(seg); l == ".env" || strings.HasPrefix(l, ".env.") {
			return true
		}
	}
	for _, ig := range append(slices.Clone(config.DefaultIgnore), e.cfg.Ignore...) {
		if dir, ok := strings.CutSuffix(ig, "/"); ok {
			if extract.UnderDir(p, dir) || strings.HasPrefix(p, dir+"/") ||
				(!strings.Contains(dir, "/") && (strings.Contains(p, "/"+dir+"/") || strings.HasSuffix(p, "/"+dir))) {
				return true
			}
			continue
		}
		if repo.MatchGlob(ig, p) || (!strings.Contains(ig, "/") && repo.MatchGlob(ig, path.Base(p))) {
			return true
		}
	}
	for _, m := range e.ignore {
		if m.Match(p) || m.Match(p+"/x") {
			return true
		}
	}
	return false
}

// sourceLines returns a file's lines as md numbers them, or nil.
func (e *env) sourceLines(p string) []string {
	if l, ok := e.lines[p]; ok {
		return l
	}
	var l []string
	if b, err := e.snap.ReadFile(p); err == nil {
		l = strings.Split(string(md.Normalize(b)), "\n")
	}
	e.lines[p] = l
	return l
}

// where returns the source lines holding needle: for each file source of f,
// the first line in its range that contains it. When no source holds it,
// the first file source's start line.
func (e *env) where(f *model.Fact, needle string) []model.Source {
	var out []model.Source
	var first *model.Source
	for i := range f.Sources {
		s := &f.Sources[i]
		if s.Path == "" {
			continue
		}
		if first == nil {
			first = s
		}
		lines := e.sourceLines(s.Path)
		start, end := max(s.Start, 1), s.End
		if end < start {
			end = start
		}
		for n := start; n <= end && n <= len(lines); n++ {
			if needle != "" && strings.Contains(lines[n-1], needle) {
				out = append(out, model.Source{Path: s.Path, Start: n})
				break
			}
		}
	}
	if len(out) == 0 && first != nil {
		out = append(out, model.Source{Path: first.Path, Start: first.Start})
	}
	return out
}

func (e *env) at(f *model.Fact, needle, code, msg string) []model.Check {
	var out []model.Check
	for _, s := range e.where(f, needle) {
		out = append(out, model.Check{Code: code, Message: msg, Path: s.Path, Line: s.Start})
	}
	return out
}

// sourceDirs returns the distinct directories of f's file sources.
func sourceDirs(f *model.Fact) []string {
	var out []string
	for _, s := range f.Sources {
		if s.Path != "" && !slices.Contains(out, dirOf(s.Path)) {
			out = append(out, dirOf(s.Path))
		}
	}
	return out
}

// firstSource is f's first file source path, or "".
func firstSource(f *model.Fact) string {
	for _, s := range f.Sources {
		if s.Path != "" {
			return s.Path
		}
	}
	return ""
}

func dirOf(p string) string {
	d := path.Dir(p)
	if d == "." || d == "/" {
		return ""
	}
	return d
}

// ancestors returns dir and every directory above it, ending with "".
func ancestors(dir string) []string {
	out := []string{dir}
	for dir != "" {
		dir = dirOf(dir)
		out = append(out, dir)
	}
	return out
}

func join(dir, p string) string {
	if dir == "" {
		return p
	}
	return dir + "/" + p
}

// conventionText is the full text of a convention: Body when the title was
// cut, else Title.
func conventionText(f *model.Fact) string {
	if f.Body != "" {
		return f.Body
	}
	return f.Title
}

var codeSpan = regexp.MustCompile("(`+)([^`]+?)(`+)")

// codeSpans returns the trimmed contents of a text's code spans.
func codeSpans(text string) []string {
	var out []string
	for _, m := range codeSpan.FindAllStringSubmatch(text, -1) {
		if s := strings.TrimSpace(m[2]); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// withoutCode replaces code spans with a space.
func withoutCode(text string) string { return codeSpan.ReplaceAllString(text, " ") }

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
