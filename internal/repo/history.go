package repo

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ravistakumar/charthouse/internal/config"
)

// History reads one bounded pass of non-merge commits, newest first: at most
// cfg.MaxCommits commits from the cfg.Months months before HEAD's commit
// date (not the wall clock, so results do not change with time). Commits
// touching more than cfg.MaxFilesPerCommit files and bot commits are left
// out of Commits, but their renames and deletions still count. A shallow
// clone or an unborn HEAD gives an empty history.
func (r *Repo) History(ctx context.Context, cfg config.HistoryConfig) (*History, error) {
	h := &History{Renames: map[string]string{}, RenamedIn: map[string]string{}, Deleted: map[string]bool{}, Shallow: r.Shallow}
	if r.Unborn || r.Shallow {
		return h, nil
	}
	head, err := time.Parse(time.RFC3339, r.HeadDate)
	if err != nil {
		return nil, err
	}
	since := head.AddDate(0, -cfg.Months, 0).UTC().Format(time.RFC3339)
	limits := []string{"--no-merges", "--since=" + since, "-n", strconv.Itoa(cfg.MaxCommits), r.Head, "--"}
	out, err := Git(ctx, r.Root, append([]string{"log", "-z", "--name-status", "-M",
		"--no-ext-diff", "--no-textconv", "--format=%x1e%H%x1f%cI%x1f%an%x1f%s%x1f%b"}, limits...)...)
	if err != nil {
		return nil, err
	}
	// The same commits, one SHA per line, with no message text that could
	// imitate the record separators above.
	list, err := Git(ctx, r.Root, append([]string{"rev-list"}, limits...)...)
	if err != nil {
		return nil, err
	}
	all := genuine(parseLog(string(out)), strings.Fields(string(list)))
	// Renames and deletions, oldest first so chains resolve forward.
	for i := len(all) - 1; i >= 0; i-- {
		c := all[i]
		for from, to := range c.Renamed {
			for k, v := range h.Renames {
				if v == from {
					h.Renames[k] = to
				}
			}
			h.Renames[from] = to
			h.RenamedIn[from] = c.SHA
			delete(h.Renames, to)
			delete(h.Deleted, to)
		}
		for _, p := range c.Removed {
			h.Deleted[p] = true
		}
		for _, p := range c.Files {
			delete(h.Deleted, p) // re-created
		}
	}
	for _, c := range all {
		if len(c.Files)+len(c.Removed) > cfg.MaxFilesPerCommit || strings.Contains(c.Author, "[bot]") {
			continue
		}
		h.Commits = append(h.Commits, c)
	}
	return h, nil
}

// genuine keeps the records whose SHA git listed for the range, each
// exactly once, and whose date parses. A commit message may contain the
// \x1e and \x1f that separate records, and so add records of its own: one
// with a made-up SHA is dropped, and one that copies a real SHA is dropped
// together with the real record, since the two cannot be told apart.
func genuine(records []Commit, shas []string) []Commit {
	listed := map[string]bool{}
	for _, s := range shas {
		listed[s] = true
	}
	count := map[string]int{}
	for _, c := range records {
		count[c.SHA]++
	}
	var out []Commit
	for _, c := range records {
		if !listed[c.SHA] || count[c.SHA] != 1 || !shaRe.MatchString(c.SHA) {
			continue
		}
		if _, err := time.Parse(time.RFC3339, c.Date); err != nil {
			continue
		}
		out = append(out, c)
	}
	return out
}

var shaRe = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

func parseLog(out string) []Commit {
	var commits []Commit
	for _, rec := range strings.Split(out, "\x1e") {
		if rec == "" {
			continue
		}
		head, rest, _ := strings.Cut(rec, "\x00")
		f := strings.SplitN(head, "\x1f", 5)
		if len(f) < 5 {
			continue
		}
		c := Commit{SHA: f[0], Date: f[1], Author: f[2], Subject: f[3], Body: strings.TrimSpace(f[4])}
		toks := strings.Split(strings.TrimLeft(rest, "\n"), "\x00")
		for i := 0; i < len(toks); i++ {
			st := strings.TrimSpace(toks[i])
			if st == "" {
				continue
			}
			switch st[0] {
			case 'R', 'C':
				if i+2 >= len(toks) {
					i = len(toks)
					continue
				}
				from, to := toks[i+1], toks[i+2]
				i += 2
				if st[0] == 'R' {
					if c.Renamed == nil {
						c.Renamed = map[string]string{}
					}
					c.Renamed[from] = to
				}
				c.Files = append(c.Files, to)
			case 'D':
				if i+1 < len(toks) {
					c.Removed = append(c.Removed, toks[i+1])
				}
				i++
			default:
				if i+1 < len(toks) {
					c.Files = append(c.Files, toks[i+1])
				}
				i++
			}
		}
		commits = append(commits, c)
	}
	return commits
}

var revertRe = regexp.MustCompile(`This reverts commit ([0-9a-f]{7,40})`)

// ParseRevert returns the SHA a revert commit reverts.
func ParseRevert(c Commit) (string, bool) {
	m := revertRe.FindStringSubmatch(c.Body)
	if m == nil {
		return "", false
	}
	return m[1], true
}
