package session

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/domain"
)

// A caller that moves an item into review must say how a human learns of it:
// "swallowed status transition" (an escalation with only a log line) recurred
// because nothing forced the choice. See docs/tasks/backlog-feature-improvement.md.
func TestTransitionCallerAudit_EveryAgentAndSystemCallerEnteringReviewDeclaresASurface(t *testing.T) {
	t.Parallel()
	for _, c := range domain.TransitionCallers() {
		if c.Forwarding || c.Class == domain.ClassOperator {
			continue
		}
		entersReview := false
		for _, e := range c.Edges {
			entersReview = entersReview || e.To == domain.BacklogStatusReview
		}
		if !entersReview {
			require.Emptyf(t, c.Surface, "%s never enters review, so it must not declare a surface", c.Name)
			continue
		}
		require.Containsf(t, []domain.SurfacePolicy{domain.SurfaceReviewFlow, domain.SurfaceNotifies}, c.Surface,
			"%s enters review without declaring how a human learns of it (set Surface in transition_callers.go)", c.Name)
	}
}
