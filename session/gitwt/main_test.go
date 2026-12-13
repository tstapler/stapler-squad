package gitwt

import (
	"os"
	"testing"

	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/git/backend/cli"
	"github.com/tstapler/stapler-squad/session/gitprovider"
	"github.com/tstapler/stapler-squad/session/gitwiring"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
)

// TestMain registers the local git backend that worktree discovery reaches through gitprovider.
func TestMain(m *testing.M) {
	gitprovider.Register(func() backend.Backend { return cli.New(gitwiring.NewLocalRunner()) })
	os.Exit(sessiontest.Main(m))
}
