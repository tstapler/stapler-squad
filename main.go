package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"syscall"
	"text/tabwriter"
	"time"

	cmdbridge "github.com/tstapler/stapler-squad/cmd"
	"github.com/tstapler/stapler-squad/cmd/commands"
	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/daemon"
	"github.com/tstapler/stapler-squad/executor"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/buildinfo"
	"github.com/tstapler/stapler-squad/pkg/warren"
	"github.com/tstapler/stapler-squad/profiling"
	"github.com/tstapler/stapler-squad/server"
	serverauth "github.com/tstapler/stapler-squad/server/auth"
	mcpserver "github.com/tstapler/stapler-squad/server/mcp"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc"
	"github.com/tstapler/stapler-squad/server/services/federation"
	"github.com/tstapler/stapler-squad/server/tlscert"
	"github.com/tstapler/stapler-squad/server/web"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/movestore"
	"github.com/tstapler/stapler-squad/session/peertunnel"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/ptydiscovery"
	"github.com/tstapler/stapler-squad/session/sessionmove"
	"github.com/tstapler/stapler-squad/session/tmux"
	"github.com/tstapler/stapler-squad/session/tymux"
	"github.com/tstapler/stapler-squad/telemetry"

	"github.com/spf13/cobra"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/server/services/claimcheck"
	"github.com/zalando/go-keyring"
)

// Tuning for --profile's lock profiles; see profiling.Config.
var (
	profileMutexFractionFlag int
	profileBlockRateFlag     int
)

