// Package model defines the facts Charthouse extracts and the index that
// holds them.
//
// A Fact is one typed, atomic piece of knowledge about a repository. It says
// where it applies (Scope) and where it came from (Sources, never empty).
// Extractors fill everything except Links and Checks, which only the link
// and check stages write. Every slice that is a set is kept sorted and
// deduplicated by Index.Normalize, so an index serialises byte-identically.
package model

// Kind is the kind of knowledge a fact holds.
type Kind string

const (
	Decision   Kind = "decision"
	Convention Kind = "convention"
	Ownership  Kind = "ownership"
	Dependency Kind = "dependency"
	Incident   Kind = "incident"
)

// Kinds lists every kind in briefing order.
var Kinds = []Kind{Convention, Decision, Ownership, Dependency, Incident}

// ValidKind reports whether k is one of Kinds.
func ValidKind(k Kind) bool {
	for _, v := range Kinds {
		if v == k {
			return true
		}
	}
	return false
}

// Trust says whether a human wrote the fact or Charthouse computed it.
type Trust string

const (
	Stated  Trust = "stated"
	Derived Trust = "derived"
)

// Status is a fact's lifecycle state. Superseded decisions stay in the index
// for search but are left out of briefings.
type Status string

const (
	Active     Status = "active"
	Proposed   Status = "proposed"
	Superseded Status = "superseded"
	Deprecated Status = "deprecated"
)

// Severity ranks conventions: Must rules come first in briefings.
type Severity string

const (
	Must   Severity = "must"
	Should Severity = "should"
)

// Source is the place a fact was read from: a file and 1-based line range,
// plus the last commit that touched the file when history knows it. Facts
// derived from history alone cite a commit with an empty Path.
type Source struct {
	Path   string `json:"path"`
	Start  int    `json:"start,omitempty"`
	End    int    `json:"end,omitempty"`
	Commit string `json:"commit,omitempty"`
	Date   string `json:"date,omitempty"`
}

// Pattern is one path pattern in the dialect of the file it came from,
// relative to Base (a repo-relative directory, "" for the root).
//
// Dialects: "github" and "gitlab" (CODEOWNERS), "glob" (Claude paths,
// Cursor globs, Copilot applyTo, Kiro fileMatchPattern) and "dir" (the
// subtree under Base; Expr is ignored).
type Pattern struct {
	Dialect string `json:"dialect"`
	Base    string `json:"base,omitempty"`
	Expr    string `json:"expr,omitempty"`
}

// Scope is the set of paths a fact applies to: the union of its patterns.
type Scope struct {
	Patterns []Pattern `json:"patterns"`
}

// RepoWide is the scope of a fact that applies everywhere.
func RepoWide() Scope { return Scope{Patterns: []Pattern{{Dialect: "dir"}}} }

// DirScope is the scope of a fact that applies under dir.
func DirScope(dir string) Scope { return Scope{Patterns: []Pattern{{Dialect: "dir", Base: dir}}} }

// Anchor lets later versions re-attach human decisions to a fact after its
// text moves or changes slightly.
type Anchor struct {
	Path     string   `json:"path,omitempty"`
	Headings []string `json:"headings,omitempty"`
	Tokens   []string `json:"tokens,omitempty"`
}

// DecisionAttrs holds what is specific to architecture decisions.
type DecisionAttrs struct {
	Number       string   `json:"number,omitempty"`
	Supersedes   []string `json:"supersedes,omitempty"`
	SupersededBy []string `json:"superseded_by,omitempty"`
	// Mentions are path-like words from the whole ADR, for the link stage.
	Mentions []string `json:"mentions,omitempty"`
}

// IncidentAttrs holds what is specific to incidents and reverts.
type IncidentAttrs struct {
	IncidentID string   `json:"incident_id,omitempty"`
	Severity   string   `json:"severity,omitempty"`
	Lesson     string   `json:"lesson,omitempty"`
	Refs       []string `json:"refs,omitempty"`
	Revert     bool     `json:"revert,omitempty"`
}

// OwnershipAttrs holds one ownership rule. Order is the rule's position in
// its file, which owner resolution depends on.
type OwnershipAttrs struct {
	Owners  []string `json:"owners,omitempty"`
	Section string   `json:"section,omitempty"`
	Exclude bool     `json:"exclude,omitempty"`
	Order   int      `json:"order"`
}

