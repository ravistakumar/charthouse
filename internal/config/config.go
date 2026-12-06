// Package config reads the optional .charthouse/config.yaml.
//
// Every field has a default, so a repository without the file works. Unknown
// keys are an error, so a typo is reported rather than silently ignored.
// Directories named in the file must be relative and stay inside the
// repository.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Path is where the config file lives, relative to the repository root.
const Path = ".charthouse/config.yaml"

// HistoryConfig bounds the git history pass and co-change detection.
type HistoryConfig struct {
	MaxCommits        int `yaml:"max_commits"`
	Months            int `yaml:"months"`
	MinCommits        int `yaml:"min_commits"`
	MinPercent        int `yaml:"min_percent"`
	MaxFilesPerCommit int `yaml:"max_files_per_commit"`
}

// Caps are the most lines each briefing section shows per page.
type Caps struct {
	Conventions  int `yaml:"conventions"`
	Decisions    int `yaml:"decisions"`
	Dependencies int `yaml:"dependencies"`
	Incidents    int `yaml:"incidents"`
}

// Config is the whole configuration.
type Config struct {
	Ignore           []string        `yaml:"ignore"`
	ADRDirs          []string        `yaml:"adr_dirs"`
	PostmortemDirs   []string        `yaml:"postmortem_dirs"`
	History          HistoryConfig   `yaml:"history"`
	IncidentPrefixes []string        `yaml:"incident_prefixes"`
	Checks           map[string]bool `yaml:"checks"`
	Caps             Caps            `yaml:"caps"`
}

// DefaultIgnore lists directories never indexed.
var DefaultIgnore = []string{"vendor/", "third_party/", "node_modules/", "testdata/", "dist/", "build/"}

// Default returns the configuration used when there is no file.
func Default() Config {
	return Config{
		History: HistoryConfig{
			MaxCommits:        10000,
			Months:            24,
			MinCommits:        5,
			MinPercent:        50,
			MaxFilesPerCommit: 30,
		},
		IncidentPrefixes: []string{"INC", "SEV", "PM", "CVE"},
		Checks:           map[string]bool{},
		Caps:             Caps{Conventions: 6, Decisions: 3, Dependencies: 4, Incidents: 3},
	}
}

// CheckEnabled reports whether the check with the given code is on. Checks
// are on unless the file turns them off.
func (c Config) CheckEnabled(code string) bool {
	on, set := c.Checks[code]
	return !set || on
}

// Load reads the config file through read, which takes a repo-relative path.
// A missing file gives Default().
func Load(read func(string) ([]byte, error)) (Config, error) {
	cfg := Default()
	data, err := read(Path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return Default(), fmt.Errorf("%s: %w", Path, err)
	}
	for _, list := range [][]string{cfg.ADRDirs, cfg.PostmortemDirs, cfg.Ignore} {
		for i, d := range list {
			clean, ok := inside(d)
			if !ok {
				return Default(), fmt.Errorf("%s: %q must be a relative path inside the repository", Path, d)
			}
			list[i] = clean
		}
	}
	if cfg.Checks == nil {
		cfg.Checks = map[string]bool{}
	}
	return cfg, nil
}

func inside(p string) (string, bool) {
	p = strings.ReplaceAll(p, "\\", "/")
	trailing := strings.HasSuffix(p, "/")
	if p == "" || strings.HasPrefix(p, "/") || (len(p) > 1 && p[1] == ':') {
		return "", false
	}
	c := path.Clean(p)
	if c == ".." || strings.HasPrefix(c, "../") {
		return "", false
	}
	if trailing && c != "." {
		c += "/"
	}
	return c, true
}