// version is normally overridden via -X main.version=... (see Makefile's
// LDFLAGS / GoReleaser's .goreleaser.yaml). "dev" is a placeholder, not a
// real fallback: resolveDevVersion() below replaces it at startup using
// Go's own automatic VCS build-info stamping (populated by a plain
// `go build`/`go install` run from inside this git checkout — no ldflags
// needed), rather than a hardcoded version string that silently goes stale
// forever. That staleness was a real, live bug: a binary this repo
// documents building via a bare `go build`/`go install` (no Makefile, no
// ldflags) reported "1.1.2" regardless of what commit it actually
// contained, because that was the last value anyone happened to hardcode
// here — verified in the field on a machine's actual ~/.local/bin install.
var (
	version                 = "dev"
	daemonFlag              bool
	mcpFlag                 bool
	testModeFlag            bool
	testDirFlag             string
	discoveryModeFlag       string
	discoverExtFlag         bool
	profileFlag             bool
	profilePortFlag         int
	traceFlag               bool
	listenAddrFlag          string
	remoteAccessFlag        bool
	enableFederationFlag    bool
	remotePortFlag          int
	rpIDFlag                string
	tmuxKeepServerFlag      bool
	tymuxdKeepServerFlag    bool
	openURLFlag             string
	registerLinuxSchemeFlag string
	listKnownHostsFlag      bool
	rootCmd                 = &cobra.Command{
		Use:   "stapler-squad",
		Short: "Stapler Squad - Manage multiple AI agents like Claude Code, Aider, Codex, and Amp (Web Mode)",
		RunE: func(cmd *cobra.Command, args []string) error {
			// signal.NotifyContext cancels ctx on SIGTERM/SIGINT, triggering graceful
			// shutdown via app.Run → app.Stop → srv.Shutdown (shutdown hooks persist
			// session state including Claude session IDs for --resume on next start).
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			// --open-url mode: translate an ssq:// deep link to a local web UI URL
			// and shell out to the OS's default opener, then exit. Never starts the
			// HTTP server, config loading, or logging — it's a fire-and-forget CLI
			// helper invoked by the OS as the ssq:// scheme handler (see
			// project_plans/backlog-deep-linking/implementation/plan.md Epic 4).
			if openURLFlag != "" {
				if err := runOpenURL(ctx, openURLFlag); err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
				return nil
			}

			// --register-linux-scheme mode: idempotently register stapler-squad as
			// the OS handler for the ssq:// URL scheme (Story 4.2). Invoked from
			// scripts/install-service.sh's Linux install path, not by end users
			// directly — hidden from --help below.
			if registerLinuxSchemeFlag != "" {
				desktopDir := filepath.Join(os.Getenv("HOME"), ".local", "share", "applications")
				if err := registerLinuxScheme(ctx, desktopDir, registerLinuxSchemeFlag); err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
				return nil
			}

			// --list-known-hosts mode (Observability Plan,
			// project_plans/backlog-deep-linking/implementation/plan.md): print the
			// local Workspace Host Registry's contents to stdout, then exit. Lets a
			// user diagnose "why didn't my link resolve" without reading logs.
			if listKnownHostsFlag {
				if err := runListKnownHosts(os.Stdout); err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
				return nil
			}

			// MCP mode: initialize logging to stderr, run MCP server.
			// Mutually exclusive with HTTP server mode — returns when stdin closes.
			//
			// Thin-client fast path: if the main stapler-squad HTTP server is already
			// running (it almost always is — this binary is spawned per Claude Code
			// subagent via .mcp.json, once per subagent process), proxy stdio tool
			// calls to its existing /mcp endpoint instead of opening a second
			// ent/SQLite connection + EventBus + ReviewQueue in this subprocess. Only
			// falls back to the fully-local path (server.RunStdioMCP) when the HTTP server
			// isn't reachable, e.g. before the daemon has started.
			if mcpFlag {
				mcpserver.InitMCPLogging()
				cfg := config.LoadConfig()
				if proxyURL := mcpProxyURL(cfg.ListenAddress); proxyURL != "" {
					proxyErr := mcpserver.RunProxyServer(ctx, proxyURL, mcpserver.ProxyHeaders())
					if proxyErr == nil {
						return nil
					}
					if errors.Is(proxyErr, mcpserver.ErrProxyUnavailable) {
						log.Warn("mcp: thin-client proxy unavailable, falling back to embedded storage", "err", proxyErr, "url", proxyURL)
					} else {
						return proxyErr
					}
				}
				// Short-lived per-session subprocess: a load-time flag read suffices.
				return server.RunStdioMCP(ctx, func() bool { return cfg.GetFeatureFlag("backlog") })
			}

			// Enable test mode if flag is set
			if testModeFlag {
				testDir := testDirFlag
				if testDir == "" {
					// Use default test directory with PID for isolation
					testDir = fmt.Sprintf("/tmp/stapler-squad-test-%d", os.Getpid())
				}
				// Set environment variable for config package to use
				if err := os.Setenv("STAPLER_SQUAD_TEST_DIR", testDir); err != nil {
					log.Warn("Failed to set STAPLER_SQUAD_TEST_DIR; test mode may use the wrong data directory", "err", err)
				}
				log.Info("Test mode enabled: using isolated data directory", "dir", testDir)
				// No Secret Service on headless CI: without this, keychain writes fail with a D-Bus error.
				keyring.MockInit()
			}

			// Load config first so we can configure logging properly
			cfg := config.LoadConfig()

			// The process-wide default backend is resolved live per session
			// (session.getSelectedBackend, via config.EffectiveTymuxEnabled) —
			// no startup-time registration needed. resolvedBackend here is only
			// for tymuxNeeded's startup-supervision decision below: whether
			// tymuxd needs to be running *right now*, given the flag's value at
			// this instant.
			resolvedBackend := proccontract.ResolveSessionBackend(cfg, "", "")

			// Load discovery config
			discoveryCfg := config.LoadDiscoveryConfig()

			// Apply discovery mode flag overrides
			if discoveryModeFlag != "" {
				mode := config.DiscoveryMode(discoveryModeFlag)
				// Validate the mode
				if mode != config.DiscoveryManagedOnly &&
					mode != config.DiscoveryExternalOnly &&
					mode != config.DiscoveryAll {
					return fmt.Errorf("invalid discovery mode '%s', must be one of: managed-only, external-only, all", discoveryModeFlag)
				}
				discoveryCfg.Mode = mode
				log.Info("Discovery mode set from flag", "mode", mode)
			}

			// Apply --discover-external shorthand flag
			if discoverExtFlag {
				discoveryCfg.Mode = config.DiscoveryAll
				discoveryCfg.AllowExternalAttach = true
				log.Info("External discovery enabled (from --discover-external flag)")
			}

			log.InitializeWithConfig(daemonFlag, buildLogConfig(daemonFlag, cfg, false))
			defer func() {
				log.LogSessionPathsToStderr()
				log.Close()
			}()

			if err := tmux.LogEnvSocket(); err != nil {
				return err
			}

			// Keep the launchd/systemd-captured raw stdout/stderr log bounded
			// even when the process runs for a long time between installs --
			// scripts/install-service.sh's own rotation only fires at
			// install/restart time. Unconditional (not gated behind
			// --profile like the goroutine monitor below).
			{
				serviceLogCtx, cancel := context.WithCancel(context.Background())
				defer cancel()
				go log.MonitorServiceLogSize(serviceLogCtx, 5*time.Minute)
			}

			// Start profiling if enabled
			if profileFlag || traceFlag {
				cleanup, err := profiling.StartProfiling(profiling.Config{
					Enabled:       true,
					HTTPPort:      profilePortFlag,
					BlockProfile:  true, // Enable block profiling for lock-up detection
					MutexProfile:  true, // Enable mutex profiling for lock contention
					MutexFraction: profileMutexFractionFlag,
					BlockRateNs:   profileBlockRateFlag,
					TraceEnabled:  traceFlag,
					TraceFile:     "", // Use default
				})
				if err != nil {
					return fmt.Errorf("failed to start profiling: %w", err)
				}
				defer cleanup()
			}

			// Load user-defined detector plugins from the config dir's detectors/
			// subfolder and start watching it for changes. Never fatal.
			if err := detection.InitPlugins(ctx); err != nil {
				log.Warn("failed to initialize detector plugins", "err", err)
			}

			if daemonFlag {
				err := daemon.RunDaemon(cfg)
				log.Error("failed to start daemon", "err", err)
				return err
			}

			// Web server mode (default and only mode)
			// Acquire an exclusive, process-lifetime lock before touching any
			// shared state (tmux server, ent DB) so a prior process that
			// launchd/systemd has lost track of (see
			// docs/explanation/service-restart-orphan-process.md) can't race
			// this one over the same instance directory.
			configDir, err := config.GetConfigDir()
			if err != nil {
				return fmt.Errorf("failed to resolve config directory: %w", err)
			}
			instanceLock, err := config.AcquireInstanceLock(configDir, config.DefaultInstanceLockTimeout)
			if err != nil {
				return err
			}
			defer func() {
				if unlockErr := instanceLock.Unlock(); unlockErr != nil {
					log.Warn("Failed to release instance lock", "err", unlockErr)
				}
			}()

			// Initialize OpenTelemetry for APM (Datadog, etc.)
			telemetryCfg := telemetry.DefaultConfig()
			telemetryProvider, err := telemetry.Initialize(ctx, telemetryCfg)
			if err != nil {
				log.Warn("Failed to initialize telemetry", "err", err)
			} else {
				defer func() {
					shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					if err := telemetryProvider.Shutdown(shutdownCtx); err != nil {
						log.Warn("Failed to shutdown telemetry", "err", err)
					}
				}()
			}

			// Start continuous profiling if configured.
			stopProfiling, err := profiling.StartContinuousProfiling(
				"stapler-squad",
				cfg.PyroscopeServerAddress,
			)
			if err != nil {
				log.Warn("Continuous profiling unavailable", "err", err)
			}
			defer stopProfiling()

			// Determine listen address: flag > PORT env > config > default
			address := cfg.ListenAddress
			if address == "" {
				address = "localhost:8543"
			}
			// PORT env var overrides for test mode
			if port := os.Getenv("PORT"); port != "" {
				address = "localhost:" + port
			}
			// --listen flag: explicit override (highest priority)
			if listenAddrFlag != "" {
				address = listenAddrFlag
			}

			if err := requireLoopbackListenAddr(address); err != nil {
				return err
			}

			// --rp-id flag overrides config
			if rpIDFlag != "" {
				cfg.PasskeyRPID = rpIDFlag
			}

			// Detect every LAN IP (not just the OS-preferred outbound one, which
			// can be a VPN tunnel) for hostname resolution and display.
			lanIPs := detectLANIPs(ctx)
			hostnameSeen := make(map[string]bool)
			var hostnames []string
			for _, ip := range lanIPs {
				for _, name := range resolveLANHostnames(ctx, ip) {
					if !hostnameSeen[name] {
						hostnameSeen[name] = true
						hostnames = append(hostnames, name)
					}
				}
			}

			app := warren.New()
			// Server.Shutdown's own sequential budget (shutdownHooksTimeout 30s +
			// backgroundTasksJoinTimeout 10s + http.Server.Shutdown's 10s ctx, see
			// server/server.go) can legitimately take up to ~50s -- longer than
			// warren's DefaultShutdownTimeout (30s), which is what bounds how long
			// the "http-server" goroutine (running Server.Shutdown) is given before
			// App.Stop reports it as leaked. Left at the default, a shutdown that
			// merely uses its documented budget gets misreported as a goroutine
			// leak. Set generously above that worst case, not shrinking the inner
			// timeouts, which were independently tuned (see their own doc comments).
			app.ShutdownTimeout = 75 * time.Second
			var (
				coreDeps *server.CoreDeps
				svcDeps  *server.ServiceDeps
				srv      *server.Server
				// backlogSvc is captured from the runtime phase for startRemoteAccess.
				backlogSvc *backlogsvc.BacklogService
			)

			// The signal-bound ctx, not the phase's: PR maintenance retries must stop on
			// SIGTERM, and its retry ticker outlives this phase.
			signalCtx := ctx
			app.Phase("core-deps", func(_ context.Context, a *warren.App) error {
				log.Info("Building core dependencies (phase 1/3)...")
				var err error
				coreDeps, err = server.BuildCoreDepsWithOptions(server.BuildOptions{RunPRMaintenance: true, Context: signalCtx})
				return err
			})

			app.Phase("service-deps", func(ctx context.Context, a *warren.App) error {
				log.Info("Building service dependencies (phase 2/3)...")
				var err error
				svcDeps, err = server.BuildServiceDeps(coreDeps)
				return err
			})

			app.Phase("runtime", func(ctx context.Context, a *warren.App) error {
				log.Info("Building runtime dependencies (phase 3/3)...")

				strictStartup := os.Getenv("STAPLER_SQUAD_STRICT_STARTUP") == "true"

				// Ensure tmux server is running BEFORE restoring sessions.
				// BuildRuntimeDeps calls Start(false) via FromInstanceData; if the server
				// is not yet up, DoesSessionExist() triggers recoverFromServerFailure which
				// starts a fresh server — then all sessions look non-existent and get cold-
				// restored into brand-new tmux sessions, losing the running processes.
				// The TmuxServerReady token enforces this ordering at compile time.
				tmuxReady, tmuxReadyErr := tmux.EnsureServerRunning("")
				if tmuxReadyErr != nil {
					if strictStartup {
						return fmt.Errorf("tmux server startup failed (unset STAPLER_SQUAD_STRICT_STARTUP to suppress): %w", tmuxReadyErr)
					}
					log.Warn("Failed to ensure tmux server running", "err", tmuxReadyErr)
				}

				// Start tymuxd supervision only when it's actually needed (Epic 2.2,
				// project_plans/tymux-bundled-integration/implementation/plan.md). Mirrors
				// tmux's own EnsureServerRunning posture immediately above: non-fatal by
				// default (log.Warn and continue) so a tymuxd that fails to start never
				// blocks stapler-squad from serving tmux-backed sessions, unless
				// STAPLER_SQUAD_STRICT_STARTUP opts into hard failure.
				//
				// tymuxNeeded also checks cfg.TymuxSessionOverrides (Phase 4): a true
				// entry there triggers startup supervision even when the global default
				// is tmux, so a session pinned to tymux by a prior process finds a daemon
				// running when it resumes.
				monitorTymuxd := func(ctx context.Context, daemonCfg tymux.DaemonConfig) {
					var onSpawn func()
					if !tymuxdKeepServerFlag {
						// A daemon the monitor started has no startup OnStop hook; register one so
						// it is stopped after the session close hooks (hooks run in reverse order).
						onSpawn = func() {
							a.OnStop("tymuxd", func(context.Context) error { return tymux.StopTymuxd(tymux.ShutdownStopReason) })
						}
					}
					tymux.MonitorDaemon(ctx, daemonCfg, func() bool {
						current := config.LoadConfig()
						if tymuxNeeded(current, proccontract.ResolveSessionBackend(current, "", "")) {
							return true
						}
						rows, err := coreDeps.Storage.ListInstanceData()
						if err != nil {
							log.Warn("Unable to check persisted tymux demand, assuming the daemon is needed", "err", err)
							return true
						}
						for _, row := range rows {
							if row.Backend == domain.BackendTymux && row.ArchivedAt == nil && !row.Status.IsSuspended() {
								return true
							}
						}
						return false
					}, onSpawn)
				}
				if tymuxNeeded(cfg, resolvedBackend) {
					if err := startTymuxdSupervisor(ctx, tymux.ResolveDaemonConfig(), strictStartup, tymuxdKeepServerFlag,
						tymux.EnsureDaemonRunning, a.OnStop, a.Go, monitorTymuxd); err != nil {
						return err
					}
				} else {
					a.Go("tymuxd-supervisor", func(ctx context.Context) { monitorTymuxd(ctx, tymux.ResolveDaemonConfig()) })
				}

				// --tmux-keep-server intentionally keeps the tmux server (and anything
				// attached to it) alive across this restart, but any control-mode client
				// this process spawns will be brand new -- so any control-mode client
				// still attached at this exact point is necessarily a leftover from the
				// previous process instance (BUG-042). Reconcile before restoring any
				// session, which is the earliest point a fresh control-mode client could
				// be spawned.
				cleanupOrphanedControlModeClients(config.IsIsolatedInstance(), tmux.KillOrphanedControlModeClients)
				// Create a keepalive session so the tmux server does not exit when all user sessions close.
				if err := tmux.CreateKeepaliveSession(""); err != nil {
					if strictStartup {
						return fmt.Errorf("failed to create tmux keepalive session (unset STAPLER_SQUAD_STRICT_STARTUP to suppress): %w", err)
					}
					log.Warn("Failed to create keepalive session", "err", err)
				}
				// Set exit-empty off so the server survives even if the keepalive dies.
				if tmuxKeepServerFlag {
					if err := tmux.SetExitEmpty("", false); err != nil {
						if strictStartup {
							return fmt.Errorf("failed to set tmux exit-empty off (unset STAPLER_SQUAD_STRICT_STARTUP to suppress): %w", err)
						}
						log.Warn("Failed to set tmux exit-empty off", "err", err)
					}
				}

				rt, err := server.BuildRuntimeDeps(tmuxReady, svcDeps, cfg)
				if err != nil {
					return err
				}

				srv = server.NewServerWithDeps(address, rt.ToServerDeps(), web.GetDistFS)
				backlogSvc = rt.BacklogService
				srv.SetHostnames(hostnames)

				// Derive the login-shell PATH for ProbeProgram lookups off the request
				// path; the service constructor stays hermetic (Task 1.1.4d2).
				coreDeps.SessionService.StartProgramProbeLoginPath()

				localOrigin := fmt.Sprintf("http://%s", address)
				srv.SetOrigins([]string{localOrigin})

				// STAPLER_SQUAD_EXTRA_ORIGINS lets an isolated DevStack's next-dev frontend past
				// CORS. Only honored when STAPLER_SQUAD_INSTANCE is also explicitly set — the
				// default/systemd instance never sets a custom instance name, so this env var is
				// a structural no-op there regardless of its value (ADR-001 §2, pre-mortem.md
				// Failure #3). Each entry must be an exact http(s)://localhost:<port> or
				// http(s)://127.0.0.1:<port> origin — anything else is rejected and logged, never
				// silently trusted.
				if os.Getenv("STAPLER_SQUAD_INSTANCE") != "" {
					if extraOriginsRaw := os.Getenv("STAPLER_SQUAD_EXTRA_ORIGINS"); extraOriginsRaw != "" {
						validExtraOrigins, _ := parseExtraOrigins(extraOriginsRaw)
						srv.SetOrigins(append(srv.GetOrigins(), validExtraOrigins...))
					}
					log.Info("CORS trusted origins", "origins", srv.GetOrigins())
				}

				if raw := os.Getenv(server.TrustedProxyHostsEnv); raw != "" {
					valid, rejected := server.ParseTrustedProxyHosts(raw)
					srv.SetTrustedProxyHosts(valid)
					log.Info("Trusted proxy hosts for the local listener", "hosts", valid, "rejected", len(rejected))
				}

				if err := setupLocalAuth(srv, cfg, !remoteAccessFlag && !cfg.PasskeyEnabled); err != nil {
					return err
				}

				// Bind and start serving :8543 (incl. /mcp) before remote access,
				// not after. startRemoteAccess does real network I/O before it ever
				// touches a socket -- per-LAN-IP reverse DNS/avahi/mDNS hostname
				// discovery (resolveLANHostnames), a forward-DNS ownership re-check
				// per discovered hostname (hostnameValidator), then TLS cert
				// generation (EnsureNetworkTLSCerts) -- measured at 16+ seconds on
				// this machine, long enough that a reconnecting MCP client's own
				// backoff window (~31s total, Claude Code's documented HTTP-transport
				// retry budget) can already be half gone before the local listener
				// even exists. None of that work touches srv's already-registered
				// mux routes, so local :8543 traffic (including /mcp) has no reason
				// to wait for it. remoteAccess (used below by startHostnameDetector)
				// is unaffected by this reorder -- only when the local listener
				// starts relative to it changes, not its own value or error handling.
				a.Go("http-server", func(ctx context.Context) {
					log.Info("Starting web server", "address", address)
					if err := srv.Start(ctx); err != nil {
						log.Error("HTTP server stopped", "err", err)
					}
				})

				// Start a second HTTPS server with passkey auth for remote access.
				var remoteAccess *remoteAccessResult
				if remoteAccessFlag || cfg.PasskeyEnabled {
					var raErr error
					remoteAccess, raErr = startRemoteAccess(ctx, srv, address, cfg, remotePortFlag, coreDeps.Storage, backlogSvc, coreDeps.SessionService)
					if raErr != nil {
						return fmt.Errorf("start remote access: %w", raErr)
					}
				}

				// The hostname detector always starts, regardless of the
				// remote-access/passkey setting -- periodic redetection of
				// Server.hostnames is this feature's primary success metric
				// and must not depend on remote access being enabled
				// (project_plans/network-hostname-redetect Task 2.1.2c).
				// WAHandler/CertStore are nil when remote access is
				// disabled; redetect's nil-checks (Epic 2.2) mean this still
				// keeps Server.hostnames current, just without RPID/TLS
				// publication. Extracted into startHostnameDetector (mirrors
				// the superviseTymuxd extraction below) so the disable-flag
				// branch and wiring are independently testable without a
				// real *warren.App or OS network monitor.
				startHostnameDetector(srv.Mux(), srv, remoteAccess,
					func() (NetworkChangeSource, error) { return newTailscaleNetmonSource() },
					a.Go, a.OnStop)

				return nil
			})

			return app.Run(ctx)
		},
	}

	resetCmd = &cobra.Command{
		Use:   "reset",
		Short: "Reset all stored instances",
		RunE: func(cmd *cobra.Command, args []string) error {
			// Load config first so we can configure logging properly
			cfg := config.LoadConfig()
			log.InitializeWithConfig(false, buildLogConfig(false, cfg, false))
			defer func() {
				log.LogSessionPathsToStderr()
				log.Close()
			}()

			repo, err := session.NewEntRepository()
			if err != nil {
				return fmt.Errorf("failed to initialize repository: %w", err)
			}
			defer repo.Close()
			storage, err := session.NewStorageWithRepository(repo)
			if err != nil {
				return fmt.Errorf("failed to initialize storage: %w", err)
			}
			if err := storage.DeleteAllInstances(); err != nil {
				return fmt.Errorf("failed to reset storage: %w", err)
			}
			fmt.Println("Storage has been reset successfully")

			if err := tmux.CleanupSessions(executor.MakeExecutor()); err != nil {
				return fmt.Errorf("failed to cleanup tmux sessions: %w", err)
			}
			fmt.Println("Tmux sessions have been cleaned up")

			if err := git.CleanupWorktrees(); err != nil {
				return fmt.Errorf("failed to cleanup worktrees: %w", err)
			}
			fmt.Println("Worktrees have been cleaned up")

			// Kill any daemon that's running.
			if err := daemon.StopDaemon(); err != nil {
				return err
			}
			fmt.Println("daemon has been stopped")

			return nil
		},
	}

	debugCmd = &cobra.Command{
		Use:   "debug",
		Short: "Print debug information like config paths",
		RunE: func(cmd *cobra.Command, args []string) error {
			// Load config first so we can configure logging properly
			cfg := config.LoadConfig()
			log.InitializeWithConfig(false, buildLogConfig(false, cfg, false))
			defer func() {
				log.LogSessionPathsToStderr()
				log.Close()
			}()

			configDir, err := config.GetConfigDir()
			if err != nil {
				return fmt.Errorf("failed to get config directory: %w", err)
			}
			configJson, _ := json.MarshalIndent(cfg, "", "  ")

			fmt.Printf("Config: %s\n%s\n", filepath.Join(configDir, config.ConfigFileName), configJson)

			// Check for key binding conflicts
			fmt.Println("\n=== Key Binding Validation ===")
			bridge := cmdbridge.GetGlobalBridge()
			issues := bridge.ValidateSetup()

			if len(issues) > 0 {
				fmt.Printf("❌ Found %d validation issues:\n", len(issues))
				for _, issue := range issues {
					fmt.Printf("  - %s\n", issue)
				}
			} else {
				fmt.Println("✅ No key binding conflicts detected")
			}

			return nil
		},
	}

	versionCmd = &cobra.Command{
		Use:   "version",
		Short: "Print the version number of stapler-squad",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Printf("stapler-squad version %s\n", version)
			if buildinfo.Branch != "" || buildinfo.Commit != "" {
				worktreeNote := ""
				if buildinfo.Worktree == "true" {
					worktreeNote = " (worktree checkout)"
				}
				fmt.Printf("  branch: %s  commit: %s%s\n", orUnknown(buildinfo.Branch), orUnknown(buildinfo.Commit), worktreeNote)
			}
			fmt.Printf("https://github.com/TylerStaplerAtFanatics/stapler-squad/releases/tag/v%s\n", version)
		},
	}

	testPtyCmd = &cobra.Command{
		Use:   "test-pty",
		Short: "Test PTY initialization and discovery",
		RunE: func(cmd *cobra.Command, args []string) error {
			// Initialize logging
			cfg := config.LoadConfig()
			log.InitializeWithConfig(false, buildLogConfig(false, cfg, true))
			defer log.Close()

			fmt.Println("=== PTY Initialization Test ===")

			// Load existing sessions
			repo, err := session.NewEntRepository()
			if err != nil {
				return fmt.Errorf("failed to initialize repository: %w", err)
			}
			defer repo.Close()
			storage, err := session.NewStorageWithRepository(repo)
			if err != nil {
				return fmt.Errorf("failed to initialize storage: %w", err)
			}

			instances, err := storage.LoadInstances() //nolint:forbidigo // this CLI path acts on every stored instance
			if err != nil {
				return fmt.Errorf("failed to load instances: %w", err)
			}

			fmt.Printf("Found %d sessions\n\n", len(instances))

			// Test PTY initialization for each session
			for _, inst := range instances {
				fmt.Printf("Session: %s\n", inst.Title)
				fmt.Printf("  Status: %v\n", inst.Status)
				fmt.Printf("  Path: %s\n", inst.Path)
				fmt.Printf("  Branch: %s\n", inst.Branch)

				// Test PTY access
				if inst.Started() {
					ptyReader, err := inst.GetPTYReader()
					if err != nil {
						fmt.Printf("  ❌ PTY Error: %v\n", err)
					} else {
						fmt.Printf("  ✅ PTY: FD %d\n", ptyReader.Fd())

						// Try to get PTY path (cross-platform)
						var ptyPath string
						linuxPath := fmt.Sprintf("/proc/self/fd/%d", ptyReader.Fd())
						macosPath := fmt.Sprintf("/dev/fd/%d", ptyReader.Fd())

						ptyPath, err = os.Readlink(linuxPath)
						if err != nil {
							ptyPath, err = os.Readlink(macosPath)
							if err != nil {
								fmt.Printf("  ⚠️  PTY Path: Unable to resolve (error: %v)\n", err)
							} else {
								fmt.Printf("  ✅ PTY Path: %s (macOS)\n", ptyPath)
							}
						} else {
							fmt.Printf("  ✅ PTY Path: %s (Linux)\n", ptyPath)
						}
					}
				} else {
					fmt.Printf("  ⚠️  Session not started\n")
				}
				fmt.Println()
			}

			// Test PTY discovery
			fmt.Println("=== PTY Discovery Test ===")
			discovery := ptydiscovery.NewPTYDiscovery()
			discovery.SetSessions(instances)
			err = discovery.Refresh()
			if err != nil {
				fmt.Printf("❌ Discovery Error: %v\n", err)
			} else {
				connections := discovery.GetConnections()
				fmt.Printf("Discovered %d PTY connections:\n\n", len(connections))
				for i, conn := range connections {
					fmt.Printf("%d. Session: %s\n", i+1, conn.SessionName)
					fmt.Printf("   Path: %s\n", conn.Path)
					fmt.Printf("   PID: %d\n", conn.PID)
					fmt.Printf("   Command: %s\n", conn.Command)
					fmt.Printf("   Status: %v\n", conn.Status)
					fmt.Println()
				}
			}

			return nil
		},
	}

	listSessionsCmd = &cobra.Command{
		Use:   "list",
		Short: "List all sessions",
		RunE: func(cmd *cobra.Command, args []string) error {
			// Initialize logging
			cfg := config.LoadConfig()
			log.InitializeWithConfig(false, buildLogConfig(false, cfg, false))
			defer log.Close()

			repo, err := session.NewEntRepository()
			if err != nil {
				return fmt.Errorf("failed to initialize repository: %w", err)
			}
			defer repo.Close()
			storage, err := session.NewStorageWithRepository(repo)
			if err != nil {
				return fmt.Errorf("failed to initialize storage: %w", err)
			}

			instances, err := storage.LoadInstances() //nolint:forbidigo // this CLI path acts on every stored instance
			if err != nil {
				return fmt.Errorf("failed to load instances: %w", err)
			}

			if len(instances) == 0 {
				fmt.Println("No sessions found")
				return nil
			}

			fmt.Printf("Found %d sessions:\n\n", len(instances))
			for i, inst := range instances {
				fmt.Printf("%d. %s\n", i+1, inst.Title)
				fmt.Printf("   Status: %v\n", inst.Status)
				fmt.Printf("   Path: %s\n", inst.Path)
				if inst.Branch != "" {
					fmt.Printf("   Branch: %s\n", inst.Branch)
				}
				if inst.Started() {
					fmt.Printf("   Started: Yes\n")
				} else {
					fmt.Printf("   Started: No\n")
				}
				fmt.Println()
			}

			return nil
		},
	}

	printQRCodesCmd = &cobra.Command{
		Use:   "print-qr-codes",
		Short: "Generate a 1-hour setup token and print QR codes for all detected domains",
		RunE: func(cmd *cobra.Command, args []string) error {
			port, _ := cmd.Flags().GetInt("remote-port")
			rpID, _ := cmd.Flags().GetString("rp-id")

			// Generate and persist a new setup token so the running server picks it up.
			configDir, err := config.GetConfigDir()
			if err != nil {
				return fmt.Errorf("get config dir: %w", err)
			}
			setupTokenPath := filepath.Join(configDir, serverauth.SetupTokenDir, serverauth.SetupTokenFile)
			mgr := serverauth.NewSetupManager()
			token, err := mgr.GenerateToFile(setupTokenPath)
			if err != nil {
				return fmt.Errorf("generate setup token: %w", err)
			}
			fmt.Fprintf(os.Stderr, "New setup token written to %s (valid 1h)\n", setupTokenPath)

			lanIPs := detectLANIPs(cmd.Context())
			lanIPStr := lanIPs[0]

			var hostnames []string
			hostnameSeen := make(map[string]bool)
			for _, ip := range lanIPs {
				for _, name := range resolveLANHostnames(cmd.Context(), ip) {
					if !hostnameSeen[name] {
						hostnameSeen[name] = true
						hostnames = append(hostnames, name)
					}
				}
			}

			displayHost := rpID
			if displayHost == "" {
				if len(hostnames) > 0 {
					displayHost = hostnames[0]
				} else {
					displayHost = lanIPStr
				}
			}

			// Collect all unique hosts to print QR codes for.
			seen := make(map[string]bool)
			var hosts []string
			addHost := func(h string) {
				if !seen[h] {
					seen[h] = true
					hosts = append(hosts, h)
				}
			}
			addHost(displayHost)
			for _, hn := range hostnames {
				addHost(hn)
			}
			for _, ip := range lanIPs {
				addHost(ip)
			}

			for _, host := range hosts {
				caURL := fmt.Sprintf("https://%s:%d/auth/ca.pem", host, port)
				setupURL := fmt.Sprintf("https://%s:%d/login?setup_token=%s", host, port, token)

				fmt.Fprintf(os.Stderr, "\n══ Domain: %s ══\n", host)
				fmt.Fprintf(os.Stderr, "\n── QR Code 1: Install CA certificate ──\n")
				if qrErr := serverauth.PrintQRToTerminal(caURL); qrErr != nil {
					fmt.Fprintf(os.Stderr, "QR print failed: %v\n", qrErr)
				}
				fmt.Fprintf(os.Stderr, "\n── QR Code 2: Register passkey (valid 1h) ──\n")
				if qrErr := serverauth.PrintQRToTerminal(setupURL); qrErr != nil {
					fmt.Fprintf(os.Stderr, "QR print failed: %v\n", qrErr)
				}
			}
			return nil
		},
	}
)

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

