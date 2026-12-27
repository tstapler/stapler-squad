package detection

import "testing"

// IsIdleStatus is the allowlist the scroll gate and the autonomous driver share: a new
// DetectedStatus is not idle until it is added here.
func TestIsIdleStatus_should_AllowOnlyIdleReadyAndSuccess(t *testing.T) {
	t.Parallel()
	want := map[DetectedStatus]bool{
		StatusIdle:    true,
		StatusReady:   true,
		StatusSuccess: true,
	}
	all := []DetectedStatus{
		StatusUnknown, StatusReady, StatusProcessing, StatusNeedsApproval, StatusInputRequired, StatusError,
		StatusTestsFailing, StatusIdle, StatusExecuting, StatusSuccess, StatusWaitingForAgent, StatusCompacting,
	}
	for _, s := range all {
		if got := IsIdleStatus(s); got != want[s] {
			t.Errorf("IsIdleStatus(%d) = %v, want %v", s, got, want[s])
		}
	}
}
