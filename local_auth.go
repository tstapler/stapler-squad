package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/localtoken"
	"github.com/tstapler/stapler-squad/server"
	serverauth "github.com/tstapler/stapler-squad/server/auth"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/push"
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
		authSessions = newAuthSessions(configDir)
	})
	return authSessions
}

func newAuthSessions(configDir string) *serverauth.SessionManager {
	return serverauth.NewSessionManager(filepath.Join(configDir, "auth-sessions.json"),
		serverauth.WithMetrics(telemetry.GetMeter()),
		serverauth.WithTokenHashing(config.FlagOn(config.FlagSessionTokenHashing)))
}

// newRemoteSetupManager is the SetupManager for :8444. Under
// setup_token_bootstrap_only a token-file token counts only while there is no LAN passkey.
func newRemoteSetupManager(store *serverauth.CredentialStore) *serverauth.SetupManager {
	mgr := serverauth.NewSetupManager()
	mgr.SetFileTokenGate(func() bool { return setupFileTokenAllowed(store) })
	return mgr
}

// Only LAN passkeys (no RP ID) can sign in on :8444, so proxy passkeys never block.
// The store does not record a LAN passkey's host name, so one from an old name still does.
func setupFileTokenAllowed(store *serverauth.CredentialStore) bool {
	return !config.FlagOn(config.FlagSetupTokenBootstrap) || !store.HasCredentialsForRP("")
}

// checkSetupTokenUsable stops print-qr-codes from printing a link the running
// server would refuse. The note warns that the server's passkeys may differ from
// the file's. The store is opened only when the flag is on.
func checkSetupTokenUsable() (note string, err error) {
	if !config.FlagOn(config.FlagSetupTokenBootstrap) {
		return "", nil
	}
	store, err := serverauth.NewCredentialStore()
	if err != nil {
		return "", fmt.Errorf("read passkeys: %w", err)
	}
	if !setupFileTokenAllowed(store) {
		return "", fmt.Errorf("a passkey is already registered and %s is on, so a setup token would be refused; "+
			"add a device with an invite from a signed-in browser. If no passkey works at this address, "+
			"remove passkeys.json from the config directory and restart the server", config.FlagSetupTokenBootstrap)
	}
	return "If you just removed passkeys.json, restart the server first: it keeps passkeys in memory until then.", nil
}

// authHost is the part of *server.Server the auth wiring needs: the shared mux,
// the two host and origin predicates and the auth middleware hook. It exists so
// wiring tests can supply a mux without building a whole Server.
type authHost interface {
	Mux() *http.ServeMux
	SetupAuth(authMiddleware func(http.Handler) http.Handler, requiresAuth bool)
	SetOwnerSessionValidator(valid func(token string) bool)
	SetPushSessionRegistry(reg push.SessionRegistry)
	IsTrustedProxyHost(host string) bool
	IsAllowedOrigin(origin string) bool
}

// passkeyProxyOn is the one passkey_proxy_enabled decision of this process,
// read once by setupLocalAuth. Every later consumer (route options, proxy RP ID
// registration) reads this, never the live config, so a flag flip during the
// long startup cannot register proxy RP IDs the SessionOnlyOnProxy gate skipped.
//
//nolint:gochecknoglobals // set once at startup by setupLocalAuth, before any route is mounted
var passkeyProxyOn atomic.Bool

// passkeyProxyEnabled reports the passkey_proxy_enabled flag; nil-safe, off by default.
func passkeyProxyEnabled(cfg *config.Config) bool {
	return cfg.GetFeatureFlag(config.FeaturePasskeyProxy)
}

// needsRemoteBootstrap reports whether :8444 has no passkey to sign in with and so
// needs a setup token. With proxy passkeys on, only LAN passkeys count: a proxy
// passkey cannot sign in on :8444.
func needsRemoteBootstrap(store *serverauth.CredentialStore, proxyOn bool) bool {
	if proxyOn {
		return !store.HasCredentialsForRP("")
	}
	return !store.HasCredentials()
}

// trustedProxyHostsFromEnv is the trusted proxy host list main.go hands the
// server, re-parsed so this seam needs no new Server accessor.
func trustedProxyHostsFromEnv() []string {
	valid, _ := server.ParseTrustedProxyHosts(os.Getenv(server.TrustedProxyHostsEnv))
	return uniqueHosts(valid)
}

