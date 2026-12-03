package pane

import (
	"os"
	"testing"

	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
	"github.com/tstapler/stapler-squad/session/sendkeysguard"
)

// TestMain clears ambient state env so nothing here reads the host's own session state.
func TestMain(m *testing.M) {
	os.Exit(sessiontest.Main(m))
}

// BUG-031: content and Enter must never share one SendKeys write.
func TestPanePackage_NoDirectSendKeysPlusEnterConcatenation(t *testing.T) {
	t.Parallel()
	sendkeysguard.CheckNoSingleWriteEnterConcatenation(t, ".")
}
