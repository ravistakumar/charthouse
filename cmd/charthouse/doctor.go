package main

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/query"
	"github.com/ravistakumar/charthouse/internal/service"
)

// Finding is one doctor line: a check on a fact, or an indexing warning.
type Finding struct {
	Code    string `json:"code"`
	Path    string `json:"path"`
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
	Fact    string `json:"fact,omitempty"`
}

func findings(ix *model.Index) (checks, warnings []Finding) {
	for i := range ix.Facts {
		f := &ix.Facts[i]
		for _, ch := range f.Checks {
			path, line := ch.Path, ch.Line
			if path == "" && len(f.Sources) > 0 {
				path, line = f.Sources[0].Path, f.Sources[0].Start
			}
			checks = append(checks, Finding{Code: string(ch.Code), Path: path, Line: line, Message: ch.Message, Fact: f.ID})
		}
	}
	for _, w := range ix.Warnings {
		warnings = append(warnings, Finding{Code: "warning", Path: w.Path, Line: w.Line, Message: w.Message})
	}
	order := func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Code, b.Code), cmp.Compare(a.Message, b.Message))
	}
	slices.SortFunc(checks, order)
	slices.SortFunc(warnings, order)
	return slices.Compact(checks), warnings
}

func cmdDoctor(c *cli, args []string) error {
	fs := c.flags("doctor", "[--strict]")
	strict := fs.Bool("strict", false, "exit 3 when there are findings (for CI)")
	pos, err := c.parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usagef("unexpected argument %q", pos[0])
	}
	s, err := c.service(service.Options{})
	if err != nil {
		return err
	}
	st, err := s.Store(c.ctx)
	if err != nil {
		return err
	}
	ix := st.Index()
	checks, warnings := findings(ix)
	if c.json {
		if err := c.printJSON(map[string]any{"findings": nonNil(checks), "warnings": nonNil(warnings)}); err != nil {
			return err
		}
	} else {
		if ix.Header.Shallow {
			fmt.Fprintln(c.stdout, "note: shallow clone; history facts and dead-path checks are off")
		}
		for _, f := range checks {
			fmt.Fprintf(c.stdout, "%s: %s: %s\n", query.Cite(model.Source{Path: f.Path, Start: f.Line, End: f.Line}), f.Code, f.Message)
		}
		for _, w := range warnings {
			fmt.Fprintf(c.stdout, "%s: note: %s\n", query.Cite(model.Source{Path: w.Path, Start: w.Line, End: w.Line}), w.Message)
		}
		switch n := len(checks); n {
		case 0:
			fmt.Fprintln(c.stdout, "no findings")
		case 1:
			fmt.Fprintln(c.stdout, "1 finding")
		default:
			fmt.Fprintf(c.stdout, "%d findings\n", n)
		}
	}
	if *strict && len(checks) > 0 {
		return exitError(exitFindings)
	}
	return nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
