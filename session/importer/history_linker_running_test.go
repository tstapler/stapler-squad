package importer

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tmux"
)

func TestHistoryLinker_should_NotTakeARunningConversation_When_SessionHasNoRecord(t *testing.T) {
	t.Parallel()
	for name, linked := range map[string]string{"linked, newer file": claimOldStart, "never linked": ""} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLiveFixture(t)
			if linked != "" {
				f.write(t, linked, "{}", time.Hour)
			}
			f.write(t, claimOther, "{}", time.Second)
			a := f.session("a", 100, linked)
			f.linker.SetInstances([]*instance.Instance{a})
			f.running(t, "elsewhere", 300, claimOther) // a Claude outside any session

			f.linker.ScanAll()

			assert.Equal(t, linked, a.GetClaudeConversationUUID())
		})
	}
}

// noPanePM is a backend like tymux, which has no local pane PID.
type noPanePM struct{ proccontract.ProcessManager }

func (noPanePM) GetPanePID() (int32, error)   { return 0, errors.New("not supported") }
func (noPanePM) GetSessionIdentifier() string { return "" }

// Environ gives pid 101 the session UUID, as tymuxd does.
func (paneProcesses) Environ(pid int32) ([]string, error) {
	if pid == 101 {
		return []string{"STAPLER_SESSION_UUID=uuid-a"}, nil
	}
	return nil, nil
}

func TestHistoryLinker_should_FollowTheRecord_When_BackendHasNoPanePID(t *testing.T) {
	t.Parallel()
	f := newLiveFixture(t)
	f.write(t, claimOldStart, "{}", time.Second)
	f.write(t, claimOther, "{}", time.Hour)
	a := instance.NewWithData(fields.Data{Title: "a", UUID: "uuid-a", Path: "/repo/shared", Status: domain.Active})
	a.SetProcessManagerForTest(noPanePM{})
	a.SetHistoryInfo(claimOldStart, "/p/old.jsonl")
	f.linker.SetInstances([]*instance.Instance{a})
	f.running(t, "", 100, claimOther)

	f.linker.ScanAll()

	assert.Equal(t, claimOther, a.GetClaudeConversationUUID())
}

type remoteRunner struct{ tmux.CommandRunner }

func (remoteRunner) IsRemote() bool { return true }

type noPty struct{}

func (noPty) StartPty(context.Context, *pty.Winsize, string, string, ...string) (tmux.PtySession, error) {
	return nil, errors.New("not used")
}

// A remote pane's PID and working directory mean nothing on this host.
func TestHistoryLinker_should_NotLinkLocalHistory_When_SessionIsRemote(t *testing.T) {
	t.Parallel()
	f := newLiveFixture(t)
	f.write(t, claimOther, "{}", time.Second)
	a := f.session("a", 100, "")
	a.ExecutionTarget = proccontract.NewRemoteExecutionTarget(proccontract.RemoteTarget{Name: "dev"}, remoteRunner{}, noPty{})
	f.linker.SetInstances([]*instance.Instance{a})

	f.linker.ScanAll()

	assert.False(t, a.HasClaudeSession())
}

// The cleared conversation's old process may append to it and then exit.
func TestHistoryLinker_should_NotReadoptTheClearedConversation_When_ItWasWrittenAfterTheClear(t *testing.T) {
	t.Parallel()
	for name, linkedAfter := range map[string]string{"never relinked": "", "relinked": claimOther} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLiveFixture(t)
			f.write(t, claimOldStart, "{}", time.Hour)
			a := f.session("a", 100, claimOldStart)
			a.ClearConversationState()
			if linkedAfter != "" {
				f.write(t, linkedAfter, "{}", time.Minute)
				a.SetHistoryInfo(linkedAfter, filepath.Join(f.dir, linkedAfter+".jsonl"))
			}
			// Alone in its directory, so the path guess follows the newest file.
			f.linker.SetInstances([]*instance.Instance{a})
			f.write(t, claimOldStart, "{}", -time.Minute)

			f.linker.ScanAll()

			assert.Equal(t, linkedAfter, a.GetClaudeConversationUUID())
		})
	}
}
