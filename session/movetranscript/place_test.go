package movetranscript

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/claudeproc"
)

const (
	convID   = "7f3c2a10-1111-4222-8333-944455556666"
	worktree = "/home/dev/.stapler-squad/workspaces/ab12/worktrees/fix-login"
)

func newLayout(t *testing.T) Layout {
	t.Helper()
	return Layout{ClaudeHome: filepath.Join(t.TempDir(), ".claude")}
}

func noSleep(context.Context, time.Duration) error { return nil }

func TestProjectDirName_should_MatchClaudeprocEncoding(t *testing.T) {
	t.Parallel()
	for _, p := range []string{worktree, "/Users/alice/.hidden/my_project", "/tmp/x y/é"} {
		require.Equal(t, claudeproc.ClaudeProjectDirName(p), ProjectDirName(p), p)
	}
}

func TestPlace_should_ComputePathOnTarget_When_WorktreeGiven(t *testing.T) {
	t.Parallel()
	l := newLayout(t)
	res, err := l.Place(worktree, convID, strings.NewReader("line\n"), PlaceOptions{})
	require.NoError(t, err)
	want := filepath.Join(l.ClaudeHome, "projects", "-home-dev--stapler-squad-workspaces-ab12-worktrees-fix-login", convID+".jsonl")
	require.Equal(t, want, res.Path)
	info, err := os.Stat(want)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	dirInfo, err := os.Stat(filepath.Dir(want))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())
	entries, err := os.ReadDir(filepath.Dir(want))
	require.NoError(t, err)
	require.Len(t, entries, 1, "no temp file may remain")
}

func TestPlace_should_RefuseSymlinkDirAndBadUUID(t *testing.T) {
	t.Parallel()
	l := newLayout(t)
	outside := t.TempDir()
	projectDir := l.ProjectDir(worktree)
	require.NoError(t, os.MkdirAll(filepath.Dir(projectDir), 0o700))
	require.NoError(t, os.Symlink(outside, projectDir))
	_, err := l.Place(worktree, convID, strings.NewReader("x"), PlaceOptions{})
	require.ErrorIs(t, err, ErrDestIsSymlink)
	entries, _ := os.ReadDir(outside)
	require.Empty(t, entries)

	_, err = l.Place(worktree, "../../x", strings.NewReader("x"), PlaceOptions{})
	require.ErrorIs(t, err, ErrInvalidConversationID)
}

func TestPlace_should_RefuseOverwrite_When_NotReplaceMode(t *testing.T) {
	t.Parallel()
	l := newLayout(t)
	_, err := l.Place(worktree, convID, strings.NewReader("a\n"), PlaceOptions{})
	require.NoError(t, err)
	_, err = l.Place(worktree, convID, strings.NewReader("a\nb\n"), PlaceOptions{})
	require.ErrorIs(t, err, ErrDestExists)
	got, err := os.ReadFile(mustPath(t, l))
	require.NoError(t, err)
	require.Equal(t, "a\n", string(got))
}

func mustPath(t *testing.T, l Layout) string {
	t.Helper()
	p, err := l.TranscriptPath(worktree, convID)
	require.NoError(t, err)
	return p
}

func TestPlace_should_KeepOrigAndLandIncoming_When_ReplaceAndStaleIsPrefix(t *testing.T) {
	t.Parallel()
	l := newLayout(t)
	stale := strings.Repeat("old line\n", 10)
	incoming := stale + "new line\n"
	_, err := l.Place(worktree, convID, strings.NewReader(stale), PlaceOptions{})
	require.NoError(t, err)

	res, err := l.Place(worktree, convID, strings.NewReader(incoming), PlaceOptions{Replace: true})
	require.NoError(t, err)
	got, err := os.ReadFile(res.Path)
	require.NoError(t, err)
	require.Equal(t, incoming, string(got))
	orig, err := os.ReadFile(res.OrigPath)
	require.NoError(t, err)
	require.Equal(t, stale, string(orig))

	require.NoError(t, l.RestoreOrig(worktree, convID))
	got, err = os.ReadFile(res.Path)
	require.NoError(t, err)
	require.Equal(t, stale, string(got))
}

