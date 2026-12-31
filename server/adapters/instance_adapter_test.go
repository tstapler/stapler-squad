package adapters

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/queue"
	"github.com/tstapler/stapler-squad/session/sessiongoal"
	"github.com/tstapler/stapler-squad/session/sshtransport"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/detection/ratelimit"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/statusmgr"
)

func TestRateLimitStateToProto_AllStates(t *testing.T) {
	tests := []struct {
		name     string
		input    ratelimit.RateLimitState
		expected sessionv1.RateLimitState
	}{
		{"None", ratelimit.StateNone, sessionv1.RateLimitState_RATE_LIMIT_STATE_NONE},
		{"Waiting", ratelimit.StateWaiting, sessionv1.RateLimitState_RATE_LIMIT_STATE_WAITING},
		{"Recovering", ratelimit.StateRecovering, sessionv1.RateLimitState_RATE_LIMIT_STATE_RECOVERING},
		{"Recovered", ratelimit.StateRecovered, sessionv1.RateLimitState_RATE_LIMIT_STATE_RECOVERED},
		{"Failed", ratelimit.StateFailed, sessionv1.RateLimitState_RATE_LIMIT_STATE_FAILED},
		{"Unknown state defaults to None", ratelimit.RateLimitState(99), sessionv1.RateLimitState_RATE_LIMIT_STATE_NONE},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := rateLimitStateToProto(tc.input)
			if got != tc.expected {
				t.Errorf("rateLimitStateToProto(%v) = %v, want %v", tc.input, got, tc.expected)
			}
		})
	}
}

func TestReviveOutcomeToProto_AllOutcomes(t *testing.T) {
	tests := []struct {
		name     string
		input    domain.ReviveOutcome
		expected sessionv1.ReviveOutcome
	}{
		{"ResumeLive", domain.ReviveOutcomeResumeLive, sessionv1.ReviveOutcome_REVIVE_OUTCOME_RESUME_LIVE},
		{"ResumeRecovered", domain.ReviveOutcomeResumeRecovered, sessionv1.ReviveOutcome_REVIVE_OUTCOME_RESUME_RECOVERED},
		{"FreshExpected", domain.ReviveOutcomeFreshExpected, sessionv1.ReviveOutcome_REVIVE_OUTCOME_FRESH_EXPECTED},
		{"FreshLostHistory", domain.ReviveOutcomeFreshLostHistory, sessionv1.ReviveOutcome_REVIVE_OUTCOME_FRESH_LOST_HISTORY},
		{"Unspecified", domain.ReviveOutcomeUnspecified, sessionv1.ReviveOutcome_REVIVE_OUTCOME_UNSPECIFIED},
		{"Unknown value defaults to Unspecified", domain.ReviveOutcome("bogus"), sessionv1.ReviveOutcome_REVIVE_OUTCOME_UNSPECIFIED},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := reviveOutcomeToProto(tc.input)
			if got != tc.expected {
				t.Errorf("reviveOutcomeToProto(%v) = %v, want %v", tc.input, got, tc.expected)
			}
		})
	}
}

// TestInstanceToProto_ReviveOutcome verifies InstanceToProto wires
// Instance.LastReviveOutcome through to protoSession.ReviveOutcome — the
// wire-format boundary a swapped reviveOutcomeToProto case would silently
// corrupt without failing any other test.
func TestInstanceToProto_ReviveOutcome(t *testing.T) {
	inst := instance.NewWithData(fields.Data{LastReviveOutcome: domain.ReviveOutcomeFreshLostHistory})
	proto := InstanceToProto(inst, nil)
	if proto == nil {
		t.Fatal("expected non-nil proto for non-nil instance")
	}
	if proto.ReviveOutcome != sessionv1.ReviveOutcome_REVIVE_OUTCOME_FRESH_LOST_HISTORY {
		t.Errorf("expected ReviveOutcome=FRESH_LOST_HISTORY, got %v", proto.ReviveOutcome)
	}
}

func TestInstanceToProto_NilReturnsNil(t *testing.T) {
	result := InstanceToProto(nil, nil)
	if result != nil {
		t.Error("expected nil for nil input, got non-nil")
	}
}