func init() {
	rootCmd.Flags().BoolVar(&mcpFlag, "mcp", false,
		"Run as an MCP server (stdio transport). Reads MCP JSON-RPC from stdin, writes to stdout. "+
			"Log output goes to stderr. Mutually exclusive with web server mode.")
	rootCmd.Flags().BoolVar(&daemonFlag, "daemon", false, "Run a program that loads all sessions"+
		" and runs autoyes mode on them.")
	rootCmd.Flags().BoolVar(&testModeFlag, "test-mode", false, "Run in test mode with isolated data directory")
	rootCmd.Flags().StringVar(&testDirFlag, "test-dir", "", "Custom test data directory (defaults to /tmp/stapler-squad-test-<PID>)")

	// Discovery mode flags
	rootCmd.Flags().StringVar(&discoveryModeFlag, "discovery-mode", "",
		"Instance discovery mode: managed-only, external-only, or all (default: managed-only)")
	rootCmd.Flags().BoolVar(&discoverExtFlag, "discover-external", false,
		"Enable external instance discovery (shorthand for --discovery-mode=all with attach enabled)")

	// Profiling flags
	rootCmd.Flags().BoolVar(&profileFlag, "profile", false, "Enable runtime profiling (HTTP server + goroutine monitoring)")
	rootCmd.Flags().IntVar(&profilePortFlag, "profile-port", 6060, "Port for pprof HTTP server (default: 6060)")
	rootCmd.Flags().IntVar(&profileMutexFractionFlag, "profile-mutex-fraction", profiling.DefaultMutexFraction, "With --profile: sample 1/N contended mutex events (1 = every event, costly)")
	rootCmd.Flags().IntVar(&profileBlockRateFlag, "profile-block-rate", profiling.DefaultBlockRateNs, "With --profile: block profile rate in ns (1 = every event, costly)")
	rootCmd.Flags().BoolVar(&traceFlag, "trace", false, "Enable execution tracing to /tmp/stapler-squad-trace-<PID>.out")

	// Remote access and passkey flags
	rootCmd.Flags().StringVar(&listenAddrFlag, "listen", "",
		"Loopback address to listen on (e.g. '127.0.0.1:8543'); non-loopback is rejected. Overrides config listen_address.")
	rootCmd.Flags().BoolVar(&remoteAccessFlag, "remote-access", false,
		"Enable remote access: starts a second HTTPS server with passkey auth on --remote-port (default 8444). "+
			"Local server on localhost remains unchanged.")
	rootCmd.Flags().BoolVar(&enableFederationFlag, "enable-federation", false,
		"Federate sessions with enrolled peer instances (read-only list, detail and terminal). Requires remote access/gossip; off by default.")
	rootCmd.Flags().IntVar(&remotePortFlag, "remote-port", 8444,
		"Port for the remote access HTTPS server (used with --remote-access, default: 8444)")
	rootCmd.Flags().StringVar(&rpIDFlag, "rp-id", "",
		"WebAuthn Relying Party ID override (your LAN IP or hostname, e.g. '192.168.1.42'). "+
			"Defaults to the detected LAN IP.")
	rootCmd.Flags().BoolVar(&tmuxKeepServerFlag, "tmux-keep-server", true,
		"Keep tmux server running even when all user sessions close (sets exit-empty off). "+
			"Use this if the tmux server frequently stops between sessions.")
	rootCmd.Flags().BoolVar(&tymuxdKeepServerFlag, "tymuxd-keep-server", true,
		"Keep the tymuxd daemon running across a stapler-squad restart, matching tmux's own "+
			"--tmux-keep-server default. Pass --tymuxd-keep-server=false to stop it via the "+
			"App.OnStop hook on shutdown instead.")
	rootCmd.Flags().StringVar(&openURLFlag, "open-url", "",
		"Translate an ssq:// deep link to a local web UI URL and open it via the OS's default "+
			"opener (open on macOS, xdg-open on Linux), then exit. Used as the ssq:// scheme handler.")
	rootCmd.Flags().StringVar(&registerLinuxSchemeFlag, "register-linux-scheme", "",
		"(Linux only, internal) Idempotently register the given binary path as the OS handler "+
			"for the ssq:// URL scheme via a .desktop file + xdg-mime, then exit. "+
			"Invoked by scripts/install-service.sh.")
	rootCmd.Flags().BoolVar(&listKnownHostsFlag, "list-known-hosts", false,
		"Print the local Workspace Host Registry's known peer hosts (identity, advertised "+
			"address(es), last-seen time) to stdout, then exit. Peers only appear here if "+
			"they're reachable at the network layer (same LAN or VPN/Tailscale-style overlay) "+
			"— this registry does not perform NAT traversal or cross-network discovery.")

	// Hide the daemonFlag as it's only for internal use
	err := rootCmd.Flags().MarkHidden("daemon")
	if err != nil {
		panic(err)
	}
	if err := rootCmd.Flags().MarkHidden("register-linux-scheme"); err != nil {
		panic(err)
	}

	printQRCodesCmd.Flags().Int("remote-port", 8444, "Port of the remote access HTTPS server")
	printQRCodesCmd.Flags().String("rp-id", "", "Override hostname/IP (defaults to detected LAN hostname)")

	rootCmd.AddCommand(debugCmd)
	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(resetCmd)
	rootCmd.AddCommand(testPtyCmd)
	rootCmd.AddCommand(listSessionsCmd)
	rootCmd.AddCommand(newTymuxSnapshotCmd())
	rootCmd.AddCommand(newIntegrationCredentialCmd())
	rootCmd.AddCommand(newContractBundleCmd())
	rootCmd.AddCommand(printQRCodesCmd)
	rootCmd.AddCommand(commands.NewGetSessionCmd())
	rootCmd.AddCommand(commands.NewCreateSessionCmd())
	rootCmd.AddCommand(commands.NewListSessionsCmd())
	rootCmd.AddCommand(commands.NewSteerCmd())
	rootCmd.AddCommand(commands.NewGetDiffCmd())
	rootCmd.AddCommand(commands.EnsurePortsFreeCmd)
	rootCmd.AddCommand(commands.NewRemoteCmd())
	rootCmd.AddCommand(commands.NewPeerCmd())
	rootCmd.AddCommand(commands.NewWorkspaceCmd())
	rootCmd.AddCommand(commands.NewPeerBridgeCmd())
}

