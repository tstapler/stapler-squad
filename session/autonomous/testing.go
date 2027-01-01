package autonomous

import "testing"

// TestSetAutonomousDriverRunID gives an unstarted driver a run id, so a service
// test can tell two registered drivers apart without a headless pool.
func TestSetAutonomousDriverRunID(t *testing.T, d *AutonomousDriver, id uint64) {
	t.Helper()
	d.runID.Store(id)
}

// TestFinishAutonomousDriver marks an unstarted driver as having run and exited.
func TestFinishAutonomousDriver(t *testing.T, d *AutonomousDriver) {
	t.Helper()
	done := make(chan struct{})
	close(done)
	d.mu.Lock()
	d.done = done
	d.mu.Unlock()
}
