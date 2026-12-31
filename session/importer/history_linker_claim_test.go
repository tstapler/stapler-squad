package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/proccontract"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/claudeproc"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

func TestHistoryLinker_SkipsConversationOwnedBySibling(t *testing.T) {
	t.Parallel()
	f := newLinkerFixture(t, "/repo/shared")
	f.write(t, claimOther, "{}", 2*time.Second)
	siblingPath := f.write(t, claimSibling, "{}", time.Second) // newest

	sibling := instance.NewWithData(fields.Data{Title: "sibling", Path: "/repo/shared", Status: domain.Active})
	sibling.SetHistoryInfo(claimSibling, siblingPath)
	fresh := instance.NewWithData(fields.Data{Title: "fresh", Path: "/repo/shared", Status: domain.Active})
	f.linker.SetInstances([]*instance.Instance{sibling, fresh})

	f.linker.correlateSession(fresh, false)

	require.True(t, fresh.HasClaudeSession())
	assert.Equal(t, claimOther, fresh.GetClaudeSession().ConversationUUID)
}

func TestHistoryLinker_AllConversationsClaimed_StaysUnlinked(t *testing.T) {
	t.Parallel()
	f := newLinkerFixture(t, "/repo/shared")
	siblingPath := f.write(t, claimSibling, "{}", time.Second)

	sibling := instance.NewWithData(fields.Data{Title: "sibling", Path: "/repo/shared", Status: domain.Active})
	sibling.SetHistoryInfo(claimSibling, siblingPath)
	lonely := instance.NewWithData(fields.Data{Title: "lonely", Path: "/repo/shared", Status: domain.Active})
	f.linker.SetInstances([]*instance.Instance{sibling, lonely})

	f.linker.correlateSession(lonely, false)

	assert.False(t, lonely.HasClaudeSession())
}

func TestHistoryLinker_LinkedSession_KeepsOwnConversation(t *testing.T) {
	t.Parallel()
	f := newLinkerFixture(t, "/repo/shared")
	ownPath := f.write(t, claimOther, "{}", time.Second) // newest

	inst := instance.NewWithData(fields.Data{Title: "self", Path: "/repo/shared", Status: domain.Active})
	inst.SetHistoryInfo(claimOther, ownPath)
	f.linker.SetInstances([]*instance.Instance{inst})

	f.linker.correlateSession(inst, true)

	assert.Equal(t, claimOther, inst.GetClaudeSession().ConversationUUID, "own file must not count as claimed")
}

// In a shared directory a newer unclaimed transcript cannot be attributed to anyone,
// so linked sessions keep their own link (tmux crash: every session took the newest file).
func TestHistoryLinker_ScanAll_should_KeepLinks_When_DirectoryIsSharedAndNewerTranscriptAppears(t *testing.T) {
	t.Parallel()
	f := newLinkerFixture(t, "/repo/shared")
	aPath := f.write(t, claimOldStart, "{}", time.Hour)
	bPath := f.write(t, claimSibling, "{}", 30*time.Minute)
	f.write(t, claimOther, "{}", time.Second) // newest, unclaimed

	a := instance.NewWithData(fields.Data{Title: "a", Path: "/repo/shared", Status: domain.Active, EverHadConversationHistory: true})
	a.SetHistoryInfo(claimOldStart, aPath)
	b := instance.NewWithData(fields.Data{Title: "b", Path: "/repo/shared", Status: domain.Active, EverHadConversationHistory: true})
	b.SetHistoryInfo(claimSibling, bPath)
	f.linker.SetInstances([]*instance.Instance{a, b})

	f.linker.ScanAll()

	assert.Equal(t, claimOldStart, a.GetConversationUUID())
	assert.Equal(t, claimSibling, b.GetConversationUUID())
}

