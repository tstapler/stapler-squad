package instance

import (
	"time"

	"github.com/tstapler/stapler-squad/session/driverrun"
	"github.com/tstapler/stapler-squad/session/retrypolicy"
)

// Driver returns the session-driver slot of this instance.
func (i *Instance) Driver() driverrun.Driver {
	return i.driverState.View(driverHost{i})
}

// driverHost feeds driverrun the current title (from the snapshot) and the join timeout
// shared with hibernation.
type driverHost struct{ i *Instance }

func (h driverHost) Title() string              { return h.i.Snapshot().Title }
func (h driverHost) JoinTimeout() time.Duration { return StopJoinTimeout }

// IsDestroyed reports whether Destroy has run, so a driver goroutine that outlives
// it can stop acting on the instance.
func (i *Instance) IsDestroyed() bool { return i.destroyed.Load() }

// DriverControl is the seam through which Instance code starts the session driver
// and runs a retry restart without importing session/driver, which sits above the
// Instance file set. Two implementations: driver.NewControl() (production) and any
// test fake installed in DriverControlHook.
type DriverControl interface {
	Start(inst *Instance, allowedPath string)
	RestartForRetry(inst *Instance, allowedPath, continuationPrompt string, policy retrypolicy.RetryPolicy, stop <-chan struct{}) error
}

// DriverControlHook is installed by driver.Register, called from BuildCoreDepsWithOptions (server/dependencies.go) and
// svctest.Main. Any new main that loads instances and can resume them
// (hibernated or crashed resume, RetryNow) MUST call driver.Register() first. The daemon, reset,
// debug-pty and list paths in main.go do not resume instances today, which is why they run without it.
var DriverControlHook DriverControl

func driverControl() DriverControl {
	if DriverControlHook == nil {
		panic("instance: DriverControl not registered (call driver.Register() from the composition root or test main)")
	}
	return DriverControlHook
}
