package domain

import "testing"

func TestClassifyLifecycleExitReason_should_MapEachRawReason_When_Classified(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"operator-destroy":          EndReasonKilled,
		"dead-pane-exited-normally": EndReasonClean,
		"dead-pane-crashed:137":     EndReasonCrash,
		"reconcile-session-missing": EndReasonCrash,
		"pty-eof":                   EndReasonCrash,
		"":                          EndReasonUnknown,
		"something-new":             EndReasonUnknown,
	}
	for raw, want := range cases {
		raw, want := raw, want
		t.Run(raw, func(t *testing.T) {
			t.Parallel()
			if got := ClassifyLifecycleExitReason(raw); got != want {
				t.Fatalf("ClassifyLifecycleExitReason(%q) = %q, want %q", raw, got, want)
			}
		})
	}
}
