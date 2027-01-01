package server

import (
	"net/http"

	"github.com/tstapler/stapler-squad/gen/proto/go/session/v1/sessionv1connect"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/transcriptrpc"
)

// registerTranscriptService mounts the chat view's read RPC. The handler answers
// flag_off until session_chat is on.
func registerTranscriptService(srv *Server, deps *ServerDependencies) {
	if deps.SessionService == nil {
		return
	}
	svc := transcriptrpc.NewTranscriptService(deps.SessionService)
	path, handler := sessionv1connect.NewTranscriptServiceHandler(svc, ConnectOptions(deps.ErrorRegistry)...)
	apiPath := "/api" + path
	srv.RegisterConnectHandler(apiPath, http.StripPrefix("/api", handler))
	log.Info("Registered TranscriptService handler", "path", apiPath)
}
