package importer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/claudeproc"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/proccontract"
)

// paneProcesses is an inspector where pid N+1 is the claude process of pane N.
type paneProcesses struct{ mockProcessInspector }

func (paneProcesses) ParentPID(pid int32) (int32, error) { return pid - 1, nil }
func (paneProcesses) CreateTime(int32) (int64, error)    { return 0, nil }
func (paneProcesses) StartToken(int32) (string, bool)    { return "7", true }

// panePM answers only what the linker asks a pane backend.
type panePM struct {
	proccontract.ProcessManager
	pid  int32
	name string
}

func (p panePM) GetPanePID() (int32, error)   { return p.pid, nil }
func (p panePM) GetSessionIdentifier() string { return p.name }

type liveFixture struct {
	*claimFixture
	linker   *HistoryLinker
	sessions string
}

func newLiveFixture(t *testing.T) *liveFixture {
	t.Helper()
	f := newClaimFixture(t, "/repo/shared")
	home := filepath.Dir(filepath.Dir(filepath.Dir(f.dir)))
	f.detector = claudeproc.NewHistoryFileDetectorWithHomeDir(&paneProcesses{}, home)
	sessions := filepath.Join(home, ".claude", "sessions")
	require.NoError(t, os.MkdirAll(sessions, 0o755))
	return &liveFixture{claimFixture: f, linker: NewHistoryLinker(f.detector, nil), sessions: sessions}
}

// session is a running instance in the shared directory whose pane process is pid.
func (f *liveFixture) session(title string, pid int32, linked string) *instance.Instance {
	inst := instance.NewWithData(fields.Data{Title: title, Path: "/repo/shared", Status: domain.Active, EverHadConversationHistory: true})
	inst.SetProcessManagerForTest(panePM{pid: pid, name: "squad_" + title})
	if linked != "" {
		inst.SetHistoryInfo(linked, filepath.Join(f.dir, linked+".jsonl"))
	}
	return inst
}

// running writes the record Claude keeps for the process in the pane.
func (f *liveFixture) running(t *testing.T, title string, panePID int32, conversation string) {
	t.Helper()
	data, err := json.Marshal(claudeproc.LiveSession{
		PID: panePID + 1, ProcStart: "7", SessionID: conversation, CWD: "/repo/shared",
		Tmux: "squad_" + title + ":@0.%0", StartedAt: f.now.Add(-time.Hour).UnixMilli(),
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(f.sessions, title+".json"), data, 0o600))
}

// /clear then /resume in one of two sessions sharing a directory: the poll, with no
// file event, moves only that session's link each time.
func TestHistoryLinker_should_FollowClearAndResume_When_DirectoryIsShared(t *testing.T) {
	t.Parallel()
	f := newLiveFixture(t)
	f.write(t, claimOldStart, "{}", time.Hour)
	f.write(t, claimSibling, "{}", time.Hour)
	a := f.session("a", 100, claimOldStart)
	b := f.session("b", 200, claimSibling)
	f.linker.SetInstances([]*instance.Instance{a, b})
	f.running(t, "a", 100, claimOldStart)
	f.running(t, "b", 200, claimSibling)

	cleared := f.write(t, claimOther, "{}", time.Second)
	f.running(t, "a", 100, claimOther)
	f.linker.scanAllSessions()

	assert.Equal(t, claimOther, a.GetClaudeConversationUUID(), "/clear")
	assert.Equal(t, cleared, a.Snapshot().HistoryFilePath)
	assert.Equal(t, claimSibling, b.GetClaudeConversationUUID())

	f.running(t, "a", 100, claimOldStart)
	f.linker.scanAllSessions()

	assert.Equal(t, claimOldStart, a.GetClaudeConversationUUID(), "/resume")
}

// A new conversation has no transcript until its first message; neither the stored
// link nor another file may replace it meanwhile.
func TestHistoryLinker_should_NotGuess_When_LiveConversationHasNoTranscript(t *testing.T) {
	t.Parallel()
	f := newLiveFixture(t)
	f.write(t, claimOther, "{}", time.Second)
	fresh := f.session("fresh", 100, "")
	f.linker.SetInstances([]*instance.Instance{fresh})
	f.running(t, "fresh", 100, claimOwnStart)

	f.linker.ScanAll()
	assert.False(t, fresh.HasClaudeSession(), "must not adopt the only other file")

	f.write(t, claimOwnStart, "{}", 0)
	f.linker.scanAllSessions()
	assert.Equal(t, claimOwnStart, fresh.GetClaudeConversationUUID())
}