func TestPlace_should_ReturnDiverged_When_ReplaceAndStaleIsNotPrefix(t *testing.T) {
	t.Parallel()
	l := newLayout(t)
	_, err := l.Place(worktree, convID, strings.NewReader("one\ntwo\n"), PlaceOptions{})
	require.NoError(t, err)
	_, err = l.Place(worktree, convID, strings.NewReader("one\nTWO\nthree\n"), PlaceOptions{Replace: true})
	require.ErrorIs(t, err, ErrTranscriptDiverged)
	got, err := os.ReadFile(mustPath(t, l))
	require.NoError(t, err)
	require.Equal(t, "one\ntwo\n", string(got))
	require.NoFileExists(t, mustPath(t, l)+".orig")
}

func TestPlace_should_ReturnDiverged_When_IncomingIsShorterThanStale(t *testing.T) {
	t.Parallel()
	l := newLayout(t)
	_, err := l.Place(worktree, convID, strings.NewReader("one\ntwo\n"), PlaceOptions{})
	require.NoError(t, err)
	_, err = l.Place(worktree, convID, strings.NewReader("one\n"), PlaceOptions{Replace: true})
	require.ErrorIs(t, err, ErrTranscriptDiverged)
}

func TestFinalizeOrig_should_RemoveOrig(t *testing.T) {
	t.Parallel()
	l := newLayout(t)
	_, err := l.Place(worktree, convID, strings.NewReader("a\n"), PlaceOptions{})
	require.NoError(t, err)
	res, err := l.Place(worktree, convID, strings.NewReader("a\nb\n"), PlaceOptions{Replace: true})
	require.NoError(t, err)
	require.NoError(t, l.FinalizeOrig(worktree, convID))
	require.NoFileExists(t, res.OrigPath)
	require.NoError(t, l.FinalizeOrig(worktree, convID), "idempotent")
}

func TestPlace_should_KeepBytesUnchanged_When_TranscriptCarriesStaleCWD(t *testing.T) {
	t.Parallel()
	l := newLayout(t)
	body := `{"type":"user","cwd":"/tmp/ssq-src/wt-a"}` + "\n" + `{"type":"assistant","cwd":"/tmp/ssq-src/wt-a"}` + "\n"
	res, err := l.Place("/tmp/ssq-dst/wt-b", convID, strings.NewReader(body), PlaceOptions{})
	require.NoError(t, err)
	got, err := os.ReadFile(res.Path)
	require.NoError(t, err)
	require.Equal(t, body, string(got), "SP-1: cwd is copied as-is")
	cwds, skipped, err := EmbeddedCWDs(bytes.NewReader(got))
	require.NoError(t, err)
	require.Equal(t, []string{"/tmp/ssq-src/wt-a"}, cwds)
	require.Zero(t, skipped)
	require.Equal(t, "copy_as_is", CWDPolicy)
}

func TestTakeSnapshot_should_ReturnNotStable_When_FileGrowsBetweenReads(t *testing.T) {
	t.Parallel()
	l := newLayout(t)
	_, err := l.Place(worktree, convID, strings.NewReader("a\n"), PlaceOptions{})
	require.NoError(t, err)
	path, err := l.Locate(worktree, convID)
	require.NoError(t, err)

	grow := func(context.Context, time.Duration) error {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		require.NoError(t, err)
		_, err = f.WriteString("more\n")
		require.NoError(t, err)
		return f.Close()
	}
	_, err = TakeSnapshot(context.Background(), path, grow)
	require.ErrorIs(t, err, ErrTranscriptNotStable)

	snap, err := TakeSnapshot(context.Background(), path, noSleep)
	require.NoError(t, err)
	require.Equal(t, int64(7), snap.Size)
	require.Len(t, snap.SHA256, 64)
	rc, err := snap.Open()
	require.NoError(t, err)
	require.NoError(t, rc.Close())
}

func TestLocate_should_ReturnMissing_When_NoTranscriptOrSymlink(t *testing.T) {
	t.Parallel()
	l := newLayout(t)
	_, err := l.Locate(worktree, convID)
	require.ErrorIs(t, err, ErrTranscriptMissing)
	require.NoError(t, os.MkdirAll(l.ProjectDir(worktree), 0o700))
	require.NoError(t, os.Symlink("/etc/hosts", filepath.Join(l.ProjectDir(worktree), convID+".jsonl")))
	_, err = l.Locate(worktree, convID)
	require.ErrorIs(t, err, ErrTranscriptMissing)
	_, err = l.Locate(worktree, "../x")
	require.ErrorIs(t, err, ErrInvalidConversationID)
}

