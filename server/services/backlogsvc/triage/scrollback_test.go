package triage

import (
	"sync"
	"testing"

	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/scrollback"
)

// TestBacklogService_ScrollbackManager_ConcurrentSetAndGet_NoRace is a regression test
// for a real data race: BacklogService.scrollbackManager used to be a bare, unguarded
// field, set via SetScrollbackManager and read directly by TriggerReReview. In
// production, server/dependencies.go wires SetScrollbackManager well after the HTTP
// server can already be serving TriggerReReview RPCs (the server starts controllers
// and begins accepting requests before all dependency wiring, including
// SetScrollbackManager, completes), so the field is genuinely read and written
// concurrently. This test concurrently calls SetScrollbackManager and the internal
// getScrollbackManager (the same accessor TriggerReReview now uses) many times; run
// with `go test -race`, it fails on the pre-fix bare field and passes once the field
// is guarded by scrollbackMu.
func TestBacklogService_ScrollbackManager_ConcurrentSetAndGet_NoRace(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := newTestHandlers(t, storage)

	sm1 := scrollback.NewScrollbackManager(scrollback.DefaultScrollbackConfig())
	sm2 := scrollback.NewScrollbackManager(scrollback.DefaultScrollbackConfig())

	var wg sync.WaitGroup
	const n = 100
	for i := 0; i < n; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				svc.SetScrollbackManager(sm1)
			} else {
				svc.SetScrollbackManager(sm2)
			}
		}(i)
		go func() {
			defer wg.Done()
			_ = svc.getScrollbackManager()
		}()
	}
	wg.Wait()
}
