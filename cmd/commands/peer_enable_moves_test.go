package commands

import (
	"bytes"
	"testing"
)

func TestPeerEnableMoves_should_SetBothFlags_When_RunAndClearThemWithDisable(t *testing.T) {
	t.Parallel()
	got := map[string]bool{}
	env := &peerEnv{SetFlag: func(n string, v bool) error { got[n] = v; return nil }}
	run := func(args ...string) {
		c := newPeerEnableMovesCmd(env)
		var out bytes.Buffer
		c.SetOut(&out)
		c.SetArgs(args)
		if err := c.Execute(); err != nil {
			t.Fatal(err)
		}
	}
	run()
	if len(got) != 2 || !got["session_move"] || !got["peer_write_channel"] {
		t.Fatalf("enable: %v", got)
	}
	run("--disable")
	if got["session_move"] || got["peer_write_channel"] {
		t.Fatalf("disable: %v", got)
	}
}
