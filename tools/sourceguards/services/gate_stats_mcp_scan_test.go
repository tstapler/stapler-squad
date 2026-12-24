package servicesguards

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// T-OB-10 (no-MCP-tool half): the stats RPC has no MCP tool (aggregate counters
// are an operator surface).
func TestGetDeliveryGateStats_ShouldHaveNoMCPTool_WhenMCPToolsAreScanned(t *testing.T) {
	t.Parallel()
	scanned := map[string]bool{}
	err := filepath.WalkDir("../mcp", func(p string, d os.DirEntry, werr error) error {
		if werr != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return werr
		}
		b, rerr := os.ReadFile(p)
		require.NoError(t, rerr)
		assert.NotContains(t, string(b), "GetDeliveryGateStats", p)
		if !strings.HasSuffix(p, "_test.go") {
			scanned[filepath.Base(filepath.Dir(p))] = true
		}
		return nil
	})
	require.NoError(t, err)
	// A leaf missing here is missing from this test's Bazel data, which would pass vacuously.
	for _, pkg := range []string{"mcp", "backlogtools", "mcpkit"} {
		assert.True(t, scanned[pkg], "no source scanned in %s", pkg)
	}
}
