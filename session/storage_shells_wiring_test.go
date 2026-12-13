package session

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/shells"
)

// Both Storage paths that hand out an Instance must inject the shell repository: without it a
// reconcile reads nothing and the persisted shell is invisible.
func TestStorage_should_InjectTheShellRepository_When_AddingOrLoadingAnInstance(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	t.Cleanup(cleanup)
	ctx := context.Background()

	added, err := instance.FromInstanceData(domain.InstanceData{
		Title: "shell-wiring", UUID: "shell-wiring-uuid", Path: t.TempDir(), Program: "bash",
		Status: domain.Paused, CreatedAt: time.Now(),
	})
	require.NoError(t, err)
	require.NoError(t, storage.AddInstance(added))
	require.NoError(t, storage.Repo.CreateShell(ctx, added.Title, domain.ShellData{ID: "sh-1", Name: "sh", Command: "bash", TmuxSessionName: "n"}))
	require.NoError(t, storage.Repo.UpdateShellStatus(ctx, "sh-1", string(shells.ShellStatusStopped), nil))

	added.Shells().ReconcileShells(ctx)
	assert.Len(t, added.Shells().ListShellsInMemory(), 1, "AddInstance")

	loaded, err := storage.LoadInstances()
	require.NoError(t, err)
	require.Len(t, loaded, 1)
	loaded[0].Shells().ReconcileShells(ctx)
	assert.Len(t, loaded[0].Shells().ListShellsInMemory(), 1, "LoadInstances")
}
