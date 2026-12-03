package session

import (
	"github.com/tstapler/stapler-squad/session/procbackend"
	"github.com/tstapler/stapler-squad/session/proccontract"
)

// Registers the process-backend factory. procbackend has no init() so a test
// binary can install its own factory; removing this makes Instance.pm() panic
// in every binary that links session.
func init() { proccontract.ProcessManagerFactoryHook = procbackend.NewProcessManager }
