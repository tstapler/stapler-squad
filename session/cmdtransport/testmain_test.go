package cmdtransport

import (
	"fmt"
	"os"
	"testing"

	"go.uber.org/goleak"
)

// helperCoverDir is set once before any test runs; under -cover the helper
// re-exec needs a GOCOVERDIR or it prints a warning onto the stderr under test.
var helperCoverDir string

// TestMain doubles as the helper-process entry: a re-exec of the test binary
// with helperEnvKey set runs a fake wrapper instead of the tests.
func TestMain(m *testing.M) {
	if os.Getenv(helperEnvKey) == "1" {
		os.Exit(runHelper(os.Args[1:]))
	}
	if testing.CoverMode() != "" {
		dir, err := os.MkdirTemp("", "cmdtransport-cover-")
		if err == nil {
			helperCoverDir = dir
		}
	}
	code := m.Run()
	if helperCoverDir != "" {
		_ = os.RemoveAll(helperCoverDir)
	}
	if code == 0 {
		if err := goleak.Find(); err != nil {
			fmt.Fprintf(os.Stderr, "goleak: %v\n", err)
			code = 1
		}
	}
	os.Exit(code)
}
