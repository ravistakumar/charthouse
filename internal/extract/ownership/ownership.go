// Package ownership extracts who owns what: CODEOWNERS rules (GitHub and
// GitLab dialects) and Backstage spec.owner.
//
// Each CODEOWNERS line becomes one fact scoped to its pattern, with its
// position in Attrs.Ownership.Order, because resolution depends on order
// (see scope.ResolveOwners). Only the file the forge would use is read:
// GitHub checks .github/, the root, then docs/; a file under .gitlab/ or
// one with [Section] headers is read in the GitLab dialect. A Backstage
// owner becomes a fact scoped to the directory of its catalog-info file.
package ownership

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/model"
)

// Name is the extractor's name.
const Name = "ownership"

// Candidates are CODEOWNERS locations in the order forges look for them.
var Candidates = []string{".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS", ".gitlab/CODEOWNERS"}

type extractor struct{}

// New returns the ownership extractor.
func New() extract.Extractor { return extractor{} }

func (extractor) Name() string         { return Name }
func (extractor) Version() int         { return 2 }
func (extractor) Phase() extract.Phase { return extract.PhaseKnowledge }
func (extractor) UsesHistory() bool    { return false }
func (extractor) Inputs(config.Config) []string {
	return append(append([]string{}, Candidates...), "**/catalog-info.yaml", "**/catalog-info.yml")
}

func (extractor) Extract(ctx context.Context, in extract.Input, out extract.Emitter) error {
	for _, p := range Candidates {
		data, err := in.Snapshot.ReadFile(p)
		if err != nil {
			continue
		}
		codeowners(in, p, data, out)
		break
	}
	for _, p := range in.Snapshot.Files() {
		if b := path.Base(p); b == "catalog-info.yaml" || b == "catalog-info.yml" {
			backstage(in, p, out)
		}
	}
	return nil
}

var sectionRe = regexp.MustCompile(`^\^?\[([^\]]+)\](?:\[\d+\])?\s*(.*)$`)

type line struct {
	pattern string
	owners  []string
	section string
	exclude bool
	n       int
}

func codeowners(in extract.Input, p string, data []byte, out extract.Emitter) {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	rows := strings.Split(string(data), "\n")
	dialect := "github"
	if strings.HasPrefix(p, ".gitlab/") {
		dialect = "gitlab"
	}
	for _, r := range rows {
		if sectionRe.MatchString(strings.TrimSpace(r)) && !strings.HasPrefix(strings.TrimSpace(r), "#") {
			dialect = "gitlab"
			break
		}
	}
	section := ""
	var defaults []string
	last := map[string]int{} // key -> index in lines
	var lines []line
	for i, raw := range rows {
		t := strings.TrimSpace(raw)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if dialect == "gitlab" {
			if m := sectionRe.FindStringSubmatch(t); m != nil {
				section = m[1]
				defaults, _ = owners(m[2])
				continue
			}
		}
		pat, rest := splitPattern(t)
		if pat == "" {
			continue
		}
		own, bad := owners(rest)
		if bad > 0 {
			out.Warn(model.Warning{Path: p, Line: i + 1, Extractor: Name, Message: fmt.Sprintf("skipped %d owner(s) that are not @user, @org/team or an email address", bad)})
		}
		l := line{pattern: pat, owners: own, section: section, n: i + 1}
		if dialect == "gitlab" && strings.HasPrefix(pat, "!") {
			l.exclude = true
			l.pattern = strings.TrimPrefix(pat, "!")
		}
		if dialect == "gitlab" && len(l.owners) == 0 && !l.exclude {
			l.owners = defaults
		}
		key := l.section + "\x00" + l.pattern + "\x00" + boolStr(l.exclude)
		if j, ok := last[key]; ok {
			lines[j] = l // a later duplicate replaces the earlier one
			continue
		}
		last[key] = len(lines)
		lines = append(lines, l)
	}
	for _, l := range lines {
		title := l.pattern + " owned by " + strings.Join(l.owners, ", ")
		switch {
		case l.exclude:
			title = l.pattern + " excluded from section " + l.section
		case len(l.owners) == 0:
			title = l.pattern + " has no owner"
		}
		out.Fact(model.Fact{
			ID:        model.NewID(model.Ownership, dialect, l.section, l.pattern, boolStr(l.exclude)),
			Kind:      model.Ownership,
			Extractor: Name,
			Title:     title,
			Scope:     model.Scope{Patterns: []model.Pattern{{Dialect: dialect, Expr: l.pattern}}},
			Sources:   []model.Source{extract.Source(in.Snapshot, p, l.n, l.n)},
			Trust:     model.Stated,
			Status:    model.Active,
			Attrs:     model.Attrs{Ownership: &model.OwnershipAttrs{Owners: l.owners, Section: l.section, Exclude: l.exclude, Order: l.n}},
			Anchor:    model.Anchor{Path: p, Tokens: []string{l.pattern}},
		})
	}
}