// tymuxNeeded reports whether tymuxd supervision should run for this process
// (Epic 2.2, project_plans/tymux-bundled-integration/implementation/plan.md
// Task 2.2.1a). True when resolvedBackend is the tymux global default, OR
// when any entry in cfg.TymuxSessionOverrides (Phase 4, config/config.go) is
// true — a per-session override set (e.g. via SetTymuxSessionOverride) before
// this process started must also trigger startup supervision, otherwise a
// session already pinned to tymux from a prior process would find no daemon
// running when it starts.
func tymuxNeeded(cfg *config.Config, resolvedBackend domain.ProcessManagerBackend) bool {
	if resolvedBackend == domain.BackendTymux {
		return true
	}
	if cfg == nil {
		return false
	}
	for _, forceTymux := range cfg.TymuxSessionOverrides {
		if forceTymux {
			return true
		}
	}
	return false
}

// superviseTymuxd is the daemon startup/shutdown decision logic for tymuxd
// (Epic 2.2, project_plans/tymux-bundled-integration/implementation/plan.md),
// extracted out of the cobra "runtime" phase's RunE closure so it's
// independently testable. Mirrors tmux's own EnsureServerRunning posture:
// non-fatal by default (log.Warn and continue) so a tymuxd that fails to
// start never blocks stapler-squad from serving tmux-backed sessions, unless
// strictStartup opts into hard failure.
//
// ensure and registerStop are injected (rather than calling
// tymux.EnsureDaemonRunning / a.OnStop directly) so tests can substitute
// fakes instead of spawning a real tymuxd subprocess or a real *warren.App.
func superviseTymuxd(ctx context.Context, cfg tymux.DaemonConfig, strictStartup, keepServer bool,
	ensure func(context.Context, tymux.DaemonConfig) (tymux.TymuxdReady, error),
	registerStop func(name string, fn func(context.Context) error)) error {
	tymuxdReady, tymuxErr := ensure(ctx, cfg)
	if tymuxErr != nil {
		if strictStartup {
			return fmt.Errorf("tymuxd startup failed (unset STAPLER_SQUAD_STRICT_STARTUP to suppress): %w", tymuxErr)
		}
		log.Warn("Failed to ensure tymuxd running", "err", tymuxErr)
		return nil
	}

	switch {
	case !tymuxdReady.Spawned:
		// This process only reused an already-healthy tymuxd -- per
		// TymuxdReady.Spawned's doc comment (session/tymux/supervise.go),
		// that daemon may belong to a DIFFERENT process sharing the same
		// configDir (default/"shared" instance, or a named instance
		// started twice). Never register a stop hook for a daemon this
		// process didn't start -- StopTymuxd() has no ownership check of
		// its own, only a PID file, so doing so could kill a daemon a
		// still-running sibling process depends on (the same "isolated
		// config dir, shared daemon" hazard config.IsNamedInstance's doc
		// comment documents for tmux).
		log.Info("tymuxd already running (reused, not started by this process) -- not registering a stop hook for it")
	case !keepServer:
		registerStop("tymuxd", func(ctx context.Context) error { return tymux.StopTymuxd(tymux.ShutdownStopReason) })
	default:
		log.Info("tymuxd will remain running across this shutdown (--tymuxd-keep-server=true)")
	}
	return nil
}

