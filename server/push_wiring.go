package server

import (
	"net/http"

	serverauth "github.com/tstapler/stapler-squad/server/auth"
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
				return push.Registration{SessionRef: ref, RPID: rpID}
			}
		}
	}
	rec, ok := access.RequestRecordFrom(r.Context())
	return push.Registration{Local: ok && rec.AuthMode == access.AuthModeNone}
}

var _ push.SessionRegistry = (*serverauth.SessionManager)(nil)
