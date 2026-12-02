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
// parse, replaces it with defaults. Any mention of SaveConfig outside its declaration is
// flagged, not only calls, so a method value (f := config.SaveConfig) or an alias cannot
// hide a caller; the unexported variants are allowed only in config/config.go at the repo root.
func TestSaveConfig_should_HaveNoProductionReferences(t *testing.T) {
	if _, err := os.Stat(filepath.Join("..", "go.mod")); err != nil {
		// This guard reads the whole source tree, so it runs under `make test` only; a
		// Bazel sandbox has no repo root and skips it.
		t.Skip("repo root not available (sandboxed test run)")
	}
	offenders := saveConfigReferences(t, "..")
	assert.Empty(t, offenders, "use config.UpdateConfig or config.BeginUpdate instead of SaveConfig")
}

func TestSaveConfigGuard_should_FlagCallsMethodValuesAndAliases(t *testing.T) {
	dir := t.TempDir()
	src := `package x
import "example.com/config"
func a() { _ = config.SaveConfig(nil) }
func b() { f := config.SaveConfig; _ = f }
var c = config.SaveConfig
func SaveConfig() {}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o644))
	got := saveConfigReferences(t, dir)
	assert.Len(t, got, 3, "the call, the method value and the alias are references; the declaration is not")
}

func saveConfigReferences(t *testing.T, root string) []string {
	t.Helper()
	skipDirs := map[string]bool{"web-app": true, "node_modules": true, ".claude": true, ".git": true, "gen": true, "website": true, "tests": true}
	var offenders []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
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
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		offenders = append(offenders, savedConfigIdents(f, path, filepath.ToSlash(rel))...)
		return nil
	})
	require.NoError(t, err)
	return offenders
}

func savedConfigIdents(f *ast.File, path, rel string) []string {
	declared := map[*ast.Ident]bool{}
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok {
			declared[fd.Name] = true
		}
	}
	inConfigGo := rel == "config/config.go" // the one file allowed to use the unexported savers
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok || declared[id] {
			return true
		}
		switch id.Name {
		case "SaveConfig":
			out = append(out, path)
		case "saveConfig", "saveConfigLocked":
			if !inConfigGo {
				out = append(out, path)
			}
		}
		return true
	})
	return out
}
