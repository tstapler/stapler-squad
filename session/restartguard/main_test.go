package restartguard

import (
	"os"
	"testing"

	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
)

// TestMain clears ambient state env so nothing here reads the host's own session state.
func TestMain(m *testing.M) {
	os.Exit(sessiontest.Main(m))
}