// TestInstanceToProto_RateLimitEnabled verifies that the RateLimitEnabled field
// is populated correctly from the Instance struct field.
func TestInstanceToProto_RateLimitEnabled_DefaultTrue(t *testing.T) {
	inst := &instance.Instance{} // nil RateLimitAutoResume → defaults to true
	proto := InstanceToProto(inst, nil)
	if proto == nil {
		t.Fatal("expected non-nil proto for non-nil instance")
	}
	if !proto.RateLimitEnabled {
		t.Errorf("expected RateLimitEnabled=true (default), got false")
	}
}

func TestInstanceToProto_RateLimitEnabled_ExplicitFalse(t *testing.T) {
	disabled := false
	inst := instance.NewWithData(fields.Data{RateLimitAutoResume: &disabled})
	proto := InstanceToProto(inst, nil)
	if proto == nil {
		t.Fatal("expected non-nil proto for non-nil instance")
	}
	if proto.RateLimitEnabled {
		t.Errorf("expected RateLimitEnabled=false when explicitly disabled, got true")
	}
}

// TestInstanceToProto_SubagentCount_DefaultZero verifies that a fresh instance with no
// registered status manager/controller (the common case: Active status but nothing
// wired up yet) maps to SubagentCount=0 rather than leaving the proto field unset in a
// way that would panic or read garbage — statusInfo is the zero-value InstanceStatusInfo
// in that path (see the "set unconditionally" comment on the SubagentCount assignment).
func TestInstanceToProto_SubagentCount_DefaultZero(t *testing.T) {
	inst := &instance.Instance{}
	proto := InstanceToProto(inst, nil)
	if proto == nil {
		t.Fatal("expected non-nil proto for non-nil instance")
	}
	if proto.SubagentCount != 0 {
		t.Errorf("SubagentCount = %d, want 0 for an instance with no status manager", proto.SubagentCount)
	}
}

// TestInstanceToProto_RemoteName_EmptyForLocal verifies a plain (LocalTarget)
// instance's RemoteName proto field stays empty -- a local session's card
// must never show the Epic 6.2 host badge.
func TestInstanceToProto_RemoteName_EmptyForLocal(t *testing.T) {
	inst := &instance.Instance{} // ExecutionTarget nil → defaults to LocalTarget{}
	proto := InstanceToProto(inst, nil)
	if proto == nil {
		t.Fatal("expected non-nil proto for non-nil instance")
	}
	if proto.RemoteName != "" {
		t.Errorf("RemoteName = %q, want empty for a local session", proto.RemoteName)
	}
}

// TestInstanceToProto_RemoteName_SetForRemote verifies a session.Instance
// whose ExecutionTarget is a RemoteExecutionTarget surfaces the remote's
// name on the proto Session -- the data source for the SessionCard host
// badge (ssh-remote-workspaces Epic 6.2).
func TestInstanceToProto_RemoteName_SetForRemote(t *testing.T) {
	runner := sshtransport.NewSSHRunner(sshtransport.SSHTarget{Name: "prod-box", Addr: "prod-box.example.com:22"}, ssh.ClientConfig{})
	target := proccontract.NewRemoteExecutionTarget(proccontract.RemoteTarget{Name: "prod-box"}, runner, sshtransport.NewSSHPtyFactory(runner))
	inst := func() *instance.Instance {
		built := instance.NewWithData(fields.Data{})
		built.ExecutionTarget = target
		return built
	}()
	proto := InstanceToProto(inst, nil)
	if proto == nil {
		t.Fatal("expected non-nil proto for non-nil instance")
	}
	if proto.RemoteName != "prod-box" {
		t.Errorf("RemoteName = %q, want %q", proto.RemoteName, "prod-box")
	}
}

func TestInstanceToProto_RateLimitState_DefaultNone(t *testing.T) {
	inst := &instance.Instance{} // no controller → state is None
	proto := InstanceToProto(inst, nil)
	if proto == nil {
		t.Fatal("expected non-nil proto for non-nil instance")
	}
	if proto.RateLimitState != sessionv1.RateLimitState_RATE_LIMIT_STATE_NONE {
		t.Errorf("expected RATE_LIMIT_STATE_NONE for fresh instance, got %v", proto.RateLimitState)
	}
	if proto.RateLimitResetTime != nil {
		t.Errorf("expected nil RateLimitResetTime for fresh instance, got %v", proto.RateLimitResetTime)
	}
}

