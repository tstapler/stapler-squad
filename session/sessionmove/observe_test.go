package sessionmove

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStartMove_should_ReportEveryPhaseOnBothSides_When_MoveCompletes(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, randomBytes(t, 1<<10))
	var mu sync.Mutex
	var seen []string
	rec := func(side, phase string, err error) {
		assert.NoError(t, err)
		mu.Lock()
		seen = append(seen, side+":"+phase)
		mu.Unlock()
	}
	a.svc.Observe, b.svc.Observe = rec, rec

	_, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.NoError(t, err)
	mu.Lock()
	defer mu.Unlock()
	assert.Contains(t, seen, "source:FINALIZED")
	assert.Contains(t, seen, "target:ACTIVE")
}
