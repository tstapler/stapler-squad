package instance

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/claudeproc"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/instance/internal/record"
	"github.com/tstapler/stapler-squad/session/vcs"
)

// readersWhile runs readers of the Claude session data and the snapshot until stop is closed, so
// a write that skips the conversation lock or i.mu is flagged by -race.
func readersWhile(inst *Instance, stop <-chan struct{}) *sync.WaitGroup {
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					_ = inst.GetClaudeSession()
					_ = inst.ToInstanceData()
					_ = inst.Snapshot().LaunchCommand
				}
			}
		}()
	}
	return &wg
}

// fakeClaudeHome points HOME at a directory holding one Claude session whose working directory
// is workDir, the layout claudeproc.NewClaudeSessionManager scans. Callers must not be parallel.
func fakeClaudeHome(t *testing.T, sessionID, workDir string) {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "sessions", sessionID)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	meta := `{"conversation_id":"conv-` + sessionID + `","project_name":"proj","working_directory":"` + workDir + `"}`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "session.json"), []byte(meta), 0o644))
	t.Setenv("HOME", home)
}

func claudeSessionInstance(t *testing.T, session domain.ClaudeSessionData) *Instance {
	t.Helper()
	inst := NewWithData(fields.Data{Title: "claude-session", Program: "claude", Path: t.TempDir()})
	inst.SetClaudeSession(&session)
	FinishInstanceConstruction(inst)
	return inst
}

// Not parallel: it sets HOME.
func TestReattachment_should_RecordLastAttached_When_TheStoredSessionStillExists(t *testing.T) {
	fakeClaudeHome(t, "sess-1", "/work")
	inst := claudeSessionInstance(t, domain.ClaudeSessionData{
		ConversationUUID: "sess-1", LastAttached: time.Now().Add(-time.Hour),
		Settings: domain.ClaudeSettings{AutoReattach: true},
	})
	stop := make(chan struct{})
	wg := readersWhile(inst, stop)

	for range 20 {
		require.NoError(t, inst.handleClaudeSessionReattachment())
	}
	close(stop)
	wg.Wait()

	assert.WithinDuration(t, time.Now(), inst.GetClaudeSession().LastAttached, time.Minute)
}

// Not parallel: it sets HOME.
func TestReattachment_should_ReplaceTheSession_When_TheStoredOneIsMissing(t *testing.T) {
	fakeClaudeHome(t, "other", "/work")
	inst := claudeSessionInstance(t, domain.ClaudeSessionData{
		ConversationUUID: "gone", LastAttached: time.Now(),
		Settings: domain.ClaudeSettings{AutoReattach: true, CreateNewOnMissing: true, SessionTimeoutMinutes: 60},
	})
	stop := make(chan struct{})
	wg := readersWhile(inst, stop)

	for range 20 {
		inst.WithClaudeSession(func(d *domain.ClaudeSessionData) { d.ConversationUUID = "gone" })
		require.NoError(t, inst.handleClaudeSessionReattachment())
	}
	close(stop)
	wg.Wait()

	got := inst.GetClaudeSession()
	assert.NotEqual(t, "gone", got.ConversationUUID, "a new session replaced the missing one")
	assert.True(t, got.Settings.AutoReattach, "settings are kept")
}

// Not parallel: it sets HOME.
func TestFindAndAttach_should_RecordTheMatchingSession(t *testing.T) {
	workDir := t.TempDir()
	fakeClaudeHome(t, "match-1", workDir)
	inst := claudeSessionInstance(t, domain.ClaudeSessionData{})
	inst.WorkingDir = workDir
	inst.Path = workDir
	FinishInstanceConstruction(inst)
	stop := make(chan struct{})
	wg := readersWhile(inst, stop)

	for range 20 {
		require.NoError(t, inst.findAndAttachToProjectSession(claudeproc.NewClaudeSessionManager()))
	}
	close(stop)
	wg.Wait()

	got := inst.GetClaudeSession()
	assert.Equal(t, "match-1", got.ConversationUUID)
	assert.Equal(t, workDir, got.Metadata["working_dir"])
}

func TestForgetResumeConversation_should_ClearTheUUIDAndHistoryPathUnderTheLocks(t *testing.T) {
	t.Parallel()
	inst := claudeSessionInstance(t, domain.ClaudeSessionData{ConversationUUID: "stale"})
	inst.SetHistoryInfo("stale", "/history/stale.jsonl")
	stop := make(chan struct{})
	wg := readersWhile(inst, stop)

	for range 20 {
		inst.SetHistoryInfo("stale", "/history/stale.jsonl")
		record.ForgetResumeConversation(&inst.rec)
	}
	close(stop)
	wg.Wait()

	assert.Empty(t, inst.GetConversationUUID())
	snap := inst.Snapshot()
	assert.Empty(t, snap.HistoryFilePath, "published, not just written")
	assert.True(t, snap.EverHadConversationHistory, "unlike ClearConversationState it keeps the history flag")
}

