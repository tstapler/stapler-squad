package triage

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tstapler/stapler-squad/session/headless"
)

func TestContinueTriage_should_ReportUnpriced_When_CallHasNoResult(t *testing.T) {
	t.Parallel()
	h := &TriageHandlers{shutdownCtx: context.Background()}
	pool := headless.NewPoolWithRunner(headless.PoolConfig{}, headless.NewFakeRunner("no result line\n"))

	raw, cost, priced := h.continueTriageAfterStatus(pool, "item", "prompt", "", "", "prior")

	assert.Equal(t, "prior", raw)
	assert.Zero(t, cost)
	assert.False(t, priced)
}

func TestContinueTriage_should_UseAFreshSession_When_Calling(t *testing.T) {
	t.Parallel()
	h := &TriageHandlers{shutdownCtx: context.Background()}
	pool := &fakeHeadlessPool{}

	h.continueTriageAfterStatus(pool, "item", "prompt", "", "", "prior")

	assert.True(t, pool.firstCall().opts.FreshSession)
}
