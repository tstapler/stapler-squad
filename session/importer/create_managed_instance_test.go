package importer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/creack/pty"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/registry"
	"github.com/tstapler/stapler-squad/session/tmux"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCreateManagedInstance_CreatesPersistedInstance_When_ParamsValid is the
// primary happy-path test for Story 1.2.0a's extracted domain function: given
// a Directory-mode session pointed at a path that already exists (via
// t.TempDir()), CreateManagedInstance must construct an *Instance, persist it
// via Storage.AddInstance so it round-trips through LoadInstances, register it
// in the live-handle Registry, and -- critically -- must NOT start tmux/the
// underlying process (no instance.Start() call), since that remains the
// caller's responsibility.
func TestCreateManagedInstance_CreatesPersistedInstance_When_ParamsValid(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()

	reg := registry.NewRegistry(storage, nil)

	dir := t.TempDir()

	instance, err := CreateManagedInstance(context.Background(), CreateManagedInstanceParams{
		Options: CreateInstanceOptions{
			Title:       "cmi-happy-path",
			Path:        dir,
			Program:     "claude",
			SessionType: domain.SessionTypeDirectory,
		},
		Storage:  storage,
		Registry: reg,
	})
	require.NoError(t, err)
	require.NotNil(t, instance)
	assert.Equal(t, "cmi-happy-path", instance.Title)
	assert.False(t, instance.Started(), "CreateManagedInstance must not start the instance")

	// Persisted: round-trips through LoadInstances.
	loaded, err := storage.ListInstanceData()
	require.NoError(t, err)
	found := false
	for _, d := range loaded {
		if d.GetStableID() == instance.GetStableID() {
			found = true
		}
	}
	assert.True(t, found, "instance must be persisted via Storage.AddInstance")

	// Registered: live handle acquirable from the registry.
	live, release, acquireErr := reg.Acquire(instance.GetStableID())
	require.NoError(t, acquireErr, "expected instance to be registered in the live-handle registry")
	defer release()
	assert.NotNil(t, live)
}

// TestCreateManagedInstance_ReturnsErrPathNotExist_When_DirectoryMissingAndNotCreateIfMissing
// covers the pre-flight path-existence check that used to live inline in
// SessionService.CreateSession: a Directory-mode session pointed at a
// nonexistent path with CreateIfMissing unset must fail fast with
// ErrPathNotExist (checked via errors.Is, per the sentinel-error contract the
// RPC handler relies on to reconstruct the original connect.CodeNotFound).
func TestCreateManagedInstance_ReturnsErrPathNotExist_When_DirectoryMissingAndNotCreateIfMissing(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()

	dir := t.TempDir()
	missingPath := dir + "/does-not-exist"

	instance, err := CreateManagedInstance(context.Background(), CreateManagedInstanceParams{
		Options: CreateInstanceOptions{
			Title:       "cmi-missing-path",
			Path:        missingPath,
			Program:     "claude",
			SessionType: domain.SessionTypeDirectory,
		},
		Storage:         storage,
		CreateIfMissing: false,
	})
	require.Error(t, err)
	assert.Nil(t, instance)
	assert.True(t, errors.Is(err, ErrPathNotExist), "expected ErrPathNotExist, got %v", err)
}

type remoteStubRunner struct{}

func (remoteStubRunner) Run(context.Context, string, string, ...string) ([]byte, error) {
	return nil, errors.New("remoteStubRunner: not used")
}

func (remoteStubRunner) Start(context.Context, string, string, ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return nil, nil, nil, errors.New("remoteStubRunner: not used")
}

func (remoteStubRunner) IsRemote() bool { return true }

type remoteStubPty struct{}

func (remoteStubPty) StartPty(context.Context, *pty.Winsize, string, string, ...string) (tmux.PtySession, error) {
	return nil, errors.New("remoteStubPty: not used")
}

