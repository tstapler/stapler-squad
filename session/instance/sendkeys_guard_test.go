package instance

import (
	"testing"

	"github.com/tstapler/stapler-squad/session/sendkeysguard"
)

// BUG-031: content and Enter must never share one SendKeys write.
func TestInstancePackage_NoDirectSendKeysPlusEnterConcatenation(t *testing.T) {
	t.Parallel()
	sendkeysguard.CheckNoSingleWriteEnterConcatenation(t, ".")
}
