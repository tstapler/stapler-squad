package instance

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/sessionevents"
)

func TestSessionActivity_Should_AdvanceWithEventLogFlagOff_When_OutputArrives(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "activity", Status: domain.Active})
	at := time.Date(2026, 10, 24, 14, 2, 11, 0, time.UTC)

	inst.Touch(sessionevents.SessionEventOutput, at)
	assert.Equal(t, at, inst.Snapshot().LastMeaningfulChangeAt)

	inst.Touch(sessionevents.SessionEventOutput, at.Add(-time.Minute))
	assert.Equal(t, at, inst.Snapshot().LastMeaningfulChangeAt, "never moves backwards")
}
