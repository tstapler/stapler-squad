//go:build !windows

package ptydiscovery

import (
	"syscall"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/testutil/wait"
)

// A running and a SIGSTOPped private child must map to different statuses per pid,
// which pins the pid and state column indexes in batchProcessStates.
func TestBatchProcessStates_StoppedAndRunningChildrenMapPerPID(t *testing.T) {
	t.Parallel()
	runningPID, stoppedPID := startParkedChild(t), startParkedChild(t)
	if err := syscall.Kill(stoppedPID, syscall.SIGSTOP); err != nil {
		t.Skipf("cannot SIGSTOP child: %v", err)
	}

	var got map[int]PTYStatus
	defer func() {
		if t.Failed() {
			t.Logf("last ps states: %v", got)
		}
	}()
	wait.RequireWithinPolls(t, func() bool {
		got = batchProcessStates([]int{runningPID, stoppedPID})
		return got[stoppedPID] == PTYIdle && got[runningPID] == PTYReady
	}, 500, 10*time.Millisecond, "children never reported as stopped=Idle, running=Ready")
}