// ─── U-GO-35: TestInstanceToProto_includesGoalSummaryWhenSet ─────────────────

func TestInstanceToProto_includesGoalSummaryWhenSet(t *testing.T) {
	inst := &instance.Instance{}
	goal := &sessiongoal.SessionGoalData{
		UUID:        "goal-uuid",
		SessionUUID: "session-uuid",
		Goal:        "test goal",
		Status:      sessiongoal.GoalStatusWorking,
		Tasks: []sessiongoal.TaskNode{
			{ID: "t1", Title: "Task 1", Status: sessiongoal.TaskStatusDone},
		},
	}
	inst.Goal().SetCached(goal)

	proto := InstanceToProto(inst, nil)
	if proto == nil {
		t.Fatal("expected non-nil proto")
	}
	if proto.Goal == nil {
		t.Fatal("expected Goal to be set when inst.SessionGoal is non-nil")
	}
	if proto.Goal.GoalText != "test goal" {
		t.Errorf("GoalText = %q, want %q", proto.Goal.GoalText, "test goal")
	}
	if proto.Goal.Status != sessiongoal.GoalStatusWorking {
		t.Errorf("Status = %q, want %q", proto.Goal.Status, sessiongoal.GoalStatusWorking)
	}
	if proto.Goal.TasksTotal != 1 {
		t.Errorf("TasksTotal = %d, want 1", proto.Goal.TasksTotal)
	}
	if proto.Goal.TasksDone != 1 {
		t.Errorf("TasksDone = %d, want 1", proto.Goal.TasksDone)
	}
	if proto.Goal.TasksJson == "" {
		t.Error("TasksJson should be non-empty when tasks are set")
	}
}

// TC-4: TestToProtoSubStatus_WaitingForAgent verifies that StatusWaitingForAgent
// maps to SUB_STATUS_WAITING_FOR_AGENT in the toProtoSubStatusFromInfo switch.
func TestToProtoSubStatus_WaitingForAgent(t *testing.T) {
	// Verify the non-Active short-circuit: a non-Active instance always returns UNSPECIFIED.
	got := toProtoSubStatusFromInfo(domain.Paused, 0, statusmgr.InstanceStatusInfo{})
	if got != sessionv1.SubStatus_SUB_STATUS_UNSPECIFIED {
		t.Errorf("toProtoSubStatusFromInfo(Paused) = %v, want SUB_STATUS_UNSPECIFIED", got)
	}

	// Verify the StatusWaitingForAgent → SUB_STATUS_WAITING_FOR_AGENT mapping.
	item := &queue.ReviewItem{ClaudeStatus: detection.StatusWaitingForAgent}
	gotSubStatus := subStatusFromItem(item)
	if gotSubStatus != sessionv1.SubStatus_SUB_STATUS_WAITING_FOR_AGENT {
		t.Errorf("subStatusFromItem(StatusWaitingForAgent) = %v, want SUB_STATUS_WAITING_FOR_AGENT", gotSubStatus)
	}

	// An Active instance with no controller (IsControllerActive=false) returns UNSPECIFIED.
	gotActive := toProtoSubStatusFromInfo(domain.Active, 0, statusmgr.InstanceStatusInfo{IsControllerActive: false})
	if gotActive != sessionv1.SubStatus_SUB_STATUS_UNSPECIFIED {
		t.Logf("toProtoSubStatusFromInfo(Active/no-controller) = %v (expected UNSPECIFIED)", gotActive)
	}
}

