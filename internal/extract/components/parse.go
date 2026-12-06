package components

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"go.yaml.in/yaml/v3"

	"github.com/ravistakumar/charthouse/internal/repo"
)

// Precedence of a declaration's name and kind when several files declare
// the same component: Backstage beats compose beats a package manifest.
const (
	rankManifest = iota
	rankCompose
	rankBackstage
)

// Dependency types, as stored in model.DependencyAttrs.Type.
const (
	typeManifest  = "manifest"
	typeCompose   = "compose"
	typeBackstage = "backstage"
)

// decl is one file's claim that a component exists.
type decl struct {
	file     string
	line     int // 1-based line of the name
	name     string
	kind     string
	rank     int
	root     string
	rootless bool
}

// target names one end of a dependency: by root directory when hasRoot,
// else (or when no component has that root) by name.
type target struct {
	root    string
	hasRoot bool
	name    string
	python  bool // match names the PEP 503 way
}

// ref is one dependency declared in a file.
type ref struct {
	typ      string
	file     string
	line     int
	from, to target
}

// problem is a file that could not be read or parsed.
type problem struct {
	file string
	msg  string
}

// parsed is everything read from a snapshot's manifests.
type parsed struct {
	decls    []decl
	refs     []ref
	problems []problem
}

// inputs are the globs both extractors read. pnpm-workspace.yaml is
// declared so that the index notices workspace changes; every workspace
// package.json is found by the "**/package.json" glob anyway.
var inputs = []string{
	"**/package.json",
	"**/go.mod",
	"**/pyproject.toml",
	"**/Cargo.toml",
	"**/docker-compose*.yml",
	"**/docker-compose*.yaml",
	"**/compose*.yml",
	"**/compose*.yaml",
	"**/catalog-info.yaml",
	"**/catalog-info.yml",
	"pnpm-workspace.yaml",
}

// parseAll reads every manifest in s, in path order. It never fails: a file
// that cannot be parsed becomes a problem and is skipped.
func parseAll(s repo.Snapshot) parsed {
	var p parsed
	for _, file := range s.Files() {
		parse := parserFor(file)
		if parse == nil {
			continue
		}
		data, err := s.ReadFile(file)
		if err != nil {
			p.problems = append(p.problems, problem{file, err.Error()})
			continue
		}
		data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
		if err := parse(&p, file, data); err != nil {
			p.problems = append(p.problems, problem{file, err.Error()})
		}
	}
	p.dropBadNames()
	return p
}

// nameShape is the only shape of component name kept. Names reach agents
// verbatim in briefings, so anything else (spaces, newlines, markup,
// over-long text) is dropped with a warning rather than indexed.
var nameShape = regexp.MustCompile(`^[@A-Za-z0-9._/:~+-]{1,214}$`)

func (p *parsed) dropBadNames() {
	bad := func(file, name string) bool {
		if name == "" || nameShape.MatchString(name) {
			return false
		}
		p.problems = append(p.problems, problem{file, fmt.Sprintf("skipped a component name that is not a package-style name (%d bytes)", len(name))})
		return true
	}
	p.decls = slices.DeleteFunc(p.decls, func(d decl) bool { return bad(d.file, d.name) })
	p.refs = slices.DeleteFunc(p.refs, func(r ref) bool { return bad(r.file, r.from.name) || bad(r.file, r.to.name) })
}

func parserFor(file string) func(*parsed, string, []byte) error {
	base := path.Base(file)
	switch {
	case base == "package.json":
		return parsePackageJSON
	case base == "go.mod":
		return parseGoMod
	case base == "pyproject.toml":
		return parsePyproject
	case base == "Cargo.toml":
		return parseCargo
	case base == "catalog-info.yaml" || base == "catalog-info.yml":
		return parseBackstage
	case isCompose(base):
		return parseCompose
	}
	return nil
}

func isCompose(base string) bool {
	ext := path.Ext(base)
	if ext != ".yml" && ext != ".yaml" {
		return false
	}
	return strings.HasPrefix(base, "docker-compose") || strings.HasPrefix(base, "compose")
}

// dirOf is the repo-relative directory of file, "" for the root.
func dirOf(file string) string {
	d := path.Dir(file)
	if d == "." {
		return ""
	}
	return d
}

// inRepo joins rel onto dir and reports whether the result stays inside
// the repository.
func inRepo(dir, rel string) (string, bool) {
	if rel == "" || path.IsAbs(rel) || strings.Contains(rel, "://") || strings.Contains(rel, "\\") {
		return "", false
	}
	j := path.Join(dir, rel)
	if j == ".." || strings.HasPrefix(j, "../") {
		return "", false
	}
	if j == "." {
		j = ""
	}
	return j, true
}