func startTymuxdSupervisor(ctx context.Context, cfg tymux.DaemonConfig, strictStartup, keepServer bool,
	ensure func(context.Context, tymux.DaemonConfig) (tymux.TymuxdReady, error),
	registerStop func(string, func(context.Context) error),
	startWorker func(string, func(context.Context)),
	monitor func(context.Context, tymux.DaemonConfig)) error {
	if err := superviseTymuxd(ctx, cfg, strictStartup, keepServer, ensure, registerStop); err != nil {
		return err
	}
	startWorker("tymuxd-supervisor", func(ctx context.Context) { monitor(ctx, cfg) })
	return nil
}

// extraOriginPattern matches an exact http(s)://localhost:<port> or
// http(s)://127.0.0.1:<port> origin — no path, query, wildcard, or other host.
var extraOriginPattern = regexp.MustCompile(`^https?://(localhost|127\.0\.0\.1):\d+$`)

// parseExtraOrigins splits raw on commas and strings.TrimSpace's each entry,
// validating it against extraOriginPattern. Entries that pass are returned in
// valid; entries that fail are logged via log.Warn (naming the offending entry)
// and returned in rejected — they are never silently included in valid.
func parseExtraOrigins(raw string) (valid []string, rejected []string) {
	for _, entry := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" {
			continue
		}
		if extraOriginPattern.MatchString(trimmed) {
			valid = append(valid, trimmed)
		} else {
			log.Warn("Rejected invalid STAPLER_SQUAD_EXTRA_ORIGINS entry", "entry", trimmed)
			rejected = append(rejected, trimmed)
		}
	}
	return valid, rejected
}

// resolveLANHostnames returns a list of domain names suitable for use as a WebAuthn rpID
// or TLS SANs. It collects all identifiable hostnames from various sources.
// ctx bounds every subprocess/DNS call this makes -- a caller with a tight
// per-cycle deadline (HostnameDetector.redetect) can cancel it mid-call
// instead of merely gating the next call from starting.
func resolveLANHostnames(ctx context.Context, lanIPStr string) []string {
	var hostnames []string
	seen := make(map[string]bool)

	add := func(name string) {
		name = strings.TrimSpace(name)
		if name != "" && strings.Contains(name, ".") && !seen[name] {
			hostnames = append(hostnames, name)
			seen[name] = true
		}
	}

	// 1. Reverse DNS — works when the DHCP server registers PTR records.
	if names, err := net.LookupAddr(lanIPStr); err == nil {
		for _, name := range names {
			// PTR records end with a trailing dot; strip it.
			if len(name) > 0 && name[len(name)-1] == '.' {
				name = name[:len(name)-1]
			}
			add(name)
		}
	}

	// 1b. macOS split-DNS scopes forward lookups by search domain (e.g. a
	// VPN profile routes *.corp.example to a corp resolver and a home
	// router's domain to the router), but a PTR query has no domain
	// suffix to match against — so it always falls through to the
	// system's default/unscoped resolver. If that default is a VPN/corp
	// resolver, a LAN router's PTR record (e.g. a UniFi "Local DNS
	// Record") is silently invisible to step 1 above even though it
	// exists and answers fine when queried directly. Ask every
	// nameserver scutil knows about — including scoped ones — so that
	// record isn't lost.
	for _, name := range reverseDNSViaKnownNameservers(ctx, lanIPStr) {
		add(name)
	}

	// 2. Linux-specific: mDNS reverse lookup via avahi-resolve
	avahiCtx, avahiCancel := context.WithTimeout(ctx, 5*time.Second)
	defer avahiCancel()
	avahiCmd := safeexec.CommandContext(avahiCtx, "avahi-resolve", "-a", lanIPStr)
	if out, err := avahiCmd.Output(); err == nil {
		fields := strings.Fields(string(out))
		if len(fields) >= 2 {
			add(fields[1])
		}
	}

	// 3. Try hostname -f for FQDN
	hostnameCtx, hostnameCancel := context.WithTimeout(ctx, 5*time.Second)
	defer hostnameCancel()
	hostnameCmd := safeexec.CommandContext(hostnameCtx, "hostname", "-f")
	if out, err := hostnameCmd.Output(); err == nil {
		add(string(out))
	}

	hostname, hostErr := os.Hostname()
	if hostErr == nil && hostname != "" {
		// 4. hostname + search domains
		for _, domain := range getDNSSearchDomains(ctx) {
			if domain == "local" {
				continue
			}
			add(hostname + "." + domain)
		}

		// 5. mDNS .local fallback
		add(hostname + ".local")
	}

	return hostnames
}

// getDNSSearchDomains returns the DNS search domains configured on this system.
// It checks /etc/resolv.conf first, then falls back to `scutil --dns` on macOS
// (where /etc/resolv.conf is not the authoritative source).
func getDNSSearchDomains(ctx context.Context) []string {
	seen := make(map[string]bool)
	var domains []string

	add := func(d string) {
		if d != "" && !seen[d] {
			seen[d] = true
			domains = append(domains, d)
		}
	}

	// /etc/resolv.conf — works reliably on Linux; present but advisory on macOS.
	if data, err := os.ReadFile("/etc/resolv.conf"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "search ") {
				for _, d := range strings.Fields(line)[1:] {
					add(d)
				}
			}
		}
	}

	// scutil --dns — macOS authoritative source for search domains.
	scutilCtx, scutilCancel := context.WithTimeout(ctx, 5*time.Second)
	defer scutilCancel()
	scutilCmd := safeexec.CommandContext(scutilCtx, "scutil", "--dns")
	if out, err := scutilCmd.Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			line = strings.TrimSpace(line)
			// Format: "search domain[N] : example.com"
			if strings.HasPrefix(line, "search domain") {
				if parts := strings.SplitN(line, ":", 2); len(parts) == 2 {
					add(strings.TrimSpace(parts[1]))
				}
			}
		}
	}

	return domains
}

// scutilNameservers extracts every nameserver IP scutil knows about,
// including ones scoped to a single search domain (e.g. a LAN router
// handling only a home domain while a VPN resolver handles everything
// else). Returns nil on non-macOS systems where scutil isn't present.
func scutilNameservers(parent context.Context) []string {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	out, err := safeexec.CommandContext(ctx, "scutil", "--dns").Output()
	if err != nil {
		return nil
	}

	seen := make(map[string]bool)
	var servers []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		// Format: "nameserver[N] : 192.168.1.1"
		if !strings.HasPrefix(line, "nameserver[") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		ns := strings.TrimSpace(parts[1])
		if ns != "" && !seen[ns] {
			seen[ns] = true
			servers = append(servers, ns)
		}
	}
	return servers
}

// forwardLookupViaKnownNameservers resolves hostname against every
// nameserver scutil reports, the forward-lookup analog of
// reverseDNSViaKnownNameservers below: a forward query is scoped by search
// domain (e.g. "staplerhome.internal"), and an unscoped VPN resolver can take
// priority over a LAN router's scoped resolver for that same domain, so
// net.LookupHost's OS-chosen resolver order can return "no such host" from
// the wrong resolver even though the LAN router would have answered.
// Querying each known nameserver directly finds a LAN-only A record that
// step would otherwise miss.
func forwardLookupViaKnownNameservers(parent context.Context, hostname string) []string {
	seen := make(map[string]bool)
	var ips []string
	for _, server := range scutilNameservers(parent) {
		resolver := &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				d := net.Dialer{Timeout: 3 * time.Second}
				return d.DialContext(ctx, network, net.JoinHostPort(server, "53"))
			},
		}
		ctx, cancel := context.WithTimeout(parent, 3*time.Second)
		found, err := resolver.LookupHost(ctx, hostname)
		cancel()
		if err != nil {
			continue
		}
		for _, ip := range found {
			if !seen[ip] {
				seen[ip] = true
				ips = append(ips, ip)
			}
		}
	}
	return ips
}

// reverseDNSViaKnownNameservers performs a PTR lookup for lanIPStr against
// every nameserver scutil reports, rather than relying on the OS's default
// resolver selection. A PTR query carries no domain suffix, so per-domain
// split-DNS scoping (which routes forward lookups like *.home.example to a
// LAN router and everything else to a VPN/corp resolver) can't route it
// correctly — it always falls through to whichever resolver is unscoped or
// listed first. Querying each known nameserver directly finds a LAN-only
// PTR record that step 1's net.LookupAddr would otherwise miss.
func reverseDNSViaKnownNameservers(parent context.Context, lanIPStr string) []string {
	seen := make(map[string]bool)
	var names []string
	for _, server := range scutilNameservers(parent) {
		resolver := &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				d := net.Dialer{Timeout: 3 * time.Second}
				return d.DialContext(ctx, network, net.JoinHostPort(server, "53"))
			},
		}
		ctx, cancel := context.WithTimeout(parent, 3*time.Second)
		found, err := resolver.LookupAddr(ctx, lanIPStr)
		cancel()
		if err != nil {
			continue
		}
		for _, name := range found {
			name = strings.TrimSuffix(name, ".")
			if name != "" && !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	return names
}

