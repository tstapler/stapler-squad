package claudeconfig

import (
	"testing"
	"time"
)

// Making the service starts the credential walk, so the first request finds it running.
func TestNewConfigService_ShouldStartThePrewarmWhenMade(t *testing.T) {
	t.Parallel()
	called := make(chan struct{}, 1)

	newConfigService(func() { called <- struct{}{} })

	select {
	case <-called:
	case <-time.After(5 * time.Second):
		t.Fatal("the credential walk was not started")
	}
}
