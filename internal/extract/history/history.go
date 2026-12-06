// Package history derives facts from the bounded git history pass. It reads
// no files (Inputs is nil): only Input.History and Input.Snapshot.Has. The
// pipeline skips it when history is off or the clone is shallow.
//
// Reverts. A commit whose body holds git's "This reverts commit <sha>" line,
// where <sha> (7 to 40 hex characters, matched as a prefix) is a commit in
// the window, gives a model.Incident fact: ID NewID(Incident, "revert",
// fullRevertedSHA); title `"<reverted subject>" was reverted`; date the
// revert's date; scope one exact "glob" pattern per file the revert touched
// that still exists (no fact when none does); one source citing the revert
// commit with no path; Attrs.Incident{Revert: true, Refs: [reverted, revert]}.
// A subject starting `Revert "` without the body line is not enough.
//
// Co-change. Each changed file that still exists counts for its parent
// directory, except root files, lockfiles, CHANGELOG*/HISTORY* and generated
// files (*.pb.go, *_generated.*, *.gen.*, *.min.js, *.snap). A commit counts
// once per directory and once per unordered pair of directories; a pair where
// one is an ancestor of the other is skipped. A pair (a < b) with joint >=
// History.MinCommits and joint*100 >= History.MinPercent*min(countA, countB)
// gives a model.Dependency fact: ID NewID(Dependency, "cochange", a, b);
// title "<a>/ and <b>/ change together"; scope both directories; one source
// citing the newest joint commit; Attrs.Dependency{Type: "cochange", From: a,
// To: b, Count: joint, Total: min}. Only the 200 strongest pairs are kept
// (by Count, then names).
//
// All history facts are Trust Derived and Status Active.
package history

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/md"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/repo"
)

// Name is the extractor's name.
const Name = "history"

// MaxPairs caps the co-change facts one index holds.
const MaxPairs = 200

type extractor struct{}

// New returns the history extractor.
func New() extract.Extractor { return extractor{} }

func (extractor) Name() string                  { return Name }
func (extractor) Version() int                  { return 3 } // 2: cat-file history, lone revert line; 3: subject capped
func (extractor) Phase() extract.Phase          { return extract.PhaseKnowledge }
func (extractor) UsesHistory() bool             { return true }
func (extractor) Inputs(config.Config) []string { return nil }

func (extractor) Extract(ctx context.Context, in extract.Input, out extract.Emitter) error {
	if in.History == nil || len(in.History.Commits) == 0 {
		return nil
	}
	if err := reverts(ctx, in, out); err != nil {
		return err
	}
	return cochange(ctx, in, out)
}

func day(date string) string {
	if len(date) >= 10 {
		return date[:10]
	}
	return date
}

func reverts(ctx context.Context, in extract.Input, out extract.Emitter) error {
	commits := in.History.Commits
	seen := map[string]bool{}
	for _, c := range commits {
		if err := ctx.Err(); err != nil {
			return err
		}
		ref, ok := repo.ParseRevert(c)
		if !ok {
			continue
		}
		var target *repo.Commit
		ambiguous := false
		for i := range commits {
			if strings.HasPrefix(commits[i].SHA, ref) {
				if target != nil && target.SHA != commits[i].SHA {
					ambiguous = true
				}
				target = &commits[i]
			}
		}
		if ambiguous {
			out.Warn(model.Warning{Extractor: Name, Message: fmt.Sprintf("commit %s reverts ambiguous sha %s", c.SHA, ref)})
			continue
		}
		if target == nil || target.SHA == c.SHA || seen[target.SHA] {
			continue
		}
		var files []string
		for _, f := range c.Files {
			if in.Snapshot.Has(f) {
				files = append(files, f)
			}
		}
		slices.Sort(files)
		files = slices.Compact(files)
		if len(files) == 0 {
			continue
		}
		seen[target.SHA] = true
		scope := model.Scope{}
		for _, f := range files {
			scope.Patterns = append(scope.Patterns, model.Pattern{Dialect: "glob", Expr: f})
		}
		title := fmt.Sprintf("%q was reverted", capSubject(target.Subject))
		date := day(c.Date)
		out.Fact(model.Fact{
			ID:        model.NewID(model.Incident, "revert", target.SHA),
			Kind:      model.Incident,
			Extractor: Name,
			Title:     md.Sanitize(title),
			Body:      fmt.Sprintf("Commit %s (%s) was reverted by %s on %s.", short(target.SHA), day(target.Date), short(c.SHA), date),
			Date:      date,
			Scope:     scope,
			Sources:   []model.Source{{Commit: c.SHA, Date: date}},
			Trust:     model.Derived,
			Status:    model.Active,
			Attrs:     model.Attrs{Incident: &model.IncidentAttrs{Revert: true, Refs: []string{target.SHA, c.SHA}}},
			Anchor:    model.Anchor{Tokens: md.Tokens(target.Subject)},
		})
	}
	return nil
}

