package triage

import (
	"os"
	"testing"

	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
)

// TestMain gives this binary backlogsvc's hermetic setup (see svctest.Main).
func TestMain(m *testing.M) {
	os.Exit(svctest.Main(m, func() {}))
}
