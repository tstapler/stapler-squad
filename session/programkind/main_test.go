package programkind_test

import (
	"os"
	"testing"

	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
)

// TestMain clears ambient state env so config.LoadConfig reads this run's own config.
func TestMain(m *testing.M) {
	os.Exit(sessiontest.Main(m))
}
