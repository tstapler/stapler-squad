package wakes

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/internal/testenv"
)

// The ports exist so server/services can depend on server/wakes (or a func
// type of its own) without a cycle; the reverse import must never appear.
// It also stays off package session (E3: wake DTOs live in session/domain).
func TestPackageDirection_should_NotImportServicesOrMCP(t *testing.T) {
	t.Parallel()
	testenv.SkipGoListUnderBazel(t)
	out, err := safeexec.CommandContext(context.Background(), "go", "list", "-deps", "github.com/tstapler/stapler-squad/server/wakes").Output()
	require.NoError(t, err)
	deps := strings.Fields(string(out))
	for _, forbidden := range []string{
		"github.com/tstapler/stapler-squad/server/services",
		"github.com/tstapler/stapler-squad/server/mcp",
		"github.com/tstapler/stapler-squad/session",
	} {
		require.NotContains(t, deps, forbidden)
	}
	for _, dep := range deps {
		require.False(t, strings.HasPrefix(dep, "github.com/tstapler/stapler-squad/server/mcp/"), "%s is an MCP subpackage", dep)
	}
	require.Contains(t, deps, "github.com/tstapler/stapler-squad/session/domain", "sanity: the list includes real dependencies")
}
