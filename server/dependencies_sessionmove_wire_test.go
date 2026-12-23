package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

func TestSecretFileScanner_should_FlagPathsNeverContents(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "clean.txt"), []byte("hello"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "leak.env"), []byte("token=ghp_"+"abcdefghijklmnopqrstuvwxyz0123456789"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "empty"), nil, 0o600))

	flagged, err := secretFileScanner{}.ScanFiles(context.Background(), dir, []string{"clean.txt", "leak.env", "empty", "deleted.txt"})
	require.NoError(t, err)
	assert.Equal(t, []string{"leak.env"}, flagged)
}

func TestClaudeTranscriptPlacer_should_WriteUnderEncodedWorktreeDir(t *testing.T) {
	t.Parallel()
	projects := t.TempDir()
	src := filepath.Join(t.TempDir(), "conv.jsonl")
	require.NoError(t, os.WriteFile(src, []byte(`{"a":1}`), 0o600))

	p := claudeTranscriptPlacer{ProjectsDir: projects}
	err := p.Place(context.Background(), sessionmove.ImportedSession{
		Projection:     movespec.InstanceProjection{ClaudeConversationID: "conv-1"},
		WorktreePath:   "/home/u/.stapler-squad/worktrees/move-abcd",
		TranscriptPath: src,
	})
	require.NoError(t, err)
	got, err := os.ReadFile(filepath.Join(projects, "-home-u--stapler-squad-worktrees-move-abcd", "conv-1.jsonl"))
	require.NoError(t, err)
	assert.Equal(t, `{"a":1}`, string(got))
}

func TestClaudeTranscriptPlacer_should_Refuse_When_NoConversationID(t *testing.T) {
	t.Parallel()
	p := claudeTranscriptPlacer{ProjectsDir: t.TempDir()}
	assert.Error(t, p.Place(context.Background(), sessionmove.ImportedSession{TranscriptPath: "/x", WorktreePath: "/w"}))
}

func TestMoveRemoteTimeout_should_ParseOverrideAndIgnoreBadValues(t *testing.T) {
	t.Parallel()
	env := func(v string) func(string) string { return func(string) string { return v } }
	require.Equal(t, 10*time.Minute, moveRemoteTimeout(env("10m")))
	for _, bad := range []string{"", "soon", "0s", "-5m", "90"} {
		require.Zero(t, moveRemoteTimeout(env(bad)), bad)
	}
}
