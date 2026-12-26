package procbackend

import (
	"os"
	"testing"

	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
	"github.com/tstapler/stapler-squad/session/proccontract"
)

func TestMain(m *testing.M) {
	proccontract.ProcessManagerFactoryHook = NewProcessManager
	os.Exit(sessiontest.Main(m))
}
