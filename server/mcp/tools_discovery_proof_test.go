package mcp

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/envtest"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/launch"
)

const testProofSentinel = "ssqmcp1.sentinel-not-a-real-proof"

func TestGetSession_should_ReportProofPresentWithoutValue(t *testing.T) {
	dir := envtest.NewIsolatedStateDir(t)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, launch.MCPProofsDirName), 0o700))
	require.NoError(t, os.WriteFile(launch.MCPProofFilePath(dir, "with-proof"), []byte(testProofSentinel), 0o600))
	d := &discoveryHandlers{store: &mcptest.StubStore{Instances: []*instance.Instance{
		instance.NewWithData(fields.Data{Title: "with", UUID: "with-proof"}), instance.NewWithData(fields.Data{Title: "without", UUID: "no-proof"}),
	}}}

	for title, want := range map[string]bool{"with": true, "without": false} {
		res, err := d.getSession(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"session_id": title}))
		require.NoError(t, err)
		assert.NotContains(t, mcptest.RequireToolTextResult(t, res), testProofSentinel, "the proof value is never returned")
		assert.Equal(t, want, mcptest.ParseResult(t, res)["proof_present"], title)
	}
}