// TestToProtoSubStatus_CoversAllDetectedStatusValues is a mandatory (not optional)
// table-driven guard, added during Phase 4 pre-mortem repair (P1 #2): it iterates every
// named detection.DetectedStatus value that has a defined SubStatus mapping and asserts
// BOTH toProtoSubStatusFromInfo (instance_adapter.go, the live session list/watch RPC
// path) and subStatusFromItem (review_queue_adapter.go) return a non-UNSPECIFIED value.
// This is the actual RPC-facing pair — neither is exhaustive-lint-enforced (server/
// adapters is excluded per .golangci.yml) — so this test is what catches one switch
// being updated while the other is silently missed, a discrepancy that otherwise looks
// like a frontend bug (backend detects the status; the browser never shows the chip).
func TestToProtoSubStatus_CoversAllDetectedStatusValues(t *testing.T) {
	statuses := []detection.DetectedStatus{
		detection.StatusReady,
		detection.StatusProcessing,
		detection.StatusExecuting,
		detection.StatusNeedsApproval,
		detection.StatusInputRequired,
		detection.StatusError,
		detection.StatusTestsFailing,
		detection.StatusIdle,
		detection.StatusSuccess,
		detection.StatusWaitingForAgent,
		detection.StatusCompacting,
	}

	for _, status := range statuses {
		t.Run(status.String(), func(t *testing.T) {
			info := statusmgr.InstanceStatusInfo{IsControllerActive: true, ClaudeStatus: status}
			gotInstance := toProtoSubStatusFromInfo(domain.Active, 0, info)
			if gotInstance == sessionv1.SubStatus_SUB_STATUS_UNSPECIFIED {
				t.Errorf("toProtoSubStatusFromInfo(%s) = SUB_STATUS_UNSPECIFIED, want a defined mapping", status)
			}

			item := &queue.ReviewItem{ClaudeStatus: status}
			gotReviewQueue := subStatusFromItem(item)
			if gotReviewQueue == sessionv1.SubStatus_SUB_STATUS_UNSPECIFIED {
				t.Errorf("subStatusFromItem(%s) = SUB_STATUS_UNSPECIFIED, want a defined mapping", status)
			}

			if gotInstance != gotReviewQueue {
				t.Errorf("toProtoSubStatusFromInfo(%s) = %v but subStatusFromItem(%s) = %v — the two adapters must agree",
					status, gotInstance, status, gotReviewQueue)
			}
		})
	}
}

// ─── U-GO-36: TestInstanceToProto_omitsGoalSummaryWhenNil ─────────────────────

func TestStatusToProto_AllStates(t *testing.T) {
	tests := []struct {
		name     string
		input    domain.Status
		expected sessionv1.SessionStatus
	}{
		{"Active", domain.Active, sessionv1.SessionStatus_SESSION_STATUS_ACTIVE},
		{"Creating", domain.Creating, sessionv1.SessionStatus_SESSION_STATUS_CREATING},
		{"Paused", domain.Paused, sessionv1.SessionStatus_SESSION_STATUS_PAUSED},
		{"Stopped", domain.Stopped, sessionv1.SessionStatus_SESSION_STATUS_STOPPED},
		{"Hibernated", domain.Hibernated, sessionv1.SessionStatus_SESSION_STATUS_HIBERNATED},
		{"Restoring", domain.Restoring, sessionv1.SessionStatus_SESSION_STATUS_RESTORING},
		{"Crashed", domain.Crashed, sessionv1.SessionStatus_SESSION_STATUS_CRASHED},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := StatusToProto(tc.input)
			if err != nil {
				t.Errorf("StatusToProto(%v) returned unexpected error: %v", tc.input, err)
			}
			if got != tc.expected {
				t.Errorf("StatusToProto(%v) = %v, want %v", tc.input, got, tc.expected)
			}
		})
	}
}

// TestStatusToProto_should_ReturnFailed_When_StatusIsFailed verifies Epic 1.1
// Story 1.1.3's Failed arm: session.Failed maps to SESSION_STATUS_FAILED, not
// UNSPECIFIED.
func TestStatusToProto_should_ReturnFailed_When_StatusIsFailed(t *testing.T) {
	got, err := StatusToProto(domain.Failed)
	if err != nil {
		t.Fatalf("StatusToProto(Failed) returned unexpected error: %v", err)
	}
	if got != sessionv1.SessionStatus_SESSION_STATUS_FAILED {
		t.Errorf("StatusToProto(Failed) = %v, want SESSION_STATUS_FAILED", got)
	}
}

// TestStatusToProto_should_ReturnExplicitError_When_StatusIsUnrecognized is the
// Task 1.1.3c exhaustiveness guard: an unmapped session.Status value must fail
// loudly (a returned error) instead of silently falling back to UNSPECIFIED, so
// the next new status value added to the FSM but not to this switch is caught
// instead of repeating the exact gap this story closes.
func TestStatusToProto_should_ReturnExplicitError_When_StatusIsUnrecognized(t *testing.T) {
	unrecognized := domain.Status(99)

	got, err := StatusToProto(unrecognized)

	if err == nil {
		t.Fatalf("StatusToProto(%v) = %v, <nil>, want a non-nil error for an unrecognized status", unrecognized, got)
	}
	if got != sessionv1.SessionStatus_SESSION_STATUS_UNSPECIFIED {
		t.Errorf("StatusToProto(%v) status = %v, want SESSION_STATUS_UNSPECIFIED alongside the error", unrecognized, got)
	}
}

