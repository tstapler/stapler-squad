package display

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/cdp"
)

type fakeHost struct{}

func (fakeHost) StableID() string         { return "id" }
func (fakeHost) Title() string            { return "t" }
func (fakeHost) NotifyStateChange(string) {}

func TestLifecycle_should_DoNothing_When_StateIsZero(t *testing.T) {
	t.Parallel()
	var s State
	d := s.View(fakeHost{})

	d.StartVNCDisplay(context.Background())
	d.StartVNCServer(context.Background())
	d.AllocateCDPPort()
	d.StartCDP(context.Background())
	d.StopVNC()
	d.StopCDP()

	assert.Nil(t, d.VNCManager())
	assert.Nil(t, d.CDPManager())
	assert.Empty(t, d.VNCDisplayEnv())
	assert.Nil(t, d.CDPDisplayEnv())
}

func TestInit_should_StoreManagersInSharedState_When_PassthroughDisabled(t *testing.T) {
	t.Parallel()
	var s State
	cfg := &config.Config{}

	s.View(fakeHost{}).InitVNC(cfg)
	s.View(fakeHost{}).InitCDP(cfg)

	assert.NotNil(t, s.View(fakeHost{}).VNCManager())
	assert.NotNil(t, s.View(fakeHost{}).CDPManager())
}

type fixedCDP struct {
	cdp.CDPStreamManager
	port int
	dir  string
}

func (f fixedCDP) Port() int          { return f.port }
func (f fixedCDP) WrapperDir() string { return f.dir }

func TestCDPDisplayEnv_should_PrependWrapperDir_When_PortAllocated(t *testing.T) {
	t.Parallel()
	s := NewState(nil, fixedCDP{port: 9222, dir: "/w"})

	got := s.View(fakeHost{}).CDPDisplayEnv()

	want := "PATH=/w"
	if p := os.Getenv("PATH"); p != "" {
		want += ":" + p
	}
	assert.Equal(t, []string{"CDP_PORT=9222", want}, got)
}

func TestCDPDisplayEnv_should_BeNil_When_PortOrWrapperMissing(t *testing.T) {
	t.Parallel()
	for _, m := range []fixedCDP{{port: 0, dir: "/w"}, {port: 9222}} {
		s := NewState(nil, m)
		assert.Nil(t, s.View(fakeHost{}).CDPDisplayEnv())
	}
}
