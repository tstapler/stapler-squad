package driver

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/session/instance"
)

// Without this, a filtered run panics: tests that reach instance.Driver() relied on another
// test having registered the control first.
func TestMain(m *testing.M) {
	Register()
	os.Exit(m.Run())
}

func TestRegister_should_InstallProductionControl_When_Called(t *testing.T) {
	Register()
	Register() // idempotent
	assert.IsType(t, sessionDriverControl{}, instance.DriverControlHook)
}