func TestHistoryLinker_should_FallBack_When_RecordDoesNotMatchThePane(t *testing.T) {
	t.Parallel()
	f := newLiveFixture(t)
	f.write(t, claimOther, "{}", time.Second)
	a := instance.NewWithData(fields.Data{Title: "a", Path: "/repo/shared", Status: domain.Active})
	a.SetProcessManagerForTest(panePM{pid: 100, name: "squad_a"})
	f.linker.SetInstances([]*instance.Instance{a})
	f.running(t, "a", 300, claimOldStart) // under some other pane

	f.linker.ScanAll()

	assert.Equal(t, claimOther, a.GetClaudeConversationUUID(), "the path scan still links")
}

func TestHistoryLinker_should_NotRelinkAClearedConversation_When_TheProcessPredatesTheClear(t *testing.T) {
	t.Parallel()
	f := newLiveFixture(t)
	f.write(t, claimOldStart, "{}", time.Hour)
	a := f.session("a", 100, claimOldStart)
	f.linker.SetInstances([]*instance.Instance{a})
	f.running(t, "a", 100, claimOldStart)
	a.ClearConversationState()
	f.write(t, claimOldStart, "{}", -time.Minute) // the process keeps appending

	f.linker.ScanAll()

	assert.False(t, a.HasClaudeSession())
}

// A record speaks only for a running Claude session.
func TestHistoryLinker_should_IgnoreTheRecord_When_SessionIsNotALiveClaude(t *testing.T) {
	t.Parallel()
	for name, data := range map[string]fields.Data{
		"another program": {Status: domain.Active, Program: "aider"},
		"paused":          {Status: domain.Paused},
		"archived":        {Status: domain.Active, ArchivedAt: new(time.Time)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLiveFixture(t)
			// Older than the linked file, so only the record could move the link.
			f.write(t, claimOther, "{}", time.Hour)
			f.write(t, claimOldStart, "{}", time.Second)
			data.Title, data.Path, data.EverHadConversationHistory = "a", "/repo/shared", true
			inst := instance.NewWithData(data)
			inst.SetProcessManagerForTest(panePM{pid: 100, name: "squad_a"})
			inst.SetHistoryInfo(claimOldStart, filepath.Join(f.dir, claimOldStart+".jsonl"))
			f.linker.SetInstances([]*instance.Instance{inst})
			f.running(t, "a", 100, claimOther)

			f.linker.ScanAll()

			assert.Equal(t, claimOldStart, inst.GetClaudeConversationUUID())
		})
	}
}

// The unlinked sibling is listed first, so only the order of passes keeps it from
// taking the conversation a just switched to.
func TestHistoryLinker_should_CommitRecordsBeforeGuessing(t *testing.T) {
	t.Parallel()
	f := newLiveFixture(t)
	f.write(t, claimOldStart, "{}", time.Hour)
	f.write(t, claimOther, "{}", time.Second)
	a := f.session("a", 100, claimOldStart)
	b := instance.NewWithData(fields.Data{Title: "b", Path: "/repo/shared", Status: domain.Active})
	b.SetProcessManagerForTest(panePM{pid: 200, name: "squad_b"})
	f.linker.SetInstances([]*instance.Instance{b, a})
	f.running(t, "a", 100, claimOther)

	f.linker.ScanAll()

	assert.Equal(t, claimOther, a.GetClaudeConversationUUID())
	assert.NotEqual(t, claimOther, b.GetClaudeConversationUUID())
}

// The write itself refuses a cleared conversation, whatever the caller saw earlier.
func TestSetLiveHistoryInfo_should_RefuseTheClearedConversation_When_TheProcessPredatesTheClear(t *testing.T) {
	t.Parallel()
	inst := instance.NewWithData(fields.Data{Title: "a", Status: domain.Active})
	inst.SetHistoryInfo(claimOldStart, "/p/old.jsonl")
	inst.ClearConversationState()

	inst.SetLiveHistoryInfo(claimOldStart, "/p/old.jsonl", time.Now().Add(-time.Hour))
	assert.False(t, inst.HasClaudeSession())

	inst.SetLiveHistoryInfo(claimOldStart, "/p/old.jsonl", time.Now().Add(time.Second))
	assert.Equal(t, claimOldStart, inst.GetClaudeConversationUUID(), "a restarted process may resume it")
}