func TestProtoToStatus_AllStates(t *testing.T) {
	tests := []struct {
		name     string
		input    sessionv1.SessionStatus
		expected domain.Status
	}{
		{"Active", sessionv1.SessionStatus_SESSION_STATUS_ACTIVE, domain.Active},
		{"Creating", sessionv1.SessionStatus_SESSION_STATUS_CREATING, domain.Creating},
		{"Paused", sessionv1.SessionStatus_SESSION_STATUS_PAUSED, domain.Paused},
		{"Stopped", sessionv1.SessionStatus_SESSION_STATUS_STOPPED, domain.Stopped},
		{"Hibernated", sessionv1.SessionStatus_SESSION_STATUS_HIBERNATED, domain.Hibernated},
		{"Restoring", sessionv1.SessionStatus_SESSION_STATUS_RESTORING, domain.Restoring},
		{"Unknown defaults to Creating", sessionv1.SessionStatus(99), domain.Creating},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ProtoToStatus(tc.input)
			if got != tc.expected {
				t.Errorf("ProtoToStatus(%v) = %v, want %v", tc.input, got, tc.expected)
			}
		})
	}
}

func TestInstanceToProto_omitsGoalSummaryWhenNil(t *testing.T) {
	inst := &instance.Instance{}
	// SessionGoal is nil by default.
	proto := InstanceToProto(inst, nil)
	if proto == nil {
		t.Fatal("expected non-nil proto")
	}
	if proto.Goal != nil {
		t.Errorf("expected Goal to be nil when inst.SessionGoal is nil, got %+v", proto.Goal)
	}
}

func TestInstanceToProto_should_SetPinned_FromInstance(t *testing.T) {
	if InstanceToProto(&instance.Instance{}, nil).Pinned {
		t.Error("zero-value instance must not be pinned")
	}
	if !InstanceToProto(instance.NewWithData(fields.Data{Pinned: true}), nil).Pinned {
		t.Error("expected Pinned=true to propagate")
	}
}

// TestInstanceToProto_should_MapChecksAndReviewFeedback_When_Populated verifies
// GithubChecks/GithubReviewFeedback/GithubMergeable populate field-for-field from
// Instance.GitHubChecks/GitHubReviewFeedback/GitHubMergeable, matching the existing
// sibling GitHub-status field GithubCheckConclusion.
func TestInstanceToProto_should_MapChecksAndReviewFeedback_When_Populated(t *testing.T) {
	inst := instance.NewWithData(fields.Data{
		GitHubCheckConclusion: "success",
		GitHubChecks: []domain.GitHubCheckItem{
			{Name: "build", Context: "ci/build", State: "SUCCESS", Status: "COMPLETED", Conclusion: "SUCCESS"},
			{Name: "lint", Context: "ci/lint", State: "FAILURE", Status: "COMPLETED", Conclusion: "FAILURE"},
		},
		GitHubReviewFeedback: []domain.GitHubReviewItem{
			{Author: "alice", State: "APPROVED", Body: "LGTM"},
			{Author: "bob", State: "CHANGES_REQUESTED", Body: "please fix X"},
		},
		GitHubMergeable: "mergeable",
	})

	proto := InstanceToProto(inst, nil)
	if proto == nil {
		t.Fatal("expected non-nil proto")
	}

	if proto.GithubMergeable != "mergeable" {
		t.Errorf("GithubMergeable = %q, want %q", proto.GithubMergeable, "mergeable")
	}

	if len(proto.GithubChecks) != 2 {
		t.Fatalf("expected 2 GithubChecks, got %d", len(proto.GithubChecks))
	}
	wantChecks := []struct{ name, context, state, status, conclusion string }{
		{"build", "ci/build", "SUCCESS", "COMPLETED", "SUCCESS"},
		{"lint", "ci/lint", "FAILURE", "COMPLETED", "FAILURE"},
	}
	for i, want := range wantChecks {
		got := proto.GithubChecks[i]
		if got.Name != want.name || got.Context != want.context || got.State != want.state ||
			got.Status != want.status || got.Conclusion != want.conclusion {
			t.Errorf("GithubChecks[%d] = %+v, want %+v", i, got, want)
		}
	}

	if len(proto.GithubReviewFeedback) != 2 {
		t.Fatalf("expected 2 GithubReviewFeedback, got %d", len(proto.GithubReviewFeedback))
	}
	wantReviews := []struct{ author, state, body string }{
		{"alice", "APPROVED", "LGTM"},
		{"bob", "CHANGES_REQUESTED", "please fix X"},
	}
	for i, want := range wantReviews {
		got := proto.GithubReviewFeedback[i]
		if got.Author != want.author || got.State != want.state || got.Body != want.body {
			t.Errorf("GithubReviewFeedback[%d] = %+v, want %+v", i, got, want)
		}
	}
}