// DependencyAttrs holds one dependency between components or paths. Type is
// "manifest", "compose", "backstage" or "cochange"; Count and Total are the
// joint and smaller-side commit counts for co-change.
type DependencyAttrs struct {
	Type  string `json:"type"`
	From  string `json:"from"`
	To    string `json:"to"`
	Count int    `json:"count,omitempty"`
	Total int    `json:"total,omitempty"`
}

// ConventionAttrs holds what is specific to rules from instruction files.
type ConventionAttrs struct {
	Files   []string `json:"files,omitempty"`
	Imports []string `json:"imports,omitempty"`
	Always  bool     `json:"always,omitempty"`
	// Section is the heading a paragraph rule sits under, so a briefing
	// can show "Section: text" for prose that leans on its heading.
	Section string `json:"section,omitempty"`
	// Process marks a rule that sits under a section about process
	// (releases, triage, governance, environment setup, benchmarks) rather
	// than about the code. Briefings leave such rules to search.
	Process bool `json:"process,omitempty"`
}

// Attrs is a union per kind plus free-form extras, so extractors never need
// to change this package.
type Attrs struct {
	Decision   *DecisionAttrs    `json:"decision,omitempty"`
	Incident   *IncidentAttrs    `json:"incident,omitempty"`
	Ownership  *OwnershipAttrs   `json:"ownership,omitempty"`
	Dependency *DependencyAttrs  `json:"dependency,omitempty"`
	Convention *ConventionAttrs  `json:"convention,omitempty"`
	Extra      map[string]string `json:"extra,omitempty"`
}

// Links are where a fact attaches in the code. Only the link stage writes them.
type Links struct {
	Paths      []string `json:"paths,omitempty"`
	Commits    []string `json:"commits,omitempty"`
	Components []string `json:"components,omitempty"`
	// Changed are the files the linked commits changed (a subset of Paths).
	Changed []string `json:"changed,omitempty"`
}

// Check codes.
const (
	DeadPath    = "dead_path"
	DeadCommand = "dead_command"
	DeadPattern = "dead_pattern"
	BrokenLink  = "broken_link"
	Conflict    = "conflict"
)

// Check is a warning that a fact may be stale. Only the check stage writes them.
type Check struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
	Line    int    `json:"line,omitempty"`
}

// Fact is one typed, atomic, cited piece of knowledge.
type Fact struct {
	ID        string   `json:"id"`
	Kind      Kind     `json:"kind"`
	Extractor string   `json:"extractor"`
	Title     string   `json:"title"`
	Body      string   `json:"body,omitempty"`
	Date      string   `json:"date,omitempty"`
	Scope     Scope    `json:"scope"`
	Sources   []Source `json:"sources"`
	Trust     Trust    `json:"trust"`
	Status    Status   `json:"status"`
	Severity  Severity `json:"severity,omitempty"`
	Attrs     Attrs    `json:"attrs"`
	Anchor    Anchor   `json:"anchor"`
	Links     Links    `json:"links"`
	Checks    []Check  `json:"checks,omitempty"`
}

// Component is a unit of the codebase: a module, package, service or
// Backstage entity, rooted at a directory when it has one.
//
// Root "" is the repository root unless Rootless is set (a compose service
// built from an image, or a Backstage entity without a directory). Aliases
// are other names the component is known by (its npm or Go module name), used
// to resolve dependencies.
type Component struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Root     string   `json:"root,omitempty"`
	Rootless bool     `json:"rootless,omitempty"`
	Aliases  []string `json:"aliases,omitempty"`
	Sources  []Source `json:"sources"`
}

// Edge types.
const (
	EdgeDependsOn  = "depends_on"
	EdgeOwns       = "owns"
	EdgeSupersedes = "supersedes"
	EdgeAffects    = "affects"
)

// Edge relates two components or facts. Fact is the ID of the fact that
// states the edge, when there is one.
type Edge struct {
	Type string `json:"rel"` // "type" is taken by the index record type
	From string `json:"from"`
	To   string `json:"to"`
	Fact string `json:"fact,omitempty"`
}

// Warning is a problem met while indexing: an unreadable file, a skipped
// source, a failing extractor. Warnings never abort indexing.
type Warning struct {
	Path      string `json:"path,omitempty"`
	Line      int    `json:"line,omitempty"`
	Extractor string `json:"extractor,omitempty"`
	Message   string `json:"message"`
}
