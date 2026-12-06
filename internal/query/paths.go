package query

import (
	"errors"
	"path/filepath"
	"strings"
)

// ErrOutside is returned for a path outside the repository.
var ErrOutside = errors.New("path is outside the repository")

// NormalisePath turns p into a repo-relative slash path. p may be relative
// to cwd, or absolute inside root; "./", backslashes and trailing slashes
// are accepted. The path need not exist. The repository root itself is "".
func NormalisePath(root, cwd, p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("empty path")
	}
	p = strings.ReplaceAll(p, `\`, "/")
	if !filepath.IsAbs(p) {
		if cwd == "" {
			cwd = root
		}
		p = filepath.Join(cwd, filepath.FromSlash(p))
	}
	rel, ok := relInside(root, p)
	if !ok {
		// Either side may sit behind a symlink (macOS /tmp -> /private/tmp).
		r2, err1 := filepath.EvalSymlinks(root)
		p2 := evalExisting(p)
		if err1 == nil {
			rel, ok = relInside(r2, p2)
		}
		if !ok {
			return "", ErrOutside
		}
	}
	if rel == "." {
		return "", nil
	}
	return filepath.ToSlash(rel), nil
}

func relInside(root, p string) (string, bool) {
	rel, err := filepath.Rel(root, filepath.Clean(p))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// evalExisting resolves symlinks in the longest existing prefix of p.
func evalExisting(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for cur := p; ; {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}
