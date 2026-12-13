package session

import (
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/claudectl"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	queuepkg "github.com/tstapler/stapler-squad/session/queue"
	"github.com/tstapler/stapler-squad/session/statusmgr"
)

// fakeStatusProvider is a test double for StatusProvider that returns predetermined statuses.
type fakeStatusProvider struct {
	statuses map[string]statusmgr.InstanceStatusInfo
}

func (f *fakeStatusProvider) GetStatus(inst statusmgr.StatusSubject) statusmgr.InstanceStatusInfo {
	if s, ok := f.statuses[inst.GetTitle()]; ok {
		return s
	}
	return statusmgr.InstanceStatusInfo{}
}

func (f *fakeStatusProvider) GetController(instanceTitle string) (*claudectl.ClaudeController, bool) {
	return nil, false
}

// fakeContentProvider is a test double for ContentProvider that returns predetermined content.
type fakeContentProvider struct {
	content map[string]string
}

func (f *fakeContentProvider) GetContent(inst *instance.Instance, _ statusmgr.InstanceStatusInfo, _ map[string]time.Time) string {
	return f.content[inst.Title]
}

func (f *fakeContentProvider) EvictInstance(title string) {
	delete(f.content, title)
}

func newFakeContentProvider(content map[string]string) *fakeContentProvider {
	return &fakeContentProvider{content: content}
}

func newFakeStatusProvider(statuses map[string]statusmgr.InstanceStatusInfo) *fakeStatusProvider {
	return &fakeStatusProvider{statuses: statuses}
}

// makeStartedInstance creates a minimal started Instance for StartupScanner tests.
func makeStartedInstance(title string) *instance.Instance {
	inst := instance.NewWithData(fields.Data{
		Title:  title,
		UUID:   "uuid-" + title,
		Status: domain.Active,
	})
	inst.MarkStarted()
	return inst
}

// TestStartupScanner_Scan_AddsSessionWithApprovalPrompt verifies that Scan() adds
// a session to the review queue when terminal content contains an approval prompt.
// This is the end-to-end regression for AC-1: startup scan detects approval without
// user navigation.
func TestStartupScanner_Scan_AddsSessionWithApprovalPrompt(t *testing.T) {
	t.Parallel()
	inst := makeStartedInstance("session-with-approval")
	approvalContent := "Do you want to allow reading /etc/hosts?\nYes, allow once\nNo"

	statusProvider := newFakeStatusProvider(map[string]statusmgr.InstanceStatusInfo{
		inst.Title: {IsControllerActive: false},
	})
	contentProvider := newFakeContentProvider(map[string]string{
		inst.Title: approvalContent,
	})

	queue := queuepkg.NewReviewQueue()
	scanner := NewStartupScanner(statusProvider, contentProvider)
	added := scanner.Scan([]*instance.Instance{inst}, queue)

	if added == 0 {
		t.Fatal("expected session with approval prompt to be added to review queue")
	}
	item, exists := queue.Get(inst.Title)
	if !exists {
		t.Fatal("expected session in review queue")
	}
	if item.Reason != queuepkg.ReasonApprovalPending {
		t.Errorf("expected reason %s, got %s", queuepkg.ReasonApprovalPending, item.Reason)
	}
}

// TestStartupScanner_Scan_SkipsSessionWithNoApproval verifies AC-2: a recently-active
// session (no approval prompt, no idle/stale threshold) is NOT added to the review queue.
// UpdatedAt and LastMeaningfulOutput are set to now to prevent idle/staleness triggers.
func TestStartupScanner_Scan_SkipsSessionWithNoApproval(t *testing.T) {
	t.Parallel()
	inst := makeStartedInstance("active-session-no-approval")
	now := time.Now()
	inst.UpdatedAt = now            // prevents idle threshold (5s)
	inst.LastMeaningfulOutput = now // prevents staleness threshold (2min)
	inst.SyncAtomicTimestamps()     // keep atomic shadow in sync — Determine() reads it lock-free

	statusProvider := newFakeStatusProvider(map[string]statusmgr.InstanceStatusInfo{
		inst.Title: {IsControllerActive: false},
	})
	contentProvider := newFakeContentProvider(map[string]string{
		inst.Title: "$ go test ./...\nok  github.com/example/project 0.042s\n",
	})

	queue := queuepkg.NewReviewQueue()
	scanner := NewStartupScanner(statusProvider, contentProvider)
	added := scanner.Scan([]*instance.Instance{inst}, queue)

	if added != 0 {
		t.Errorf("expected 0 sessions added for recently-active session, got %d (false positive)", added)
	}
	if _, exists := queue.Get(inst.Title); exists {
		t.Error("recently-active session with no prompt must not appear in review queue")
	}
}

