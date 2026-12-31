package session

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/queue"
	"github.com/tstapler/stapler-squad/session/statusmgr"
)

func TestDeterminer_PlanReview_InputRequired(t *testing.T) {
	t.Parallel()
	screen, err := os.ReadFile("detection/testdata/claude_plan_review_idle.txt")
	require.NoError(t, err)

	for name, tc := range map[string]struct {
		content string
		info    statusmgr.InstanceStatusInfo
	}{
		"controller-less": {content: string(screen)},
		"controller": {info: statusmgr.InstanceStatusInfo{
			IsControllerActive: true,
			ClaudeStatus:       detection.StatusInputRequired,
			StatusContext:      detection.PlanReviewContext,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst := instance.NewWithData(fields.Data{Title: "test", UUID: "uuid", Status: domain.Active})
			inst.MarkStarted()
			inst.LastMeaningfulOutput = time.Now().Add(-time.Second)
			inst.UpdatedAt = time.Now()
			inst.SyncAtomicTimestamps()

			result := NewDefaultStatusDeterminer(DefaultReviewQueuePollerConfig()).
				Determine(inst, tc.content, tc.info, detection.NewStatusDetector(), DeterminerOptions{})

			assert.Equal(t, DetectionActionAdd, result.Action)
			assert.Equal(t, queue.ReasonInputRequired, result.Reason)
			assert.Equal(t, detection.PlanReviewContext, result.Context)
		})
	}
}
