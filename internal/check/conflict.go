package check

import (
	"regexp"
	"slices"
	"strings"

	"github.com/ravistakumar/charthouse/internal/model"
)

// lockfiles maps lockfile names to their package manager.
var lockfiles = []struct{ name, manager string }{
	{"package-lock.json", "npm"},
	{"npm-shrinkwrap.json", "npm"},
	{"yarn.lock", "yarn"},
	{"pnpm-lock.yaml", "pnpm"},
	{"bun.lockb", "bun"},
	{"bun.lock", "bun"},
}

var (
	pmVerbRe = regexp.MustCompile(`(?i)\b(npm|yarn|pnpm|bun)\s+(install|i|ci|add|run|exec|dlx|x)\b`)
	pmUseRe  = regexp.MustCompile(`(?i)\buse\s+(npm|yarn|pnpm|bun)\b`)
	negRe    = regexp.MustCompile(`(?i)\b(never|not|don['’]?t|do not|avoid|instead of|rather than|no longer|without)\b`)
	pmWordRe = map[string]*regexp.Regexp{}
)

func init() {
	for _, l := range lockfiles {
		pmWordRe[l.manager] = regexp.MustCompile(`(?i)\b` + l.manager + `\b`)
	}
}

func (e *env) conflicts(f *model.Fact) []model.Check {
	if f.Kind != model.Convention {
		return nil
	}
	text := conventionText(f)
	named := map[string]string{} // manager -> first match text
	for _, re := range []*regexp.Regexp{pmVerbRe, pmUseRe} {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			mgr := strings.ToLower(m[1])
			if _, ok := named[mgr]; !ok {
				named[mgr] = m[0]
			}
		}
	}
	if len(named) == 0 || negRe.MatchString(text) {
		return nil
	}
	lock, mgr := e.lockfile(dirOf(firstSource(f)))
	if lock == "" || pmWordRe[mgr].MatchString(text) {
		return nil
	}
	var mgrs []string
	for m := range named {
		mgrs = append(mgrs, m)
	}
	slices.Sort(mgrs)
	var out []model.Check
	for _, m := range mgrs {
		msg := "rule says " + m + ", but the lockfile is " + lock + " (" + mgr + ")"
		out = append(out, e.at(f, named[m], model.Conflict, msg)...)
	}
	return out
}

// lockfile returns the lockfile of the nearest directory (from dir up to
// the root) that has any, and its manager; "" when there is none or the
// lockfiles there belong to several managers.
func (e *env) lockfile(dir string) (string, string) {
	for _, d := range ancestors(dir) {
		var first, mgr string
		several := false
		for _, l := range lockfiles {
			p := join(d, l.name)
			if !e.snap.Has(p) {
				continue
			}
			if first == "" {
				first, mgr = p, l.manager
			} else if l.manager != mgr {
				several = true
			}
		}
		if several {
			return "", ""
		}
		if first != "" {
			return first, mgr
		}
	}
	return "", ""
}