// TestStartupScanner_Scan_SkipsPausedInstances verifies that paused sessions
// are not evaluated during startup scan.
func TestStartupScanner_Scan_SkipsPausedInstances(t *testing.T) {
	t.Parallel()
	inst := instance.NewWithData(fields.Data{
		Title:  "paused-session",
		Status: domain.Paused,
	})
	inst.MarkStarted()

	approvalContent := "Yes, allow once"
	statusProvider := newFakeStatusProvider(map[string]statusmgr.InstanceStatusInfo{})
	contentProvider := newFakeContentProvider(map[string]string{
		inst.Title: approvalContent,
	})

	queue := queuepkg.NewReviewQueue()
	scanner := NewStartupScanner(statusProvider, contentProvider)
	added := scanner.Scan([]*instance.Instance{inst}, queue)

	if added != 0 {
		t.Errorf("paused session must not be scanned, got %d additions", added)
	}
}

// TestStartupScanner_Scan_ControllerActiveWithApproval verifies that a session
// whose active controller reports StatusNeedsApproval is added to the queue.
func TestStartupScanner_Scan_ControllerActiveWithApproval(t *testing.T) {
	t.Parallel()
	inst := makeStartedInstance("controller-approval-session")

	statusProvider := newFakeStatusProvider(map[string]statusmgr.InstanceStatusInfo{
		inst.Title: {
			IsControllerActive: true,
			ClaudeStatus:       detection.StatusNeedsApproval,
		},
	})
	contentProvider := newFakeContentProvider(map[string]string{
		inst.Title: "",
	})

	queue := queuepkg.NewReviewQueue()
	scanner := NewStartupScanner(statusProvider, contentProvider)
	added := scanner.Scan([]*instance.Instance{inst}, queue)

	if added == 0 {
		t.Fatal("session with active controller reporting NeedsApproval must be added to queue")
	}
	item, exists := queue.Get(inst.Title)
	if !exists {
		t.Fatal("session must be in queue")
	}
	if item.Reason != queuepkg.ReasonApprovalPending {
		t.Errorf("expected reason %s, got %s", queuepkg.ReasonApprovalPending, item.Reason)
	}
}

// TestStartupScanner_Scan_MultipleSessionsMixedState verifies that Scan() correctly
// partitions a mixed set of instances: sessions with approval prompts are added,
// recently-active sessions with no prompts are not.
func TestStartupScanner_Scan_MultipleSessionsMixedState(t *testing.T) {
	t.Parallel()
	needsApproval := makeStartedInstance("needs-approval")
	// activeSession has fresh timestamps so idle/staleness thresholds won't trigger.
	activeSession := makeStartedInstance("active-no-prompt")
	now := time.Now()
	activeSession.UpdatedAt = now
	activeSession.LastMeaningfulOutput = now
	activeSession.SyncAtomicTimestamps() // keep atomic shadow in sync — Determine() reads it lock-free
	inputRequired := makeStartedInstance("input-required")

	statusProvider := newFakeStatusProvider(map[string]statusmgr.InstanceStatusInfo{
		needsApproval.Title: {IsControllerActive: false},
		activeSession.Title: {IsControllerActive: false},
		inputRequired.Title: {IsControllerActive: false},
	})
	contentProvider := newFakeContentProvider(map[string]string{
		needsApproval.Title: "Do you want to allow this action?\nYes, allow once",
		activeSession.Title: "$ go build ./...\nok",
		inputRequired.Title: "Please enter your name: ",
	})

	queue := queuepkg.NewReviewQueue()
	scanner := NewStartupScanner(statusProvider, contentProvider)
	added := scanner.Scan([]*instance.Instance{needsApproval, activeSession, inputRequired}, queue)

	if added < 1 {
		t.Errorf("expected at least 1 session added, got %d", added)
	}
	if _, ok := queue.Get(activeSession.Title); ok {
		t.Error("recently-active session with no prompt must not appear in queue (false positive)")
	}
	if _, ok := queue.Get(needsApproval.Title); !ok {
		t.Error("approval session must appear in queue")
	}
}

