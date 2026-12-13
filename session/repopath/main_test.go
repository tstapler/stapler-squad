package repopath

import (
	"os"
	"testing"

	// Registers the git backend with session/gitprovider, as the binary does.
	_ "github.com/tstapler/stapler-squad/session/gitwiring"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
)

func TestMain(m *testing.M) {
	os.Exit(sessiontest.Main(m))
}
