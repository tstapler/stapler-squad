package unfinished

import (
	"sort"
	"time"

	pkgevents "github.com/tstapler/stapler-squad/pkg/events"
)

const (
	// EventUnfinishedWorkUpdated is published when a worktree scan result changes.
	EventUnfinishedWorkUpdated pkgevents.EventType = "unfinished.work_updated"
	// EventUnfinishedWorkRemoved is published when a worktree is dismissed/snoozed/gone.
	EventUnfinishedWorkRemoved pkgevents.EventType = "unfinished.work_removed"
	// EventUnfinishedScanCompleted is published after each full scan pass.
	EventUnfinishedScanCompleted pkgevents.EventType = "unfinished.scan_completed"
)

// UnfinishedEvent extends pkgevents.Event with extra fields for unfinished-work events.
// It reuses the existing pkgevents.Event type by embedding the ScanResult in Context.
type UnfinishedEvent struct {
	pkgevents.Event
	ScanResult  ScanResult
	CompletedAt time.Time
}

func newUnfinishedWorkUpdatedEvent(r ScanResult) *pkgevents.Event {
	return &pkgevents.Event{
		Type:      EventUnfinishedWorkUpdated,
		Timestamp: time.Now(),
		Context:   r.RepoPath + "|" + r.Branch,
		// The service handler retrieves the actual ScanResult from the Scanner.
	}
}

func (s *Scanner) markAnswered(repoPath string) {
	s.lastScanDone.Store(time.Now().UnixNano())
	if _, tracked := s.repoSet.Load(repoPath); tracked {
		s.answered.Store(repoPath, struct{}{})
	}
}

// clearListFailure makes a repo that lists again unanswered until its results are published.
func (s *Scanner) clearListFailure(repoPath string) {
	if _, failed := s.listFailed.Load(repoPath); failed {
		s.answered.Delete(repoPath) // before the failure: SnapshotCompletion reads them in the other order
		s.listFailed.Delete(repoPath)
	}
}

// SnapshotCompletion reports whether GetAllResults is an answer rather than a pending one: every
// tracked repo has published, or none is tracked. completedAt is zero when nothing has been scanned;
// failedRepos lists, sorted, the repos whose worktrees could not be listed.
func (s *Scanner) SnapshotCompletion() (completedAt time.Time, failedRepos []string, final bool) {
	final = true
	s.repoSet.Range(func(key, _ any) bool {
		repoPath, _ := key.(string)
		_, failed := s.listFailed.Load(repoPath)
		if _, ok := s.answered.Load(repoPath); !ok {
			final = false
		} else if failed {
			failedRepos = append(failedRepos, repoPath)
		}
		return final
	})
	if ns := s.lastScanDone.Load(); ns != 0 {
		completedAt = time.Unix(0, ns)
	}
	sort.Strings(failedRepos)
	return completedAt, failedRepos, final
}

func newScanCompletedEvent() *pkgevents.Event {
	return &pkgevents.Event{
		Type:      EventUnfinishedScanCompleted,
		Timestamp: time.Now(),
	}
}