func TestHistoryLinker_NeverLinked_should_StayUnlinked_When_SeveralTranscriptsAreEligibleInSharedDir(t *testing.T) {
	t.Parallel()
	f := newLinkerFixture(t, "/repo/shared")
	f.write(t, claimOldStart, "{}", time.Hour)
	f.write(t, claimOther, "{}", time.Second)

	a := instance.NewWithData(fields.Data{Title: "a", Path: "/repo/shared", Status: domain.Active, EverHadConversationHistory: true})
	b := instance.NewWithData(fields.Data{Title: "b", Path: "/repo/shared", Status: domain.Active, EverHadConversationHistory: true})
	f.linker.SetInstances([]*instance.Instance{a, b})

	f.linker.ScanAll()

	assert.False(t, a.HasClaudeSession())
	assert.False(t, b.HasClaudeSession())
}

// An archived neighbor writes nothing, so it must not stop a lone session following /clear.
func TestHistoryLinker_LinkedSession_should_FollowClear_When_OnlyNeighborIsArchived(t *testing.T) {
	t.Parallel()
	f := newLinkerFixture(t, "/repo/shared")
	oldPath := f.write(t, claimOldStart, "{}", time.Hour)
	f.write(t, claimOther, "{}", time.Second)

	archivedAt := f.now.Add(-time.Hour)
	gone := instance.NewWithData(fields.Data{Title: "gone", Path: "/repo/shared", Status: domain.Stopped, ArchivedAt: &archivedAt})
	live := instance.NewWithData(fields.Data{Title: "live", Path: "/repo/shared", Status: domain.Active, EverHadConversationHistory: true})
	live.SetHistoryInfo(claimOldStart, oldPath)
	live.SetProcessManagerForTest(livePanePM{})
	f.linker.SetInstances([]*instance.Instance{gone, live})

	f.linker.ScanAll()

	assert.Equal(t, claimOther, live.GetConversationUUID())
}

// One transcript, two unlinked sessions: it could be either one's.
func TestHistoryLinker_NeverLinked_should_StayUnlinked_When_AnotherUnlinkedSessionSharesTheDir(t *testing.T) {
	t.Parallel()
	f := newLinkerFixture(t, "/repo/shared")
	f.write(t, claimOther, "{}", time.Second)

	a := instance.NewWithData(fields.Data{Title: "a", Path: "/repo/shared", Status: domain.Active})
	b := instance.NewWithData(fields.Data{Title: "b", Path: "/repo/shared", Status: domain.Active})
	f.linker.SetInstances([]*instance.Instance{a, b})

	f.linker.ScanAll()

	assert.False(t, a.HasClaudeSession())
	assert.False(t, b.HasClaudeSession())
}

// With its pane gone a session cannot have run /clear, so a newer file is not its own.
func TestHistoryLinker_LinkedSession_should_KeepItsLink_When_ItsPaneIsDead(t *testing.T) {
	t.Parallel()
	f := newLinkerFixture(t, "/repo/lone")
	oldPath := f.write(t, claimOldStart, "{}", time.Hour)
	f.write(t, claimOther, "{}", time.Second)

	inst := instance.NewWithData(fields.Data{Title: "lone", Path: "/repo/lone", Status: domain.Active})
	inst.SetHistoryInfo(claimOldStart, oldPath)
	f.linker.SetInstances([]*instance.Instance{inst})

	f.linker.ScanAll()

	assert.Equal(t, claimOldStart, inst.GetConversationUUID())
}

// An archived twin claiming the same id must not push a session off its own link.
func TestHistoryLinker_LinkedSession_should_KeepItsLink_When_AnotherRecordClaimsTheSameConversation(t *testing.T) {
	t.Parallel()
	f := newLinkerFixture(t, "/repo/twin")
	ownPath := f.write(t, claimOldStart, "{}", time.Hour)
	f.write(t, claimOther, "{}", time.Second)

	archivedAt := f.now.Add(-time.Hour)
	twin := instance.NewWithData(fields.Data{Title: "twin", Path: "/repo/twin", Status: domain.Stopped, ArchivedAt: &archivedAt})
	twin.SetHistoryInfo(claimOldStart, ownPath)
	a := instance.NewWithData(fields.Data{Title: "a", Path: "/repo/twin", Status: domain.Active})
	a.SetHistoryInfo(claimOldStart, ownPath)
	f.linker.SetInstances([]*instance.Instance{twin, a})

	f.linker.ScanAll()

	assert.Equal(t, claimOldStart, a.GetConversationUUID())
}

