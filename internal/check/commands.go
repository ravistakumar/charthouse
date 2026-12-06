package check

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/ravistakumar/charthouse/internal/md"
	"github.com/ravistakumar/charthouse/internal/model"
)

func (e *env) deadCommands(f *model.Fact) []model.Check {
	if f.Kind != model.Convention {
		return nil
	}
	text := conventionText(f)
	src := firstSource(f)
	var out []model.Check
	for _, c := range makeCommands(text) {
		if msg := e.missingTarget(dirOf(src), c.target); msg != "" {
			out = append(out, e.at(f, c.needle, model.DeadCommand, `"make `+c.target+`": `+msg)...)
		}
	}
	for _, c := range scriptCommands(text) {
		if msg := e.missingScript(dirOf(src), c); msg != "" {
			out = append(out, e.at(f, c.needle, model.DeadCommand, `"`+c.display+`": `+msg)...)
		}
	}
	return out
}

// ---- make ----

type makeCmd struct{ target, needle string }

var (
	runMakeRe = regexp.MustCompile(`(?i)\brun\s+make\s+([A-Za-z0-9_][\w.\-/]*)`)
	targetRe  = regexp.MustCompile(`^[A-Za-z0-9_][\w.\-/]*$`)
)

// makeCommands finds make targets: in code spans starting with "make ",
// and as "run make <target>" in plain text.
func makeCommands(text string) []makeCmd {
	var out []makeCmd
	for _, s := range codeSpans(text) {
		words := strings.Fields(s)
		if len(words) < 2 || words[0] != "make" {
			continue
		}
		var targets []string
		ok := true
	scan:
		for _, w := range words[1:] {
			switch {
			case w == "-C" || w == "-f" || w == "-I" || strings.HasPrefix(w, "-C") || strings.HasPrefix(w, "-f") ||
				strings.HasPrefix(w, "--directory") || strings.HasPrefix(w, "--file") || strings.HasPrefix(w, "--makefile"):
				ok = false
				break scan
			case strings.HasPrefix(w, "-"), strings.Contains(w, "="), isNumber(w):
				continue
			case targetRe.MatchString(w):
				targets = append(targets, w)
			default:
				break scan // shell syntax: &&, ;, |, >
			}
		}
		if !ok {
			continue
		}
		for _, t := range targets {
			out = append(out, makeCmd{target: t, needle: "make " + targets[0]})
		}
	}
	for _, m := range runMakeRe.FindAllStringSubmatch(withoutCode(text), -1) {
		t := strings.TrimRight(m[1], ".:-/")
		if targetRe.MatchString(t) {
			out = append(out, makeCmd{target: t, needle: "make " + t})
		}
	}
	return out
}