// A remote session's path exists only on its host: the local stat that guards a local Directory or
// NewWorktree session would reject every remote one ("path does not exist") after the remote tmux
// session had already been created.
func TestCreateManagedInstance_ShouldNotStatTheLocalDisk_When_TheTargetIsRemote(t *testing.T) {
	t.Parallel()
	remote := proccontract.NewRemoteExecutionTarget(proccontract.RemoteTarget{Name: "dev-1"}, remoteStubRunner{}, remoteStubPty{})
	for name, sessionType := range map[string]domain.SessionType{"directory": domain.SessionTypeDirectory, "new_worktree": domain.SessionTypeNewWorktree} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()

			inst, err := CreateManagedInstance(context.Background(), CreateManagedInstanceParams{
				Options: CreateInstanceOptions{
					Title:           "cmi-remote-" + name,
					Path:            "/srv/only/on/the/remote/host",
					Program:         "claude",
					SessionType:     sessionType,
					ExecutionTarget: remote,
				},
				Storage: storage,
			})

			require.NoError(t, err, "a remote path must not be checked against the local disk")
			assert.True(t, inst.IsRemote())
		})
	}
}

// TestCreateManagedInstance_ReturnsErrPathNotExist_When_NewWorktreeMissing
// covers the "steam-controls" regression (found 2026-09-05): the web-app's
// "New Project, opened as New Worktree" flow used to submit
// SessionTypeNewWorktree against a deliberately-nonexistent path. Before this
// fix, that failed asynchronously deep inside instance.Start() with a
// confusing "repository path does not exist" error instead of this
// synchronous, actionable one. CreateIfMissing is irrelevant to NewWorktree's
// contract (it never bootstraps, with no exception — see
// setupFirstTimeWorktree's SessionTypeNewWorktree doc comment) so this must
// fail identically regardless of its value; that flow now correctly routes
// through SessionTypeNewProject instead, which does support bootstrapping.
func TestCreateManagedInstance_ReturnsErrPathNotExist_When_NewWorktreeMissing(t *testing.T) {
	t.Parallel()

	for _, createIfMissing := range []bool{false, true} {
		t.Run(fmt.Sprintf("CreateIfMissing=%v", createIfMissing), func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()

			dir := t.TempDir()
			missingPath := dir + "/does-not-exist"

			instance, err := CreateManagedInstance(context.Background(), CreateManagedInstanceParams{
				Options: CreateInstanceOptions{
					Title:       "cmi-new-worktree-missing-path",
					Path:        missingPath,
					Program:     "claude",
					SessionType: domain.SessionTypeNewWorktree,
				},
				Storage:         storage,
				CreateIfMissing: createIfMissing,
			})
			require.Error(t, err)
			assert.Nil(t, instance)
			assert.True(t, errors.Is(err, ErrPathNotExist), "expected ErrPathNotExist, got %v", err)
		})
	}
}

// TestCreateManagedInstance_ReturnsErrResumePathNotExist_When_ResumingMissingPath
// covers the resume-specific variant of the same guard: a missing path with a
// non-empty ResumeID means the original project directory is gone, which the
// handler maps to a different user-facing message via errors.Is(err,
// ErrResumePathNotExist).
func TestCreateManagedInstance_ReturnsErrResumePathNotExist_When_ResumingMissingPath(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()

	dir := t.TempDir()
	missingPath := dir + "/does-not-exist"

	instance, err := CreateManagedInstance(context.Background(), CreateManagedInstanceParams{
		Options: CreateInstanceOptions{
			Title:       "cmi-missing-resume-path",
			Path:        missingPath,
			Program:     "claude",
			SessionType: domain.SessionTypeDirectory,
		},
		Storage:  storage,
		ResumeID: "abc-123",
	})
	require.Error(t, err)
	assert.Nil(t, instance)
	assert.True(t, errors.Is(err, ErrResumePathNotExist), "expected ErrResumePathNotExist, got %v", err)
}