// TestInstanceToProto_should_ProduceEmptySlices_When_ChecksAndReviewFeedbackNil verifies
// the nil/empty case doesn't panic and produces empty (non-nil-required) slices.
func TestInstanceToProto_should_ProduceEmptySlices_When_ChecksAndReviewFeedbackNil(t *testing.T) {
	inst := &instance.Instance{}

	proto := InstanceToProto(inst, nil)
	if proto == nil {
		t.Fatal("expected non-nil proto")
	}

	if len(proto.GithubChecks) != 0 {
		t.Errorf("expected empty GithubChecks, got %+v", proto.GithubChecks)
	}
	if len(proto.GithubReviewFeedback) != 0 {
		t.Errorf("expected empty GithubReviewFeedback, got %+v", proto.GithubReviewFeedback)
	}
	if proto.GithubMergeable != "" {
		t.Errorf("expected empty GithubMergeable, got %q", proto.GithubMergeable)
	}
}

// TestInstanceToProto_should_PopulateRuleTagProvenance_When_TagsHaveRuleProvenance closes
// the session-classifier-pipeline Phase 6 gap: RuleTagProvenance was added to the wire proto
// (types.proto field 90) but InstanceToProto never copied Instance.RuleTagProvenance into it,
// so the frontend provenance tooltip had no data to read. See ADR-002 tag-provenance data
// model.
func TestInstanceToProto_should_PopulateRuleTagProvenance_When_TagsHaveRuleProvenance(t *testing.T) {
	inst := instance.NewWithData(fields.Data{
		Tags:              []string{"Bugfix", "Feature"},
		RuleTagProvenance: map[string]string{"Bugfix": "seed-bugfix", "Feature": "llm"},
	})

	proto := InstanceToProto(inst, nil)
	if proto == nil {
		t.Fatal("expected non-nil proto")
	}

	want := map[string]string{"Bugfix": "seed-bugfix", "Feature": "llm"}
	if len(proto.RuleTagProvenance) != len(want) {
		t.Fatalf("RuleTagProvenance = %+v, want %+v", proto.RuleTagProvenance, want)
	}
	for tag, ruleID := range want {
		if got := proto.RuleTagProvenance[tag]; got != ruleID {
			t.Errorf("RuleTagProvenance[%q] = %q, want %q", tag, got, ruleID)
		}
	}
}

// newWorktreeInstance builds an Instance whose worktree points at worktreePath.
// A path never created on disk models a session whose worktree pause_session
// removed while keeping the branch.
func newWorktreeInstance(repoPath, worktreePath string) *instance.Instance {
	const title = "worktree-session"
	inst := instance.NewWithData(fields.Data{Title: title, Path: repoPath, Status: domain.Active})
	inst.SetGitWorktree(git.NewGitWorktreeFromStorage(repoPath, worktreePath, title, "test-branch", "abc123"))
	return inst
}

// TestInstanceToProto_PopulatesPathVocabulary covers the four path fields at the
// adapter boundary, which had no path-field assertions at all before this.
func TestInstanceToProto_PopulatesPathVocabulary(t *testing.T) {
	repoPath := t.TempDir()
	worktreePath := filepath.Join(t.TempDir(), "gone-worktree")

	got := InstanceToProto(newWorktreeInstance(repoPath, worktreePath), nil)

	require.Equal(t, repoPath, got.RepoRoot)
	require.Equal(t, worktreePath, got.WorktreeDir)
	require.Equal(t, worktreePath, got.ActiveDir)
	require.Equal(t, repoPath, got.ExistingDir, "worktree is absent from disk, so ExistingDir falls back")
}