// --- package.json ---------------------------------------------------------

var npmDepSections = []string{"dependencies", "devDependencies", "peerDependencies", "optionalDependencies"}

// parsePackageJSON reads the name and the dependency keys of a package.json,
// with the line of each. It uses the token stream because encoding/json does
// not report positions.
func parsePackageJSON(p *parsed, file string, data []byte) error {
	if !json.Valid(data) {
		var v any
		err := json.Unmarshal(data, &v)
		if err == nil {
			err = errors.New("invalid JSON")
		}
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, _ := dec.Token(); tok != json.Delim('{') {
		return errors.New("not a JSON object")
	}
	lineAt := func() int { return 1 + bytes.Count(data[:dec.InputOffset()], []byte("\n")) }
	var (
		name     string
		nameLine int
		nameErr  error
		deps     []ref
	)
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := tok.(string)
		line := lineAt()
		switch {
		case key == "name":
			var v any
			if err := dec.Decode(&v); err != nil {
				return err
			}
			s, ok := v.(string)
			if !ok {
				nameErr = fmt.Errorf("line %d: name is not a string", line)
				continue
			}
			name, nameLine, nameErr = s, line, nil
		case slices.Contains(npmDepSections, key):
			tok, err := dec.Token()
			if err != nil {
				return err
			}
			if tok != json.Delim('{') {
				if d, ok := tok.(json.Delim); ok && d == '[' {
					if err := skipRest(dec); err != nil {
						return err
					}
				}
				continue
			}
			for dec.More() {
				t, err := dec.Token()
				if err != nil {
					return err
				}
				dep, _ := t.(string)
				l := lineAt()
				var skip json.RawMessage
				if err := dec.Decode(&skip); err != nil {
					return err
				}
				deps = append(deps, ref{typ: typeManifest, file: file, line: l,
					from: target{root: dirOf(file), hasRoot: true}, to: target{name: dep}})
			}
			if _, err := dec.Token(); err != nil { // '}'
				return err
			}
		default:
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return err
			}
		}
	}
	p.refs = append(p.refs, deps...)
	if nameErr != nil {
		return nameErr
	}
	if name != "" {
		p.decls = append(p.decls, decl{file: file, line: nameLine, name: name, kind: "package", rank: rankManifest, root: dirOf(file)})
	}
	return nil
}

// skipRest consumes tokens up to and including the close of the array or
// object whose opening delimiter was just read.
func skipRest(dec *json.Decoder) error {
	for depth := 1; depth > 0; {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		if d, ok := t.(json.Delim); ok {
			if d == '{' || d == '[' {
				depth++
			} else {
				depth--
			}
		}
	}
	return nil
}

// --- go.mod ---------------------------------------------------------------

