package session

import (
	"reflect"
	"testing"

	"github.com/tstapler/stapler-squad/session/procbackend"
	"github.com/tstapler/stapler-squad/session/proccontract"
)

func TestProcessManagerHook_RegisteredWhenSessionLinked(t *testing.T) {
	t.Parallel()
	if proccontract.ProcessManagerFactoryHook == nil {
		t.Fatal("proccontract.ProcessManagerFactoryHook is nil: session/backend_wiring.go must set it to procbackend.NewProcessManager")
	}
	got := reflect.ValueOf(proccontract.ProcessManagerFactoryHook).Pointer()
	want := reflect.ValueOf(procbackend.NewProcessManager).Pointer()
	if got != want {
		t.Error("proccontract.ProcessManagerFactoryHook is not procbackend.NewProcessManager")
	}
}