// maxSubject is the most bytes of a commit subject a title quotes.
const maxSubject = 200

// capSubject cuts s to maxSubject bytes on a rune boundary, ending in "…".
func capSubject(s string) string {
	if len(s) <= maxSubject {
		return s
	}
	cut := maxSubject
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

var lockfiles = map[string]bool{
	"package-lock.json": true, "pnpm-lock.yaml": true, "yarn.lock": true, "go.sum": true,
	"Cargo.lock": true, "poetry.lock": true, "uv.lock": true, "composer.lock": true, "Gemfile.lock": true,
}

var generated = []string{"*.pb.go", "*_generated.*", "*.gen.*", "*.min.js", "*.snap"}

// ignored reports whether a file says nothing about coupling.
func ignored(p string) bool {
	base := path.Base(p)
	if lockfiles[base] {
		return true
	}
	up := strings.ToUpper(base)
	if strings.HasPrefix(up, "CHANGELOG") || strings.HasPrefix(up, "HISTORY") {
		return true
	}
	for _, g := range generated {
		if ok, _ := path.Match(g, base); ok {
			return true
		}
	}
	return false
}

type pair struct{ a, b string }

type stat struct {
	joint     int
	sha, date string // newest joint commit
	total     int
}

func related(a, b string) bool {
	return strings.HasPrefix(b, a+"/") || strings.HasPrefix(a, b+"/")
}

func cochange(ctx context.Context, in extract.Input, out extract.Emitter) error {
	count := map[string]int{}
	pairs := map[pair]*stat{}
	for _, c := range in.History.Commits {
		if err := ctx.Err(); err != nil {
			return err
		}
		var dirs []string
		for _, f := range c.Files {
			if ignored(f) || !in.Snapshot.Has(f) {
				continue
			}
			if d := path.Dir(f); d != "." && d != "" {
				dirs = append(dirs, d)
			}
		}
		slices.Sort(dirs)
		dirs = slices.Compact(dirs)
		for i, a := range dirs {
			count[a]++
			for _, b := range dirs[i+1:] {
				if related(a, b) {
					continue
				}
				k := pair{a, b}
				s := pairs[k]
				if s == nil {
					// Commits are newest first: the first joint commit is the newest.
					s = &stat{sha: c.SHA, date: day(c.Date)}
					pairs[k] = s
				}
				s.joint++
			}
		}
	}
	hc := in.Config.History
	var keep []pair
	for k, s := range pairs {
		s.total = min(count[k.a], count[k.b])
		if s.joint >= hc.MinCommits && s.joint*100 >= hc.MinPercent*s.total {
			keep = append(keep, k)
		}
	}
	slices.SortFunc(keep, func(x, y pair) int {
		if c := cmp.Compare(pairs[y].joint, pairs[x].joint); c != 0 {
			return c
		}
		if c := cmp.Compare(x.a, y.a); c != 0 {
			return c
		}
		return cmp.Compare(x.b, y.b)
	})
	if len(keep) > MaxPairs {
		keep = keep[:MaxPairs]
	}
	for _, k := range keep {
		s := pairs[k]
		scope := model.Scope{Patterns: append(model.DirScope(k.a).Patterns, model.DirScope(k.b).Patterns...)}
		out.Fact(model.Fact{
			ID:        model.NewID(model.Dependency, "cochange", k.a, k.b),
			Kind:      model.Dependency,
			Extractor: Name,
			Title:     md.Sanitize(fmt.Sprintf("%s/ and %s/ change together", k.a, k.b)),
			Body:      fmt.Sprintf("%d of the %d commits touching the less-changed side also touched the other.", s.joint, s.total),
			Scope:     scope,
			Sources:   []model.Source{{Commit: s.sha, Date: s.date}},
			Trust:     model.Derived,
			Status:    model.Active,
			Attrs:     model.Attrs{Dependency: &model.DependencyAttrs{Type: "cochange", From: k.a, To: k.b, Count: s.joint, Total: s.total}},
			Anchor:    model.Anchor{Tokens: md.Tokens(k.a + " " + k.b)},
		})
	}
	return nil
}
