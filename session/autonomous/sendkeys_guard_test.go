package autonomous

import (
	"testing"

	"github.com/tstapler/stapler-squad/session/sendkeysguard"
)

// BUG-031: content and Enter must never share one SendKeys write.
func TestAutonomousPackage_NoDirectSendKeysPlusEnterConcatenation(t *testing.T) {
	t.Parallel()
	sendkeysguard.CheckNoSingleWriteEnterConcatenation(t, ".")
}