func uniqueHosts(hosts []string) []string {
	seen := make(map[string]bool, len(hosts))
	var out []string
	for _, h := range hosts {
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}

// setupLocalAuth enforces credentials on the :8543 listener when
// cfg.RequireLocalAuth is set: passkey session cookie or the local API token as
// a Bearer, plus the one-time-code login routes used by --open-url. With the
// flag off nothing needs a credential, but owner-only actions still do: it installs
// the owner validator and login routes, plus an "auth is off" /auth/status (when withStatusRoute).
//
// With passkey_proxy_enabled as well, and no remote access (withStatusRoute is
// true exactly then), it also builds the token-only passkey stack and hands
// /auth/status and /auth/logout to it, so login_methods can list passkey.
func setupLocalAuth(srv authHost, cfg *config.Config, withStatusRoute bool) error {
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
	proxyOn := passkeyProxyEnabled(cfg)
	passkeyProxyOn.Store(proxyOn)
	// Owner-only actions need a signed-in browser whatever require_local_auth says.
	sessions := sharedAuthSessions(configDir)
	srv.SetOwnerSessionValidator(sessions.ValidateAuthSession)
	srv.SetPushSessionRegistry(sessions)
	validator := serverauth.NewLocalValidator(sessions, token)
	loginOpts := []serverauth.LocalLoginOption{
		serverauth.WithLoginHeaderHint(localTokenHeaderHint(configDir)),
		serverauth.WithLoginListener(listenerOf),
		serverauth.WithLoginTrustedProxyHost(srv.IsTrustedProxyHost),
		serverauth.WithLoginAllowedOrigin(srv.IsAllowedOrigin),
		serverauth.WithLoginMetrics(telemetry.GetMeter()),
	}
	if proxyOn {
		loginOpts = append(loginOpts, serverauth.WithLoginSessionRPID(proxyRPIDOf(srv)))
	}
	if !cfg.RequireLocalAuth {
		// The local token is no credential on :8444, so it must not mint a session there.
		loginOpts = append(loginOpts, serverauth.WithLoginRefusedOnRemote())
	}
	login := serverauth.NewLocalLogin(sessions, validator, loginOpts...)
	if !cfg.RequireLocalAuth {
		serverauth.RegisterLocalLoginRoutes(srv.Mux(), login, false)
		if withStatusRoute {
			// The UI treats a failed status fetch as unknown, not as "auth off", so say it explicitly.
			serverauth.RegisterAuthDisabledStatusRoute(srv.Mux(), sessions, localTokenHeaderHint(configDir))
		}
		return nil
	}
	proxyPasskeys := withStatusRoute && proxyOn
	serverauth.RegisterLocalLoginRoutes(srv.Mux(), login, withStatusRoute && !proxyPasskeys)
	if proxyPasskeys {
		store, err := serverauth.NewCredentialStore()
		if err != nil {
			return fmt.Errorf("local auth: proxy passkeys: %w", err)
		}
		if err := setupProxyPasskeys(srv, sessions, store, trustedProxyHostsFromEnv()); err != nil {
			return fmt.Errorf("local auth: proxy passkeys: %w", err)
		}
	}
	srv.SetupAuth(middleware.Auth(validator), middleware.AuthRequires(validator))
	log.Info("local listener auth enabled", "token_file", localtoken.Path(configDir))
	return nil
}

// proxyRPIDOf names the proxy origin a request's session is confined to: the
// lower-cased Host (port stripped) when it is a trusted proxy host, else "" (LAN class).
func proxyRPIDOf(srv authHost) func(*http.Request) string {
	return func(r *http.Request) string {
		if !srv.IsTrustedProxyHost(r.Host) {
			return ""
		}
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		return strings.TrimSuffix(strings.ToLower(host), ".")
	}
}

// setupProxyPasskeys builds the token-only (no remote access) passkey stack: a
// Handler whose only RP IDs are the trusted proxy hosts, an inert SetupManager
// (never initialised or watched, so no setup token can exist), no InviteManager,
// and one RegisterRoutes call that owns /auth/status and /auth/logout. Without
// any trusted host there is nothing to register passkeys for, so it mounts nothing.
func setupProxyPasskeys(srv authHost, sessions *serverauth.SessionManager, store *serverauth.CredentialStore, hosts []string) error {
	if !passkeyProxyOn.Load() {
		return nil
	}
	if len(hosts) == 0 {
		log.Warn("passkey_proxy_enabled is on but " + server.TrustedProxyHostsEnv + " lists no valid host; no proxy passkeys")
		return nil
	}
	wa, err := serverauth.NewProxyHandler(hosts, store, sessions)
	if err != nil {
		return err
	}
	serverauth.RegisterRoutes(srv.Mux(), wa, sessions, store, serverauth.NewSetupManager(), nil, "", "", 0, remoteRouteOptions(srv, true)...)
	log.Info("passkeys enabled on trusted proxy hosts", "hosts", hosts)
	return nil
}

// installProxyPasskeyOrigins makes the trusted proxy hosts RP IDs of the
// remote-access Handler and makes that Handler refuse any trusted host it could
// not register. initRemoteAuth calls it between NewHandler and RegisterRoutes, so
// no request can reach the shared mux while a proxy host is still unregistered.
// It needs setupLocalAuth to have run first (it reads the cached flag decision)
// and does nothing when that decision is off.
func installProxyPasskeyOrigins(wa *serverauth.Handler, srv authHost) {
	if !passkeyProxyOn.Load() {
		return
	}
	wa.RefuseUnregisteredProxyHosts(srv.IsTrustedProxyHost)
	registerProxyOrigins(wa, trustedProxyHostsFromEnv())
}

// registerProxyOrigins is the only place that calls RegisterOrigin, and it
// refuses unless the cached flag decision is on. A host that cannot be
// registered stays refused (see installProxyPasskeyOrigins), so the failure is
// fail-closed and loud rather than fatal to remote access.
func registerProxyOrigins(wa *serverauth.Handler, hosts []string) {
	if !passkeyProxyOn.Load() {
		return
	}
	for _, host := range hosts {
		if err := wa.RegisterOrigin(host, "https://"+host); err != nil {
			log.Error("proxy passkey origin not registered; host refused", "host", host, "err", err)
		}
	}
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
func remoteRouteOptions(srv authHost, requireLocalAuth bool) []serverauth.RouteOption {
	opts := []serverauth.RouteOption{
		serverauth.RequireLocalAuth(requireLocalAuth),
		serverauth.WithListener(listenerOf),
		serverauth.WithTrustedProxyHost(srv.IsTrustedProxyHost),
		serverauth.WithRouteMetrics(telemetry.GetMeter()),
	}
	if !requireLocalAuth {
		if configDir, err := config.GetConfigDir(); err == nil {
			opts = append(opts, serverauth.WithOwnerSignInHint(localTokenHeaderHint(configDir)))
		}
	}
	if passkeyProxyOn.Load() {
		opts = append(opts, serverauth.SessionOnlyOnProxy(), serverauth.WithRouteAllowedOrigin(srv.IsAllowedOrigin))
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