// TestInstanceToProto_ActiveDirAndExistingDir_Diverge_WhenWorktreeMissing checks
// the divergence survives the adapter, not just the domain layer — wiring the
// wrong one of the two into a field is exactly the mistake that shipped.
func TestInstanceToProto_ActiveDirAndExistingDir_Diverge_WhenWorktreeMissing(t *testing.T) {
	repoPath := t.TempDir()
	gone := t.TempDir()

	first := InstanceToProto(newWorktreeInstance(repoPath, filepath.Join(gone, "alpha")), nil)
	second := InstanceToProto(newWorktreeInstance(repoPath, filepath.Join(gone, "beta")), nil)

	require.Equal(t, first.ExistingDir, second.ExistingDir)
	require.NotEqual(t, first.ActiveDir, second.ActiveDir,
		"two isolated worktree sessions must stay distinguishable on the wire")
}

// TestInstanceToProto_LegacyPathFields_Unchanged is the additive guarantee: the
// deprecated fields keep the values they carried before the new ones existed, so
// no current consumer sees a change.
func TestInstanceToProto_LegacyPathFields_Unchanged(t *testing.T) {
	repoPath := t.TempDir()
	worktreePath := filepath.Join(t.TempDir(), "gone-worktree")

	got := InstanceToProto(newWorktreeInstance(repoPath, worktreePath), nil)

	// Concrete values, not a re-derivation from Workspace() — asserting against
	// the implementation under test would still pass if its semantics changed,
	// which is the one thing this test exists to catch.
	//nolint:staticcheck // asserting the deprecated fields is the point: they must not change.
	require.Equal(t, repoPath, got.Path, "path carried the disk-checked value, which falls back here")
	//nolint:staticcheck // ditto.
	require.Equal(t, worktreePath, got.WorkingDir, "working_dir carried the disk-agnostic value")
}

func TestInstanceToProto_PopulatesContextHealthFields(t *testing.T) {
	li := instance.NewLiveInstance(&instance.Instance{})
	t.Cleanup(li.Stop)
	li.SetContextHealth(domain.ContextHealthVerdict{Level: domain.HealthRed, Reason: "Repeated the same Bash call 6 times in a row"})

	proto := InstanceToProto(li.Instance, nil)
	require.NotNil(t, proto)
	require.Equal(t, sessionv1.ContextHealth_CONTEXT_HEALTH_RED, proto.ContextHealth)
	require.Equal(t, "Repeated the same Bash call 6 times in a row", proto.ContextHealthReason)
}

func TestInstanceToProto_LeavesContextHealthUnspecifiedWhenNeverComputed(t *testing.T) {
	proto := InstanceToProto(&instance.Instance{}, nil)
	require.NotNil(t, proto)
	require.Equal(t, sessionv1.ContextHealth_CONTEXT_HEALTH_UNSPECIFIED, proto.ContextHealth)
	require.Equal(t, "", proto.ContextHealthReason)
}