// getOutboundIP detects the primary LAN IP by consulting the OS routing table.
// No data is sent – this just triggers a routing lookup.
func getOutboundIP() (net.IP, error) {
	conn, err := net.Dial("udp", "8.8.8.8:53")
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).IP, nil
}

// listNonLoopbackIPs enumerates every non-loopback, non-link-local IPv4
// address bound to an up local interface. getOutboundIP only reports the
// single interface the OS routing table picks for outbound internet traffic
// -- typically a VPN tunnel when one is active -- so it can miss the real LAN
// entirely (and any hostnames that only resolve on that LAN, e.g. a router's
// local DNS record). This enumerates all of them instead.
func listNonLoopbackIPs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seen := make(map[string]bool)
	var ips []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			s := ip4.String()
			if !seen[s] {
				seen[s] = true
				ips = append(ips, s)
			}
		}
	}
	return ips
}

// detectLANIPs returns every LAN IP that TLS certs and WebAuthn origins
// should cover: the OS-preferred outbound address first (preserving prior
// single-IP behavior and its use as the default display/rpID address), then
// any other interface addresses listNonLoopbackIPs finds that
// getOutboundIP's routing-table heuristic missed. ctx is accepted (though
// unused today, since neither collaborator here shells out or does network
// I/O with a cancelable context) so this matches HostnameDetector's
// detectFn func(context.Context) []string signature.
func detectLANIPs(_ context.Context) []string {
	seen := make(map[string]bool)
	var ips []string
	if lanIP, err := getOutboundIP(); err == nil && lanIP != nil {
		s := lanIP.String()
		seen[s] = true
		ips = append(ips, s)
	}
	for _, ip := range listNonLoopbackIPs() {
		if !seen[ip] {
			seen[ip] = true
			ips = append(ips, ip)
		}
	}
	if len(ips) == 0 {
		ips = []string{"127.0.0.1"}
	}
	return ips
}

// verifyHostnameOwnership reports whether hostname forward-resolves to an IP
// this machine actually owns. It gates two independent consumers against a
// single implementation: startRemoteAccess's boot-time candidate filter and
// reactive per-request rpID acceptance (both below), and (Epic 2.2)
// HostnameDetector's periodic-redetection validation gate -- a hostname
// discovered post-boot must pass the exact same ownership check as one seen
// at startup, not a second hand-rolled copy of it.
//
// A hostname not owned by this host may still be a legitimate LAN client --
// discovery (detectLANIPs/resolveLANHostnames) is one-shot at boot and can
// miss anything not yet resolvable at that instant (e.g. Wi-Fi/DHCP still
// coming up when launchd started this process). Accept it as a new rpID only
// if it forward-resolves to an IP this machine actually owns, so a request
// can't claim an arbitrary hostname as its RPID.
// ctx bounds the underlying DNS lookups -- HostnameDetector passes its
// per-cycle cycleCtx so a hung resolver can't stall redetect past
// cycleTimeout (see hostname_detector.go's redetect/cycleCtx doc comments);
// startRemoteAccess's one-shot boot-time call uses context.Background() via
// a thin adapter below since it isn't part of a bounded cycle loop.
func verifyHostnameOwnership(ctx context.Context, hostname string) bool {
	resolvedIPs, _ := net.DefaultResolver.LookupHost(ctx, hostname)
	// The OS's default resolver order can shadow a LAN-only search domain
	// with an unscoped VPN resolver (see forwardLookupViaKnownNameservers)
	// -- always also check every nameserver scutil knows about directly
	// rather than only falling back to it when net.LookupHost errors.
	resolvedIPs = append(resolvedIPs, forwardLookupViaKnownNameservers(ctx, hostname)...)
	ownIPs := listNonLoopbackIPs()
	for _, resolved := range resolvedIPs {
		for _, own := range ownIPs {
			if resolved == own {
				return true
			}
		}
	}
	return false
}

// remoteAccessResult carries the collaborators startRemoteAccess builds that
// HostnameDetector needs to keep publishing hostname/TLS/RPID state after
// startup: the WebAuthn handler (to register newly-verified hostnames as
// trusted RPIDs), the TLS cert store (to keep SANs current), and the initial
// per-IP hostname map (the detector's starting `networks` state).
type remoteAccessResult struct {
	Handler   *serverauth.Handler
	CertStore *tlscert.NetworkCertStore
	Networks  map[string][]string
	// VerifiedHostnames is the boot-time set that passed verifyHostnameOwnership;
	// Networks holds the raw, unverified candidates and must not feed the verdict.
	VerifiedHostnames []string
}

// remoteAuthSetup carries the auth-subsystem collaborators initRemoteAuth
// builds that startRemoteAccess still needs afterward: configDir (for the
// host-advertisement identity load that follows), store/setupMgr (for the
// bootstrap QR-code check), and sessions/waHandler (for the auth middleware
// and remoteAccessResult respectively).
type remoteAuthSetup struct {
	ConfigDir string
	Store     *serverauth.CredentialStore
	Sessions  *serverauth.SessionManager
	WAHandler *serverauth.Handler
	SetupMgr  *serverauth.SetupManager
}

// initRemoteAuth brings up the WebAuthn credential store, session manager,
// setup-token watcher, and route registration for the remote HTTPS server.
// Extracted out of startRemoteAccess to keep that function under the funlen
// gate -- this block is a self-contained "auth subsystem bring-up" unit with
// no branching into the surrounding TLS/hostname-detection logic, so it can
// be named and tested independently.
func initRemoteAuth(ctx context.Context, srv *server.Server, allRPIDs, origins []string, hostnameValidator func(string) bool, caFile, displayHost string, remotePort int, requireLocalAuth bool) (*remoteAuthSetup, error) {
	store, err := serverauth.NewCredentialStore()
	if err != nil {
		return nil, fmt.Errorf("create credential store: %w", err)
	}

	// Persist auth sessions so the phone stays logged in across server restarts.
	configDir, err := config.GetConfigDir()
	if err != nil {
		return nil, fmt.Errorf("get config dir: %w", err)
	}
	sessions := sharedAuthSessions(configDir)

	waHandler, err := serverauth.NewHandler(allRPIDs, origins, store, sessions, hostnameValidator)
	if err != nil {
		return nil, fmt.Errorf("create webauthn handler: %w", err)
	}
	installProxyPasskeyOrigins(waHandler, srv)

	setupMgr := serverauth.NewSetupManager()
	inviteMgr := serverauth.NewInviteManager()

	// Ensure the auth subdirectory exists so WatchFile can watch a quiet directory
	// instead of the busy root state dir (eliminates spurious fsnotify wakeups).
	authDir := filepath.Join(configDir, serverauth.SetupTokenDir)
	if err := os.MkdirAll(authDir, 0700); err != nil {
		log.Warn("failed to create auth dir", "path", authDir, "err", err)
	}
	setupTokenPath := filepath.Join(authDir, serverauth.SetupTokenFile)
	go setupMgr.WatchFile(ctx, setupTokenPath)

	// Register auth routes on the shared mux (accessible via both servers).
	serverauth.RegisterRoutes(srv.Mux(), waHandler, sessions, store, setupMgr, inviteMgr, caFile, displayHost, remotePort, remoteRouteOptions(srv, requireLocalAuth)...)

	return &remoteAuthSetup{
		ConfigDir: configDir,
		Store:     store,
		Sessions:  sessions,
		WAHandler: waHandler,
		SetupMgr:  setupMgr,
	}, nil
}

// startHostGossip registers the gossip-style host advertisement endpoint
// (docs/adr/ADR-002-workspace-host-registry-gossip.md) and the cross-host claim
// gossip endpoint on mux -- the same shared --remote-port mux, see
// host_advertisement.go's doc comment -- and starts their background loops.
// It also wires the resulting ClaimRecorder into storage, so every backlog
// item created with an ExternalURL records a claim (ADR-002 of
// project_plans/cross-host-claim-dedup/decisions/), and hands backlogSvc and
// storage the claim checkers. backlogSvc may be nil. Failures disable gossip
// with a warning rather than aborting remote access.
//
// The returned wait blocks until the advertiser, prune and claim-gossip loops
// have exited, which they do once ctx is cancelled. A loop can still touch
// configDir after the cancel, so a caller that removes configDir must wait first.
func startHostGossip(ctx context.Context, mux *http.ServeMux, configDir string, hostnames, lanIPs []string, remotePort int, storage *session.Storage, backlogSvc *backlogsvc.BacklogService, sessionSvc *services.SessionService, tlsPin func() string, tlsPinFor func(*http.Request) string, bindMove func(*sessionmove.Service, *movestore.Moves)) (wait func()) {
	var loops sync.WaitGroup
	wait = loops.Wait
	hostIdentity, err := hostclaim.LoadOrCreateHostIdentity(configDir)
	if err != nil {
		log.Warn("failed to load/create host identity, host advertisement disabled", "err", err)
		return wait
	}
	hostRegistry, err := hostclaim.NewHostRegistry(configDir, hostclaim.DefaultHostRegistryTTL)
	if err != nil {
		log.Warn("failed to open host registry, host advertisement disabled", "err", err)
		return wait
	}
	selfAddresses := make([]string, 0, len(hostnames)+len(lanIPs))
	for _, hn := range hostnames {
		selfAddresses = append(selfAddresses, fmt.Sprintf("%s:%d", hn, remotePort))
	}
	for _, ip := range lanIPs {
		selfAddresses = append(selfAddresses, fmt.Sprintf("%s:%d", ip, remotePort))
	}
	advertiser := hostclaim.NewHostAdvertiser(hostIdentity, hostRegistry, selfAddresses, hostclaim.DefaultHostAdvertisementInterval)
	peerRoutes := peertunnel.NewRoutes(configDir)
	advertiser.SetDialerFor(func(id hostclaim.HostID) hostclaim.DialFunc {
		if argv, ok := peerRoutes.Lookup(id.String()); ok {
			return peertunnel.Dialer{Argv: argv}.DialContext
		}
		return nil
	})
	serverauth.RegisterHostAdvertisementRoute(mux, hostIdentity, hostRegistry, advertiser, selfAddresses)
	wirePeerPairing(mux, advertiser, configDir, hostIdentity, hostRegistry, tlsPin, tlsPinFor)
	if storage != nil && sessionSvc != nil {
		// The routes answer 404 until the config-only session_move and peer_write_channel flags are on.
		if _, err := server.WireSessionMove(ctx, mux, server.SessionMoveBoot{
			ConfigDir: configDir, Identity: hostIdentity, Registry: hostRegistry, Storage: storage, Sessions: sessionSvc, Bind: bindMove,
		}); err != nil {
			log.Warn("failed to wire session move", "err", err)
		}
	}
	loops.Go(func() { advertiser.Run(ctx) })
	if enableFederationFlag {
		startSessionFederation(ctx, mux, hostIdentity, hostRegistry, sessionSvc)
	}
	pruneTicker := time.NewTicker(hostclaim.DefaultHostAdvertisementInterval)
	loops.Go(func() {
		defer pruneTicker.Stop()
		hostRegistry.RunPruneLoop(ctx, pruneTicker.C)
	})

	claimIndex, err := hostclaim.NewClaimIndex(configDir, hostRegistry)
	if err != nil {
		log.Warn("failed to open claim index, cross-host claim gossip disabled", "err", err)
		return wait
	}
	claimGossiper, err := hostclaim.NewClaimGossiper(hostIdentity, hostRegistry, claimIndex, selfAddresses, hostclaim.DefaultHostAdvertisementInterval)
	if err != nil {
		log.Warn("failed to build claim gossiper, cross-host claim gossip disabled", "err", err)
		return wait
	}
	serverauth.RegisterClaimAdvertisementRoute(mux, claimIndex, claimGossiper)
	loops.Go(func() { claimGossiper.Run(ctx) })

	deepLinkHost := ""
	if len(selfAddresses) > 0 {
		deepLinkHost, _, _ = net.SplitHostPort(selfAddresses[0])
	}
	recorder, err := session.NewClaimIndexRecorder(hostIdentity, claimIndex, claimGossiper, deepLinkHost, nil)
	if err != nil {
		log.Warn("failed to build claim recorder, claims will not be recorded", "err", err)
		return wait
	}
	storage.SetClaimRecorder(recorder)

	// The checks below are all gated by the cross_host_claim_dedup feature flag
	// (off by default), so wiring them here changes nothing until it is enabled.
	storage.SetForeignClaimLookup(claimcheck.NewFlagGatedForeignClaimLookup(recorder))
	storage.SetPRProvenanceSource(backlogsvc.NewFlagGatedPRProvenance(recorder))
	if backlogSvc != nil {
		checker := claimcheck.NewLocalClaimChecker(claimIndex, hostIdentity.ID, hostRegistry).SignLookupsWith(hostIdentity)
		backlogSvc.SetClaimChecker(checker, checker)
	}
	return wait
}