// splitPattern splits a CODEOWNERS line into its pattern (with "\ " and
// "\#" escapes resolved) and the rest.
func splitPattern(t string) (string, string) {
	var b strings.Builder
	for i := 0; i < len(t); i++ {
		c := t[i]
		if c == '\\' && i+1 < len(t) {
			b.WriteByte(t[i+1])
			i++
			continue
		}
		if c == ' ' || c == '\t' {
			return b.String(), t[i:]
		}
		b.WriteByte(c)
	}
	return b.String(), ""
}

// owners returns the owner-shaped tokens of rest, and how many others it
// skipped. Owners reach agents verbatim, so only @user, @org/team (GitLab:
// nested groups and @@role) and email addresses pass.
func owners(rest string) ([]string, int) {
	if i := strings.Index(rest, " #"); i >= 0 {
		rest = rest[:i]
	}
	var out []string
	bad := 0
	for _, f := range strings.Fields(rest) {
		if strings.HasPrefix(f, "#") {
			break
		}
		if !ownerShape.MatchString(f) {
			bad++
			continue
		}
		out = append(out, f)
	}
	return out, bad
}

var ownerShape = regexp.MustCompile(`^(@@?[A-Za-z0-9][A-Za-z0-9._-]{0,99}(/[A-Za-z0-9._-]{1,100}){0,8}|[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,190}\.[A-Za-z]{2,24})$`)

func boolStr(b bool) string {
	if b {
		return "!"
	}
	return ""
}

type entity struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		Owner string `yaml:"owner"`
	} `yaml:"spec"`
}

func backstage(in extract.Input, p string, out extract.Emitter) {
	data, err := in.Snapshot.ReadFile(p)
	if err != nil {
		out.Warn(model.Warning{Path: p, Extractor: Name, Message: err.Error()})
		return
	}
	dir := path.Dir(p)
	if dir == "." {
		dir = ""
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	for {
		var e entity
		if err := dec.Decode(&e); err != nil {
			if !errors.Is(err, io.EOF) {
				out.Warn(model.Warning{Path: p, Extractor: Name, Message: "invalid YAML: " + err.Error()})
			}
			return
		}
		if e.Spec.Owner == "" || e.Metadata.Name == "" {
			continue
		}
		// Both reach agents verbatim, so only reference-shaped values pass.
		if !refShape.MatchString(e.Spec.Owner) || !refShape.MatchString(e.Metadata.Name) {
			out.Warn(model.Warning{Path: p, Extractor: Name, Message: "skipped a Backstage owner or name that is not a plain entity reference"})
			continue
		}
		n := lineOf(data, "owner:")
		where := dir + "/"
		if dir == "" {
			where = "the repository"
		}
		out.Fact(model.Fact{
			ID:        model.NewID(model.Ownership, "backstage", dir, e.Metadata.Name),
			Kind:      model.Ownership,
			Extractor: Name,
			Title:     where + " owned by " + e.Spec.Owner + " (Backstage " + e.Metadata.Name + ")",
			Scope:     model.DirScope(dir),
			Sources:   []model.Source{extract.Source(in.Snapshot, p, n, n)},
			Trust:     model.Stated,
			Status:    model.Active,
			Attrs:     model.Attrs{Ownership: &model.OwnershipAttrs{Owners: []string{e.Spec.Owner}}},
			Anchor:    model.Anchor{Path: p, Tokens: []string{e.Metadata.Name}},
		})
	}
}

// refShape is a Backstage entity reference or name: "payments",
// "group:default/payments-team", "user:jane.doe".
var refShape = regexp.MustCompile(`^[@A-Za-z0-9._/:~+-]{1,214}$`)

func lineOf(data []byte, needle string) int {
	for i, l := range strings.Split(string(data), "\n") {
		if strings.Contains(l, needle) {
			return i + 1
		}
	}
	return 1
}