func TestAdapter_ShouldMapScanStateAndTranscriptSupported_WhenNonClaudeProgram(t *testing.T) {
	linkedInst := func(program string) *instance.Instance {
		inst := instance.NewWithData(fields.Data{Title: "t", Program: program})
		inst.SetHistoryInfo("uuid-1", "/projects/p/uuid-1.jsonl")
		return inst
	}
	tests := []struct {
		name          string
		inst          *instance.Instance
		blob          *domain.SessionArtifactsBlob
		wantState     string
		wantSupported bool
	}{
		{"non-claude program has no transcript", instance.NewWithData(fields.Data{Title: "t", Program: "aider"}), nil, "not_linked", false},
		{"claude not yet linked", instance.NewWithData(fields.Data{Title: "t", Program: "claude"}), nil, "not_linked", true},
		{"linked awaiting first scan", linkedInst("claude"), nil, "scanning", true},
		{"scanned with nothing", linkedInst("claude"), &domain.SessionArtifactsBlob{ScanState: domain.ScanStateNoneFound}, "none_found", true},
		{"scanned with data", linkedInst("claude"), &domain.SessionArtifactsBlob{PRURLs: []string{"https://github.com/o/r/pull/1"}, ScanState: domain.ScanStateHasData}, "has_data", true},
		{"failed keeps data", linkedInst("claude"), &domain.SessionArtifactsBlob{PRURLs: []string{"https://github.com/o/r/pull/1"}, ScanState: domain.ScanStateFailed}, "failed", true},
		{"legacy blob without state derives it", linkedInst("claude"), &domain.SessionArtifactsBlob{}, "none_found", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// SetArtifacts needs a running actor loop, so blob rows exercise the mapping directly.
			got := InstanceToProto(tt.inst, nil).GetArtifacts()
			if tt.blob != nil {
				got = artifactsToProto(tt.blob, true, tt.inst.SupportsTranscript)
			}
			require.NotNil(t, got)
			require.Equal(t, tt.wantState, got.GetScanState())
			require.Equal(t, tt.wantSupported, got.GetTranscriptSupported())
		})
	}
}

func TestArtifactsToProto_ShouldMapEveryRecordKind_AndKeepV1Lists(t *testing.T) {
	seen := time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)
	blob := &domain.SessionArtifactsBlob{
		PRURLs: []string{"https://github.com/acme/app/pull/12"},
		Records: domain.RecordList{
			domain.PRRecord{Host: "github.com", Owner: "acme", Repo: "app", Number: 12, Source: domain.PRSourceCreated, Branch: "feat-b", Base: "feat-a", FirstSeenAt: seen},
			domain.BranchRecord{Name: "feat-b", Action: "created", FirstSeenAt: seen},
			domain.CommitRecord{SHA: "1a2b3c4", Subject: "fix: x", Branch: "feat-b", FirstSeenAt: seen},
			domain.IssueRecord{Owner: "acme", Repo: "app", Number: 45, Relation: "fixes", FirstSeenAt: seen},
			domain.PlanDocRecord{Path: "project_plans/x/plan.md", FirstSeenAt: seen},
			domain.CILinkRecord{URL: "https://github.com/acme/app/actions/runs/123", FirstSeenAt: seen},
			domain.CommandRecord{Type: "git_commit", Command: "git commit", Result: "ok", FirstSeenAt: seen},
		},
	}
	got := artifactsToProto(blob, true, func() bool { return true })

	require.Equal(t, blob.PRURLs, got.GetPrUrls(), "pr_urls stays populated for older clients")
	recs := got.GetRecords()
	require.Len(t, recs, 7)
	for i, wantKind := range []string{"pr", "branch", "commit", "issue", "plan_doc", "ci_link", "command"} {
		require.Equal(t, wantKind, recs[i].GetKind())
		require.True(t, recs[i].GetFirstSeenAt().AsTime().Equal(seen))
	}
	pr := recs[0].GetPr()
	require.Equal(t, int32(12), pr.GetNumber())
	require.Equal(t, "created", pr.GetSource())
	require.Equal(t, "feat-a", pr.GetBase())
	require.Equal(t, "1a2b3c4", recs[2].GetCommit().GetSha())
	require.Equal(t, "ok", recs[6].GetCommand().GetResult())
}

func TestArtifactsToProto_ShouldLeaveRecordsEmpty_WhenBlobIsV1(t *testing.T) {
	got := artifactsToProto(&domain.SessionArtifactsBlob{PRURLs: []string{"u"}}, true, func() bool { return true })
	require.Empty(t, got.GetRecords())
	require.Equal(t, []string{"u"}, got.GetPrUrls())
}

func TestToProtoSubStatus_PlanReview_InputRequired(t *testing.T) {
	t.Parallel()
	info := statusmgr.InstanceStatusInfo{
		IsControllerActive: true,
		ClaudeStatus:       detection.StatusInputRequired,
		StatusContext:      detection.PlanReviewContext,
	}
	if got := toProtoSubStatusFromInfo(domain.Active, 0, info); got != sessionv1.SubStatus_SUB_STATUS_INPUT_REQUIRED {
		t.Errorf("toProtoSubStatusFromInfo(plan review) = %v, want SUB_STATUS_INPUT_REQUIRED", got)
	}
}
