package remotespec

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestProbeReport_should_FailOnlyOnFailStep_When_WarnsPresent(t *testing.T) {
	t.Parallel()
	r := ProbeReport{Steps: []ProbeStep{
		{ID: StepWrapperFound, Outcome: OutcomePass},
		{ID: StepApprovals, Outcome: OutcomeWarn, Cause: "socat missing"},
	}}
	assert.False(t, r.Failed())
	s, ok := r.Step(StepApprovals)
	assert.True(t, ok)
	assert.Equal(t, "socat missing", s.Cause)
	_, ok = r.Step(StepHostKey)
	assert.False(t, ok)

	r.Steps = append(r.Steps, ProbeStep{ID: StepTmuxGit, Outcome: OutcomeFail, Cause: "git not found"})
	assert.True(t, r.Failed())
}

func TestProbeStepConstructors_should_SetOutcomeAndCause(t *testing.T) {
	t.Parallel()
	assert.Equal(t, ProbeStep{ID: StepHostKey, Outcome: OutcomePass}, PassStep(StepHostKey))
	assert.Equal(t, ProbeStep{ID: StepHostKey, Outcome: OutcomeFail, Cause: "c"}, FailStep(StepHostKey, "c"))
	assert.Equal(t, ProbeStep{ID: StepHostKey, Outcome: OutcomeSkipped, Cause: "c"}, SkipStep(StepHostKey, "c"))
	assert.Equal(t, ProbeStep{ID: StepHostKey, Outcome: OutcomeWarn, Cause: "c"}, WarnStep(StepHostKey, "c"))
}