// TestScan_SkipsHiddenInstance_ForSuppressedReasonsOnly verifies that StartupScanner.Scan
// relies entirely on Determine()'s reason-scoped Hidden gate (session/review_queue_determiner.go)
// rather than adding its own Hidden check. A Hidden instance whose status is TaskComplete-shaped
// must NOT be added (added == 0), while a Hidden instance whose status is ErrorState-shaped MUST
// still be added (added == 1) — the deliberate safety-net narrowing: no other durable detector
// watches a still-alive, stuck-in-error Hidden review session.
func TestScan_SkipsHiddenInstance_ForSuppressedReasonsOnly(t *testing.T) {
	t.Parallel()
	t.Run("task_complete_suppressed_for_hidden", func(t *testing.T) {
		t.Parallel()
		inst := makeStartedInstance("hidden-task-complete")
		inst.Hidden = true

		statusProvider := newFakeStatusProvider(map[string]statusmgr.InstanceStatusInfo{
			inst.Title: {
				IsControllerActive: true,
				ClaudeStatus:       detection.StatusSuccess,
			},
		})
		contentProvider := newFakeContentProvider(map[string]string{
			inst.Title: "",
		})

		queue := queuepkg.NewReviewQueue()
		scanner := NewStartupScanner(statusProvider, contentProvider)
		added := scanner.Scan([]*instance.Instance{inst}, queue)

		if added != 0 {
			t.Errorf("expected 0 sessions added for Hidden instance with TaskComplete-shaped status, got %d", added)
		}
		if _, exists := queue.Get(inst.Title); exists {
			t.Error("Hidden instance with ReasonTaskComplete must not appear in review queue")
		}
	})

	t.Run("error_state_not_suppressed_for_hidden", func(t *testing.T) {
		t.Parallel()
		inst := makeStartedInstance("hidden-error-state")
		inst.Hidden = true

		statusProvider := newFakeStatusProvider(map[string]statusmgr.InstanceStatusInfo{
			inst.Title: {
				IsControllerActive: true,
				ClaudeStatus:       detection.StatusError,
			},
		})
		contentProvider := newFakeContentProvider(map[string]string{
			inst.Title: "",
		})

		queue := queuepkg.NewReviewQueue()
		scanner := NewStartupScanner(statusProvider, contentProvider)
		added := scanner.Scan([]*instance.Instance{inst}, queue)

		if added != 1 {
			t.Errorf("expected 1 session added for Hidden instance with ErrorState-shaped status (safety net), got %d", added)
		}
		item, exists := queue.Get(inst.Title)
		if !exists {
			t.Fatal("Hidden instance with ReasonErrorState must appear in review queue")
		}
		if item.Reason != queuepkg.ReasonErrorState {
			t.Errorf("expected reason %s, got %s", queuepkg.ReasonErrorState, item.Reason)
		}
	})
}

// TestStartupScanner_Scan_SkipsArchivedInstance verifies AC: a soft-archived
// session (ArchivedAt set, e.g. by archiveItemWorkSessions superseding a prior
// round) with a long-dead pane is never re-added to the review queue on server
// restart — regression for the stale "No activity for Xh Ym" notification
// pileup on archived work sessions.
func TestStartupScanner_Scan_SkipsArchivedInstance(t *testing.T) {
	t.Parallel()
	inst := makeStartedInstance("archived-session")
	archivedAt := time.Now().Add(-201 * time.Hour)
	inst.ArchivedAt = &archivedAt
	// Old timestamps simulate a pane that's been dead since well past the
	// staleness threshold, the exact shape that used to trigger ReasonStale.
	inst.UpdatedAt = archivedAt
	inst.LastMeaningfulOutput = archivedAt
	inst.SyncAtomicTimestamps()

	statusProvider := newFakeStatusProvider(map[string]statusmgr.InstanceStatusInfo{
		inst.Title: {IsControllerActive: false},
	})
	contentProvider := newFakeContentProvider(map[string]string{
		inst.Title: "",
	})

	queue := queuepkg.NewReviewQueue()
	scanner := NewStartupScanner(statusProvider, contentProvider)
	added := scanner.Scan([]*instance.Instance{inst}, queue)

	if added != 0 {
		t.Errorf("expected 0 sessions added for archived instance, got %d", added)
	}
	if _, exists := queue.Get(inst.Title); exists {
		t.Error("archived instance must not appear in review queue")
	}
}

// TestStartupScanner_Scan_EmptyInstanceList verifies graceful handling of an empty list.
func TestStartupScanner_Scan_EmptyInstanceList(t *testing.T) {
	t.Parallel()
	statusProvider := newFakeStatusProvider(map[string]statusmgr.InstanceStatusInfo{})
	contentProvider := newFakeContentProvider(map[string]string{})

	queue := queuepkg.NewReviewQueue()
	scanner := NewStartupScanner(statusProvider, contentProvider)
	added := scanner.Scan([]*instance.Instance{}, queue)

	if added != 0 {
		t.Errorf("expected 0 added for empty list, got %d", added)
	}
}

func TestStartupScanner_Should_ReadOptionsFromSamePerCycleSourceAsPoller_When_FirstCycleRuns(t *testing.T) {
	t.Parallel()
	insts := []*instance.Instance{makeStartedInstance("scan-opts-a"), makeStartedInstance("scan-opts-b")}
	rec := &optsRecordingDeterminer{}
	scanner := NewStartupScanner(newFakeStatusProvider(nil), newFakeContentProvider(nil))
	scanner.determiner = rec

	var reads int
	source := func() (DeterminerOptions, RuleOptions) {
		reads++
		return DeterminerOptions{ProseQuestion: true, IdleClockOutput: true}, RuleOptions{}
	}
	scanner.SetOptionsSource(source)
	scanner.Scan(insts, queuepkg.NewReviewQueue())

	if reads != 1 {
		t.Errorf("source reads = %d, want 1 per Scan", reads)
	}
	want := DeterminerOptions{ProseQuestion: true, IdleClockOutput: true}
	if len(rec.seen) != 2 || rec.seen[0] != want || rec.seen[1] != want {
		t.Errorf("determiner saw %+v, want both = %+v", rec.seen, want)
	}
}
