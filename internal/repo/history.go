package repo

import (
	"bytes"
	"context"
	"fmt"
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
	all, err := r.readCommits(ctx, limits)
	if err != nil {
		return nil, err
	}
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

// readCommits reads the commits git lists for limits, newest first. No
// message text is parsed in-band, so a message cannot add, hide or alter a
// record: rev-list gives the SHAs, git log gives only each SHA's file list
// (paths are NUL-terminated and read by position), and the metadata and
// messages come from cat-file, which frames every object by its size.
func (r *Repo) readCommits(ctx context.Context, limits []string) ([]Commit, error) {
	list, err := Git(ctx, r.Root, append([]string{"rev-list"}, limits...)...)
	if err != nil {
		return nil, err
	}
	shas := strings.Fields(string(list))
	if len(shas) == 0 {
		return nil, nil
	}
	for _, sha := range shas {
		if !shaRe.MatchString(sha) {
			return nil, fmt.Errorf("git rev-list: unexpected output %q", sha)
		}
	}
	out, err := Git(ctx, r.Root, append([]string{"log", "-z", "--name-status", "-M",
		"--no-ext-diff", "--no-textconv", "--format=%x1e%H"}, limits...)...)
	if err != nil {
		return nil, err
	}
	files, err := parseFileLists(string(out))
	if err != nil {
		return nil, err
	}
	objs, err := GitInput(ctx, r.Root, []byte(strings.Join(shas, "\n")+"\n"), "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	commits, err := parseCommitObjects(objs, shas)
	if err != nil {
		return nil, err
	}
	for i := range commits {
		f, ok := files[commits[i].SHA]
		if !ok {
			return nil, fmt.Errorf("git log: no entry for %s", commits[i].SHA)
		}
		commits[i].Files, commits[i].Renamed, commits[i].Removed = f.Files, f.Renamed, f.Removed
	}
	return commits, nil
}

var shaRe = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// parseFileLists reads `git log -z --name-status --format=%x1e%H`: per
// commit a "\x1e<sha>" token, then status tokens each followed by one path
// (two for renames and copies). Tokens are NUL-terminated; a path is taken
// whole whatever it contains, so no path can start a record.
func parseFileLists(out string) (map[string]Commit, error) {
	files := map[string]Commit{}
	toks := strings.Split(out, "\x00")
	cur := ""
	for i := 0; i < len(toks); i++ {
		tok := strings.TrimLeft(toks[i], "\n")
		if tok == "" {
			continue
		}
		if tok[0] == '\x1e' {
			cur = tok[1:]
			if _, dup := files[cur]; dup || !shaRe.MatchString(cur) {
				return nil, fmt.Errorf("git log: unexpected record %q", cur)
			}
			files[cur] = Commit{}
			continue
		}
		if cur == "" || !statusRe.MatchString(tok) {
			return nil, fmt.Errorf("git log: unexpected token %q", tok)
		}
		c := files[cur]
		switch n := 1 + strings.Count("RC", tok[:1]); {
		case i+n >= len(toks):
			return nil, fmt.Errorf("git log: truncated entry for %s", cur)
		case tok[0] == 'R':
			from, to := toks[i+1], toks[i+2]
			if c.Renamed == nil {
				c.Renamed = map[string]string{}
			}
			c.Renamed[from] = to
			c.Files = append(c.Files, to)
		case tok[0] == 'C':
			c.Files = append(c.Files, toks[i+2])
		case tok[0] == 'D':
			c.Removed = append(c.Removed, toks[i+1])
		default:
			c.Files = append(c.Files, toks[i+1])
		}
		if tok[0] == 'R' || tok[0] == 'C' {
			i += 2
		} else {
			i++
		}
		files[cur] = c
	}
	return files, nil
}

var statusRe = regexp.MustCompile(`^[ACDMRTUXB][0-9]{0,3}$`)

// parseCommitObjects reads `git cat-file --batch` output for shas, in order:
// "<sha> commit <size>\n<size bytes>\n" each.
func parseCommitObjects(out []byte, shas []string) ([]Commit, error) {
	commits := make([]Commit, 0, len(shas))
	for _, sha := range shas {
		nl := bytes.IndexByte(out, '\n')
		if nl < 0 {
			return nil, fmt.Errorf("git cat-file: truncated output at %s", sha)
		}
		f := strings.Fields(string(out[:nl]))
		if len(f) != 3 || f[0] != sha || f[1] != "commit" {
			return nil, fmt.Errorf("git cat-file: unexpected header %q", out[:nl])
		}
		size, err := strconv.Atoi(f[2])
		if err != nil || size < 0 || nl+1+size+1 > len(out) || out[nl+1+size] != '\n' {
			return nil, fmt.Errorf("git cat-file: bad object %s", sha)
		}
		c, err := parseCommitObject(sha, string(out[nl+1:nl+1+size]))
		if err != nil {
			return nil, err
		}
		commits = append(commits, c)
		out = out[nl+1+size+1:]
	}
	return commits, nil
}

// parseCommitObject reads a raw commit: header lines up to the first blank
// line (lines starting with a space continue the previous header), then the
// message. Subject and Body follow git's %s and %b.
func parseCommitObject(sha, raw string) (Commit, error) {
	c := Commit{SHA: sha}
	head, msg, _ := strings.Cut(raw, "\n\n")
	var author, committer string
	for _, l := range strings.Split(head, "\n") {
		switch {
		case strings.HasPrefix(l, "author "):
			author = l[len("author "):]
		case strings.HasPrefix(l, "committer "):
			committer = l[len("committer "):]
		}
	}
	if i := strings.LastIndex(author, " <"); i >= 0 {
		c.Author = author[:i]
	}
	date, err := identDate(committer)
	if err != nil {
		return c, fmt.Errorf("commit %s: %w", sha, err)
	}
	c.Date = date
	lines := strings.Split(strings.TrimLeft(msg, "\n"), "\n")
	n := 0
	for n < len(lines) && strings.TrimSpace(lines[n]) != "" {
		n++
	}
	c.Subject = strings.TrimSpace(strings.Join(lines[:n], " "))
	c.Body = strings.TrimSpace(strings.Join(lines[n:], "\n"))
	return c, nil
}

// identDate turns "Name <email> 1767268800 +0000" into %cI form.
func identDate(ident string) (string, error) {
	i := strings.LastIndexByte(ident, '>')
	f := strings.Fields(ident[i+1:])
	if i < 0 || len(f) != 2 {
		return "", fmt.Errorf("unreadable committer %q", ident)
	}
	sec, err := strconv.ParseInt(f[0], 10, 64)
	if err != nil {
		return "", fmt.Errorf("unreadable committer date %q", f[0])
	}
	zone, err := time.Parse("-0700", f[1])
	if err != nil {
		return "", fmt.Errorf("unreadable committer zone %q", f[1])
	}
	return time.Unix(sec, 0).In(zone.Location()).Format("2006-01-02T15:04:05-07:00"), nil
}

var revertRe = regexp.MustCompile(`(?m)^This reverts commit ([0-9a-f]{7,64})\.?$`)

// ParseRevert returns the SHA a revert commit reverts: git revert's own
// line, "This reverts commit <sha>.", alone on a line of the body.
func ParseRevert(c Commit) (string, bool) {
	m := revertRe.FindStringSubmatch(c.Body)
	if m == nil {
		return "", false
	}
	return m[1], true
}
