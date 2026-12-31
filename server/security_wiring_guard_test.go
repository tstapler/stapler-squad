package server

import (
	_ "embed"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	serverauth "github.com/tstapler/stapler-squad/server/auth"
	"github.com/tstapler/stapler-squad/server/push"

	"github.com/tstapler/stapler-squad/testutil/srctext"
)

//go:embed server.go
var serverSource string

//go:embed push_wiring.go
var pushWiringSource string

// The composition root has no seam for these; each line is one a protection depends on.
func TestServer_should_KeepItsSecurityWiring(t *testing.T) {
	t.Parallel()
	server, pushWiring := srctext.Uncommented(serverSource), srctext.Uncommented(pushWiringSource)
	assert.Contains(t, server, "pushHandler.SetRegistrar(srv.pushRegistration)")
	assert.Contains(t, server, "NewSlackInteractiveHandler(deps.SessionService.SlackApprovals())")
	assert.Equal(t, 2, strings.Count(server, "s.requireSignedInPush()"), "both listeners require it")
	assert.Contains(t, pushWiring, "s.pushService.BindSessions(reg)")
	assert.Contains(t, pushWiring, "s.pushService.RequireSignedInSubscriptions()")
}

type pushSessionsStub struct{ live *bool }

func (p pushSessionsStub) SessionRef(string) (string, string, bool)   { return "ref", "rp", *p.live }
func (p pushSessionsStub) OnRevoke(func(func(ref, rpID string) bool)) {}

func TestPushRegistration_should_BindTheSignIn_And_RecheckIt(t *testing.T) {
	t.Parallel()
	live := true
	s := &Server{}
	s.SetPushSessionRegistry(push.SessionRegistry(pushSessionsStub{&live}))
	r, err := http.NewRequest(http.MethodPost, "/api/push/subscribe", nil)
	assert.NoError(t, err)
	r.AddCookie(&http.Cookie{Name: serverauth.AuthCookieName, Value: "token"})

	reg := s.pushRegistration(r)

	assert.Equal(t, "ref", reg.SessionRef)
	assert.True(t, reg.StillSignedIn())
	live = false
	assert.False(t, reg.StillSignedIn())
}
