package sessioncreate

import (
	"os"
	"testing"

	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
)

// TestMain also doubles as the fake stdio wrapper (see remote_command_integration_test.go).
// It gives this binary a temp HOME, so config and state stay out of the
// developer's, and server/services' driver-leak check.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == stdioHelperArg {
		os.Exit(runStdioRelay(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == sshStubArg {
		os.Exit(runSSHStub(os.Args[2:]))
	}
	cleanup, err := svctest.UseTempHome()
	if err != nil {
		panic(err)
	}
	code := svctest.Main(m, func() {})
	cleanup()
	os.Exit(code)
}
