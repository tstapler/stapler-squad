package server

import (
	"net/http"

	serverauth "github.com/tstapler/stapler-squad/server/auth"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/push"
	"github.com/tstapler/stapler-squad/server/services/access"
)

// SetPushSessionRegistry binds push subscriptions to sign-in sessions, so logout and
// revocation end their pushes.
func (s *Server) SetPushSessionRegistry(reg push.SessionRegistry) {
	s.pushSessions.Store(&reg)
	if s.pushService != nil {
		s.pushService.BindSessions(reg)
	}
}

// requireSignedInPush is called once a listener demands a credential.
func (s *Server) requireSignedInPush() {
	if s.pushService != nil {
		s.pushService.RequireSignedInSubscriptions()
	}
}

func (s *Server) pushRegistration(r *http.Request) push.Registration {
	if reg := s.pushSessions.Load(); reg != nil {
		for _, cookie := range r.Cookies() {
			if cookie.Name != serverauth.AuthCookieName {
				continue
			}
			if ref, rpID, ok := (*reg).SessionRef(cookie.Value); ok {
				sessions, token := *reg, cookie.Value
				return push.Registration{SessionRef: ref, RPID: rpID, StillSignedIn: func() bool {
					_, _, live := sessions.SessionRef(token)
					return live
				}}
			}
		}
	}
	rec, ok := access.RequestRecordFrom(r.Context())
	// Local means a direct caller on this machine: a proxy also connects from loopback.
	return push.Registration{Local: ok && rec.AuthMode == access.AuthModeNone &&
		!rec.Proxied && middleware.PeerIsLoopback(r.RemoteAddr)}
}

var _ push.SessionRegistry = (*serverauth.SessionManager)(nil)
