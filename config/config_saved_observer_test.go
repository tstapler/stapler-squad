package config

import (
	"sync/atomic"
	"testing"
)

func TestOnSaved_should_RunObserver_When_ConfigSaved(t *testing.T) {
	var calls atomic.Int32
	OnSaved(func() { calls.Add(1) })
	before := calls.Load()
	notifySaved()
	if calls.Load() != before+1 {
		t.Fatalf("observer not called")
	}
}
