package fileops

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

func TestSearchFilesInWorktree_should_HideAtomicTempFiles(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "notes.txt"), []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".notes.txt.ssq-tmp-abc123"), []byte("x"), 0o600))

	files, _, total, err := searchFilesInWorktree(context.Background(), root, "notes", true, 10, nil)
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.Equal(t, "notes.txt", files[0].Name)
	assert.EqualValues(t, 1, total)
}

func TestFileService_SearchFiles_should_RefuseSession_When_WorktreeIsGone(t *testing.T) {
	t.Parallel()
	repoRoot := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(repoRoot, "target.go"), []byte("x"), 0o644))

	svc := NewFileService(pausedWorkspace{existing: repoRoot})
	_, err := svc.SearchFiles(context.Background(), connect.NewRequest(&sessionv1.SearchFilesRequest{
		SessionId: "s", Query: "target",
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
}
