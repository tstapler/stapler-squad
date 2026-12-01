package server

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/fsops"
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
	_, err = policy.Resolve(filepath.Join(attachments, "shot.png"))
	require.NoError(t, err)

	_, err = policy.Resolve(filepath.Join(dir, "config.json"))
	require.Truef(t, errors.Is(err, fsops.ErrNotBrowsable), "config.json: %v", err)
}
