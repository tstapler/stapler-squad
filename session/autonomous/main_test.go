package autonomous

import (
	"fmt"
	"os"
	"testing"

	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
)

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

// runTests gives the package an empty HOME: the driver's loop check walks
// ~/.claude/projects every turn, which on a large history blows the tests' deadlines.
func runTests(m *testing.M) int {
	home, err := os.MkdirTemp("", "autonomous-home-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "TestMain: %v\n", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(home) }()
	if err := os.Setenv("HOME", home); err != nil {
		fmt.Fprintf(os.Stderr, "TestMain: %v\n", err)
		return 1
	}
	return sessiontest.Main(m)
}
