package mcp

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// mcpSourceDirs are the directories holding server/mcp's production code. Every source-scanning
// guard in this package covers each of them; a new subpackage is added here, to allowedImports and
// to its own depguard row. Under Bazel the sources come from scandata's module_go_sources.
var mcpSourceDirs = []string{".", "backlogtools", "mcpkit"}

// testSupportDir holds fixtures only; the import set keeps production code from importing it.
const testSupportDir = "internal/mcptest"

// dirsWithSource returns every directory under root holding a non-test .go file.
func dirsWithSource(root string) ([]string, error) {
	var dirs []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		rel, err := filepath.Rel(root, filepath.Dir(path))
		if rel = filepath.ToSlash(rel); err == nil && !slices.Contains(dirs, rel) {
			dirs = append(dirs, rel)
		}
		return err
	})
	slices.Sort(dirs)
	return dirs, err
}

// nonTestSources returns the non-test .go files of every mcpSourceDirs entry, failing when one has
// none: under Bazel that means its go_sources are missing from this test's data.
func nonTestSources(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, dir := range mcpSourceDirs {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		require.NoError(t, err)
		before := len(out)
		for _, f := range files {
			if !strings.HasSuffix(f, "_test.go") {
				out = append(out, f)
			}
		}
		require.Greater(t, len(out), before, "no source seen in %s", dir)
	}
	return out
}

func TestServerMCP_should_ScanEverySourceDirectory_When_TreeWalked(t *testing.T) {
	t.Parallel()
	got, err := dirsWithSource(".")
	require.NoError(t, err)
	got = slices.DeleteFunc(got, func(d string) bool { return d == testSupportDir })
	require.Equal(t, mcpSourceDirs, got, "a server/mcp subpackage the guards do not cover (or a listed one is gone)")
}

func TestDirsWithSource_should_ReportNestedPackages_When_TreeHasThem(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, f := range []string{"a.go", "sub/b.go", "sub/deeper/c.go", "onlytests/d_test.go"} {
		require.NoError(t, os.MkdirAll(filepath.Join(root, filepath.Dir(f)), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(root, f), []byte("package p\n"), 0o600))
	}

	got, err := dirsWithSource(root)

	require.NoError(t, err)
	require.Equal(t, []string{".", "sub", "sub/deeper"}, got)
}