func isNumber(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// makefile is what a Makefile defines. Uncertain means it may define any
// target (pattern rules, computed names, .DEFAULT, unfollowable includes).
type makefile struct {
	path      string
	targets   map[string]bool
	patterns  [][2]string // prefix, suffix of "%" pattern rules
	uncertain bool
}

func (m *makefile) defines(t string) bool {
	if m.uncertain || m.targets[t] {
		return true
	}
	for _, p := range m.patterns {
		if len(t) > len(p[0])+len(p[1]) && strings.HasPrefix(t, p[0]) && strings.HasSuffix(t, p[1]) {
			return true
		}
	}
	return false
}

// makefileIn returns the makefile make would read in dir, or nil.
func (e *env) makefileIn(dir string) *makefile {
	if m, ok := e.makes[dir]; ok {
		return m
	}
	var m *makefile
	for _, name := range []string{"GNUmakefile", "makefile", "Makefile"} {
		if p := join(dir, name); e.snap.Has(p) {
			m = &makefile{path: p, targets: map[string]bool{}}
			e.parseMake(m, dir, p, map[string]bool{})
			break
		}
	}
	e.makes[dir] = m
	return m
}

var includeRe = regexp.MustCompile(`^(-include|sinclude|include)\s+(.*)$`)

func (e *env) parseMake(m *makefile, dir, p string, seen map[string]bool) {
	if seen[p] || len(seen) > 20 {
		m.uncertain = m.uncertain || len(seen) > 20
		return
	}
	seen[p] = true
	b, err := e.snap.ReadFile(p)
	if err != nil {
		m.uncertain = true
		return
	}
	raw := strings.Split(string(md.Normalize(b)), "\n")
	var lines []string
	for i := 0; i < len(raw); i++ {
		l := raw[i]
		for strings.HasSuffix(l, `\`) && i+1 < len(raw) {
			i++
			l = strings.TrimSuffix(l, `\`) + " " + raw[i]
		}
		lines = append(lines, l)
	}
	inDefine := false
	for _, l := range lines {
		if strings.HasPrefix(l, "\t") {
			continue // recipe
		}
		if i := strings.IndexByte(l, '#'); i >= 0 {
			l = l[:i]
		}
		l = strings.TrimSpace(l)
		if inDefine {
			if strings.HasPrefix(l, "endef") {
				inDefine = false
			}
			continue
		}
		if strings.HasPrefix(l, "define ") || l == "define" {
			inDefine = true
			continue
		}
		if mm := includeRe.FindStringSubmatch(l); mm != nil {
			for _, inc := range strings.Fields(mm[2]) {
				ip := path.Clean(join(dir, inc))
				if strings.ContainsAny(inc, "$*?[") || strings.HasPrefix(ip, "..") || !e.snap.Has(ip) {
					m.uncertain = true
					continue
				}
				e.parseMake(m, dir, ip, seen)
			}
			continue
		}
		i := strings.IndexByte(l, ':')
		if i <= 0 || strings.Contains(l[:i], "=") {
			continue
		}
		rest := l[i+1:]
		if strings.HasPrefix(rest, "=") || strings.HasPrefix(rest, ":=") || strings.HasPrefix(rest, "::=") {
			continue // := ::= :::= assignments
		}
		for _, t := range strings.Fields(l[:i]) {
			switch {
			case strings.Contains(t, "$"), t == ".DEFAULT", t == "%":
				m.uncertain = true
			case strings.Contains(t, "%"):
				pre, suf, _ := strings.Cut(t, "%")
				m.patterns = append(m.patterns, [2]string{pre, suf})
			case strings.HasPrefix(t, "."):
				// .PHONY and other special targets define nothing.
			default:
				m.targets[t] = true
			}
		}
	}
}

// missingTarget returns why target is dead, or "" when some Makefile may
// define it (or there is none to ask).
func (e *env) missingTarget(dir, target string) string {
	var chain []*makefile
	for _, d := range ancestors(dir) {
		if m := e.makefileIn(d); m != nil {
			chain = append(chain, m)
		}
	}
	if len(chain) == 0 {
		return ""
	}
	for _, m := range chain {
		if m.defines(target) || e.implicitTarget(dirOf(m.path), target) {
			return ""
		}
	}
	// A target defined in any other Makefile is probably run from there.
	for _, f := range e.files {
		switch path.Base(f) {
		case "GNUmakefile", "makefile", "Makefile":
			if m := e.makefileIn(dirOf(f)); m != nil && m.targets[target] {
				return ""
			}
		}
	}
	var names []string
	for _, m := range chain {
		names = append(names, m.path)
	}
	return "no target " + target + " in " + strings.Join(names, " or ")
}

// implicitTarget reports whether make could build target without a rule:
// it names an existing file, or a file it can be built from (foo from foo.c).
func (e *env) implicitTarget(dir, target string) bool {
	p := join(dir, target)
	if e.present(p) {
		return true
	}
	prefix := p + "."
	i, _ := slices.BinarySearch(e.files, prefix)
	return i < len(e.files) && strings.HasPrefix(e.files[i], prefix) && !strings.Contains(e.files[i][len(prefix):], "/")
}

// ---- package scripts ----

type scriptCmd struct {
	manager, script, display, needle string
	short                            bool // "pnpm x", not "pnpm run x"
}

var runScriptRe = regexp.MustCompile(`\b(npm|pnpm|yarn)\s+(run|run-script)\s+(\S+)`)

func cleanScript(s string) (string, bool) {
	s = strings.TrimRight(s, ".,;:)!?`'\"")
	if s == "" || strings.HasPrefix(s, "-") || !scriptRe.MatchString(s) {
		return "", false
	}
	return s, true
}

var scriptRe = regexp.MustCompile(`^[\w@][\w:@./-]*$`)

// scriptCommands finds package script runs: "<m> run <s>" anywhere, and the
// short forms only at the start of a code span.
func scriptCommands(text string) []scriptCmd {
	var out []scriptCmd
	for _, m := range runScriptRe.FindAllStringSubmatch(strings.ReplaceAll(text, "`", " "), -1) {
		if s, ok := cleanScript(m[3]); ok {
			d := m[1] + " " + m[2] + " " + s
			out = append(out, scriptCmd{manager: m[1], script: s, display: d, needle: d})
		}
	}
	for _, span := range codeSpans(text) {
		w := strings.Fields(span)
		if len(w) < 2 || w[1] == "run" || w[1] == "run-script" {
			continue
		}
		s, ok := cleanScript(w[1])
		if !ok {
			continue
		}
		switch w[0] {
		case "npm":
			if s != "test" && s != "start" {
				continue
			}
		case "pnpm", "yarn":
			if s != "test" && s != "start" && builtins[w[0]][s] {
				continue
			}
		default:
			continue
		}
		d := w[0] + " " + s
		out = append(out, scriptCmd{manager: w[0], script: s, display: d, needle: d, short: true})
	}
	return out
}

func set(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

var builtins = map[string]map[string]bool{
	"pnpm": set(`add approve-builds audit bin cache cat-file cat-index catalog config create dedupe deploy dist-tag dlx docs
		doctor env exec fetch find-hash fund help i ignored-builds import info init install install-test it licenses link list
		ln login logout ls outdated owner pack patch patch-commit patch-remove ping prune publish rb rebuild remove repo rm
		root run sbom search self-update server setup store team test token un uninstall unlink unpublish up update version
		view whoami why x start restart stop c t`),
	"yarn": set(`add audit autoclean bin cache check config constraints create dedupe dlx exec explain generate-lock-entry global
		help import info init install licenses link list login logout node npm outdated owner pack patch patch-commit plugin
		policies publish rebuild remove run search set stage tag team test start unlink unplug up upgrade upgrade-interactive
		version versions why workspace workspaces`),
}

// commonBins are tool binaries often run as "pnpm <bin>" / "yarn <bin>"
// whose package has a different name.
var commonBins = set(`tsc tsx ts-node eslint prettier jest vitest vite next nuxt turbo nx lerna playwright cypress webpack
	rollup esbuild biome changeset node astro svelte-kit remix storybook tailwindcss prisma drizzle-kit knip oxlint
	vue-tsc ng expo react-native wrangler vercel netlify sst serverless cdk`)

type pkgJSON struct {
	path    string
	scripts map[string]string
	deps    map[string]bool
}

func (e *env) pkgIn(dir string) *pkgJSON {
	if p, ok := e.pkgs[dir]; ok {
		return p
	}
	var out *pkgJSON
	p := join(dir, "package.json")
	if b, err := e.snap.ReadFile(p); err == nil {
		var raw struct {
			Scripts map[string]any `json:"scripts"`
			Deps    map[string]any `json:"dependencies"`
			Dev     map[string]any `json:"devDependencies"`
			Peer    map[string]any `json:"peerDependencies"`
			Opt     map[string]any `json:"optionalDependencies"`
		}
		if json.Unmarshal(b, &raw) == nil {
			out = &pkgJSON{path: p, scripts: map[string]string{}, deps: map[string]bool{}}
			for k := range raw.Scripts {
				out.scripts[k] = ""
			}
			for _, m := range []map[string]any{raw.Deps, raw.Dev, raw.Peer, raw.Opt} {
				for k := range m {
					out.deps[k] = true
					out.deps[path.Base(k)] = true
				}
			}
		} else {
			out = &pkgJSON{path: p} // unreadable: nil scripts means unknown
		}
	}
	e.pkgs[dir] = out
	return out
}

// missingScript returns why a script run is dead, or "".
func (e *env) missingScript(dir string, c scriptCmd) string {
	var pkg *pkgJSON
	for _, d := range ancestors(dir) {
		if pkg = e.pkgIn(d); pkg != nil {
			break
		}
	}
	if pkg == nil || pkg.scripts == nil {
		return ""
	}
	if _, ok := pkg.scripts[c.script]; ok {
		return ""
	}
	if c.manager == "npm" && c.script == "start" && e.snap.Has(join(dirOf(pkg.path), "server.js")) {
		return ""
	}
	if c.short && c.manager != "npm" {
		if commonBins[c.script] || pkg.deps[c.script] {
			return ""
		}
		if root := e.pkgIn(""); root != nil && root.deps[c.script] {
			return ""
		}
	}
	return "no script " + c.script + " in " + pkg.path
}
