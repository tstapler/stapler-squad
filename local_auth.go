package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/localtoken"
	"github.com/tstapler/stapler-squad/server"
	serverauth "github.com/tstapler/stapler-squad/server/auth"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/telemetry"
)

//nolint:gochecknoglobals // process-wide singleton: local and remote listeners must share one session store
var (
	authSessionsOnce sync.Once
	authSessions     *serverauth.SessionManager
)

// sharedAuthSessions returns the process-wide auth session manager. The local
// (require_local_auth) and remote listeners must share one: two managers on the
// same auth-sessions.json would overwrite each other's persisted sessions.
func sharedAuthSessions(configDir string) *serverauth.SessionManager {
	authSessionsOnce.Do(func() {
		authSessions = serverauth.NewSessionManager(filepath.Join(configDir, "auth-sessions.json"),
			serverauth.WithMetrics(telemetry.GetMeter()))
	})
	return authSessions
}

// setupLocalAuth enforces credentials on the :8543 listener when
// cfg.RequireLocalAuth is set: passkey session cookie or the local API token as
// a Bearer, plus the one-time-code login routes used by --open-url. With the
// flag off it only serves an "auth is off" /auth/status (when withStatusRoute).
func setupLocalAuth(srv *server.Server, cfg *config.Config, withStatusRoute bool) error {
	configDir, err := config.GetConfigDir()
	if err != nil {
		return fmt.Errorf("local auth: get config dir: %w", err)
	}
	// Always materialize the token and its curl header file so hook commands
	// generated while require_local_auth is off keep working if it is turned on later.
	token, err := localtoken.LoadOrCreate(localtoken.Path(configDir))
	if err != nil {
		return fmt.Errorf("local auth: %w", err)
	}
	if !cfg.RequireLocalAuth {
		if withStatusRoute {
			// The UI treats a failed status fetch as unknown, not as "auth off", so say it explicitly.
			serverauth.RegisterAuthDisabledStatusRoute(srv.Mux())
		}
		return nil
	}
	sessions := sharedAuthSessions(configDir)
	validator := serverauth.NewLocalValidator(sessions, token)
	login := serverauth.NewLocalLogin(sessions, validator,
		serverauth.WithLoginHeaderHint(localTokenHeaderHint(configDir)),
		serverauth.WithLoginListener(listenerOf),
		serverauth.WithLoginTrustedProxyHost(srv.IsTrustedProxyHost),
		serverauth.WithLoginAllowedOrigin(srv.IsAllowedOrigin),
		serverauth.WithLoginMetrics(telemetry.GetMeter()),
	)
	serverauth.RegisterLocalLoginRoutes(srv.Mux(), login, withStatusRoute)
	srv.SetupAuth(middleware.Auth(validator), middleware.AuthRequires(validator))
	log.Info("local listener auth enabled", "token_file", localtoken.Path(configDir))
	return nil
}

// listenerOf reports the listener the request chain stamped on the context.
// server/auth cannot import services/access, so it receives this as a func.
func listenerOf(r *http.Request) string {
	if rec, ok := access.RequestRecordFrom(r.Context()); ok {
		switch rec.Listener {
		case access.ListenerLocal:
			return serverauth.ListenerLocal
		case access.ListenerRemote:
			return serverauth.ListenerRemote
		}
	}
	return serverauth.ListenerUnknown
}

// remoteRouteOptions are the options for the shared serverauth.RegisterRoutes
// call. The mux is shared with :8543, so every option here must also be right
// for requests that are not stamped remote.
func remoteRouteOptions(srv *server.Server, requireLocalAuth bool) []serverauth.RouteOption {
	opts := []serverauth.RouteOption{
		serverauth.RequireLocalAuth(requireLocalAuth),
		serverauth.WithListener(listenerOf),
		serverauth.WithTrustedProxyHost(srv.IsTrustedProxyHost),
		serverauth.WithRouteMetrics(telemetry.GetMeter()),
	}
	if requireLocalAuth {
		// Only token login shows the hint; passkey-only mode must not leak it.
		if configDir, err := config.GetConfigDir(); err == nil {
			opts = append(opts, serverauth.WithHeaderHint(localTokenHeaderHint(configDir)))
		}
	}
	return opts
}

// localTokenHeaderHint is the home-relative path of the token header file the
// login page tells the user to read. It follows configDir, so instance and
// workspace modes are right by construction. Empty when it cannot be shown safely.
func localTokenHeaderHint(configDir string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return serverauth.HeaderHint(localtoken.HeaderPath(configDir), home)
}

// requireLoopbackListenAddr rejects any :8543 listen address that is not
// loopback. The listener is unauthenticated by default, so binding it to a LAN
// interface would expose every route; remote access belongs on the HTTPS listener.
func requireLoopbackListenAddr(addr string) error {
	if !middleware.ListenAddrIsLoopback(addr) {
		return fmt.Errorf("listen address %q is not loopback: the local listener only binds localhost, 127.0.0.1 or ::1 (use --remote-access for LAN access)", addr)
	}
	return nil
}