// parseGoMod reads the module directive and the required module paths.
func parseGoMod(p *parsed, file string, data []byte) error {
	var (
		module string
		line   int
		inReq  bool
		reqs   []ref
	)
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for n := 1; sc.Scan(); n++ {
		text := sc.Text()
		if i := strings.Index(text, "//"); i >= 0 {
			text = text[:i]
		}
		fields := strings.Fields(text)
		if len(fields) == 0 {
			continue
		}
		if inReq {
			if fields[0] == ")" {
				inReq = false
				continue
			}
			reqs = append(reqs, goReq(file, n, fields[0]))
			continue
		}
		switch fields[0] {
		case "module":
			if len(fields) < 2 {
				return fmt.Errorf("line %d: module directive without a path", n)
			}
			if module == "" {
				module, line = unquoteGo(fields[1]), n
			}
		case "require":
			switch {
			case len(fields) >= 2 && fields[1] == "(":
				inReq = true
			case len(fields) >= 2:
				reqs = append(reqs, goReq(file, n, fields[1]))
			}
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	p.refs = append(p.refs, reqs...)
	if module == "" {
		return errors.New("no module directive")
	}
	p.decls = append(p.decls, decl{file: file, line: line, name: module, kind: "go-module", rank: rankManifest, root: dirOf(file)})
	return nil
}

func goReq(file string, line int, mod string) ref {
	return ref{typ: typeManifest, file: file, line: line, from: target{root: dirOf(file), hasRoot: true}, to: target{name: unquoteGo(mod)}}
}

func unquoteGo(s string) string {
	if u, err := strconv.Unquote(s); err == nil {
		return u
	}
	return s
}

// --- TOML (pyproject.toml, Cargo.toml) ------------------------------------

// tomlLines locates keys and table headers in a TOML file by line, since
// the decoder does not report positions. Keys are full dotted paths with
// quotes and spaces removed ("dependencies.serde").
type tomlLines struct {
	lines []string
	keys  map[string]int
}

func indexTOML(data []byte) *tomlLines {
	t := &tomlLines{lines: strings.Split(string(data), "\n"), keys: map[string]int{}}
	table := ""
	for i, raw := range t.lines {
		s := strings.TrimSpace(raw)
		if s == "" || s[0] == '#' {
			continue
		}
		if s[0] == '[' {
			h := strings.Trim(strings.TrimSpace(cutComment(s)), "[]")
			table = normKey(h)
			if _, ok := t.keys[table]; !ok {
				t.keys[table] = i + 1
			}
			continue
		}
		k, _, ok := strings.Cut(s, "=")
		if !ok {
			continue
		}
		full := normKey(k)
		if table != "" {
			full = table + "." + full
		}
		if _, ok := t.keys[full]; !ok {
			t.keys[full] = i + 1
		}
	}
	return t
}

func cutComment(s string) string {
	if i := strings.Index(s, "#"); i >= 0 {
		return s[:i]
	}
	return s
}

func normKey(k string) string {
	var parts []string
	for _, part := range strings.Split(k, ".") {
		parts = append(parts, strings.Trim(strings.TrimSpace(part), `"'`))
	}
	return strings.Join(parts, ".")
}

// line returns the line of the first key found, or 1.
func (t *tomlLines) line(keys ...string) int {
	for _, k := range keys {
		if n, ok := t.keys[k]; ok {
			return n
		}
	}
	return 1
}

// entryLine finds the line of string entry s in the array that starts at
// line start, falling back to start.
func (t *tomlLines) entryLine(start int, s string) int {
	for i := start - 1; i < len(t.lines); i++ {
		l := t.lines[i]
		if strings.Contains(l, `"`+s) || strings.Contains(l, `'`+s) {
			return i + 1
		}
		if i > start-1 && strings.Contains(l, "]") {
			break
		}
	}
	return start
}

func table(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// dig walks nested tables.
func dig(m map[string]any, keys ...string) any {
	var v any = m
	for _, k := range keys {
		t := table(v)
		if t == nil {
			return nil
		}
		v = t[k]
	}
	return v
}

// pyName is the distribution name at the start of a PEP 508 requirement.
var pyName = regexp.MustCompile(`^\s*([A-Za-z0-9][A-Za-z0-9._-]*)`)

// parsePyproject reads [project] (PEP 621) or [tool.poetry] and their
// dependencies.
func parsePyproject(p *parsed, file string, data []byte) error {
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		return err
	}
	lines := indexTOML(data)
	dir := dirOf(file)
	from := target{root: dir, hasRoot: true}
	addReq := func(req string, line int) {
		if m := pyName.FindStringSubmatch(req); m != nil {
			p.refs = append(p.refs, ref{typ: typeManifest, file: file, line: lines.entryLine(line, m[1]), from: from, to: target{name: m[1], python: true}})
		}
	}
	if reqs, ok := dig(doc, "project", "dependencies").([]any); ok {
		start := lines.line("project.dependencies")
		for _, r := range reqs {
			addReq(str(r), start)
		}
	}
	for group, v := range sortedTable(table(dig(doc, "project", "optional-dependencies"))) {
		reqs, _ := v.([]any)
		start := lines.line("project.optional-dependencies."+group, "project.optional-dependencies")
		for _, r := range reqs {
			addReq(str(r), start)
		}
	}
	poetry := table(dig(doc, "tool", "poetry"))
	poetryDeps := func(prefix string, deps map[string]any) {
		for name, spec := range sortedTable(deps) {
			if strings.EqualFold(name, "python") {
				continue
			}
			to := target{name: name, python: true}
			if pth := str(table(spec)["path"]); pth != "" {
				to.root, to.hasRoot = inRepo(dir, pth)
			}
			p.refs = append(p.refs, ref{typ: typeManifest, file: file, line: lines.line(prefix+"."+name, prefix), from: from, to: to})
		}
	}
	poetryDeps("tool.poetry.dependencies", table(poetry["dependencies"]))
	poetryDeps("tool.poetry.dev-dependencies", table(poetry["dev-dependencies"]))
	for group, g := range sortedTable(table(poetry["group"])) {
		poetryDeps("tool.poetry.group."+group+".dependencies", table(table(g)["dependencies"]))
	}

	name, key := "", ""
	if v, ok := dig(doc, "project", "name").(string); ok {
		name, key = v, "project.name"
	} else if v, ok := poetry["name"].(string); ok {
		name, key = v, "tool.poetry.name"
	}
	if name != "" {
		p.decls = append(p.decls, decl{file: file, line: lines.line(key), name: name, kind: "python-package", rank: rankManifest, root: dir})
	}
	return nil
}

// parseCargo reads [package].name and path or named dependencies.
func parseCargo(p *parsed, file string, data []byte) error {
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		return err
	}
	lines := indexTOML(data)
	dir := dirOf(file)
	from := target{root: dir, hasRoot: true}
	for _, section := range []string{"dependencies", "dev-dependencies", "build-dependencies"} {
		for key, spec := range sortedTable(table(doc[section])) {
			to := target{name: key}
			if t := table(spec); t != nil {
				if pkg := str(t["package"]); pkg != "" {
					to.name = pkg
				}
				if pth := str(t["path"]); pth != "" {
					to.root, to.hasRoot = inRepo(dir, pth)
				}
			}
			p.refs = append(p.refs, ref{typ: typeManifest, file: file, line: lines.line(section+"."+key, section), from: from, to: to})
		}
	}
	if name, ok := dig(doc, "package", "name").(string); ok && name != "" {
		p.decls = append(p.decls, decl{file: file, line: lines.line("package.name"), name: name, kind: "crate", rank: rankManifest, root: dir})
	}
	return nil
}

// sortedTable iterates a table in key order, for deterministic output.
func sortedTable(m map[string]any) func(func(string, any) bool) {
	return func(yield func(string, any) bool) {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			if !yield(k, m[k]) {
				return
			}
		}
	}
}

