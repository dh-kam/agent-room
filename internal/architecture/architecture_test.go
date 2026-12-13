// Package architecture verifies clean-architecture dependency direction
// and SOLID boundaries by inspecting imports of every package.
package architecture

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const module = "github.com/dh-kam/agent-room"

func importsOf(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			out = append(out, strings.Trim(imp.Path.Value, `"`))
		}
	}
	return out
}

func TestDependencyDirection(t *testing.T) {
	root := filepath.Join("..", "..")
	rules := []struct {
		dir    string
		forbid []string // import prefixes that must not appear
	}{
		// domain: pure rules, no adapters/usecase/bootstrap, no DB/HTTP
		{"internal/domain", []string{module + "/internal/adapter", module + "/internal/usecase",
			module + "/internal/bootstrap", "database/sql", "net/http", "modernc.org"}},
		// usecase: ports + domain only (DIP), never adapters/bootstrap
		{"internal/usecase", []string{module + "/internal/adapter", module + "/internal/bootstrap", "net/http", "modernc.org"}},
		// adapters: may use domain/usecase ports, never bootstrap or each
		// other's internals except cli->herdr (sidecar wake bridge).
		{"internal/adapter/sqlite", []string{module + "/internal/bootstrap", module + "/internal/adapter/httpapi", module + "/internal/adapter/cli"}},
		{"internal/adapter/httpapi", []string{module + "/internal/bootstrap", module + "/internal/adapter/sqlite", module + "/internal/adapter/cli", module + "/internal/adapter/herdr"}},
		{"internal/adapter/herdr", []string{module + "/internal/bootstrap", module + "/internal/usecase", module + "/internal/adapter/sqlite", module + "/internal/adapter/httpapi", module + "/internal/adapter/cli"}},
		{"internal/adapter/cli", []string{module + "/internal/bootstrap", module + "/internal/adapter/sqlite", module + "/internal/adapter/httpapi"}},
	}
	for _, r := range rules {
		for _, imp := range importsOf(t, filepath.Join(root, r.dir)) {
			for _, bad := range r.forbid {
				if imp == bad || strings.HasPrefix(imp, bad+"/") {
					t.Errorf("%s must not import %s", r.dir, imp)
				}
			}
		}
	}
	// cmd is a thin entrypoint: only bootstrap.
	for _, imp := range importsOf(t, filepath.Join(root, "cmd/agent-room")) {
		if strings.HasPrefix(imp, module) && imp != module+"/internal/bootstrap" {
			t.Errorf("cmd/agent-room must only import bootstrap, got %s", imp)
		}
	}
}
