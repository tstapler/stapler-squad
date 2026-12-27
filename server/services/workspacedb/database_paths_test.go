package workspacedb

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
)

func TestDatabaseRPCs_ShouldRejectDirsThatCleanToOutsideTheBaseDir(t *testing.T) {
	t.Parallel()
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	// Never created: an accepted target would answer NotFound, not restart anything.
	target := filepath.Join(home, ".stapler-squad") + "/../no-such-workspace-dir"
	svc := NewDatabaseService()

	_, err = svc.SwitchDatabase(context.Background(), connect.NewRequest(&sessionv1.SwitchDatabaseRequest{ConfigDir: target}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "switch: %v", err)

	_, err = svc.MergeDatabase(context.Background(), connect.NewRequest(&sessionv1.MergeDatabaseRequest{ConfigDir: target}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "merge: %v", err)
}
