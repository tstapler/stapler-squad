package instance

import (
	"testing"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/tagging"
)

// A session restored from storage keeps what makes it unattended.
func TestRunsUnattended_should_SurviveARestore_When_TheSessionWasSavedWithItsRoleMarkers(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		data domain.InstanceData
		want bool
	}{
		"ordinary":     {domain.InstanceData{}, false},
		"workflow run": {domain.InstanceData{WorkflowID: "wf-1"}, true},
		"work tag":     {domain.InstanceData{Tags: []string{tagging.TagBacklogWork}}, true},
		"one-shot":     {domain.InstanceData{OneShot: true}, true},
		"autonomous":   {domain.InstanceData{AutonomousMode: true}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tc.data.Title, tc.data.Path, tc.data.Status = "restored", t.TempDir(), domain.Paused
			restored, err := FromInstanceData(tc.data)
			if err != nil {
				t.Fatal(err)
			}
			if got := restored.RunsUnattended(); got != tc.want {
				t.Fatalf("restored RunsUnattended = %v, want %v", got, tc.want)
			}
			again, err := FromInstanceData(restored.ToInstanceData())
			if err != nil {
				t.Fatal(err)
			}
			if got := again.RunsUnattended(); got != tc.want {
				t.Fatalf("after a second round trip = %v, want %v", got, tc.want)
			}
		})
	}
}