func TestSidecar_should_CollectAndPlaceWithinCaps_When_FilesAreRegular(t *testing.T) {
	t.Parallel()
	src := newLayout(t)
	dir, err := src.SidecarDir(worktree, convID)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "subagents"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "subagents", "a1.jsonl"), []byte("x"), 0o600))

	files, err := src.CollectSidecar(worktree, convID, DefaultSidecarCaps())
	require.NoError(t, err)
	require.Equal(t, []SidecarFile{{Name: "subagents/a1.jsonl", Size: 1}}, files)
	rc, err := src.OpenSidecar(worktree, convID, "subagents/a1.jsonl")
	require.NoError(t, err)
	require.NoError(t, rc.Close())

	dst := newLayout(t)
	require.NoError(t, dst.PlaceSidecarFile(worktree, convID, "subagents/a1.jsonl", strings.NewReader("x"), DefaultSidecarCaps()))
	got, err := os.ReadFile(filepath.Join(dst.ProjectDir(worktree), convID, "subagents", "a1.jsonl"))
	require.NoError(t, err)
	require.Equal(t, "x", string(got))
	require.Error(t, dst.PlaceSidecarFile(worktree, convID, "subagents/a1.jsonl", strings.NewReader("y"), DefaultSidecarCaps()), "O_EXCL")

	none, err := newLayout(t).CollectSidecar(worktree, convID, DefaultSidecarCaps())
	require.NoError(t, err)
	require.Empty(t, none)
}

func TestSidecar_should_RejectSymlinkTraversalAndCaps(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"../x", "/abs", "a/./b", `a\b`, "", "a/b/c/d/e"} {
		require.ErrorIs(t, ValidateSidecarName(bad, 4), ErrBadSidecarName, bad)
	}
	l := newLayout(t)
	dir, err := l.SidecarDir(worktree, convID)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.Symlink("/etc/hosts", filepath.Join(dir, "link")))
	_, err = l.CollectSidecar(worktree, convID, DefaultSidecarCaps())
	require.ErrorIs(t, err, ErrBadSidecarName)

	require.NoError(t, os.Remove(filepath.Join(dir, "link")))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a"), []byte("1234"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "b"), []byte("1234"), 0o600))
	_, err = l.CollectSidecar(worktree, convID, SidecarCaps{MaxFiles: 1, MaxBytes: 1 << 20, MaxDepth: 4})
	require.ErrorIs(t, err, ErrSidecarTooLarge)
	_, err = l.CollectSidecar(worktree, convID, SidecarCaps{MaxFiles: 10, MaxBytes: 6, MaxDepth: 4})
	require.ErrorIs(t, err, ErrSidecarTooLarge)
}

func TestRemovePlaced_should_DeleteThePlacedFile_And_BeIdempotent(t *testing.T) {
	t.Parallel()
	l := newLayout(t)
	res, err := l.Place(worktree, convID, strings.NewReader("a\n"), PlaceOptions{})
	require.NoError(t, err)

	require.NoError(t, l.RemovePlaced(worktree, convID))
	require.NoFileExists(t, res.Path)
	require.NoError(t, l.RemovePlaced(worktree, convID), "a second remove changes nothing")
	require.ErrorIs(t, l.RemovePlaced(worktree, "../x"), ErrInvalidConversationID)
}

func TestRestoreOrig_should_BeIdempotent_When_TheOrigWasAlreadyRestored(t *testing.T) {
	t.Parallel()
	l := newLayout(t)
	res, err := l.Place(worktree, convID, strings.NewReader("a\n"), PlaceOptions{})
	require.NoError(t, err)
	_, err = l.Place(worktree, convID, strings.NewReader("a\nb\n"), PlaceOptions{Replace: true})
	require.NoError(t, err)

	require.NoError(t, l.RestoreOrig(worktree, convID))
	got, err := os.ReadFile(res.Path)
	require.NoError(t, err)
	require.Equal(t, "a\n", string(got))
	require.NoError(t, l.RestoreOrig(worktree, convID), "a second restore finds the transcript in place and does nothing")
	got, _ = os.ReadFile(res.Path)
	require.Equal(t, "a\n", string(got))

	require.NoError(t, os.Remove(res.Path))
	require.Error(t, l.RestoreOrig(worktree, convID), "neither file exists: nothing to restore")
}
