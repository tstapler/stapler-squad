package instance

import (
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/instance/internal/record"
)

// A publisher that stores after unlocking can overwrite a newer setter's snapshot.
func TestSnapshotPublish_should_NeverGoBackwards_When_PublishersRace(t *testing.T) {
	t.Parallel()
	ref, err := domain.NewPRRef("github.com", "acme", "app", 1)
	require.NoError(t, err)
	// A writer that publishes only on a change resets its precondition first.
	for name, publish := range map[string]func(*Instance){
		"ReclassifyTagsAfterCreate": (*Instance).ReclassifyTagsAfterCreate,
		"SetMCPServerURL":           func(i *Instance) { i.SetMCPServerURL("http://mcp") },
		"SetHistoryInfo":            func(i *Instance) { i.SetHistoryInfo("conv", "/history") },
		"ClearConversationState":    (*Instance).ClearConversationState,
		"UpdatePRStatus":            func(i *Instance) { i.UpdatePRStatus(domain.PRStatusUpdate{Priority: "p"}) },
		"publishPRSetAndUnlock":     func(i *Instance) { i.ApplyPRUpdate(ref, domain.PRStatusUpdate{State: "open"}) },
		"TryForceStatusIfEpoch":     func(i *Instance) { i.TryForceStatusIfEpoch(0, domain.Failed, "x") },
		"SetPinned":                 func(i *Instance) { _ = i.SetPinned(true) },
		"ArchiveAtIfNilLocked": func(i *Instance) {
			i.SetArchivedAt(nil)
			i.SetArchivedAtIfNil(time.Unix(1, 0))
		},
		"MarkPermanentlyFailed": func(i *Instance) {
			i.ForceStatus(domain.Active)
			record.MarkPermanentlyFailed(&i.rec)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst := NewWithData(fields.Data{Title: "publish-race", UUID: "u", PRs: []domain.PRView{{Ref: ref}}, Tags: []string{"a", "b", "c"}})
			FinishInstanceConstruction(inst)
			stop := make(chan struct{})
			var wg sync.WaitGroup
			for range 4 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for {
						select {
						case <-stop:
							return
						default:
							publish(inst)
						}
					}
				}()
			}
			defer wg.Wait()
			defer close(stop)

			for n := range 20000 {
				path := strconv.Itoa(n)
				inst.setWorkingDirForPublishTest(path)
				if got := inst.Snapshot().WorkingDir; got != path {
					t.Fatalf("snapshot went backwards at write %d: got %q", n, got)
				}
			}
		})
	}
}

// setWorkingDirForPublishTest is a setter that publishes under the lock, as setters must.
func (i *Instance) setWorkingDirForPublishTest(path string) {
	i.mu().Lock()
	defer i.mu().Unlock()
	i.WorkingDir = path
	i.snapshot().Store(BuildSnapshot(i))
}

func TestRename_should_PublishTheSnapshot(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "before"})
	FinishInstanceConstruction(inst)

	require.NoError(t, inst.Rename("after-rename"))

	assert.Equal(t, "after-rename", inst.Snapshot().Title)
}

func TestMarkWorkingDirTrusted_should_NotRace_When_TitleAndProgramChange(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "trust-race", Program: "claude", Path: t.TempDir()})
	FinishInstanceConstruction(inst)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for n := range 200 {
			assert.NoError(t, inst.Rename("title-"+strconv.Itoa(n)))
			_ = inst.sendSyncErr(func(s *instanceState) error {
				s.inst.mu().Lock()
				defer s.inst.mu().Unlock()
				s.inst.Program = "claude"
				return nil
			})
		}
	}()
	for range 200 {
		inst.markWorkingDirTrusted()
	}
	<-done
}

// Every runtime reader and writer of the Claude session must hold record's conversation lock.
func TestClaudeSessionAccess_should_NotRace_When_ConversationChanges(t *testing.T) {
	t.Parallel()
	for name, access := range map[string]func(*Instance){
		"ToInstanceData":   func(i *Instance) { _ = i.ToInstanceData().ClaudeSession.Metadata["k"] },
		"CreateCheckpoint": func(i *Instance) { _, _ = i.CreateCheckpoint("cp", 0) },
		"reattachment":     func(i *Instance) { _ = i.handleClaudeSessionReattachment() },
		"TryExtract":       (*Instance).TryExtractConversationUUID,
		"GetClaudeSession": func(i *Instance) { _ = i.GetClaudeSession().ConversationUUID },
		"initTmuxSession":  func(i *Instance) { i.initTmuxSession() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst := NewWithData(fields.Data{Title: "claude-race", Program: "claude", Path: t.TempDir()})
			*inst.claudeSessionRef() = &domain.ClaudeSessionData{
				ConversationUUID: "seed",
				Settings:         domain.ClaudeSettings{AutoReattach: true, SessionTimeoutMinutes: 1},
				Metadata:         map[string]string{"k": "v"},
			}
			FinishInstanceConstruction(inst)
			done := make(chan struct{})
			go func() {
				defer close(done)
				for n := range 100 {
					id := "conv-" + strconv.Itoa(n)
					inst.SetHistoryInfo(id, "/nonexistent/"+id)
					inst.WithClaudeSession(func(d *domain.ClaudeSessionData) { d.Metadata["k"] = id })
				}
			}()
			for range 50 {
				access(inst)
			}
			<-done
		})
	}
}