// A resume whose transcript is gone must not be retried forever.
func TestStart_should_ForgetTheStaleConversation_When_ItsTranscriptIsGone(t *testing.T) {
	t.Parallel()
	f := newDisplayFixture(t)
	f.inst.historyDetector = newClaimFixture(t, f.inst.GetEffectiveRootDir()).detector
	f.inst.SetHistoryInfo("stale", "/history/stale.jsonl")

	require.NoError(t, f.inst.Start(false))

	assert.Empty(t, f.inst.GetConversationUUID())
	assert.Empty(t, f.inst.Snapshot().HistoryFilePath)
}

// A shared directory cannot be re-detected from, so the resumed id is the only record of it.
func TestStart_should_KeepTheResumedConversation_When_ColdRestoringInASharedDirectory(t *testing.T) {
	t.Parallel()
	f := newDisplayFixture(t)
	files := newClaimFixture(t, f.inst.GetEffectiveRootDir())
	f.inst.historyDetector = files.detector
	own := files.write(t, claimOldStart, "{}", time.Hour)
	files.write(t, claimSibling, "{}", time.Minute)
	files.write(t, claimOther, "{}", time.Second)
	f.inst.SetHistoryInfo(claimOldStart, own)
	require.True(t, f.inst.piState.SetSessionID("kept-pi-session"))

	require.NoError(t, f.inst.Start(false))

	assert.Equal(t, claimOldStart, f.inst.GetConversationUUID())
	assert.Equal(t, own, f.inst.Snapshot().HistoryFilePath)
	assert.Equal(t, domain.ReviveOutcomeResumeLive, f.inst.Snapshot().LastReviveOutcome)
	assert.Equal(t, "kept-pi-session", f.inst.piState.SessionID(),
		"a cold restore in the same worktree resumes pi's session; only a recreated worktree forgets it")
}

// A paused session's worktree is recreated at a new path, so history recorded under the old one
// would fail --resume with "no conversation found".
func TestResolveRestartWorktreePath_should_ForgetTheConversation_When_RecreatingAPausedWorktree(t *testing.T) {
	t.Parallel()
	inst := startedWorktreeInstance(t, "restart-forget")
	require.NoError(t, inst.gitManager.Remove())
	inst.SetClaudeSession(&domain.ClaudeSessionData{ConversationUUID: "stale"})
	inst.SetHistoryInfo("stale", "/history/stale.jsonl")
	conv := "stale"

	_, err := inst.resolveRestartWorktreePath(true, &conv)

	require.NoError(t, err)
	assert.Empty(t, conv)
	assert.Empty(t, inst.GetConversationUUID())
	assert.Empty(t, inst.Snapshot().HistoryFilePath)
}

// One restart drops every stored resume handle: a session whose program changed still must not
// resume the pi session of the old worktree next to a Claude UUID it just cleared.
func TestResolveRestartWorktreePath_should_ForgetBothThePiSessionAndTheClaudeUUID(t *testing.T) {
	t.Parallel()
	inst := startedWorktreeInstance(t, "restart-forget-both")
	require.NoError(t, inst.gitManager.Remove())
	inst.SetClaudeSession(&domain.ClaudeSessionData{ConversationUUID: "stale"})
	require.True(t, inst.piState.SetSessionID("old-pi-session"))
	conv := "stale"

	_, err := inst.resolveRestartWorktreePath(true, &conv)

	require.NoError(t, err)
	assert.Empty(t, inst.GetConversationUUID())
	assert.Empty(t, inst.piState.SessionID(), "the pi session of the old worktree is gone too")
}

func TestRecordLaunchCommand_should_PublishTheCommandInTheSnapshot(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "launch-record"})
	FinishInstanceConstruction(inst)

	inst.recordLaunchCommand("claude --resume x")

	assert.Equal(t, "claude --resume x", inst.Snapshot().LaunchCommand)
	assert.Equal(t, "claude --resume x", inst.ToInstanceData().LaunchCommand)
}

// Run under -race: recordLaunchCommand writes LaunchCommand, which ToInstanceData and snapshot
// builders read under i.mu.
func TestRecordLaunchCommand_should_HoldTheInstanceLockWhileReadersRun(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "launch-record-race"})
	FinishInstanceConstruction(inst)
	stop := make(chan struct{})
	wg := readersWhile(inst, stop)

	for range 50 {
		inst.recordLaunchCommand("claude --resume x")
	}
	close(stop)
	wg.Wait()

	assert.Equal(t, "claude --resume x", inst.Snapshot().LaunchCommand)
}

