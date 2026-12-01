package config

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Writers must go through UpdateConfig/BeginUpdate (or a Config setter). A bare
// LoadConfig()+SaveConfig() pair loses concurrent updates and, when config.json does not
// parse, replaces it with defaults.
func TestSaveConfig_should_HaveNoProductionCallers(t *testing.T) {
	if _, err := os.Stat(filepath.Join("..", "go.mod")); err != nil {
		t.Skip("repo root not available (sandboxed test run)")
	}
	skipDirs := map[string]bool{"web-app": true, "node_modules": true, ".claude": true, ".git": true, "gen": true, "website": true, "tests": true}
	var offenders []string
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] || strings.HasPrefix(d.Name(), "bazel-") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, perr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if perr != nil {
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch fn := call.Fun.(type) {
			case *ast.Ident:
				if fn.Name == "SaveConfig" {
					offenders = append(offenders, path)
				}
			case *ast.SelectorExpr:
				if fn.Sel.Name == "SaveConfig" {
					offenders = append(offenders, path)
				}
			}
			return true
		})
		return nil
	})
	require.NoError(t, err)
	assert.Empty(t, offenders, "use config.UpdateConfig or config.BeginUpdate instead of SaveConfig")
}
