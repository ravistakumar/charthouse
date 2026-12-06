// Package arch holds tests that enforce the project's structural rules.
package arch

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// moduleRoot is two levels up from this package.
const moduleRoot = "../.."

// forbidden maps an import path to the only directories (slash paths
// relative to the module root, with their subdirectories) allowed to use it.
var forbidden = map[string][]string{
	// Only the hardened git wrapper runs processes.
	"os/exec": {"internal/repo"},
	// No network clients: Charthouse makes no outbound connections.
	"net/http/httptrace": {},
}

func TestImportRules(t *testing.T) {
	fset := token.NewFileSet()
	checked := 0
	err := filepath.WalkDir(moduleRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(moduleRoot, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == ".cache" || rel == ".git" || rel == "bin" || strings.HasPrefix(d.Name(), ".") && rel != "." {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		checked++
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			allowed, ok := forbidden[path]
			if !ok {
				continue
			}
			okHere := false
			for _, dir := range allowed {
				if rel == dir || strings.HasPrefix(rel, dir+"/") {
					okHere = true
				}
			}
			if !okHere {
				t.Errorf("%s imports %s; only %v may", rel, path, allowed)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 50 {
		t.Fatalf("checked only %d files; is moduleRoot right?", checked)
	}
}
