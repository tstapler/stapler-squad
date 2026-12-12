package movestore

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func nonTestFiles(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	var out []string
	for _, f := range files {
		if !strings.HasSuffix(f, "_test.go") {
			out = append(out, f)
		}
	}
	return out
}

// The hub wires ArchiveSessionTx into Ports; the leaf must not import its owner (D24).
func TestMovestore_should_NotImportInstancestoreOrHub(t *testing.T) {
	t.Parallel()
	for _, name := range nonTestFiles(t) {
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		require.NoError(t, err)
		for _, imp := range f.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			assert.NotContains(t, path, "/session/instancestore", name)
			assert.NotEqual(t, "github.com/tstapler/stapler-squad/session", path, name)
		}
	}
}

// Only instancestore writes the hub archived_at column (plan Story 4.2).
func TestMovestore_should_NotNameTheArchivedAtColumn(t *testing.T) {
	t.Parallel()
	for _, name := range nonTestFiles(t) {
		b, err := os.ReadFile(name)
		require.NoError(t, err)
		assert.NotContains(t, strings.ToLower(string(b)), "archived_at", name)
		assert.NotContains(t, string(b), "ArchivedAt", name)
	}
}