// wirePeerPairing makes the advertisement carry the TLS leaf pin and registers the pairing
// endpoint. The endpoint answers 404 for everyone until the config-only peer_write_channel
// flag is on, so wiring it changes nothing by default.
func wirePeerPairing(mux *http.ServeMux, advertiser *hostclaim.HostAdvertiser, configDir string, identity hostclaim.HostIdentity, registry *hostclaim.HostRegistry, tlsPin func() string, tlsPinFor func(*http.Request) string) {
	if tlsPin != nil {
		advertiser.SetTLSPin(tlsPin)
	}
	if err := server.RegisterPeerPairing(mux, server.PeerPairingConfig{ConfigDir: configDir, Identity: identity, Registry: registry, TLSPin: tlsPin, TLSPinFor: tlsPinFor}); err != nil {
		log.Warn("failed to register the peer pairing endpoint", "err", err)
	}
}

// startSessionFederation serves this host's own sessions to enrolled peers and
// merges theirs into sessionSvc's ListSessions. sessionSvc may be nil.
func startSessionFederation(ctx context.Context, mux *http.ServeMux, identity hostclaim.HostIdentity, registry *hostclaim.HostRegistry, sessionSvc *services.SessionService) {
	if sessionSvc == nil {
		return
	}
	mux.HandleFunc("GET "+hostclaim.SessionFederationEndpointPath, federation.SessionFederationHandler(registry, sessionSvc.LocalSessions))
	mux.HandleFunc("GET "+hostclaim.SessionFederationTerminalPath, federation.SessionFederationTerminalHandler(registry, sessionSvc.LocalPaneSnapshot, 250*time.Millisecond))
	federated := federation.NewFederatedSessions(identity, registry)
	sessionSvc.SetFederation(federated)
	go federated.Run(ctx, federation.DefaultFederationRefreshInterval)
}

// startRemoteAccess starts a second HTTPS server on all interfaces with passkey
// authentication, while the local server on localhost stays unchanged.
func startRemoteAccess(ctx context.Context, srv *server.Server, localAddr string, cfg *config.Config, remotePort int, storage *session.Storage, backlogSvc *backlogsvc.BacklogService, sessionSvc *services.SessionService) (*remoteAccessResult, error) {
	// Detect every LAN IP (not just the OS-preferred outbound one, which can
	// be a VPN tunnel) for QR code URLs and TLS cert SANs.
	lanIPs := detectLANIPs(ctx)
	lanIPStr := lanIPs[0]

	// Use hostnames already resolved and stored on the server -- this is
	// already a flattened, deduplicated union across every detected LAN IP
	// (see the early detectLANIPs()-based resolution that feeds SetHostnames).
	hostnames := srv.GetHostnames()

	remoteAddr := fmt.Sprintf("0.0.0.0:%d", remotePort)

	// Build one SAN set per network the server answers on, so each leaf cert
	// only ever advertises its own network's identity. WebAuthn rpID must be
	// a hostname, so including the LAN IP in the SANs is fine for HTTPS, but
	// rpID itself must be a hostname for most browsers.
	networks := map[string][]string{
		"127.0.0.1": {"localhost", "127.0.0.1"},
	}
	for _, ip := range lanIPs {
		networks[ip] = append([]string{ip}, resolveLANHostnames(ctx, ip)...)
	}

	caFile, netCerts, err := tlscert.EnsureNetworkTLSCerts(networks)
	if err != nil {
		return nil, fmt.Errorf("ensure TLS certs: %w", err)
	}
	certStore := tlscert.NewNetworkCertStore(netCerts)

	tlsCfg := &tls.Config{
		GetCertificate: tlscert.GetCertificateByLocalAddr(certStore),
		MinVersion:     tls.VersionTLS12,
	}

	// startRemoteAccess's own hostnameValidator is just verifyHostnameOwnership
	// -- no second implementation (see that function's doc comment). This is
	// a one-shot boot-time check, not part of a bounded per-cycle loop, so
	// context.Background() is fine here (unlike HostnameDetector's ValidateFn,
	// which must thread the cycle's own bounded context).
	hostnameValidator := func(hostname string) bool {
		return verifyHostnameOwnership(context.Background(), hostname)
	}

	// resolveLANHostnames' boot-time candidates (reverse DNS/PTR, avahi/mDNS,
	// hostname -f, search-domain guesses) are never re-checked after this
	// point, unlike a hostname registered dynamically at request time via
	// hostnameValidator above. Run them through the same forward-DNS-ownership
	// check here so a stale or spoofable boot-time guess can't sit in the
	// static rpID list unverified for the life of the process.
	rawHostnames := hostnames
	var verifiedHostnames []string
	for _, hn := range hostnames {
		if hostnameValidator(hn) {
			verifiedHostnames = append(verifiedHostnames, hn)
		} else {
			log.Warn("webauthn: dropping unverified boot-time hostname candidate", "hostname", hn)
		}
	}
	hostnames = verifiedHostnames

	// Determine rpID: config/flag override > first detected hostname > detected LAN IP.
	// WebAuthn spec requires a domain name; IP addresses are not accepted by browsers.
	rpID := cfg.PasskeyRPID
	if rpID == "" {
		if len(hostnames) > 0 {
			rpID = hostnames[0]
		} else {
			rpID = lanIPStr
		}
	}
	allRPIDs := []string{rpID}
	if len(hostnames) > 1 {
		allRPIDs = append(allRPIDs, hostnames...)
	}

	origins := []string{fmt.Sprintf("https://%s:%d", rpID, remotePort)}
	for _, hn := range hostnames {
		origins = append(origins, fmt.Sprintf("https://%s:%d", hn, remotePort))
	}
	origins = append(origins, fmt.Sprintf("https://localhost:%d", remotePort))

	// displayHost is shown to the user (QR code, setup URL, console banner) --
	// it is not trusted as an rpID/origin here. If every boot-time candidate
	// failed hostnameValidator above (e.g. DNS/Wi-Fi still coming up when this
	// process started), prefer an unverified hostname over lanIPStr: WebAuthn
	// requires a domain name, browsers reject IP RPIDs, and a real request to
	// this hostname is re-validated for real by webauthnForHost's runtime path
	// (server/auth/webauthn.go) before it's ever trusted as an rpID.
	displayHost := rpID
	switch {
	case len(hostnames) > 0:
		displayHost = hostnames[0]
	case len(rawHostnames) > 0:
		displayHost = rawHostnames[0]
	}
	origin := fmt.Sprintf("https://%s:%d", displayHost, remotePort)

	srv.SetOrigins(append(srv.GetOrigins(), origins...))

	auth, err := initRemoteAuth(ctx, srv, allRPIDs, origins, hostnameValidator, caFile, displayHost, remotePort, cfg.RequireLocalAuth)
	if err != nil {
		return nil, err
	}
	configDir, store, sessions, waHandler, setupMgr := auth.ConfigDir, auth.Store, auth.Sessions, auth.WAHandler, auth.SetupMgr

	// The advertisement carries the primary LAN leaf's pin; pairing reports the leaf served on its own
	// connection (LeafPinForRequest), which is the loopback leaf through a tunnel.
	primaryLeafPin := func() string {
		nc, ok := certStore.Load()[lanIPStr]
		if !ok {
			return ""
		}
		pin, err := tlscert.LeafSPKIPin(nc.Cert)
		if err != nil {
			return ""
		}
		return pin
	}
	startHostGossip(ctx, srv.Mux(), configDir, hostnames, lanIPs, remotePort, storage, backlogSvc, sessionSvc, primaryLeafPin, tlscert.LeafPinForRequest(certStore), srv.BindSessionMove)

	// Start the remote HTTPS server with auth middleware applied.
	if err := srv.StartRemote(ctx, remoteAddr, tlsCfg, middleware.Auth(sessions, middleware.WithSelfAuthenticatedPaths(srv.SelfAuthenticatedPath)), middleware.AuthRequires(sessions)); err != nil {
		return nil, fmt.Errorf("start remote server: %w", err)
	}

	// Store the HTTPS URL so /api/server-info can expose it to the settings UI.
	srv.SetHTTPSURL(origin)

	// Bootstrap: if no passkeys registered, print setup + CA QR codes.
	if needsRemoteBootstrap(store, passkeyProxyOn.Load()) {
		token, tokenErr := setupMgr.Init()
		if tokenErr != nil {
			log.Warn("Failed to generate setup token", "err", tokenErr)
		} else {
			setupURL := fmt.Sprintf("https://%s:%d/login?setup_token=%s", displayHost, remotePort, token)
			caURL := fmt.Sprintf("https://%s:%d/auth/ca.pem", displayHost, remotePort)

			fmt.Fprintf(os.Stderr, "\n╔══════════════════════════════════════════════════════╗\n")
			fmt.Fprintf(os.Stderr, "║  REMOTE ACCESS ENABLED                               ║\n")
			fmt.Fprintf(os.Stderr, "╠══════════════════════════════════════════════════════╣\n")
			fmt.Fprintf(os.Stderr, "║  Local  (no auth): http://%-26s ║\n", localAddr)
			fmt.Fprintf(os.Stderr, "║  Remote (HTTPS):   https://%s:%-5d               ║\n", displayHost, remotePort)
			fmt.Fprintf(os.Stderr, "╠══════════════════════════════════════════════════════╣\n")
			fmt.Fprintf(os.Stderr, "║  No passkeys registered — scan QR codes below:       ║\n")
			fmt.Fprintf(os.Stderr, "╚══════════════════════════════════════════════════════╝\n")

			fmt.Fprintf(os.Stderr, "\n── QR Code 1: Install CA certificate (trust HTTPS on your phone) ──\n")
			if qrErr := serverauth.PrintQRToTerminal(caURL); qrErr != nil {
				log.Warn("CA QR print failed", "err", qrErr)
			}

			fmt.Fprintf(os.Stderr, "\n── QR Code 2: Register passkey (after installing CA cert) ──\n")
			if qrErr := serverauth.PrintQRToTerminal(setupURL); qrErr != nil {
				log.Warn("Setup QR print failed", "err", qrErr)
			}
		}
	}

	log.Info("auth: remote access enabled", "port", remotePort, "rpID", rpID, "host", displayHost, "lan_ip", lanIPStr)
	log.Info("auth: TLS CA cert", "path", caFile)
	return &remoteAccessResult{Handler: waHandler, CertStore: certStore, Networks: networks,
		VerifiedHostnames: append([]string(nil), verifiedHostnames...)}, nil
}

