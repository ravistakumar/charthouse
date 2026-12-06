// Package service keeps one repository's index fresh and serves it to the
// CLI, MCP and HTTP surfaces.
//
// The index is cached under the user cache directory, never inside the
// repository; if that is not writable it lives in memory only. At most once
// per Interval a request compares a cheap state key (HEAD, the git index
// file, size and mtime of every indexed file); on change the index is
// rebuilt. When HEAD has not moved the previous history pass is reused, so
// a rebuild costs milliseconds; when it has, the rebuild uses the previous
// history at once and a background pass re-reads history and swaps in a
// second rebuild.
package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/extract/registry"
	"github.com/ravistakumar/charthouse/internal/index"
	"github.com/ravistakumar/charthouse/internal/indexfile"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/repo"
	"github.com/ravistakumar/charthouse/internal/store"
)

// Options configure a Service.
type Options struct {
	// IndexPath overrides the cache file. It must be outside the repository.
	IndexPath string
	// NoCache keeps the index in memory only.
	NoCache bool
	// Interval is the shortest time between freshness checks (default 5s;
	// negative checks on every request).
	Interval time.Duration
	// Extractors overrides the registry (tests).
	Extractors []extract.Extractor
	// NoHistory skips the history pass.
	NoHistory bool
}

// ErrInsideRepo is returned for an index path inside the repository.
var ErrInsideRepo = errors.New("charthouse never writes inside the indexed repository; choose a path outside it")

// Service owns one repository's index.
type Service struct {
	opts Options
	repo *repo.Repo

	mu        sync.Mutex
	st        *store.Store
	cfg       config.Config
	hist      *repo.History
	histHead  string
	quick     string // cheap state at the last build
	lastCheck time.Time
	cached    bool // the current index came from the cache file
	persisted string
	bg        sync.WaitGroup
}

// New opens the repository containing dir.
func New(ctx context.Context, dir string, opts Options) (*Service, error) {
	r, err := repo.Open(ctx, dir)
	if err != nil {
		return nil, err
	}
	if opts.Interval == 0 {
		opts.Interval = 5 * time.Second
	}
	if opts.Extractors == nil {
		opts.Extractors = registry.All()
	}
	if opts.IndexPath == "" && !opts.NoCache {
		opts.IndexPath = CachePath(r.Root)
	}
	if opts.IndexPath != "" {
		abs, err := filepath.Abs(opts.IndexPath)
		if err != nil {
			return nil, err
		}
		if Inside(r.Root, abs) {
			return nil, ErrInsideRepo
		}
		opts.IndexPath = abs
	}
	return &Service{opts: opts, repo: r, cfg: config.Default()}, nil
}

// Root is the repository's absolute path.
func (s *Service) Root() string { return s.repo.Root }

// Repo is the opened repository.
func (s *Service) Repo() *repo.Repo { return s.repo }

// Caps are the briefing caps from the repository's config.
func (s *Service) Caps() config.Caps {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Caps
}

// Config is the repository's config as of the last build.
func (s *Service) Config() config.Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// CachePath is where the index of the repository at root is cached.
func CachePath(root string) string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(dir, "charthouse", hex.EncodeToString(sum[:8]), "index.jsonl")
}