// --- YAML (compose, Backstage) --------------------------------------------

// yamlDocs decodes every document in data.
func yamlDocs(data []byte) ([]*yaml.Node, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var docs []*yaml.Node
	for {
		var n yaml.Node
		err := dec.Decode(&n)
		if errors.Is(err, io.EOF) {
			return docs, nil
		}
		if err != nil {
			return nil, err
		}
		if expandedSize(&n, map[*yaml.Node]int{}, map[*yaml.Node]bool{}) > maxExpanded {
			return nil, errors.New("YAML aliases expand too far; skipped")
		}
		docs = append(docs, &n)
	}
}

// maxExpanded bounds a document's size with every alias expanded. Checked
// once per document before any walk, so no later walk can amplify a small
// file through aliases or merge keys.
const maxExpanded = 100_000

// expandedSize counts n's nodes with aliases expanded, memoised per node and
// stopping early past maxExpanded. An alias cycle counts as too large.
func expandedSize(n *yaml.Node, memo map[*yaml.Node]int, busy map[*yaml.Node]bool) int {
	if n == nil {
		return 0
	}
	if v, ok := memo[n]; ok {
		return v
	}
	if busy[n] {
		return maxExpanded + 1
	}
	busy[n] = true
	size := 1
	if n.Kind == yaml.AliasNode {
		size += expandedSize(n.Alias, memo, busy)
	}
	for _, c := range n.Content {
		if size > maxExpanded {
			break
		}
		size += expandedSize(c, memo, busy)
	}
	busy[n] = false
	memo[n] = size
	return size
}

// resolve unwraps documents and aliases.
func resolve(n *yaml.Node) *yaml.Node {
	for i := 0; n != nil && i < 64; i++ {
		switch {
		case n.Kind == yaml.DocumentNode && len(n.Content) == 1:
			n = n.Content[0]
		case n.Kind == yaml.AliasNode:
			n = n.Alias
		default:
			return n
		}
	}
	return n
}

// pair is one key/value of a mapping.
type pair struct{ key, val *yaml.Node }

// pairs lists a mapping's entries, with "<<" merge keys expanded after the
// mapping's own keys so that own keys win.
// Merges are expanded at most 8 deep and to at most maxPairs entries in
// all, so aliases cannot amplify a small file into a huge walk.
func pairs(n *yaml.Node) []pair {
	budget := maxPairs
	return pairsDepth(n, 0, &budget)
}

const maxPairs = 4096

func pairsDepth(n *yaml.Node, depth int, budget *int) []pair {
	n = resolve(n)
	*budget--
	if n == nil || n.Kind != yaml.MappingNode || depth > 8 || *budget <= 0 {
		return nil
	}
	*budget -= len(n.Content) / 2
	var own, merged []pair
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if k.Kind == yaml.ScalarNode && k.Value == "<<" {
			v = resolve(v)
			if v != nil && v.Kind == yaml.SequenceNode {
				for _, m := range v.Content {
					if *budget <= 0 {
						break
					}
					merged = append(merged, pairsDepth(m, depth+1, budget)...)
				}
			} else {
				merged = append(merged, pairsDepth(v, depth+1, budget)...)
			}
			continue
		}
		own = append(own, pair{k, v})
	}
	return append(own, merged...)
}