// startHostnameDetector wires up LAN hostname redetection: builds the
// HostnameDetector from remoteAccess's collaborators (nil-safe -- see
// HostnameDetectorConfig's doc comment), starts the OS-network-change source
// and its cleanup hook, starts the Run goroutine, and registers the
// manual-trigger HTTP endpoint. Extracted out of the cobra "runtime" phase's
// RunE closure, mirroring the superviseTymuxd extraction below, so the
// STAPLER_SQUAD_HOSTNAME_REDETECT_DISABLE branch and the wiring itself are
// independently testable via injected goFn/onStop/newSource instead of a
// real *warren.App or OS network monitor.
//
// The disable-flag check runs before newSource is invoked (not after), so a
// disabled detector never starts the real netmon/eventbus goroutine at all.
func startHostnameDetector(mux *http.ServeMux, srv *server.Server, remoteAccess *remoteAccessResult,
	newSource func() (NetworkChangeSource, error),
	goFn func(name string, fn func(context.Context)),
	onStop func(name string, fn func(context.Context) error)) *HostnameDetector {
	initialNetworks := map[string][]string{}
	var waHandler *serverauth.Handler
	var certStore *tlscert.NetworkCertStore
	var initialVerified []string
	if remoteAccess != nil {
		initialVerified = remoteAccess.VerifiedHostnames
		initialNetworks = remoteAccess.Networks
		waHandler = remoteAccess.Handler
		certStore = remoteAccess.CertStore
	}

	// STAPLER_SQUAD_HOSTNAME_REDETECT_DISABLE is a Risk Control (plan.md
	// Story 4.2.1): an operator can turn off the redetection loop without a
	// code change. When disabled, no goroutine ever drains detector.manual,
	// so the manual-trigger endpoint below must independently check the same
	// env var rather than assume Run is listening.
	redetectDisabled := os.Getenv("STAPLER_SQUAD_HOSTNAME_REDETECT_DISABLE") == "true"

	var netChangeEvents chan struct{}
	if redetectDisabled {
		log.Info("hostname-detect: disabled via STAPLER_SQUAD_HOSTNAME_REDETECT_DISABLE")
	} else {
		var netChangeCleanup func()
		netChangeEvents, netChangeCleanup = setupNetworkChangeEvents(newSource)
		onStop("hostname-detector-netchange", func(ctx context.Context) error {
			netChangeCleanup()
			return nil
		})
	}

	detector := NewHostnameDetector(HostnameDetectorConfig{
		Srv:             srv,
		InitialNetworks: initialNetworks,
		InitialVerified: initialVerified,
		Tick:            time.NewTicker(hostnameRedetectInterval()).C,
		Events:          netChangeEvents,
		WAHandler:       waHandler,
		CertStore:       certStore,
		// ValidateFn left nil: NewHostnameDetector defaults it to
		// verifyHostnameOwnership unconditionally.
	})

	if !redetectDisabled {
		goFn("hostname-detector", func(ctx context.Context) {
			detector.Run(ctx)
		})
	}

	registerRedetectHostnamesEndpoint(mux, detector, redetectDisabled, defaultRedetectHostnamesManualTimeout)

	return detector
}

func main() {
	if version == "dev" {
		resolveDevVersion()
	}
	// GoReleaser's release build only sets main.version (`-X
	// main.version={{.Version}}`, kept as its own ldflag target deliberately
	// — see Makefile's LDFLAGS comment), never buildinfo.Version. Fill it in
	// here so the web UI's /api/server-info still reports a version on a
	// released binary instead of an empty string.
	if buildinfo.Version == "" {
		buildinfo.Version = version
	}
	if err := rootCmd.Execute(); err != nil {
		// stderr, and not at all when the subcommand already reported it, so
		// scripts capturing stdout (id=$(ssq create-session ...)) never see errors.
		if !commands.IsReported(err) {
			fmt.Fprintln(os.Stderr, err)
		}
		// Every invocation of this binary exited 0 regardless of success or
		// failure before this line existed — verified: `./stapler-squad
		// nonexistent-command; echo $?` printed the cobra error and still
		// exited 0. That silently defeated install-service.sh's new
		// ensure-ports-free capability probe and its primary safety check
		// (macos_stop_service): both branch on this process's exit code to
		// tell "subcommand missing" / "genuinely failed to free the port"
		// apart from "succeeded", and all three looked identical to the
		// caller without this.
		os.Exit(1)
	}
}

// resolveDevVersion replaces the "dev" placeholder with real VCS info from
// Go's own automatic build-info stamping (present on any `go build`/
// `go install` run from inside a git checkout, no ldflags required) — see
// the version var's doc comment for why a hardcoded fallback string isn't
// good enough. No-ops (leaves "dev") if build info or a revision genuinely
// isn't available, e.g. building from a source tarball with no .git dir.
func resolveDevVersion() {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return
	}
	var revision string
	var modified bool
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	if revision == "" {
		return
	}
	if len(revision) > 12 {
		revision = revision[:12]
	}
	if modified {
		revision += "-dirty"
	}
	version = revision
}

// buildLogConfig converts application config to a log.LogConfig. consoleEnabled
// controls whether output is also written to stdout (false for server/CLI modes,
// true for interactive diagnostic commands).
func buildLogConfig(daemon bool, cfg *config.Config, consoleEnabled bool) *log.LogConfig {
	return &log.LogConfig{
		LogsEnabled:    true,
		LogsDir:        "",
		LogMaxSize:     cfg.LogMaxSize,
		LogMaxFiles:    cfg.LogMaxFiles,
		LogMaxAge:      cfg.LogMaxAge,
		LogCompress:    cfg.LogCompress,
		UseSessionLogs: cfg.UseSessionLogs,
		ConsoleEnabled: consoleEnabled,
		FileEnabled:    true,
		// INFO by default — DEBUG floods the log with per-poll-cycle noise
		// (staleness checks, history-linker correlation, terminal snapshots)
		// on every boot. Adjustable at runtime without a restart via
		// POST /api/debug/log-level. Both must be set: initializeWithConfig
		// seeds the runtime level from min(FileLevel, ConsoleLevel), and an
		// unset ConsoleLevel zero-values to DEBUG (LogLevel's iota starts at
		// DEBUG=0), silently overriding FileLevel.
		FileLevel:    log.INFO,
		ConsoleLevel: log.INFO,
	}
}

// mcpProxyURL builds the /mcp endpoint URL for the configured HTTP listen
// address, normalizing wildcard/empty hosts (used for remote-access mode) to
// "localhost" since the MCP proxy always dials the server on the same host.
// Mirrors the URL shape SessionService.SetMCPServerURL builds for the
// --mcp-config flag passed to newly launched sessions (server/server.go).
// Returns "" if listenAddr has no parseable host:port.
func mcpProxyURL(listenAddr string) string {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil || port == "" {
		return ""
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port) + "/mcp"
}

// runListKnownHosts implements --list-known-hosts: open this instance's
// local Workspace Host Registry (using the same state-dir resolution as
// startRemoteAccess's hostclaim.NewHostRegistry call) and print its current
// contents to out. Registry-open failures (e.g. a corrupted
// host_registry.json) are returned as a single-line error, mirroring
// runOpenURL's error-handling convention, rather than exiting via panic.
func runListKnownHosts(out io.Writer) error {
	configDir, err := config.GetConfigDir()
	if err != nil {
		return fmt.Errorf("list-known-hosts: failed to resolve config directory: %w", err)
	}
	registry, err := hostclaim.NewHostRegistry(configDir, hostclaim.DefaultHostRegistryTTL)
	if err != nil {
		return fmt.Errorf("list-known-hosts: failed to open host registry: %w", err)
	}
	formatKnownHosts(out, registry.Snapshot())
	return nil
}

// formatKnownHosts renders entries as a human-readable table (host id,
// advertised address(es), last-seen time) to out, sorted by HostID for
// deterministic output. Separated from runListKnownHosts so the formatting
// logic is directly testable without touching disk.
func formatKnownHosts(out io.Writer, entries []hostclaim.RegistryEntry) {
	if len(entries) == 0 {
		fmt.Fprintln(out, "No known hosts.")
		return
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].HostID.String() < entries[j].HostID.String()
	})
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "HOST ID\tADVERTISED ADDRESS(ES)\tLAST SEEN")
	for _, entry := range entries {
		fmt.Fprintf(w, "%s\t%s\t%s\n",
			entry.HostID.String(),
			strings.Join(entry.AdvertisedAddress, ", "),
			entry.LastSeenAt.Local().Format(time.RFC3339))
	}
	_ = w.Flush()
}
