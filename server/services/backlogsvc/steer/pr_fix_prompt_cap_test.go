package steer

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/session/markerstore"
)

func TestCommentPromptCount_should_ForgetPromptsOlderThanTheWindow(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	marker := func(age time.Duration) markerstore.FlowMarkerData {
		return markerstore.FlowMarkerData{Value: commentMarkerPrefix("s") + "lead|x", PRNumber: 7, CreatedAt: now.Add(-age)}
	}
	markers := []markerstore.FlowMarkerData{marker(25 * time.Hour), marker(23 * time.Hour), marker(time.Hour)}

	assert.Equal(t, 2, commentPromptCount(markers, 7, "s", []string{"lead"}, now))
}
