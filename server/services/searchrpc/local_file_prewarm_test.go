package searchrpc

import (
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/server/services/fsops"
)

// Making the service starts reading the credential directories, so the first request finds them in progress.
func TestNewLocalFileService_ShouldStartThePrewarmWhenMade(t *testing.T) {
	t.Parallel()
	called := make(chan struct{}, 1)

	newLocalFileService(fsops.BrowsePolicy{}, func() { called <- struct{}{} })

	select {
	case <-called:
	case <-time.After(5 * time.Second):
		t.Fatal("the credential walk was not started")
	}
}
