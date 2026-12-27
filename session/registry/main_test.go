package registry

import (
	"os"
	"testing"

	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
)

// TestMain installs no-op backends so instances can be built without session's init().
func TestMain(m *testing.M) {
	instance.InstallHermeticHooksForTest()
	os.Exit(sessiontest.Main(m))
}