func TestHistoryLinker_LinkedSession_should_FillItsHistoryPath_When_DirectoryIsShared(t *testing.T) {
	t.Parallel()
	f := newLinkerFixture(t, "/repo/shared")
	ownPath := f.write(t, claimOldStart, "{}", time.Hour)
	f.write(t, claimOther, "{}", time.Second)

	a := instance.NewWithData(fields.Data{Title: "a", Path: "/repo/shared", Status: domain.Active})
	a.SetClaudeSession(&domain.ClaudeSessionData{ConversationUUID: claimOldStart})
	b := instance.NewWithData(fields.Data{Title: "b", Path: "/repo/shared", Status: domain.Active})
	f.linker.SetInstances([]*instance.Instance{a, b})

	f.linker.correlateSession(a, true)

	assert.Equal(t, claimOldStart, a.GetConversationUUID())
	assert.Equal(t, ownPath, a.Snapshot().HistoryFilePath)
}

func TestHistoryLinker_should_ThrottleRescans_When_TheSameFileKeepsBeingWritten(t *testing.T) {
	t.Parallel()
	hl := NewHistoryLinker(nil, nil)
	now := time.Now()

	assert.False(t, hl.recentlyRescanned("/p/a.jsonl", now))
	assert.True(t, hl.recentlyRescanned("/p/a.jsonl", now.Add(time.Second)))
	assert.False(t, hl.recentlyRescanned("/p/b.jsonl", now.Add(time.Second)), "a new file is not throttled")
	assert.False(t, hl.recentlyRescanned("/p/a.jsonl", now.Add(historyLinkerRescanInterval)))
}

// Original incident: the newest file is an unclaimed conversation that began
// before the new session existed.
func TestHistoryLinker_NeverLinked_SkipsConversationPredatingSession(t *testing.T) {
	t.Parallel()
	f := newLinkerFixture(t, "/repo/predate")
	created := f.now.Add(-time.Minute)
	f.write(t, claimOwnStart, stampedEntry(created.Add(10*time.Second)), 5*time.Second)
	f.write(t, claimOldStart, stampedEntry(created.Add(-time.Hour)), time.Second) // newest mtime

	fresh := instance.NewWithData(fields.Data{Title: "fresh", Path: "/repo/predate", Status: domain.Active, CreatedAt: created})
	f.linker.SetInstances([]*instance.Instance{fresh})

	f.linker.correlateSession(fresh, false)

	require.True(t, fresh.HasClaudeSession())
	assert.Equal(t, claimOwnStart, fresh.GetClaudeSession().ConversationUUID)
}

func TestHistoryLinker_PredatingConversation_AcceptedWhenNotFreshlyUnlinked(t *testing.T) {
	t.Parallel()
	created := time.Now().Add(-time.Minute)
	oldEntry := stampedEntry(created.Add(-time.Hour))

	tests := []struct {
		name string
		inst *instance.Instance
		prep func(*instance.Instance, string)
	}{
		{
			name: "EverHadConversationHistory",
			inst: instance.NewWithData(fields.Data{Title: "veteran", Path: "/repo/p", Status: domain.Active, CreatedAt: created, EverHadConversationHistory: true}),
		},
		{
			// resume_id sessions are pre-linked to the older conversation they resume.
			name: "linked via resume_id",
			inst: instance.NewWithData(fields.Data{Title: "resumed", Path: "/repo/p", Status: domain.Active, CreatedAt: created}),
			prep: func(i *instance.Instance, path string) {
				i.SetClaudeSession(&domain.ClaudeSessionData{ConversationUUID: claimOther})
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newLinkerFixture(t, "/repo/p")
			path := f.write(t, claimOldStart, oldEntry, time.Second)
			if tt.prep != nil {
				tt.prep(tt.inst, path)
			}
			tt.inst.SetProcessManagerForTest(livePanePM{})
			f.linker.SetInstances([]*instance.Instance{tt.inst})

			f.linker.correlateSession(tt.inst, true)

			assert.Equal(t, claimOldStart, tt.inst.GetClaudeSession().ConversationUUID)
		})
	}
}