// Inside reports whether p is root or inside it, following symlinks on
// whichever prefix of p exists. Besides comparing paths, it compares the
// identity of every existing ancestor of p with root's, so another spelling
// of the same directory (on a case-insensitive file system, say) is inside
// too.
func Inside(root, p string) bool {
	check := func(r, q string) bool {
		rel, err := filepath.Rel(r, q)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	if check(root, p) {
		return true
	}
	if ri, err := os.Stat(root); err == nil {
		for q := filepath.Clean(p); ; q = filepath.Dir(q) {
			if qi, err := os.Stat(q); err == nil && os.SameFile(ri, qi) {
				return true
			}
			if filepath.Dir(q) == q {
				break
			}
		}
	}
	rr, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	q := p
	rest := ""
	for {
		if r, err := filepath.EvalSymlinks(q); err == nil {
			return check(rr, filepath.Join(r, rest))
		}
		parent := filepath.Dir(q)
		if parent == q {
			return false
		}
		rest = filepath.Join(filepath.Base(q), rest)
		q = parent
	}
}

// Store returns a current index, building or refreshing it if needed.
func (s *Service) Store(ctx context.Context) (*store.Store, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st == nil {
		if err := s.loadOrBuild(ctx); err != nil {
			return nil, err
		}
		return s.st, nil
	}
	if s.opts.Interval > 0 && time.Since(s.lastCheck) < s.opts.Interval {
		return s.st, nil
	}
	s.lastCheck = time.Now()
	quick, err := s.quickState(ctx)
	if err != nil {
		return s.st, nil // serve the last good index
	}
	if quick == s.quick {
		return s.st, nil
	}
	if err := s.rebuild(ctx); err != nil {
		return s.st, nil
	}
	return s.st, nil
}

// Rebuild forces a full rebuild with a fresh history pass.
func (s *Service) Rebuild(ctx context.Context) (*model.Index, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hist, s.histHead = nil, ""
	if _, err := s.repo.Refresh(ctx); err != nil {
		return nil, err
	}
	if err := s.build(ctx); err != nil {
		return nil, err
	}
	return s.st.Index(), nil
}

func (s *Service) quickState(ctx context.Context) (string, error) {
	if _, err := s.repo.Refresh(ctx); err != nil {
		return "", err
	}
	snap, err := s.repo.Snapshot(ctx, s.cfg.Ignore)
	if err != nil {
		return "", err
	}
	defer snap.Close()
	return s.repo.State(ctx, snap)
}

func (s *Service) loadOrBuild(ctx context.Context) error {
	if s.opts.IndexPath != "" {
		if ix, err := readIndex(s.opts.IndexPath); err == nil && ix.Header.Head == s.repo.Head && ix.Header.NoHistory == s.opts.NoHistory {
			// Confirm the cached index matches the work tree by rebuilding
			// without history; if equal, keep the cached one (which has history).
			res, err := index.Build(ctx, s.repo, index.Options{Extractors: s.opts.Extractors, NoHistory: true})
			if err == nil && res.Index.Header.State == ix.Header.State {
				st, err := store.New(ix)
				if err == nil {
					s.st, s.cfg, s.cached, s.persisted = st, res.Config, true, s.opts.IndexPath
					s.histHead = "" // history not in memory; next HEAD move re-reads it
					s.quick, _ = s.quickState(ctx)
					s.lastCheck = time.Now()
					return nil
				}
			}
		}
	}
	return s.build(ctx)
}

func (s *Service) rebuild(ctx context.Context) error {
	if s.histHead != "" && s.histHead != s.repo.Head && s.hist != nil && !s.opts.NoHistory {
		// HEAD moved: answer now with the old history, refresh it behind.
		if err := s.buildWith(ctx, s.hist); err != nil {
			return err
		}
		s.bg.Add(1)
		go func() {
			defer s.bg.Done()
			s.mu.Lock()
			defer s.mu.Unlock()
			s.hist = nil
			_ = s.build(context.WithoutCancel(ctx))
		}()
		return nil
	}
	if s.histHead == s.repo.Head && s.hist != nil {
		return s.buildWith(ctx, s.hist)
	}
	return s.build(ctx)
}

// build rebuilds with a fresh history pass (or none).
func (s *Service) build(ctx context.Context) error { return s.buildWith(ctx, nil) }

func (s *Service) buildWith(ctx context.Context, h *repo.History) error {
	res, err := index.Build(ctx, s.repo, index.Options{Extractors: s.opts.Extractors, NoHistory: s.opts.NoHistory, History: h})
	if err != nil {
		return err
	}
	st, err := store.New(res.Index)
	if err != nil {
		return err
	}
	s.st, s.cfg, s.cached = st, res.Config, false
	if h == nil {
		s.hist, s.histHead = res.History, s.repo.Head
	}
	s.quick, _ = s.quickState(ctx)
	s.lastCheck = time.Now()
	s.persisted = ""
	if s.opts.IndexPath != "" && writeIndex(s.opts.IndexPath, res.Index) == nil {
		s.persisted = s.opts.IndexPath
	}
	return nil
}

// Wait blocks until background history refreshes finish (tests, shutdown).
func (s *Service) Wait() { s.bg.Wait() }

// Status describes the current index.
type Status struct {
	Root      string          `json:"root"`
	Head      string          `json:"head"`
	Dirty     bool            `json:"dirty"`
	Shallow   bool            `json:"shallow"`
	Counts    map[string]int  `json:"counts"`
	IndexPath string          `json:"index_path"` // "" when in memory only
	Warnings  []model.Warning `json:"warnings,omitempty"`
}

// Status returns the current index's status, building it if needed.
func (s *Service) Status(ctx context.Context) (Status, error) {
	st, err := s.Store(ctx)
	if err != nil {
		return Status{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	h := st.Index().Header
	return Status{Root: s.repo.Root, Head: h.Head, Dirty: h.Dirty, Shallow: h.Shallow, Counts: h.Counts, IndexPath: s.persisted, Warnings: st.Index().Warnings}, nil
}

func readIndex(p string) (*model.Index, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ix, err := indexfile.Read(f)
	if err != nil {
		return nil, err
	}
	index.Scrub(ix)
	return ix, nil
}

func writeIndex(p string, ix *model.Index) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".index-*.jsonl")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := indexfile.Write(tmp, ix); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		return fmt.Errorf("write index: %w", err)
	}
	return nil
}

// WriteIndex writes ix to path, refusing paths inside root.
func WriteIndex(root, path string, ix *model.Index) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if Inside(root, abs) {
		return ErrInsideRepo
	}
	return writeIndex(abs, ix)
}