// get returns the value under key in mapping n, or nil.
func get(n *yaml.Node, key string) *yaml.Node {
	for _, p := range pairs(n) {
		if p.key.Kind == yaml.ScalarNode && p.key.Value == key {
			return resolve(p.val)
		}
	}
	return nil
}

// scalar returns n's value when it is a scalar.
func scalar(n *yaml.Node) string {
	if n == nil || n.Kind != yaml.ScalarNode {
		return ""
	}
	return n.Value
}

// parseCompose reads compose services, their build roots and depends_on.
func parseCompose(p *parsed, file string, data []byte) error {
	docs, err := yamlDocs(data)
	if err != nil {
		return err
	}
	dir := dirOf(file)
	for _, doc := range docs {
		services := get(doc, "services")
		type svc struct {
			name    string
			line    int
			root    string
			rooted  bool
			depends []*yaml.Node
		}
		var list []svc
		for _, pr := range pairs(services) {
			name := scalar(pr.key)
			if name == "" {
				continue
			}
			s := svc{name: name, line: pr.key.Line}
			build := get(pr.val, "build")
			ctx := scalar(build)
			if build != nil && build.Kind == yaml.MappingNode {
				ctx = scalar(get(build, "context"))
				if ctx == "" && get(build, "context") == nil {
					ctx = "."
				}
			}
			if ctx != "" {
				s.root, s.rooted = inRepo(dir, ctx)
			}
			switch dep := get(pr.val, "depends_on"); {
			case dep == nil:
			case dep.Kind == yaml.SequenceNode:
				s.depends = append(s.depends, dep.Content...)
			case dep.Kind == yaml.MappingNode:
				for _, d := range pairs(dep) {
					s.depends = append(s.depends, d.key)
				}
			}
			list = append(list, s)
		}
		byName := map[string]target{}
		for _, s := range list {
			byName[s.name] = target{root: s.root, hasRoot: s.rooted, name: s.name}
			d := decl{file: file, line: s.line, name: s.name, kind: "service", rank: rankCompose, root: s.root, rootless: !s.rooted}
			p.decls = append(p.decls, d)
		}
		for _, s := range list {
			for _, d := range s.depends {
				d = resolve(d)
				name := scalar(d)
				if name == "" {
					continue
				}
				to, ok := byName[name]
				if !ok {
					to = target{name: name}
				}
				p.refs = append(p.refs, ref{typ: typeCompose, file: file, line: d.Line, from: byName[s.name], to: to})
			}
		}
	}
	return nil
}

// backstageKinds are the entity kinds that become components. A Component
// is rooted at its file's directory; the others describe things that live
// elsewhere and are rootless.
var backstageKinds = map[string]bool{"component": true, "api": true, "resource": true, "system": true}

// parseBackstage reads Backstage entities and their dependsOn and
// consumesApis relations.
func parseBackstage(p *parsed, file string, data []byte) error {
	docs, err := yamlDocs(data)
	if err != nil {
		return err
	}
	dir := dirOf(file)
	for _, doc := range docs {
		kind := strings.ToLower(scalar(get(doc, "kind")))
		if !backstageKinds[kind] {
			continue
		}
		nameNode := get(get(doc, "metadata"), "name")
		name := scalar(nameNode)
		if name == "" {
			continue
		}
		spec := get(doc, "spec")
		ckind := scalar(get(spec, "type"))
		if ckind == "" {
			ckind = kind
		}
		rooted := kind == "component"
		d := decl{file: file, line: nameNode.Line, name: name, kind: ckind, rank: rankBackstage, rootless: !rooted}
		from := target{name: name}
		if rooted {
			d.root = dir
			from.root, from.hasRoot = dir, true
		}
		p.decls = append(p.decls, d)
		for _, rel := range []string{"dependsOn", "consumesApis"} {
			seq := get(spec, rel)
			if seq == nil || seq.Kind != yaml.SequenceNode {
				continue
			}
			for _, e := range seq.Content {
				e = resolve(e)
				if to := entityName(scalar(e)); to != "" {
					p.refs = append(p.refs, ref{typ: typeBackstage, file: file, line: e.Line, from: from, to: target{name: to}})
				}
			}
		}
	}
	return nil
}

// entityName is the name part of a Backstage entity reference
// ("component:default/money" -> "money").
func entityName(ref string) string {
	if i := strings.LastIndexAny(ref, ":/"); i >= 0 {
		ref = ref[i+1:]
	}
	return strings.TrimSpace(ref)
}
