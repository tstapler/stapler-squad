package statusmgr

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
)

// fakeApprovalMetadataProvider is keyed by session ID (UUID or Title, matching how
// GetStatus/ReviewQueuePoller look approvals up).
type fakeApprovalMetadataProvider struct {
	bySessionID map[string][]domain.ApprovalMetadata
}

func (f *fakeApprovalMetadataProvider) GetApprovalMetadataBySession(sessionID string) []domain.ApprovalMetadata {
	return f.bySessionID[sessionID]
}

type fakeSubject struct {
	title string
	snap  domain.InstanceSnapshot
}

func (f fakeSubject) GetTitle() string                   { return f.title }
func (f fakeSubject) Snapshot() *domain.InstanceSnapshot { return &f.snap }

func piSubject() fakeSubject {
	return fakeSubject{title: "pi-session", snap: domain.InstanceSnapshot{
		Title: "pi-session", UUID: "pi-session-uuid", Status: domain.Active,
	}}
}

type fakePiSource struct {
	status  detection.DetectedStatus
	context string
}

func (f *fakePiSource) CurrentStatus() detection.DetectedStatus { return f.status }
func (f *fakePiSource) StatusContext() string                   { return f.context }

func TestGetStatus_should_ReportThePiSource_When_NoClaudeController(t *testing.T) {
	t.Parallel()
	ism := NewInstanceStatusManager()
	ism.RegisterPiStatusSource("pi-session", &fakePiSource{status: detection.StatusExecuting, context: "ctx"})

	info := ism.GetStatus(piSubject())

	assert.Equal(t, InstanceStatusInfo{
		BasicStatus: domain.Active, ClaudeStatus: detection.StatusExecuting, StatusContext: "ctx", IsControllerActive: true,
	}, info)
}

func TestGetStatus_should_StayInactive_When_NoPiSourceNoController(t *testing.T) {
	t.Parallel()

	info := NewInstanceStatusManager().GetStatus(piSubject())

	assert.False(t, info.IsControllerActive)
	assert.Equal(t, detection.StatusUnknown, info.ClaudeStatus)
}

func TestGetStatus_should_IgnoreTheSource_When_ANilPointerWasRegistered(t *testing.T) {
	t.Parallel()
	ism := NewInstanceStatusManager()
	var source *fakePiSource
	ism.RegisterPiStatusSource("pi-session", source)

	info := ism.GetStatus(piSubject())

	assert.False(t, info.IsControllerActive)
}

func TestGetStatus_should_ReportNeedsApproval_When_IdleWithAPendingApproval(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"pi-session-uuid", "pi-session"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			ism := NewInstanceStatusManager()
			ism.RegisterPiStatusSource("pi-session", &fakePiSource{status: detection.StatusIdle})
			ism.SetApprovalProvider(&fakeApprovalMetadataProvider{bySessionID: map[string][]domain.ApprovalMetadata{
				key: {{ApprovalID: "appr-1", ToolName: "bash"}},
			}})

			info := ism.GetStatus(piSubject())

			assert.Equal(t, detection.StatusNeedsApproval, info.ClaudeStatus)
			assert.Equal(t, 1, info.PendingApprovals)
		})
	}
}

func TestGetStatus_should_LeaveIdle_When_NothingIsPending(t *testing.T) {
	t.Parallel()
	for name, provider := range map[string]domain.ApprovalMetadataProvider{
		"empty provider": &fakeApprovalMetadataProvider{},
		"no provider":    nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ism := NewInstanceStatusManager()
			ism.RegisterPiStatusSource("pi-session", &fakePiSource{status: detection.StatusIdle})
			if provider != nil {
				ism.SetApprovalProvider(provider)
			}

			info := ism.GetStatus(piSubject())

			assert.Equal(t, detection.StatusIdle, info.ClaudeStatus)
			assert.Zero(t, info.PendingApprovals)
		})
	}
}

func TestRegisterPiStatusSource_should_RoundTrip_When_Unregistered(t *testing.T) {
	t.Parallel()
	ism := NewInstanceStatusManager()
	source := &fakePiSource{}

	ism.RegisterPiStatusSource("s1", source)
	got, ok := ism.GetPiStatusSource("s1")
	require.True(t, ok)
	assert.Same(t, source, got)

	ism.UnregisterPiStatusSource("s1")
	_, ok = ism.GetPiStatusSource("s1")
	assert.False(t, ok)
}
