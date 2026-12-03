package markerstore

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Markers are only trustworthy because no agent-reachable surface can write
// them; fail if the MCP package ever references the writer.
func TestFlowMarkerWriter_should_NotBeReachableFromMCP_When_ServerMcpScanned(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "..", "server", "mcp")
	scanned := map[string]bool{}
	require.NoError(t, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		b, err := os.ReadFile(path)
		require.NoError(t, err)
		scanned[filepath.Base(filepath.Dir(path))] = true
		require.NotContains(t, string(b), "RecordFlowMarker", path)
		require.NotContains(t, string(b), "FlowMarker", path)
		require.NotContains(t, string(b), "ManualNudge", path)
		return nil
	}))
	// A leaf missing here is missing from this test's Bazel data, which would pass vacuously.
	for _, pkg := range []string{"mcp", "backlogtools", "mcpkit"} {
		require.True(t, scanned[pkg], "no source scanned in %s", pkg)
	}
}