func TestHistoryLinker_StartBoundary_EqualToCreatedAtAccepted(t *testing.T) {
	t.Parallel()
	f := newLinkerFixture(t, "/repo/edge")
	created := f.now.Add(-time.Minute).Truncate(time.Millisecond)
	f.write(t, claimOwnStart, stampedEntry(created), time.Second)

	fresh := instance.NewWithData(fields.Data{Title: "fresh", Path: "/repo/edge", Status: domain.Active, CreatedAt: created})
	f.linker.SetInstances([]*instance.Instance{fresh})
	f.linker.correlateSession(fresh, false)
	assert.True(t, fresh.HasClaudeSession())

	f2 := newLinkerFixture(t, "/repo/edge")
	f2.write(t, claimOwnStart, stampedEntry(created.Add(-time.Millisecond)), time.Second)
	fresh2 := instance.NewWithData(fields.Data{Title: "fresh2", Path: "/repo/edge", Status: domain.Active, CreatedAt: created})
	f2.linker.SetInstances([]*instance.Instance{fresh2})
	f2.linker.correlateSession(fresh2, false)
	assert.False(t, fresh2.HasClaudeSession())
}

func TestJSONLStartTime(t *testing.T) {
	t.Parallel()
	want := time.Date(2026, 10, 16, 8, 0, 44, 889000000, time.UTC)
	stamped := `{"timestamp":"2026-10-16T08:00:44.889Z"}` + "\n"

	tests := []struct {
		name    string
		content string
		wantOK  bool
	}{
		{"first entry", stamped, true},
		{"skips untimestamped entries", "{}\n{\"type\":\"x\"}\n" + stamped, true},
		{"skips unparseable timestamp", `{"timestamp":"yesterday"}` + "\n" + stamped, true},
		{"empty file", "", false},
		{"malformed json", "not json\n", false},
		{"no timestamps", "{}\n{}\n", false},
		{"timestamp past entry scan limit", strings.Repeat("{}\n", claudeproc.JsonlStartScanEntries) + stamped, false},
		{"first entry beyond read cap", `{"pad":"` + strings.Repeat("x", claudeproc.JsonlStartScanBytes) + `"}` + "\n" + stamped, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := filepath.Join(t.TempDir(), "c.jsonl")
			require.NoError(t, os.WriteFile(p, []byte(tt.content), 0644))
			got, ok := claudeproc.JsonlStartTime(p)
			require.Equal(t, tt.wantOK, ok)
			if ok {
				assert.True(t, got.Equal(want), "got %s", got)
			}
		})
	}

	_, ok := claudeproc.JsonlStartTime(filepath.Join(t.TempDir(), "missing.jsonl"))
	assert.False(t, ok, "unreadable file fails open")
}

func TestHistoryLinker_UndatableConversation_AdoptedByFreshSession(t *testing.T) {
	t.Parallel()
	f := newLinkerFixture(t, "/repo/undated")
	f.write(t, claimOwnStart, "{}\n", time.Second)

	fresh := instance.NewWithData(fields.Data{Title: "fresh", Path: "/repo/undated", Status: domain.Active, CreatedAt: f.now.Add(-time.Minute)})
	f.linker.SetInstances([]*instance.Instance{fresh})
	f.linker.correlateSession(fresh, false)

	assert.True(t, fresh.HasClaudeSession())
}

// linkerFixture adds a HistoryLinker over the claim fixture's detector.
type linkerFixture struct {
	*claimFixture
	linker *HistoryLinker
}

func newLinkerFixture(t *testing.T, repoPath string) *linkerFixture {
	t.Helper()
	f := newClaimFixture(t, repoPath)
	return &linkerFixture{claimFixture: f, linker: NewHistoryLinker(f.detector, nil)}
}

// livePanePM reports a running pane process that has no transcript open.
type livePanePM struct{ proccontract.ProcessManager }

func (livePanePM) GetPanePID() (int32, error) { return 1, nil }
