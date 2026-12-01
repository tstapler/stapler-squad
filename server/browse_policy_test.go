package server

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/fsops"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
)

// Backlog descriptions embed uploaded images through /api/local/serve, so the
// attachment directory must stay reachable while the rest of the state dir is not.
func TestBrowsePolicy_ShouldReachAttachmentsButNotOtherState(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STAPLER_SQUAD_TEST_DIR", dir)
	cfg := config.LoadConfig()
	policy := newBrowsePolicy(cfg, nil)

	attachments, err := cfg.BacklogAttachmentDirOrDefault()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(attachments, 0o750))
	_, err = policy.Resolve(filepath.Join(attachments, "shot.png"))
	require.NoError(t, err)

	_, err = policy.Resolve(filepath.Join(dir, "config.json"))
	require.Truef(t, errors.Is(err, fsops.ErrNotBrowsable), "config.json: %v", err)
}

// Links written under another workspace keep working after a switch.
func TestBrowsePolicy_ShouldReachTheAttachmentsOfOtherWorkspaces(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	state := filepath.Join(home, ".stapler-squad")
	other := filepath.Join(state, "workspaces", "other-ws", config.BacklogAttachmentDirName)
	require.NoError(t, os.MkdirAll(other, 0o750))
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(state, "workspaces", "other-ws")) })
	policy := newBrowsePolicy(config.LoadConfig(), nil)

	_, err = policy.Resolve(filepath.Join(other, "shot.png"))
	require.NoError(t, err)
	_, err = policy.Resolve(filepath.Join(state, "workspaces", "other-ws", "config.json"))
	require.Truef(t, errors.Is(err, fsops.ErrNotBrowsable), "%v", err)
}

func sessionAt(t *testing.T, path string) *instance.Instance {
	t.Helper()
	now := time.Now()
	inst, err := instance.FromInstanceData(domain.InstanceData{
		Title: "browse-" + filepath.Base(path), Path: path, Program: "claude",
		Status: domain.Paused, CreatedAt: now, UpdatedAt: now,
	})
	require.NoError(t, err)
	return inst
}

// A session's directory is browsable, unless that would open a system directory.
func TestBrowsePolicy_ShouldOpenSessionDirsExceptSystemOnes(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	repo := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(repo, "main.go"), nil, 0o600))
	instances := func() []*instance.Instance {
		return []*instance.Instance{sessionAt(t, repo), sessionAt(t, "/etc"), sessionAt(t, "/tmp")}
	}
	policy := newBrowsePolicy(config.LoadConfig(), instances)

	_, err := policy.Resolve(filepath.Join(repo, "main.go"))
	require.NoError(t, err)
	for _, p := range []string{"/etc/hostname", "/tmp", "/etc"} {
		_, err = policy.Resolve(p)
		assert.Truef(t, errors.Is(err, fsops.ErrNotBrowsable), "%s: %v", p, err)
	}
}

func TestSessionDirs_ShouldListEachDirectoryOnce(t *testing.T) {
	repo := t.TempDir()
	one := sessionAt(t, repo)

	dirs := sessionDirs(func() []*instance.Instance { return []*instance.Instance{one, one} })

	assert.Equal(t, []string{repo}, dirs)
	assert.Nil(t, sessionDirs(nil))
}
