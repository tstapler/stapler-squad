package domain

import "testing"

func TestClassifyLifecycleExitReason_should_MapEachRawReason_When_Classified(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"operator-destroy":                                  EndReasonKilled,
		ExitReasonPaneKilled:                                EndReasonKilled,
		ExitReasonIdleStop:                                  EndReasonIdleTimeout,
		"dead-pane-exited-normally":                         EndReasonClean,
		"dead-pane-crashed: exit code 137":                  EndReasonCrash,
		DeadPaneExitReason(0, ""):                           EndReasonClean,
		DeadPaneExitReason(2, ""):                           EndReasonCrash,
		DeadPaneExitReason(0, "KILL"):                       EndReasonCrash,
		"reconcile-session-missing":                         EndReasonCrash,
		"crash: process exited unexpectedly":                EndReasonCrash,
		"exited: code=0":                                    EndReasonClean,
		"exited: code=1":                                    EndReasonCrash,
		"exited: code=unknown":                              EndReasonUnknown,
		"pty-eof":                                           EndReasonUnknown,
		"control-mode-%exit":                                EndReasonUnknown,
		"control-mode-pipe-closed":                          EndReasonUnknown,
		"session-closed":                                    EndReasonUnknown,
		"reconnect failed: pane no longer exists in tymuxd": EndReasonUnknown,
	}
	for raw, want := range cases {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()
			got, known := LookupLifecycleExitReason(raw)
			if got != want || !known {
				t.Fatalf("LookupLifecycleExitReason(%q) = %q, %v; want %q, known", raw, got, known, want)
			}
		})
	}
	for _, raw := range []string{"", "something-new", "exited: code=nope"} {
		if got, known := LookupLifecycleExitReason(raw); got != EndReasonUnknown || known {
			t.Errorf("LookupLifecycleExitReason(%q) = %q, %v; want unknown, not known", raw, got, known)
		}
	}
}

func TestEndReasonForStop_should_DecideEveryStopReason_When_Mapped(t *testing.T) {
	t.Parallel()
	want := map[StopReason]string{
		StopReasonDone:               EndReasonClean,
		StopReasonMaxTurns:           EndReasonTurnCap,
		StopReasonStartupTimeout:     EndReasonIdleTimeout,
		StopReasonStaleWork:          EndReasonIdleTimeout,
		StopReasonDeadPane:           EndReasonCrash,
		StopReasonCancelledExternal:  EndReasonKilled,
		StopReasonCancelledShutdown:  EndReasonUnknown,
		StopReasonOrchestratorError:  EndReasonUnknown,
		StopReasonSubmitFailed:       EndReasonUnknown,
		StopReasonLeaseTimeout:       EndReasonUnknown,
		StopReasonRateLimitExhausted: EndReasonUnknown,
		StopReasonPanic:              EndReasonUnknown,
		StopReasonLoopDetected:       EndReasonUnknown,
		StopReasonUnsentText:         EndReasonUnknown,
	}
	for _, r := range AllStopReasons {
		expected, ok := want[r]
		if !ok {
			t.Errorf("stop reason %q has no expected end_reason", r)
			continue
		}
		if got := EndReasonForStop(r, StopSnapshot{PaneDead: true, ExitCode: 1}); got != expected {
			t.Errorf("EndReasonForStop(%q) = %q, want %q", r, got, expected)
		}
	}
	if got := EndReasonForStop(StopReasonDeadPane, StopSnapshot{PaneDead: true}); got != EndReasonClean {
		t.Errorf("a pane that exited 0 = %q, want clean", got)
	}
}