// fakeVCS answers only what switching a revision or a worktree asks.
type fakeVCS struct{ vcs.VCS }

func (fakeVCS) HasUncommittedChanges() (bool, error)     { return false, nil }
func (fakeVCS) SwitchTo(string, vcs.SwitchOptions) error { return nil }
func (fakeVCS) ListWorktrees() ([]vcs.Worktree, error) {
	return []vcs.Worktree{{Path: "/wt/new", Name: "new", Bookmark: "feature"}}, nil
}

// Actor commands that move the session (workspace switches) and SetArtifacts change snapshot
// fields; goroutines outside the actor (MarkViewed, saves) build snapshots under i.mu, so the
// writes need i.mu too, and must publish. Run under -race.
func TestSnapshotFieldWrites_should_HoldTheInstanceLockAndPublish(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		write func(*Instance) error
		check func(*testing.T, *Instance)
	}{
		"SetArtifacts": {
			write: func(i *Instance) error { i.SetArtifacts(&domain.SessionArtifactsBlob{ScanOffsetBytes: 7}); return nil },
			check: func(t *testing.T, i *Instance) {
				require.NotNil(t, i.Snapshot().Artifacts)
				assert.EqualValues(t, 7, i.Snapshot().Artifacts.ScanOffsetBytes)
			},
		},
		"SetLastAddedToQueue": {
			write: func(i *Instance) error { i.SetLastAddedToQueue(time.Unix(1700000000, 0)); return nil },
			check: func(t *testing.T, i *Instance) {
				assert.Equal(t, time.Unix(1700000000, 0), i.Snapshot().LastAddedToQueue, "published, not just written")
			},
		},
		"switchRevision": {
			write: func(i *Instance) error {
				return i.switchRevision(fakeVCS{}, WorkspaceSwitchRequest{Target: "feature"}, &WorkspaceSwitchResult{})
			},
			check: func(t *testing.T, i *Instance) { assert.Equal(t, "feature", i.Snapshot().Branch) },
		},
		"switchWorktree": {
			write: func(i *Instance) error {
				return i.switchWorktree(fakeVCS{}, WorkspaceSwitchRequest{Target: "new"}, &WorkspaceSwitchResult{})
			},
			check: func(t *testing.T, i *Instance) {
				assert.Equal(t, "/wt/new", i.Snapshot().Path)
				assert.Equal(t, "feature", i.Snapshot().Branch)
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst := NewWithData(fields.Data{Title: "snapshot-writes", Path: t.TempDir()})
			FinishInstanceConstruction(inst)
			stop := make(chan struct{})
			var viewer sync.WaitGroup
			viewer.Add(1)
			go func() {
				defer viewer.Done()
				for {
					select {
					case <-stop:
						return
					default:
						inst.MarkViewed()
					}
				}
			}()

			for range 50 {
				require.NoError(t, tc.write(inst))
			}
			close(stop)
			viewer.Wait()

			tc.check(t, inst)
		})
	}
}

func TestChangeDirectory_should_HoldTheInstanceLockAndPublish(t *testing.T) {
	t.Parallel()
	f := newDisplayFixture(t)
	require.NoError(t, f.inst.Start(false))
	sub := filepath.Join(f.inst.Path, "sub")
	require.NoError(t, os.Mkdir(sub, 0o755))
	stop := make(chan struct{})
	var viewer sync.WaitGroup
	viewer.Add(1)
	go func() {
		defer viewer.Done()
		for {
			select {
			case <-stop:
				return
			default:
				f.inst.MarkViewed()
			}
		}
	}()

	for range 50 {
		require.NoError(t, f.inst.changeDirectory(sub))
	}
	close(stop)
	viewer.Wait()

	assert.Equal(t, sub, f.inst.Snapshot().WorkingDir)
}

// Restart writes the launch command while other goroutines build snapshots.
func TestRestart_should_RecordTheLaunchCommandUnderTheLock(t *testing.T) {
	t.Parallel()
	f := newDisplayFixture(t)
	require.NoError(t, f.inst.Start(false))
	stop := make(chan struct{})
	wg := readersWhile(f.inst, stop)
	var viewed sync.WaitGroup
	viewed.Add(1)
	go func() {
		defer viewed.Done()
		for {
			select {
			case <-stop:
				return
			default:
				f.inst.MarkViewed()
			}
		}
	}()

	for range 10 {
		require.NoError(t, f.inst.Restart(false, ""))
	}
	close(stop)
	wg.Wait()
	viewed.Wait()

	assert.NotEmpty(t, f.inst.Snapshot().LaunchCommand)
}
