package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"

	"entgo.io/ent/dialect"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/gen/proto/go/session/v1/sessionv1connect"
	"github.com/tstapler/stapler-squad/internal/syncutil"
	"github.com/tstapler/stapler-squad/log"
	pkganalytics "github.com/tstapler/stapler-squad/pkg/analytics"
	"github.com/tstapler/stapler-squad/pkg/buildinfo"
	"github.com/tstapler/stapler-squad/pkg/credfiles"
	"github.com/tstapler/stapler-squad/profiling"
	"github.com/tstapler/stapler-squad/server/actuator"
	"github.com/tstapler/stapler-squad/server/adapters"
	"github.com/tstapler/stapler-squad/server/analytics"
	"github.com/tstapler/stapler-squad/server/analytics/escapedb"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/handlers"
	"github.com/tstapler/stapler-squad/server/interceptors"
	servermcp "github.com/tstapler/stapler-squad/server/mcp"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/notifications"
	"github.com/tstapler/stapler-squad/server/push"
	"github.com/tstapler/stapler-squad/server/services"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/adminmisc"
	"github.com/tstapler/stapler-squad/server/services/approvals"
	"github.com/tstapler/stapler-squad/server/services/backlogmisc"
	"github.com/tstapler/stapler-squad/server/services/capturetap"
	"github.com/tstapler/stapler-squad/server/services/completionreview"
	"github.com/tstapler/stapler-squad/server/services/devtools"
	"github.com/tstapler/stapler-squad/server/services/diagnosesvc"
	"github.com/tstapler/stapler-squad/server/services/escapecode"
	"github.com/tstapler/stapler-squad/server/services/federation"
	"github.com/tstapler/stapler-squad/server/services/flagsvc"
	"github.com/tstapler/stapler-squad/server/services/forwardsync"
	"github.com/tstapler/stapler-squad/server/services/guidance"
	"github.com/tstapler/stapler-squad/server/services/healthnotify"
	"github.com/tstapler/stapler-squad/server/services/hookrecv"
	"github.com/tstapler/stapler-squad/server/services/importsvc"
	"github.com/tstapler/stapler-squad/server/services/notify"
	"github.com/tstapler/stapler-squad/server/services/notifyactions"
	"github.com/tstapler/stapler-squad/server/services/piextension"
	"github.com/tstapler/stapler-squad/server/services/quota"
	"github.com/tstapler/stapler-squad/server/services/remote"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/server/services/searchrpc"
	"github.com/tstapler/stapler-squad/server/services/sessionbundle"
	"github.com/tstapler/stapler-squad/server/services/sessioncreate"
	"github.com/tstapler/stapler-squad/server/services/sessionmoverpc"
	"github.com/tstapler/stapler-squad/server/services/sessionretention"
	"github.com/tstapler/stapler-squad/server/services/sessionstream"
	"github.com/tstapler/stapler-squad/server/services/summaryrpc"
	"github.com/tstapler/stapler-squad/server/services/uploads"
	"github.com/tstapler/stapler-squad/server/services/wakerpc"
	"github.com/tstapler/stapler-squad/server/services/webhooktrigger"
	"github.com/tstapler/stapler-squad/server/services/wsconn"
	"github.com/tstapler/stapler-squad/server/workflows"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/autonomous"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/driver"
	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/importer"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/memory"
	"github.com/tstapler/stapler-squad/session/pisession"
	"github.com/tstapler/stapler-squad/session/prmirror"
	"github.com/tstapler/stapler-squad/session/programkind"
	"github.com/tstapler/stapler-squad/session/prpoller"
	"github.com/tstapler/stapler-squad/session/repopath"
	"github.com/tstapler/stapler-squad/session/sessionpr"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/streamhub"
	"github.com/tstapler/stapler-squad/session/summaries"
	"github.com/tstapler/stapler-squad/session/sweeper"
	"github.com/tstapler/stapler-squad/session/tmux"
	"github.com/tstapler/stapler-squad/session/tymux"
	"github.com/tstapler/stapler-squad/session/unfinished"
	"github.com/tstapler/stapler-squad/telemetry"

	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"connectrpc.com/connect"
	"connectrpc.com/otelconnect"
)

// Server manages the HTTP server with ConnectRPC handlers.
type Server struct {
	// moveRPC serves SessionMoveService; its move service is bound late by BindSessionMove.
	moveRPC *sessionmoverpc.Service
	// addr holds the listen address. It starts as the requested address (e.g.
	// "localhost:0") and is overwritten with the real OS-assigned address once
	// Start()'s listener goroutine binds — read via GetAddr() from other
	// goroutines (lazy hook/MCP URL closures, tests), so it must be atomic.
	addr                       atomic.Pointer[string]
	httpServer                 *http.Server
	mux                        *http.ServeMux
	wsUnaryBridge              atomic.Pointer[wsconn.UnaryWsBridge]     // serves /actuator/ws-unary; set when the bridge is built
	terminalMuxBridge          atomic.Pointer[wsconn.TerminalMuxBridge] // serves /actuator/terminal-mux
	unfinishedScanner          *unfinished.Scanner                      // serves /actuator/unfinished-scanner; nil without deps
	prLinkGC                   *sessionpr.SessionPRLinkGC               // orphan session-PR link collector; nil without storage
	tlsConfig                  *tls.Config                              // non-nil when TLS is enabled
	authMiddleware             func(http.Handler) http.Handler          // nil when auth is disabled
	requiresAuth               bool                                     // explicit: a real validator is wired
	ownerSessions              atomic.Pointer[func(string) bool]
	pushSessions               atomic.Pointer[push.SessionRegistry]
	pushService                *push.PushService          // nil without a config dir
	dispatchersMu              sync.RWMutex               // guards dispatchers
	dispatchers                map[string]http.Handler    // listener name -> dispatcher the unary WS bridge re-enters
	httpsURL                   atomic.Pointer[string]     // set when remote access is enabled
	hostnames                  atomic.Pointer[[]string]   // detected LAN hostnames; published add-only via SetHostnames, read lock-free via GetHostnames
	trustedProxyHosts          atomic.Pointer[[]string]   // hostnames of a trusted same-box reverse proxy; see trusted_proxy_hosts.go
	verifiedHostnames          atomic.Pointer[[]string]   // forward-verified subset; replaced wholesale via ReplaceVerifiedHostnames, read lock-free via GetVerifiedHostnames
	origins                    []string                   // allowed CORS origins
	shutdownHooks              []func()                   // called before HTTP server stops
	closeAfterJoin             []func()                   // run after background tasks join (databases whose writers those tasks drive)
	connCtxCancel              context.CancelFunc         // cancels BaseContext → closes active streams on shutdown
	availablePrograms          []string                   // cached once at startup; programs change only on system changes
	startedAt                  time.Time                  // set once in newServerBase; used to gate orphan notification pruning until instance data has had time to load
	approvalHandler            *approvals.ApprovalHandler // set in wireDepsIntoServer; exposed only for wiring regression tests (same-package field access, e.g. TestWireDepsIntoServer_SharesSingleSlackNotifierInstance...)
	slackInteractiveDisabled   bool                       // set in wireDepsIntoServer; see ServeHTTP's doc comment for why this can't be expressed as an s.mux registration
	finalStatsFlush            func()                     // delivery-gate stats flush; deferred at the top of Shutdown
	backgroundTasksWG          sync.WaitGroup             // joined by Shutdown() — every goroutine wireDepsIntoServer starts (sweepers, pollers, watchers, tickers)
	backgroundTasksJoinTimeout time.Duration              // bounds Shutdown's join of backgroundTasksWG; defaults to defaultBackgroundTasksJoinTimeout, overridable in tests
	selfAuthMu                 sync.RWMutex               // guards selfAuthPaths
	selfAuthPaths              []func(path string) bool   // routes that authenticate every request themselves; the remote listener's passkey middleware steps aside for them (see SelfAuthenticatedPath)
	hookIPC                    *hookIPCState              // resident instance-scoped PreToolUse classifier; started with the HTTP server

	// workflowEngineSoak is what /actuator/workflow-engine reads; set via SetWorkflowEngineSoakSource.
	workflowEngineSoak atomic.Pointer[actuator.WorkflowEngineSoakSource]
}

// ServeHTTP makes *Server an http.Handler wrapping s.mux. Beyond delegating,
// it intercepts the Slack interactive-approvals path pre-mux when disabled,
// so s.mux itself has zero registration for it (registering even a 404
// handler on s.mux wouldn't do — this app's SPA catch-all at "/" would
// otherwise turn a genuinely-unregistered path into a 200, not a 404).
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.slackInteractiveDisabled && r.URL.Path == "/api/hooks/slack-interactive" {
		http.NotFound(w, r)
		return
	}
	s.mux.ServeHTTP(w, r)
}

// healthEventPublisherFunc adapts a plain func to
// sshremote.HealthEventPublisher -- RemoteHealthProber needs an interface
// value (session/sshremote/health_prober.go can't import pkg/events itself;
// see that file's doc comment for the import-cycle reason), while this
// file's existing EventBus-publish callbacks (tmux.RegisterForkPressureAlert
// / SetServerRecoveryCallback in wireDepsIntoServer) are plain funcs -- this
// is the same "closure straight into deps.EventBus.Publish" pattern, just
// wrapped to satisfy the one-method interface RemoteHealthProber's
// constructor requires. Must be a package-level type (not declared inside a
// function) since Go doesn't allow methods on function-local types.
type healthEventPublisherFunc func(remoteName string, state, previousState sshremote.RemoteConnectionState)

// PublishRemoteHealthChanged implements sshremote.HealthEventPublisher.
func (f healthEventPublisherFunc) PublishRemoteHealthChanged(remoteName string, state, previousState sshremote.RemoteConnectionState) {
	f(remoteName, state, previousState)
}

// newServerBase creates the base Server struct and returns it alongside the
// connection context that drives active-stream cancellation on shutdown.
// Both NewServer and NewServerWithDeps call this before wiring dependencies.
func newServerBase(addr string) (*Server, context.Context) {
	mux := http.NewServeMux()
	connCtx, connCtxCancel := context.WithCancel(context.Background())
	srv := &Server{
		mux:                        mux,
		connCtxCancel:              connCtxCancel,
		backgroundTasksJoinTimeout: defaultBackgroundTasksJoinTimeout,
		httpServer: &http.Server{
			Addr:         addr,
			Handler:      nil, // Set in Start() after middleware chain is built
			ReadTimeout:  15 * time.Second,
			WriteTimeout: 0, // No write timeout — streaming connections are long-lived
			IdleTimeout:  60 * time.Second,
			// BaseContext is cancelled during Shutdown() so active streaming
			// connections (ConnectRPC terminal streams, SSE) see a done context
			// and self-close instead of blocking the graceful shutdown timeout.
			BaseContext: func(_ net.Listener) context.Context { return connCtx },
			// ConnState feeds http.server.connections_open/
			// http.server.connections_hijacked_total (http_connection_metrics.go)
			// — see that file's doc comment for why this is the natural place
			// to maintain the count.
			ConnState: trackHTTPConnState,
			ErrorLog:  serverErrorLog(listenerMain),
		},
	}
	srv.addr.Store(&addr)
	srv.startedAt = time.Now()
	return srv, connCtx
}

// NewServerWithDeps creates a Server using pre-built dependencies.
// Use this when deps are constructed externally (e.g. via Warren lifecycle phases)
// so the build phases can be observed and timed independently.
//
// Initialization Order (dependencies flow downward):
//
//  1. SessionService      — creates Storage (Ent-backed), EventBus, ReviewQueue
//  2. StatusManager       — depends on nothing; created before instances load
//  3. ReviewQueuePoller   — depends on ReviewQueue, StatusManager, Storage
//  4. Instance wiring     — LoadInstances, SetReviewQueue + SetStatusManager on each
//  5. Instance.Start()    — starts tmux sessions; requires wired dependencies
//  6. Controller startup  — requires started instances and StatusManager
//  7. ReactiveQueueMgr    — depends on ReviewQueue, Poller, EventBus, StatusManager, Storage
//  8. ScrollbackManager   — independent; depends only on filesystem paths
//  9. TmuxStreamerManager — independent
//
// 11. ExternalDiscovery   — depends on Storage, ReviewQueue, StatusManager, Poller (via callbacks)
// 12. ExternalApprovalMonitor — depends on ExternalDiscovery
//
// Violating this order causes nil pointer panics or silent failures.
// Dependency construction is encapsulated in BuildDependencies (server/dependencies.go).
// See docs/tasks/architecture-refactor.md for the ongoing simplification plan.
func NewServerWithDeps(addr string, deps *ServerDependencies, webDist WebDistFunc) *Server {
	srv, connCtx := newServerBase(addr)
	wireDepsIntoServer(srv, deps, connCtx)
	registerStaticRoutes(srv, webDist)
	srv.registerChangelogHandlers(deps.SessionService).Start(connCtx)
	return srv
}

// goBackground runs fn on backgroundTasksWG so Shutdown joins it. fn must
// return once the server context is cancelled.
func (s *Server) goBackground(fn func()) {
	s.backgroundTasksWG.Go(fn)
}

// joinAfterCancel registers join on backgroundTasksWG to run once ctx (the
// server context Shutdown cancels) is done. Use it for components whose Start
// returns immediately after spawning its own goroutines: join must block until
// those goroutines have exited and must not itself wait on anything Shutdown
// holds, or Shutdown's bounded join would just time out.
func (s *Server) joinAfterCancel(ctx context.Context, join func()) {
	s.backgroundTasksWG.Go(func() {
		<-ctx.Done()
		join()
	})
}

// sessionHealthCheckInterval is how often SessionHealthChecker polls for dead
// tmux panes and stale sessions. With failureThreshold (session/autonomous/health.go) at 2
// consecutive misses, a dead pane surfaces within ~2x this interval.
const sessionHealthCheckInterval = 15 * time.Second

// liveSessionCount reports how many sessions own goroutines (Active or Creating; hibernated,
// paused, stopped and failed ones hold none) and whether the review-queue poller has been given its
// instances yet. Until it first holds one the count is unknown, so the leak watch does not judge the
// process against an empty budget during startup; once seen, an empty poller is a real zero.
func liveSessionCount(deps *ServerDependencies) func() (int, bool) {
	var populated atomic.Bool
	return func() (int, bool) {
		if deps.ReviewQueuePoller == nil {
			return 0, false
		}
		all := deps.ReviewQueuePoller.GetInstances()
		if len(all) > 0 {
			populated.Store(true)
		}
		if !populated.Load() {
			return 0, false
		}
		n := 0
		for _, inst := range all {
			if inst.IsActive() || inst.IsCreating() {
				n++
			}
		}
		return n, true
	}
}

// remoteTransportsShutdownHook drains and closes every cached remote transport on graceful
// shutdown, bounded by remoteregistry.DefaultCloseAllTimeout.
func remoteTransportsShutdownHook(reg *remoteregistry.Registry) func() {
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), remoteregistry.DefaultCloseAllTimeout+time.Second)
		defer cancel()
		if err := reg.CloseAll(ctx); err != nil {
			log.Warn("close remote transports", "err", err)
		}
	}
}

// wireDepsIntoServer wires pre-built ServerDependencies into srv: starts background
// components, registers shutdown hooks, and mounts all ConnectRPC/HTTP handlers.
// serverCtx (== connCtx from newServerBase) is cancelled by Shutdown() to signal
// active streaming connections to close.
func wireDepsIntoServer(srv *Server, deps *ServerDependencies, serverCtx context.Context) {
	srv.hookIPC = newHookIPCState(deps)
	srv.unfinishedScanner = deps.UnfinishedScanner
	srv.shutdownHooks = append(srv.shutdownHooks, srv.hookIPC.Close)

	// Always-on goroutine leak watch; /actuator/health reads its verdict.
	srv.goBackground(func() {
		profiling.RunGoroutineWatch(serverCtx, profiling.DefaultGoroutineWatch, profiling.GoroutineSampleInterval, liveSessionCount(deps))
	})

	// Start background components
	srv.goBackground(func() {
		deps.ReactiveQueueMgr.Start(serverCtx)
		deps.ReactiveQueueMgr.Wait()
	})
	log.Info("ReactiveQueueManager started")

	deps.PRStatusPoller.Start(serverCtx)
	srv.joinAfterCancel(serverCtx, deps.PRStatusPoller.Wait)
	log.Info("PRStatusPoller started")

	if deps.Storage != nil {
		mirrorReconciler := prmirror.NewReconciler(deps.PRStatusPoller.GetInstances, deps.Storage)
		mirrorReconciler.Start(serverCtx)
		srv.joinAfterCancel(serverCtx, mirrorReconciler.Wait)

		// The collector gates itself on session_multi_pr each pass, so it is
		// always started and does nothing while the flag is off.
		if gc := deps.Storage.NewSessionPRLinkGC(0); gc != nil {
			gc.Start(serverCtx)
			srv.joinAfterCancel(serverCtx, gc.Wait)
			srv.prLinkGC = gc
		}
	}

	if deps.StopPRMaintenance != nil {
		srv.joinAfterCancel(serverCtx, deps.StopPRMaintenance)
	}
	if deps.StopBootInit != nil {
		srv.joinAfterCancel(serverCtx, deps.StopBootInit)
	}

	if deps.SessionTagClassificationPoller != nil {
		deps.SessionTagClassificationPoller.Start(serverCtx)
		srv.joinAfterCancel(serverCtx, deps.SessionTagClassificationPoller.Wait)
		log.Info("SessionTagClassificationPoller started")
	}

	// Start SessionHealthChecker: polls for dead tmux panes (remain-on-exit
	// placeholders left after the wrapped program exits) and stale
	// started-but-tmux-missing instances, marking dead panes Crashed/Stopped so
	// the UI can surface a banner instead of raw pane text. Previously this
	// checker was constructed only in tests and never actually started in
	// production -- see session/autonomous/health.go.
	if deps.Storage != nil {
		healthOpts := []autonomous.HealthCheckerOption{autonomous.WithDeadPaneRecorder(deps.SessionService.DeadPaneRecorder()), autonomous.WithContext(serverCtx)}
		if repo := deps.Storage.Repository(); repo != nil {
			guard := moveHoldsSession(repo)
			healthOpts = append(healthOpts, autonomous.WithMoveGuard(guard))
			driver.SetMoveGuard(guard)
		}
		healthChecker := autonomous.NewSessionHealthChecker(deps.Storage, healthOpts...)
		srv.goBackground(func() {
			healthChecker.ScheduledHealthCheck(sessionHealthCheckInterval, serverCtx.Done())
		})
		log.Info("SessionHealthChecker started", "interval", sessionHealthCheckInterval)
	}

	srv.shutdownHooks = append(srv.shutdownHooks, repopath.StopWorktreeEnricher)

	// Start HistoryLinker: detects Claude JSONL files and links conversation
	// UUIDs to sessions so cold restore can use --resume on restart.
	// Known startup race: the initial ScanAll in Start fires before the
	// background goroutine below has re-populated live tmux sessions, so the
	// proc_pidinfo open-file path will miss; recoverFromStaleResume is the
	// safety net for sessions that slip through.
	srv.goBackground(func() {
		deps.HistoryLinker.Start(serverCtx)
		deps.HistoryLinker.Wait()
	})
	log.Info("HistoryLinker started")

	// Start ClaudeSettingsWatcher: hot-reloads auto-approval rules derived from
	// ~/.claude/settings.json (and project-level equivalents) on edit. serverCtx
	// cancellation on Shutdown() is what stops its goroutine cleanly — no separate
	// shutdown hook needed.
	if deps.ClaudeSettingsWatcher != nil {
		srv.goBackground(func() {
			deps.ClaudeSettingsWatcher.Start(serverCtx)
			<-deps.ClaudeSettingsWatcher.Stopped()
		})
		log.Info("ClaudeSettingsWatcher started")
	}

	// Shadow ledger recorder: flushes the soak window every minute and once more
	// when serverCtx ends; the actuator reads the same recorder.
	if we := deps.WorkflowEngine; we != nil {
		srv.SetWorkflowEngineSoakSource(we.Soak)
		srv.goBackground(func() { we.Recorder.Run(serverCtx) })
	}

	// Start UnfinishedWork scanner.
	if deps.UnfinishedScanner != nil {
		deps.UnfinishedScanner.Start(serverCtx)
		srv.joinAfterCancel(serverCtx, deps.UnfinishedScanner.Wait)
		log.Info("UnfinishedWork scanner started")
	}

	// Start UnfinishedWatchDirWatcher: discovers repos under user-configured
	// watch directories (Settings → Unfinished Work Sources) and registers
	// them with UnfinishedScanner. Must start after UnfinishedScanner above
	// since it calls UnfinishedScanner.AddRepo during its initial walk.
	if deps.UnfinishedWatchDirWatcher != nil {
		deps.UnfinishedWatchDirWatcher.Start(serverCtx)
		srv.joinAfterCancel(serverCtx, deps.UnfinishedWatchDirWatcher.Wait)
		log.Info("UnfinishedWork watch-dir watcher started")
	}

	// Start WorktreePRPoller: enriches worktrees-without-sessions with GitHub PR data.
	if deps.WorktreePRPoller != nil {
		deps.WorktreePRPoller.Start(serverCtx)
		srv.joinAfterCancel(serverCtx, deps.WorktreePRPoller.Wait)
		log.Info("WorktreePRPoller started")
	}

	// Start JulesSessionPoller: nil unless config.Config.Jules.Enabled and the
	// API key resolved at startup (server/dependencies.go's jules wiring
	// block) — never started, and no "jules poll tick" line ever logged,
	// when the feature is off.
	if deps.JulesSessionPoller != nil {
		deps.JulesSessionPoller.Start(serverCtx)
		srv.joinAfterCancel(serverCtx, deps.JulesSessionPoller.Wait)
		log.Info("JulesSessionPoller started")
	}

	// Register shutdown hook: capture pane working dirs and persist instance
	// state so cold restore can find the right directory on next start.
	// Uses HistoryLinker.Instances() (not the startup snapshot) so externally
	// discovered sessions added after startup are also captured.
	historyLinker := deps.HistoryLinker
	storage := deps.Storage
	srv.shutdownHooks = append(srv.shutdownHooks, func() {
		instances := historyLinker.Instances()
		deadline := time.Now().Add(4 * time.Second) // leave headroom for HTTP graceful shutdown
		captured := 0
		for _, inst := range instances {
			if time.Now().After(deadline) {
				log.Warn("[shutdown] Capture deadline exceeded; skipped instances", "skipped", len(instances)-captured, "total", len(instances))
				break
			}
			if err := inst.CaptureCurrentState(); err != nil {
				log.Warn("[shutdown] CaptureCurrentState failed", "session", inst.Title, "err", err)
			}
			captured++
		}
		if err := storage.SaveInstances(instances); err != nil {
			log.Warn("[shutdown] SaveInstances failed", "err", err)
		} else {
			log.Info("[shutdown] Persisted working dirs for instances", "count", captured)
		}
	})

	// Initialize notification history store and EventBus subscriber.
	// notifStore is declared here so it can be wired into the approval handler below.
	var notifStore *notifications.NotificationHistoryStore
	configDir, configErr := config.GetConfigDir()
	if configErr != nil {
		log.Error("Failed to get config dir for notification store", "err", configErr)
	} else {
		notifStorePath := filepath.Join(configDir, "notifications.json")
		var storeErr error
		notifStore, storeErr = notifications.NewNotificationHistoryStore(notifStorePath)
		if storeErr != nil {
			log.Error("Failed to create notification history store", "err", storeErr)
			notifStore = nil
		} else {
			// Wire into SessionService BEFORE subscribing to EventBus so any
			// in-flight event handler that calls GetNotificationStore() sees a
			// non-nil value even if the subscriber goroutine races ahead.
			deps.SessionService.SetNotificationStore(notifStore)
			subscriberDone := notifications.StartSubscriber(serverCtx, deps.EventBus, notifStore)
			// Joined by Shutdown: the subscriber's final flush on ctx cancel writes
			// notifications.json, which must not outlive Shutdown() (it raced a
			// caller's removal of the config dir).
			srv.backgroundTasksWG.Go(func() { <-subscriberDone })
			log.Info("NotificationHistoryStore initialized", "path", notifStorePath)

			// Periodically demote URGENT notifications whose urgency has aged out
			// (UrgentTTL) so a stale alert stops showing as urgent in the /notifications
			// page — see StartUrgencyDecaySweeper's doc comment. 5 minutes is frequent
			// enough that nothing sits visibly stale for long past the 1-hour TTL without
			// adding meaningful overhead.
			notifications.StartUrgencyDecaySweeper(serverCtx, notifStore, 5*time.Minute, &srv.backgroundTasksWG)

			// A queue item that leaves or drops to informational retires its alerts, so the
			// Alerts badge stays equal to what still needs a decision.
			if deps.ReactiveQueueMgr != nil {
				deps.ReactiveQueueMgr.SetNotificationRetirer(func(match func(id, sessionID string) bool) {
					if _, err := notifStore.MarkReadWhere(func(r *notifications.NotificationRecord) bool { return match(r.ID, r.SessionID) }); err != nil {
						log.Warn("retire review-queue notifications failed", "err", err)
					}
				})
			}

			// Retire item-scoped notifications whose item is done/archived or no longer
			// stuck; stuck-state resolution alone never did.
			notifications.StartResolvedItemReaper(serverCtx, notifStore, backlogItemStateLookup(storage), 5*time.Minute, &srv.backgroundTasksWG)

			// Wire the batch-fetch session-existence lookup used by the store's
			// orphan-pruning sweep (enforceRetention → pruneOrphanedRecords).
			// See buildSessionExistenceLookup for the uptime-gate rationale.
			notifStore.SetSessionExistenceLookup(buildSessionExistenceLookup(storage, srv.startedAt))

			// Wire the notification decision lister into SessionSummaryGenerator now
			// that notifStore exists — session/summaries/session_summary_service.go's
			// SetNotificationLister doc comment explains why this is late-bound rather
			// than passed at construction (dependencies.go builds the generator before
			// notifStore exists).
			if deps.SessionSummaryGenerator != nil {
				deps.SessionSummaryGenerator.SetNotificationLister(&notificationDecisionListerAdapter{store: notifStore})
			}
		}
	}

	// Keep the delivery gate's flag fresh (edits to config.json apply within one
	// tick) and join its reloader on shutdown.
	if gate := deps.SessionService.DeliveryGate(); gate != nil {
		gate.StartFlagReloader(serverCtx, 5*time.Second)
		gate.WarnExplicitOffKinds()
		srv.shutdownHooks = append(srv.shutdownHooks, gate.Stop)
		srv.startGateStatsWriter(serverCtx, deps, gate, configDir, configErr)
	}
	srv.startLeaseWedgeWatcher(serverCtx, deps)
	deps.SessionService.StartSearchIndexSync(serverCtx)
	deps.SessionService.StartArchivedSessionReaper(serverCtx)
	srv.shutdownHooks = append(srv.shutdownHooks, deps.SessionService.WaitSearchIndexSync)

	// Initialize push notification service.
	if configErr == nil {
		pushService := push.NewPushService(configDir)
		pushHandler := push.NewPushHandler(pushService)
		srv.pushService = pushService
		pushHandler.SetRegistrar(srv.pushRegistration)
		pushHandler.RegisterRoutes(srv.mux)
		var pushOpts []push.DeliveryOption
		if gate := deps.SessionService.DeliveryGate(); gate != nil {
			pushOpts = append(pushOpts, push.WithSessionDeliveryGate(gate))
		}
		pushDone := push.StartPushSubscriber(serverCtx, deps.EventBus, pushService, pushOpts...)
		srv.backgroundTasksWG.Go(func() { <-pushDone })
		log.Info("Push notification service initialized")
	}

	// Wire fork pressure monitor → push notification + emergency reconcile.
	// Fires when capture-pane subprocess failures or zombie counts exceed thresholds,
	// indicating that dead sessions are flooding the poller with fork() calls.
	tmux.RegisterForkPressureAlert(func(level tmux.ForkPressureLevel, stats tmux.ForkPressureStats) {
		event, body := buildForkPressureNotification(level, stats)
		publishForkPressureNotification(deps.EventBus.Publish, os.Getenv, event)

		if level == tmux.ForkPressureOK {
			log.Info("[ForkPressure] cleared", "body", body)
			return
		}
		log.Warn("[ForkPressure] alert dispatched", "level", level, "body", body)

		// Immediately reconcile to mark dead sessions Stopped, cutting spawn rate.
		// Nothing to reconcile on a clear (handled above), so this only runs for
		// a genuinely elevated level.
		if deps.ReviewQueuePoller != nil {
			deps.ReviewQueuePoller.ForceReconcile()
		}
	})

	// Start fork pressure logger (logs stats every 30s when activity > 0).
	tmux.StartForkPressureLogger(serverCtx, 30*time.Second, func(format string, args ...any) {
		log.Info(fmt.Sprintf(format, args...))
	}, &srv.backgroundTasksWG)

	// Become the subreaper for our process tree so that tmux's zombie children
	// get reparented to us (not init) when tmux hasn't yet reaped them.
	// No-op on macOS and Windows; effective on Linux only.
	if err := tmux.SetSubreaper(); err != nil {
		log.Warn("[zombie] SetSubreaper failed (non-fatal)", "err", err)
	} else {
		log.Info("[zombie] subreaper enabled: tmux descendant zombies will be reparented here")
	}

	// Start zombie watcher (scans for zombie child processes every 30s).
	tmux.StartZombieWatcher(serverCtx, 30*time.Second, func(format string, args ...any) {
		log.Warn(fmt.Sprintf(format, args...))
	}, &srv.backgroundTasksWG)

	// Start zombie reaper (calls waitpid(-1, WNOHANG) every 60s to reap any
	// zombie children left by cmd.Start() paths that skipped cmd.Wait()).
	tmux.StartZombieReaper(serverCtx, 60*time.Second, func(format string, args ...any) {
		log.Info(fmt.Sprintf(format, args...))
	}, &srv.backgroundTasksWG)

	// Wire tmux server recovery → web UI toast notification.
	tmux.SetServerRecoveryCallback(func() {
		deps.EventBus.Publish(buildTmuxServerRecoveredNotification())
		log.Info("[tmux] recovery notification sent to connected clients")
	})

	// Note: SetExternalDiscovery is now called inside BuildRuntimeDeps.

	// Start external session infrastructure
	deps.ExternalDiscovery.Start(5 * time.Second)
	// Discovery's own ctx is rooted at context.Background, so it must be stopped
	// explicitly on shutdown rather than inheriting serverCtx's cancellation.
	srv.joinAfterCancel(serverCtx, func() {
		deps.ExternalDiscovery.Stop()
		deps.ExternalDiscovery.Wait()
	})
	deps.ExternalApprovalMonitor.Start()
	deps.ExternalApprovalMonitor.IntegrateWithDiscoveryTmux(deps.ExternalDiscovery, deps.TmuxStreamerManager)

	// Wire the shared streamer manager into SessionService so StopShell can evict a
	// shell's streamer on close, before it's handed to the WebSocket handler below.
	deps.SessionService.SetTmuxStreamerManager(deps.TmuxStreamerManager)

	// Register ConnectRPC WebSocket handler (must come before unary handler)
	wsHandler := wsconn.NewConnectRPCWebSocketHandler(
		deps.SessionService, deps.ScrollbackManager, deps.TmuxStreamerManager,
	)
	wsPath := "/api" + sessionv1connect.SessionServiceStreamTerminalProcedure
	srv.mux.HandleFunc(wsPath, wsHandler.HandleWebSocket)
	log.Info("Registered ConnectRPC WebSocket handler", "path", wsPath)

	// Shared terminal sockets (ADR-033). Clients use it only behind the terminal_ws_pool flag.
	muxPool := wsconn.TerminalMuxPoolSizeFromEnv()
	muxBridge := wsconn.NewTerminalMuxBridgeForHandler(wsHandler, muxPool,
		wsconn.WithTerminalMuxOriginPolicy(access.ListenerRemote, srv.wsUnaryRemoteOriginPolicy()),
		wsconn.WithTerminalMuxDispatchers(srv.unaryDispatcher))
	srv.terminalMuxBridge.Store(muxBridge)
	srv.mux.Handle(wsconn.TerminalMuxPath, muxBridge)
	log.Info("Registered terminal mux", "path", wsconn.TerminalMuxPath, "poolSize", muxPool)

	// Register VNC browser-passthrough WebSocket proxy.
	// Use ReviewQueuePoller (in-memory) rather than Storage (SQLite) for session lookup.
	vncProxy := devtools.NewVNCProxyHandler(deps.ReviewQueuePoller)
	srv.mux.HandleFunc("/api/sessions/{id}/vnc", vncProxy.HandleWebSocket)
	log.Info("Registered VNC WebSocket proxy at /api/sessions/{id}/vnc")

	// Register CDP browser-streaming WebSocket handler.
	// Use ReviewQueuePoller (in-memory) rather than Storage (SQLite) for session lookup.
	cdpStream := devtools.NewCDPStreamHandler(deps.ReviewQueuePoller)
	srv.mux.HandleFunc("/api/sessions/{id}/cdp-stream", cdpStream.HandleWebSocket)
	log.Info("Registered CDP stream WebSocket handler at /api/sessions/{id}/cdp-stream")

	// Register one-shot element inspection for Browser Passthrough (CDP).
	inspectElement := devtools.NewInspectElementHandler(deps.ReviewQueuePoller)
	srv.mux.HandleFunc("POST /api/sessions/{id}/inspect-element", inspectElement.ServeHTTP)
	log.Info("Registered element inspect handler at POST /api/sessions/{id}/inspect-element")

	cdpRetry := devtools.NewCDPRetryHandler(deps.ReviewQueuePoller)
	srv.mux.HandleFunc("POST /api/sessions/{id}/cdp-retry", cdpRetry.ServeHTTP)
	log.Info("Registered CDP retry handler at POST /api/sessions/{id}/cdp-retry")

	// Register general ConnectRPC handler (unary calls)
	sessionOpts := append(
		ConnectOptions(deps.ErrorRegistry),
		connect.WithInterceptors(interceptors.NewScopedFeatureFlagInterceptor(
			"programs:cli-flag-probe",
			programCLIFlagProbeGate(deps.SessionService),
			flagsvc.ProgramCLIFlagProbeGatedMethod,
		), interceptors.NewFederatedSessionGuard()),
	)
	// Build the capture tap registry now so an env-enabled tap logs its ACTIVE warning at startup.
	_ = streamhub.DefaultTapRegistry()
	path, handler := sessionv1connect.NewSessionServiceHandler(deps.SessionService, sessionOpts...)
	handler = capturetap.WithRequestHost(handler)
	handler = withFileBodyLimits(handler)
	apiPath := "/api" + path

	// Register StreamingWSBridge for server-streaming Watch* RPCs so browsers use
	// WebSocket instead of HTTP long-polling, avoiding the 6-connection-per-origin limit.
	// Exact-path registration takes priority over the prefix-registered general handler.
	wsBridge := wsconn.NewStreamingWSBridge(handler)
	watchSessionsPath := "/api" + sessionv1connect.SessionServiceWatchSessionsProcedure
	watchReviewQueuePath := "/api" + sessionv1connect.SessionServiceWatchReviewQueueProcedure
	watchWorkflowsPath := "/api" + sessionv1connect.SessionServiceWatchWorkflowsProcedure
	srv.mux.Handle(watchSessionsPath, wsBridge.Handler("/api"))
	srv.mux.Handle(watchReviewQueuePath, wsBridge.Handler("/api"))
	srv.mux.Handle(watchWorkflowsPath, wsBridge.Handler("/api"))
	log.Info("Registered StreamingWSBridge", "watchSessions", watchSessionsPath, "watchReviewQueue", watchReviewQueuePath, "watchWorkflows", watchWorkflowsPath)

	// Unary multiplex over one socket (Epic 5). Calls re-enter the listener's
	// dispatcher (published by Start/StartRemote); the remote listener upgrades only
	// with an authenticated session and an allow-listed Origin.
	unaryBridge := wsconn.NewUnaryWsBridge(srv.unaryDispatcher,
		wsconn.WithUnaryOriginPolicy(access.ListenerRemote, srv.wsUnaryRemoteOriginPolicy()))
	srv.wsUnaryBridge.Store(unaryBridge)
	srv.mux.Handle(wsconn.UnaryWsPath, unaryBridge)
	// HTTP request batching (flag batch_unary): same per-call re-entry as the bridge.
	srv.mux.Handle(wsconn.UnaryBatchPath, wsconn.NewUnaryBatchHandler(srv.unaryDispatcher))

	srv.RegisterConnectHandler(apiPath, http.StripPrefix("/api", handler))

	// Register UnfinishedWorkService handler.
	if deps.UnfinishedWorkService != nil {
		uwPath, uwHandler := sessionv1connect.NewUnfinishedWorkServiceHandler(deps.UnfinishedWorkService, ConnectOptions(deps.ErrorRegistry)...)
		uwAPIPath := "/api" + uwPath
		srv.RegisterConnectHandler(uwAPIPath, http.StripPrefix("/api", uwHandler))
		log.Info("Registered UnfinishedWorkService handler", "path", uwAPIPath)

		// Bridge WatchUnfinishedWork over WebSocket too (see StreamingWSBridge's
		// doc comment) — otherwise it's one more long-lived HTTP/1.1 connection
		// competing with WatchSessions/WatchReviewQueue/etc. for the browser's
		// 6-connections-per-origin budget.
		uwWsBridge := wsconn.NewStreamingWSBridge(uwHandler)
		watchUnfinishedWorkPath := "/api" + sessionv1connect.UnfinishedWorkServiceWatchUnfinishedWorkProcedure
		srv.mux.Handle(watchUnfinishedWorkPath, uwWsBridge.Handler("/api"))
		log.Info("Registered StreamingWSBridge", "watchUnfinishedWork", watchUnfinishedWorkPath)
	}

	// Register SessionSummaryService handler.
	if deps.SessionSummaryGenerator != nil {
		sessionSummaryService := summaryrpc.NewSessionSummaryService(deps.SessionSummaryGenerator, deps.SessionService)
		ssPath, ssHandler := sessionv1connect.NewSessionSummaryServiceHandler(sessionSummaryService, ConnectOptions(deps.ErrorRegistry)...)
		ssAPIPath := "/api" + ssPath
		srv.RegisterConnectHandler(ssAPIPath, http.StripPrefix("/api", ssHandler))
		log.Info("Registered SessionSummaryService handler", "path", ssAPIPath)
	}

	// Register HandoffSummaryService handler (Story 2.2.1).
	if deps.HandoffSummaryGenerator != nil {
		handoffSummaryService := summaryrpc.NewHandoffSummaryService(deps.HandoffSummaryGenerator)
		hsPath, hsHandler := sessionv1connect.NewHandoffSummaryServiceHandler(handoffSummaryService, ConnectOptions(deps.ErrorRegistry)...)
		hsAPIPath := "/api" + hsPath
		srv.RegisterConnectHandler(hsAPIPath, http.StripPrefix("/api", hsHandler))
		log.Info("Registered HandoffSummaryService handler", "path", hsAPIPath)
	}

	registerTranscriptService(srv, deps)

	// Register InsightsService handler for token usage analytics.
	if deps.InsightsService != nil {
		insightsPath, insightsHandler := sessionv1connect.NewInsightsServiceHandler(deps.InsightsService, ConnectOptions(deps.ErrorRegistry)...)
		insightsAPIPath := "/api" + insightsPath
		srv.RegisterConnectHandler(insightsAPIPath, http.StripPrefix("/api", insightsHandler))
		log.Info("Registered InsightsService handler", "path", insightsAPIPath)

		// Bridge WatchInsights over WebSocket too — see StreamingWSBridge's doc
		// comment (avoids the browser's 6-connections-per-origin HTTP/1.1 limit).
		insightsWsBridge := wsconn.NewStreamingWSBridge(insightsHandler)
		watchInsightsPath := "/api" + sessionv1connect.InsightsServiceWatchInsightsProcedure
		srv.mux.Handle(watchInsightsPath, insightsWsBridge.Handler("/api"))
		log.Info("Registered StreamingWSBridge", "watchInsights", watchInsightsPath)
	}

	// Register BacklogFlowService handler (backlog flow observability).
	if deps.BacklogFlowService != nil {
		flowPath, flowHandler := sessionv1connect.NewBacklogFlowServiceHandler(deps.BacklogFlowService, ConnectOptions(deps.ErrorRegistry)...)
		flowAPIPath := "/api" + flowPath
		srv.RegisterConnectHandler(flowAPIPath, http.StripPrefix("/api", flowHandler))
		log.Info("Registered BacklogFlowService handler", "path", flowAPIPath)
	}

	// Register GitHubUserService handler (GitHub Work Continuity feature).
	if deps.GitHubUserService != nil {
		ghPath, ghHandler := sessionv1connect.NewGitHubUserServiceHandler(deps.GitHubUserService, ConnectOptions(deps.ErrorRegistry)...)
		ghAPIPath := "/api" + ghPath
		srv.RegisterConnectHandler(ghAPIPath, http.StripPrefix("/api", ghHandler))
		log.Info("Registered GitHubUserService handler", "path", ghAPIPath)

		// Bridge WatchUserPRs over WebSocket too — the browser sends every Watch*
		// call through the WS transport (see createSessionWatchTransport), so an
		// unbridged one fails to connect.
		watchUserPRsPath := "/api" + sessionv1connect.GitHubUserServiceWatchUserPRsProcedure
		srv.mux.Handle(watchUserPRsPath, wsconn.NewStreamingWSBridge(ghHandler).Handler("/api"))
		log.Info("Registered StreamingWSBridge", "watchUserPRs", watchUserPRsPath)
	}

	// Register TymuxRolloutService handler (tymux-bundled-integration Epic
	// 3.3: operator-facing controls for the staged tymux rollout, mirroring
	// StreamHubRolloutService's registration). Config-backed with no
	// external deps, so it's constructed inline rather than threaded
	// through ServerDependencies.
	{
		tymuxRolloutSvc := adminmisc.NewTymuxRolloutService()
		tymuxRolloutPath, tymuxRolloutHandler := sessionv1connect.NewTymuxRolloutServiceHandler(tymuxRolloutSvc, ConnectOptions(deps.ErrorRegistry)...)
		tymuxRolloutAPIPath := "/api" + tymuxRolloutPath
		srv.RegisterConnectHandler(tymuxRolloutAPIPath, http.StripPrefix("/api", tymuxRolloutHandler))
		log.Info("Registered TymuxRolloutService handler", "path", tymuxRolloutAPIPath)
	}

	// SessionMoveService answers FAILED_PRECONDITION until BindSessionMove attaches the move
	// service, and always while the config-only session_move flags are off.
	{
		srv.moveRPC = sessionmoverpc.New()
		movePath, moveHandler := sessionv1connect.NewSessionMoveServiceHandler(srv.moveRPC, ConnectOptions(deps.ErrorRegistry)...)
		srv.RegisterConnectHandler("/api"+movePath, http.StripPrefix("/api", moveHandler))
		log.Info("Registered SessionMoveService handler", "path", "/api"+movePath)
	}

	// Register GuidanceRequestService handler (durable-guidance-request Phase
	// 2: create/answer/read a durable question/answer, mirroring
	// TymuxRolloutService's registration). Storage-backed, so it's threaded
	// through deps.Storage rather than constructed with zero args like the
	// config-only rollout services above.
	var guidanceRequestSvc *guidance.GuidanceRequestService
	var wakeTriggerSvc *wakerpc.WakeTriggerService
	if deps.Storage != nil {
		failInterruptedGuidanceDeliveries(deps) // before any attempt can start
		guidanceRequestSvc = newGuidanceRequestService(deps)
		wakeTriggerSvc = registerWakeTriggerService(srv, deps, guidanceRequestSvc)
		srv.goBackground(func() { guidanceRequestSvc.FinishPendingAskEffects(serverCtx) })
		if deps.SessionService != nil {
			var backlogTransitions notifyactions.BacklogTransitioner // stays nil unless set: a boxed nil *BacklogService would defeat the nil check
			if deps.BacklogService != nil {
				backlogTransitions = deps.BacklogService
			}
			deps.SessionService.WireNotificationActions(services.NotificationActionWiring{
				Storage: deps.Storage, Guidance: guidanceRequestSvc, Backlog: backlogTransitions, Cancels: wakeTriggerSvc,
			})
		}
		guidanceRequestPath, guidanceRequestHandler := sessionv1connect.NewGuidanceRequestServiceHandler(guidanceRequestSvc, ConnectOptions(deps.ErrorRegistry)...)
		guidanceRequestAPIPath := "/api" + guidanceRequestPath
		srv.RegisterConnectHandler(guidanceRequestAPIPath, http.StripPrefix("/api", guidanceRequestHandler))
		log.Info("Registered GuidanceRequestService handler", "path", guidanceRequestAPIPath)
	}

	// Register DiagnosticService handler ("Diagnose & Nudge", backlog item
	// 68964304): AssembleDiagnosticBundle/DispatchDiagnose. deps.SessionService
	// satisfies diagnosesvc.DiagnosticSpawner (SpawnDiagnosticSession); a nil
	// *SessionService (same nil-interface-boxing hazard the GuidanceRequestService
	// block above documents) is guarded by only assigning it when non-nil.
	if deps.Storage != nil {
		var diagnosticSpawner diagnosesvc.DiagnosticSpawner
		if deps.SessionService != nil {
			diagnosticSpawner = deps.SessionService
		}
		diagnosticSvc := diagnosesvc.NewDiagnosticService(deps.Storage, diagnosticSpawner)
		diagnosticSvc.SetPoller(deps.ReviewQueuePoller)
		diagnosticSvc.SetExternalDiscovery(deps.ExternalDiscovery)
		diagnosticPath, diagnosticHandler := sessionv1connect.NewDiagnosticServiceHandler(diagnosticSvc, ConnectOptions(deps.ErrorRegistry)...)
		diagnosticAPIPath := "/api" + diagnosticPath
		srv.RegisterConnectHandler(diagnosticAPIPath, http.StripPrefix("/api", diagnosticHandler))
		log.Info("Registered DiagnosticService handler", "path", diagnosticAPIPath)
	}

	// Register SessionBundleService handler (RUM session diagnostic bundle
	// export, Epic 1.2): ExportSessionBundle (server-streaming, browser
	// download) and SaveSessionBundle (unary, server-side write). The assembler
	// pipeline is wired in Epic 1.3; these stubs return CodeUnimplemented until
	// then so the registration plumbing can be verified independently.
	if deps.Storage != nil {
		// Wrap concrete pointers in their interface types here so a nil concrete
		// pointer becomes a nil interface value — not a non-nil interface holding
		// a nil pointer, which would bypass the nil guards inside SessionBundleService.
		var bundleCtxHistory sessionbundle.ContextHistoryReader
		if deps.CtxHistoryStore != nil {
			bundleCtxHistory = deps.CtxHistoryStore
		}
		var bundleScrollback sessionbundle.ScrollbackReader
		if deps.ScrollbackManager != nil {
			bundleScrollback = deps.ScrollbackManager
		}
		bundleSvc := sessionbundle.NewSessionBundleService(NewBundleStorage(deps.Storage, deps.AnalyticsEntClient), bundleCtxHistory, bundleScrollback)
		bundleSvc.SetPoller(deps.ReviewQueuePoller)
		bundleSvc.SetExternalDiscovery(deps.ExternalDiscovery)
		bundlePath, bundleHandler := sessionv1connect.NewSessionBundleServiceHandler(bundleSvc, ConnectOptions(deps.ErrorRegistry)...)
		bundleAPIPath := "/api" + bundlePath
		srv.RegisterConnectHandler(bundleAPIPath, http.StripPrefix("/api", bundleHandler))
		log.Info("Registered SessionBundleService handler", "path", bundleAPIPath)
	}

	// Register RemoteService handler (ssh-remote-workspaces Epic 3.3: TOFU
	// host-key confirmation flow for configured SSH remotes). KnownHostsStore
	// construction is the only fallible step (it touches disk under
	// config.GetConfigDir()); on failure, RemoteService is skipped entirely
	// rather than registered half-working -- Settings' "Test connection" UI
	// simply won't be reachable until the next restart, matching the
	// suspended-process-store/backlog-attachment-handler degradation pattern
	// used elsewhere in this function.
	if wiring := deps.RemoteWiring; wiring == nil {
		log.Error("Remote wiring unavailable, RemoteService disabled")
	} else {
		remoteReg, knownHosts, keyStore := wiring.Registry, wiring.KnownHosts, wiring.KeyStore
		remoteregistry.WarnCommandRemotesFor(remoteReg, config.LoadConfig())
		// One RemoteHealthProber per saved remote. Each shares the registry transport a session's own
		// runner and approval relay for that remote use, so it opens no connection of its own
		// (BuildRemoteHealthProber's doc comment). The set follows Create/Update/Delete through
		// WithRemotesChanged, so a remote added or edited in Settings is probed without a restart.
		healthPublisher := healthEventPublisherFunc(func(remoteName string, state, previousState sshremote.RemoteConnectionState) {
			deps.EventBus.Publish(events.NewRemoteHealthChangedEvent(remoteName, state, previousState))
		})
		probers := remote.NewProberSet(serverCtx, remoteReg, config.LoadConfig, healthPublisher, knownHosts)
		probers.Sync()
		srv.shutdownHooks = append(srv.shutdownHooks, probers.Stop)
		remoteSvc := remote.NewRemoteService(knownHosts, keyStore, config.LoadConfig, remote.WithRegistry(remoteReg), remote.WithRemotesChanged(probers.Sync))
		remotePath, remoteHandler := sessionv1connect.NewRemoteServiceHandler(remoteSvc, ConnectOptions(deps.ErrorRegistry)...)
		remoteAPIPath := "/api" + remotePath
		srv.RegisterConnectHandler(remoteAPIPath, http.StripPrefix("/api", remoteHandler))
		log.Info("Registered RemoteService handler", "path", remoteAPIPath)

		srv.shutdownHooks = append(srv.shutdownHooks, remoteTransportsShutdownHook(remoteReg))
	}

	// Register BacklogService handler.
	// The feature-flag interceptor is added on top of the standard options so that
	// all BacklogService RPCs return CodeNotFound when the "backlog" flag is off.
	// isEnabled re-reads config on every request so flag changes take effect immediately.
	if deps.BacklogService != nil {
		blOpts := append(
			ConnectOptions(deps.ErrorRegistry),
			connect.WithInterceptors(interceptors.NewFeatureFlagInterceptor("backlog", flagsvc.BacklogFlagEnabled)),
		)
		blPath, blHandler := sessionv1connect.NewBacklogServiceHandler(deps.BacklogService, blOpts...)
		blAPIPath := "/api" + blPath
		srv.RegisterConnectHandler(blAPIPath, http.StripPrefix("/api", blHandler))
		log.InfoLog().Printf("Registered BacklogService handler at %s", blAPIPath)

		// Bridge WatchBacklogItems over WebSocket too — see StreamingWSBridge's
		// doc comment (avoids the browser's 6-connections-per-origin HTTP/1.1
		// limit). Wraps blHandler directly so the feature-flag interceptor
		// above still applies (StreamingWSBridge calls handler.ServeHTTP for
		// both transports).
		blWsBridge := wsconn.NewStreamingWSBridge(blHandler)
		watchBacklogItemsPath := "/api" + sessionv1connect.BacklogServiceWatchBacklogItemsProcedure
		srv.mux.Handle(watchBacklogItemsPath, blWsBridge.Handler("/api"))
		log.InfoLog().Printf("Registered StreamingWSBridge for watchBacklogItems at %s", watchBacklogItemsPath)
	}

	// Start UserPRCache and register GitHubUserService handler.
	if deps.UserPRCache != nil {
		deps.UserPRCache.Start(serverCtx)
		srv.shutdownHooks = append(srv.shutdownHooks, deps.UserPRCache.Stop)
		log.Info("UserPRCache started")
	}
	// Start WorkflowScheduler (nil guard: disabled when workflow repo is unavailable).
	if deps.WorkflowScheduler != nil {
		deps.WorkflowScheduler.Start(serverCtx)
		srv.shutdownHooks = append(srv.shutdownHooks, deps.WorkflowScheduler.Stop)
		log.Info("WorkflowScheduler started")
	}
	startWakes(serverCtx, srv, deps, guidanceRequestSvc, wakeTriggerSvc) // ADR-006 wake timer; server/wakes_module.go
	startPRWatch(serverCtx, srv, deps)                                   // PR watch inbox consumer; server/prwatchhost

	// Register BacklogService shutdown so in-flight triage goroutines are signalled
	// to stop acquiring new semaphore slots and existing calls can complete cleanly.
	if deps.BacklogService != nil {
		srv.shutdownHooks = append(srv.shutdownHooks, deps.BacklogService.Shutdown)
	}

	// Start workflow session retention enforcer (hourly sweep).
	// Requires both the session ent client and a workflow repository.
	if deps.WorkflowRepo != nil && deps.Storage != nil {
		if entClient := deps.Storage.GetEntClient(); entClient != nil {
			workflows.StartRetentionEnforcer(serverCtx, entClient, deps.WorkflowRepo, time.Hour, &srv.backgroundTasksWG,
				workflows.WithLiveSessionStopper(liveSessionStopper(deps.ReviewQueuePoller)))
			log.Info("WorkflowRetentionEnforcer started")
		}
	}

	// Register HeadlessService handler (nil guard: pool may be absent if claude not found).
	if deps.HeadlessPool != nil {
		hlSvc := backlogmisc.NewHeadlessService(deps.HeadlessPool)
		hlPath, hlHandler := sessionv1connect.NewHeadlessServiceHandler(hlSvc, ConnectOptions(deps.ErrorRegistry)...)
		hlAPIPath := "/api" + hlPath
		srv.RegisterConnectHandler(hlAPIPath, http.StripPrefix("/api", hlHandler))
		log.Info("Registered HeadlessService handler", "path", hlAPIPath)
	}

	// LLMBackendService: live-editable headless backend selection (always registered;
	// the selector's backends report their own availability).
	{
		llmPath, llmHandler := sessionv1connect.NewLLMBackendServiceHandler(
			backlogmisc.NewLLMBackendService(deps.LLMSelector), ConnectOptions(deps.ErrorRegistry)...)
		srv.RegisterConnectHandler("/api"+llmPath, http.StripPrefix("/api", llmHandler))
		log.Info("Registered LLMBackendService handler", "path", "/api"+llmPath)
	}

	// QuotaService: live-editable quota gate settings (always registered; the gate
	// re-reads config.json each reconcile).
	{
		quotaPath, quotaHandler := sessionv1connect.NewQuotaServiceHandler(
			quota.NewQuotaSettingsService(), ConnectOptions(deps.ErrorRegistry)...)
		srv.RegisterConnectHandler("/api"+quotaPath, http.StripPrefix("/api", quotaHandler))
		log.Info("Registered QuotaService handler", "path", "/api"+quotaPath)
	}

	// Register ImportService handler (import-external-session, Phase 1).
	// Gated behind STAPLER_SQUAD_ENABLE_SESSION_IMPORT: only the three
	// mutating RPCs (CommitImportExternalSession, ConfirmKillExternalSession,
	// CancelPendingKill) return CodeUnimplemented when the flag is off, per
	// Story 1.3.2 / plan.md Task 0. PreviewImportExternalSession is
	// read-only (no persistence, no signaling) and must always be reachable
	// regardless of flag state, so it is deliberately excluded from the
	// gated method list -- gating the whole handler (as
	// NewFeatureFlagInterceptor would) incorrectly blocks Preview too. Uses
	// CodeUnimplemented rather than the CodeNotFound used by the
	// config-persisted "backlog" flag, since this is an unshipped/opt-in
	// capability rather than a togglable UI feature.
	suspendedStore, err := importer.NewSuspendedProcessStore()
	if err != nil {
		log.Error("failed to create suspended process store, import-external-session disabled", "error", err)
	} else if err := importer.ReconcileSuspendedProcesses(serverCtx, suspendedStore, deps.Storage); err != nil {
		log.Error("failed to reconcile suspended processes from a prior server incarnation", "error", err)
	}
	importSvc := importsvc.NewImportServiceWithRealInspector(deps.Storage, deps.Registry, deps.HistoryLinker, suspendedStore)
	importOpts := append(
		ConnectOptions(deps.ErrorRegistry),
		connect.WithInterceptors(interceptors.NewScopedFeatureFlagInterceptor(
			"session_import",
			func() bool { return config.ImportSessionEnabled() },
			"CommitImportExternalSession",
			"ConfirmKillExternalSession",
			"CancelPendingKill",
		)),
	)
	importPath, importHandler := sessionv1connect.NewImportServiceHandler(importSvc, importOpts...)
	importAPIPath := "/api" + importPath
	srv.RegisterConnectHandler(importAPIPath, http.StripPrefix("/api", importHandler))
	log.Info("Registered ImportService handler", "path", importAPIPath)

	// Wire external session support into the unified WebSocket handler
	wsHandler.SetExternalSessionSupport(deps.ExternalDiscovery)
	log.Info("Unified WebSocket handler configured for external session support")

	// Register external approval endpoints
	externalWsHandler := sessionstream.NewExternalWebSocketHandler(
		deps.ExternalDiscovery,
		deps.TmuxStreamerManager,
		deps.ExternalApprovalMonitor,
		deps.EventBus,
	)
	srv.mux.HandleFunc("/api/external/approvals", externalWsHandler.HandleApprovals)
	srv.mux.HandleFunc("/api/external/approvals/respond", externalWsHandler.HandleApprovalResponse)
	log.Info("Registered External Session approval handlers at /api/external/approvals/*")

	// Shared lazy base-URL resolver for Claude Code hook callbacks (Epic 1.3, Story 1.3.1).
	// Read at the moment a hook URL is actually needed (per-session, at hook-injection time),
	// never snapshotted before Start() binds the real listen address -- so hook URLs resolve
	// correctly even when PORT=0 assigns an OS-chosen port. Mirrors the mcpURL lazy-read
	// pattern below (srv.GetAddr(), Task 1.1.1c).
	hookBaseURLFn := func() string { return "http://" + srv.GetAddr() }

	// Wire the same lazy base-URL resolver into ReactiveQueueManager as the
	// dashboard-link fallback for Slack review-queue notifications (Epic 1.3,
	// Story 1.3.1, Task 1.3.1c) — only used when cfg.Slack.DashboardBaseURL is
	// unset. ReactiveQueueManager is built before Server in the dependency
	// graph (server/dependencies.go), so this is a late-bound setter here
	// rather than a constructor argument, exactly like hookBaseURLFn's own
	// wiring above.
	if deps.ReactiveQueueMgr != nil {
		deps.ReactiveQueueMgr.SetDashboardBaseURLFn(hookBaseURLFn)
		if gate := deps.SessionService.DeliveryGate(); gate != nil {
			deps.ReactiveQueueMgr.SetQueueItemGate(gate.AllowQueueItem)
		}
	}

	// Register Claude Code HTTP hook approval endpoint
	approvalHandler := approvals.NewApprovalHandler(
		deps.SessionService.GetApprovalStore(),
		deps.Storage,
		deps.EventBus,
	)
	// Hidden-session auto-allow history rows go through the delivery gate.
	if gate := deps.SessionService.DeliveryGate(); gate != nil {
		approvalHandler.SetAutoApprovedGate(gate)
	}
	// Reply: hook sender proofs (best-effort provenance) and the pending-question registry.
	wireHookProofsAndQuestions(approvalHandler, deps, srv.goBackground, serverCtx)
	wireMCPProofs(serverCtx, deps, srv.goBackground) // per-session MCP credential (ADR-007 rule 0)
	// Wire the lazy base-URL resolver into the hook injector (hook_injector.go); both
	// InjectHookConfig's PermissionRequest URL and InjectHooksConfig's stop/pre-tool-use/
	// post-tool-use/prompt-submit endpoints resolve through this single shared mechanism.
	approvals.SetHookBaseURLFn(hookBaseURLFn)
	// PR-body footers identify this instance from any of the owner's machines, so they
	// must never carry the loopback listen address hookBaseURLFn returns.
	if deps.BacklogLifecycleListener != nil {
		deps.BacklogLifecycleListener.SetDashboardBaseURLFn(func() string {
			return resolvePRBodyBaseURL(prBaseURLSources{
				configured:     config.LoadConfig().Slack.DashboardBaseURL,
				remoteHTTPSURL: srv.GetHTTPSURL(),
				listenAddr:     srv.GetAddr(),
				hostnames:      srv.GetHostnames(),
			})
		})
		if cfgDir, cfgDirErr := config.GetConfigDir(); cfgDirErr == nil {
			deps.BacklogLifecycleListener.SetHostRefFn(newHostRefResolver(cfgDir, srv.GetHostnames))
		}
		deps.BacklogLifecycleListener.SetNoopDispatchThresholdFn(func() int {
			return config.LoadConfig().NoopDispatchThresholdOrDefault()
		})
	}
	// Wire the review queue poller for immediate queue checks on new approvals (Story 3, Task 3.1)
	approvalHandler.SetQueueChecker(deps.ReviewQueuePoller)
	// Wire the classifier and analytics store for auto-approve/deny before manual review
	approvalHandler.SetClassifier(deps.SessionService.GetClassifier())
	approvalHandler.SetAnalyticsStore(deps.SessionService.ClassificationRecorder())
	wireDomainChecker(approvalHandler, srv.hookIPC, deps.SessionService) // off unless STAPLER_SQUAD_DOMAIN_AGE_CHECK is set
	// Wire the shared Slack notifier (Epic 1.3, Story 1.3.2) — the same instance
	// deps.SlackNotifier constructed and wired into ReactiveQueueMgr, so
	// GetDeliveryStatus() reflects sends from both trigger points.
	approvalHandler.SetSlackNotifier(deps.SlackNotifier)
	// Same dashboard-link fallback as ReactiveQueueMgr above (Task 1.3.1c) —
	// approval-pending Slack messages were silently dropping their "View X"
	// link whenever cfg.Slack.DashboardBaseURL was unset, since ApprovalHandler
	// never got this wired despite ReactiveQueueManager getting it.
	approvalHandler.SetDashboardBaseURLFn(hookBaseURLFn)
	// Wire the same shared instance into SessionService's SlackConfigService so
	// GetSlackConfig's last_delivery reflects real review-queue/approval sends,
	// not just TestSlackWebhook calls against SessionService's own private notifier.
	deps.SessionService.SetSlackNotifier(deps.SlackNotifier)
	wireGuidanceCreatedNotifier(deps, hookBaseURLFn)
	// Wire the notification stamper so approval outcomes persist across page refreshes
	if notifStore != nil {
		approvalHandler.SetNotificationStamper(notifStore)
		approvalHandler.SetAutoApprovalLogger(notifStore)
	}
	// Wire LLM approval for autonomous sessions (E5)
	if deps.LLMClient != nil {
		approvalHandler.SetHeadlessPool(deps.LLMClient)
	}
	approvalHandler.SetAutonomousChecker(func(sessionID string) bool {
		inst := deps.SessionService.FindLiveInstance(sessionID)
		return inst != nil && inst.AutonomousMode
	})
	// Thread the poller's live-configured interval into the CI-status staleness guard
	// (Task 1.1.2b) so it can't silently desync from the real poll interval.
	if deps.PRStatusPoller != nil {
		approvalHandler.SetPollInterval(deps.PRStatusPoller.PollInterval())
	}
	// CI status (GitHubCheckConclusion/LastPRStatusCheck) is not persisted — it only
	// lives on the poller's in-memory Instance — so the classifier's ci_passing
	// condition (Task 1.1.2a) must read through the live registry, not deps.Storage.
	approvalHandler.SetLiveInstanceFinder(deps.SessionService)
	srv.mux.HandleFunc("/api/hooks/permission-request", approvalHandler.HandlePermissionRequest)
	log.Info("Registered Claude Code hook approval handler at /api/hooks/permission-request")
	srv.approvalHandler = approvalHandler

	// pi approval-extension health tracking (pi-support Epic 4.2). The route
	// itself is registered unconditionally (mirroring every other
	// /api/hooks/* route above), but HandlePiExtensionLoaded gates on
	// config.FeaturePiSupport as its first line and 404s when the flag is
	// off — so with the flag off this never records into piHealthTracker's
	// in-memory map, matching every other pi surface.
	piHealthTracker := piextension.NewPiExtensionHealthTracker()
	approvalHandler.SetPiExtensionHealthTracker(piHealthTracker)
	srv.mux.HandleFunc("/api/hooks/pi-extension-loaded", approvalHandler.HandlePiExtensionLoaded)
	log.Info("Registered pi approval-extension health-ping handler at /api/hooks/pi-extension-loaded")
	// Feed the tracker into InstanceToProto (server/adapters/instance_adapter.go)
	// via the same package-level-resolver pattern hookBaseURLFn uses above --
	// adapters can't import services directly (services already imports
	// adapters), so server.go is the one place that can wire the two together.
	adapters.SetPiExtensionHealthResolver(func(sessionID, program string) sessionv1.PiExtensionHealth {
		if !config.LoadConfig().GetFeatureFlag(config.FeaturePiSupport) || !programkind.IsPi(program) {
			return sessionv1.PiExtensionHealth_PI_EXTENSION_HEALTH_UNSPECIFIED
		}
		switch piHealthTracker.HealthFor(sessionID) {
		case piextension.PiExtensionHealthLoaded:
			return sessionv1.PiExtensionHealth_PI_EXTENSION_HEALTH_LOADED
		case piextension.PiExtensionHealthFailed:
			return sessionv1.PiExtensionHealth_PI_EXTENSION_HEALTH_FAILED
		default:
			return sessionv1.PiExtensionHealth_PI_EXTENSION_HEALTH_UNKNOWN
		}
	})
	// Evict a destroyed session's tracker entry (pi-support Epic 4.2 MAJOR 1
	// fix) -- session cannot import server/services directly (services
	// already imports session), so this is the mirror-image of the resolver
	// wiring just above: instance.Instance.Destroy() calls this closure via
	// pisession.SetPiExtensionHealthForgetter, and server.go is the one place
	// that can wire the two packages together.
	pisession.SetPiExtensionHealthForgetter(func(sessionID string) {
		piHealthTracker.Forget(sessionID)
	})
	// Wire the same ApprovalHandler as the PermissionRequestHandler every
	// remote session's RemoteApprovalRelay drives its requests through
	// (ssh-remote-workspaces Phase 5 correction, ADR-003's addendum) --
	// mirrors SetRemoteDeps's existing pattern of injecting a server.go-
	// constructed dependency into SessionService rather than SessionService
	// owning a second instance of its own.
	deps.SessionService.SetPermissionRequestHandler(approvalHandler)

	// Register non-approval hook receivers (stop, pre/post-tool-use, prompt-submit,
	// post-tool-use-drift-check — the BUG-044 follow-up steering hook, wired only
	// into autonomous backlog work sessions by spawnSessionAfterGates)
	hookReceiver := hookrecv.NewHookReceiver()
	if deps.SessionService != nil {
		hookReceiver.SetPostToolUseObserver(deps.SessionService.ObservePostToolUse)
		hookReceiver.SetTurnBoundaryObserver(deps.SessionService.ObserveTurnBoundary)
	}
	hookReceiver.RegisterRoutes(srv.mux)
	log.Info("Registered Claude Code hook receivers at /api/hooks/{stop,pre-tool-use,post-tool-use,prompt-submit,post-tool-use-drift-check}")

	// Register the inbound Slack interactive-approvals endpoint (Phase 2,
	// Epic 2.1, Story 2.1.3) — gated on ApprovalEnabled so an unconfigured
	// instance exposes zero additional attack surface. When the flag is off,
	// nothing is registered on srv.mux for this path at all — Server.ServeHTTP
	// (see its doc comment) intercepts it before the mux ever sees it, so the
	// route is both genuinely unregistered AND still answers a real 404, not
	// the SPA catch-all's 200. This deliberately differs from the
	// webhook_triggers gate just below, which leaves its paths unbound so a
	// disabled route is indistinguishable from a never-existed one to an
	// unauthenticated prober scanning generic guessable webhook paths
	// (plan.md Risk Control) — that rationale doesn't apply here:
	// /api/hooks/slack-interactive is a single, fixed, already
	// publicly-documented path (docs/how-to/expose-slack-interactive-endpoint.md),
	// not a guessable pattern, so an explicit 404 leaks nothing a prober
	// couldn't already find in the docs. Boot-time-only gate either way
	// (flipping the flag requires a restart to take effect).
	// SlackInteractiveHandler resolves the signing secret live from
	// config.LoadConfig() on every request (see its constructor doc comment),
	// so only the route's presence/absence is decided here at boot.
	if config.LoadConfig().Slack.ApprovalEnabled {
		slackInteractiveHandler := notify.NewSlackInteractiveHandler(deps.SessionService.SlackApprovals())
		srv.mux.HandleFunc("/api/hooks/slack-interactive", slackInteractiveHandler.Handle)
		log.Info("Registered Slack interactive-approvals handler at /api/hooks/slack-interactive")
	} else {
		srv.slackInteractiveDisabled = true
		log.Info("Slack interactive-approvals route left unregistered (Slack.ApprovalEnabled is false) — Server.ServeHTTP answers 404 for this path directly; the interactive handler itself is never invoked until enabled and the service restarts")
	}

	// Register inbound webhook-trigger receivers (webhook-triggers Epic 2.2/2.3) — like
	// the hook receivers just above, these are external-POST, verify-signature-first,
	// trust-boundary-adjacent routes, registered near /api/hooks/permission-request per
	// Task 2.2.1e. Both handlers self-gate on the "webhook_triggers" feature flag as
	// their own first line (defense in depth); nil-guarded here too so route
	// registration itself is skipped entirely when there's no workflow repository to
	// back it, mirroring WorkflowScheduler's own nil guard above.
	if deps.WorkflowRepo != nil && deps.TriggerFireEventRepo != nil {
		// config.LoadConfig() (not a threaded deps.Config — ServerDependencies has no
		// such field) matches this function's own established pattern for feature-flag
		// reads elsewhere (see the "backlog" flag check above and cfg := config.LoadConfig()
		// further down in this function).
		webhookCfg := config.LoadConfig()
		// Route registration itself is flag-gated (not just each handler's internal
		// first-line check) so that when webhook_triggers is off, /webhooks/* falls
		// through to the same catch-all behavior as any other undefined path, rather
		// than deterministically 404ing from a registered-but-disabled handler — the
		// latter is a discoverable "feature exists but disabled" signal to an
		// unauthenticated prober (plan.md Risk Control). This does mean flipping the
		// flag off requires a restart to stop serving these routes, same limitation the
		// "backlog" flag already has for its own route-gated pieces.
		if webhookCfg.GetFeatureFlag("webhook_triggers") {
			// deps.BacklogLifecycleListener is nil-guarded (rather than passed directly)
			// to avoid boxing a nil *session.BacklogLifecycleListener into a non-nil
			// webhooktrigger.PRFixEventRouter interface value (a "typed nil" — handlePRFixEvent's
			// `h.prFixRouter == nil` check would then never trip).
			var prFixRouter webhooktrigger.PRFixEventRouter
			if deps.BacklogLifecycleListener != nil {
				prFixRouter = deps.BacklogLifecycleListener
			}
			// pollerInvalidationAdapter wraps deps.PRStatusPoller/deps.WorktreePRPoller
			// (session/poller_invalidation_adapter.go) so a verified PR-fix webhook
			// event also invalidates the shared GitHub poller cache (Epic 5.3),
			// alongside the existing prFixRouter dispatch. deps.WorktreePRPoller may
			// be nil (not constructed when no GitHub token is available at startup);
			// the adapter itself nil-guards it.
			pollerInvalidator := prpoller.NewPollerInvalidationAdapter(deps.PRStatusPoller, deps.WorktreePRPoller)
			githubWebhookHandler := webhooktrigger.NewGitHubWebhookHandler(deps.WorkflowRepo, deps.WorkflowScheduler, deps.TriggerFireEventRepo, webhookCfg, prFixRouter, pollerInvalidator)
			githubWebhookHandler.RegisterRoutes(srv.mux)
			genericWebhookHandler := webhooktrigger.NewGenericWebhookHandler(deps.WorkflowRepo, deps.WorkflowScheduler, deps.TriggerFireEventRepo, webhookCfg)
			genericWebhookHandler.RegisterRoutes(srv.mux)
			log.Info("Registered webhook-trigger receivers at POST /webhooks/{github,{slug}}")
		} else {
			// Pre-mortem P2 #4: route registration is boot-time only, so an operator who
			// flips this flag on expecting /webhooks/* to work immediately otherwise gets
			// silent 404s from the mux with zero signal anywhere in the app (no
			// TriggerFireEvent row is ever created for a request to an unregistered
			// route). This log line at least makes the boot-time-only nature of the gate
			// visible in the service log.
			log.Info("webhook-trigger routes NOT registered (webhook_triggers flag off) — /webhooks/* will 404 until the flag is enabled and the service restarts")
			if webhookCfg.GetFeatureFlag("pr_event_webhooks") {
				// pr_event_webhooks has no effect unless webhook_triggers is also enabled
				// (the route itself isn't registered above) — a silent-404 trap an
				// operator could otherwise hit with zero signal.
				log.Warn("pr_event_webhooks is enabled but webhook_triggers is not — /webhooks/github is not registered, PR-fix webhook events will silently 404")
			}
		}
		// Must share webhookCfg with the receivers above: each *config.Config lazily
		// generates its own machine encryption key when none is persisted, so a separate
		// instance would encrypt secrets with a key the receiver can never decrypt with.
		registerWebhookManagement(srv, deps, webhookCfg)
	}

	// Register session-aware image upload endpoint (multipart/form-data, saves to worktree).
	sessionUploadHandler := uploads.NewSessionImageUploadHandler(deps.Storage, deps.ReviewQueuePoller)
	srv.mux.HandleFunc("POST /api/v1/upload-image", sessionUploadHandler.HandleUpload)
	log.Info("Registered session image upload handler at POST /api/v1/upload-image")

	// Register MCP HTTP transport at /mcp so Claude sessions can connect
	// without spawning a subprocess. The URL is passed via --mcp-server to
	// claude when creating new sessions (no settings-file injection needed).
	//
	// deps.BacklogService is nil-guarded here (mirroring the other three
	// nil-checks on this same field in this function) rather than passed
	// directly (see mcpAutoReopener): boxing a nil *backlogsvc.BacklogService
	// straight into the interface parameter would produce a non-nil
	// interface value around a nil pointer — submitReviewVerdict's own
	// `h.autoReopener != nil` guard would then read true, and calling
	// AutoReopenAfterFailedReview would panic on the nil receiver instead of
	// being skipped.
	autoReopener := mcpAutoReopener(deps.BacklogService)
	backlogRPC := mcpBacklogRPC(deps.BacklogService)
	// Reuses the same liveness primitive wired onto BacklogLifecycleListener
	// (see newSessionLivenessChecker's doc comment in dependencies.go) so
	// link_session_to_item's exclusivity check doesn't trust a stale
	// EndedAt==nil row for a crashed/killed session.
	var mcpLiveCheck func(sessionUUID string) bool
	if deps.Registry != nil {
		mcpLiveCheck = newSessionLivenessChecker(deps.SessionService.FindLiveInstance, deps.Registry)
	}
	mcpHTTPHandler := servermcp.NewHTTPHandler(deps.Storage, mcpSessionRPC(deps.SessionService), deps.ScrollbackManager, deps.Storage, deps.EventBus, deps.BacklogEnabledCheck, autoReopener, backlogRPC, mcpLiveCheck, mcpCoreOptions(deps)...)
	// Wrap with middleware that injects session UUID from X-Stapler-Session-UUID header.
	plannerLive := wireEpicPlannerIdentity(deps.BacklogService, func() string { return "http://" + srv.GetAddr() + "/mcp" })
	mcpWithUUID := newMCPIdentityMiddleware(mcpHTTPHandler, deps.SessionService, plannerLive)
	srv.mux.Handle("/mcp", mcpWithUUID)
	srv.mux.Handle("/mcp/", mcpWithUUID)
	deps.SessionService.SetMCPServerURL(func() string { return "http://" + srv.GetAddr() + "/mcp" })
	log.Info("Registered MCP HTTP handler at /mcp", "url", "http://"+srv.GetAddr()+"/mcp (resolved lazily at session-creation time)")

	// Bind server lifecycle context so autonomous driver goroutines exit on shutdown.
	deps.SessionService.SetLifecycleContext(serverCtx)

	// Register SessionService shutdown so the AnalyticsStore flush goroutine
	// exits cleanly instead of leaking for the life of the process.
	srv.shutdownHooks = append(srv.shutdownHooks, deps.SessionService.Shutdown)

	// Start background expiration cleanup for pending approvals
	approvals.StartExpirationCleanup(serverCtx, deps.SessionService.GetApprovalStore(), &srv.backgroundTasksWG)

	// Register Escape Code Analytics handler for debugging terminal rendering
	escapeCodeHandler := escapecode.NewEscapeCodeHandler()
	escapeCodeHandler.RegisterRoutes(srv.mux)
	log.Info("Registered Escape Code Analytics handlers at /api/debug/escape-codes/*")

	// Register runtime log-level handler (used by the debug menu in the web UI)
	logLevelHandler := adminmisc.NewLogLevelHandler()
	logLevelHandler.RegisterRoutes(srv.mux)
	log.Info("Registered log-level handler at /api/debug/log-level")

	adminmisc.NewClientLogHandler().RegisterRoutes(srv.mux)
	log.Info("Registered client-log handler at /api/client-logs")
	log.Info("server deploy id", "deploy_id", events.DeployID())

	// Register Circuit Breaker debug handler for observability
	cbHandler := adminmisc.NewCircuitBreakerHandler()
	cbHandler.RegisterRoutes(srv.mux)
	log.Info("Registered Circuit Breaker debug handler at /api/debug/circuit-breakers")

	// Register the ssq:// deep-link resolver (project_plans/backlog-deep-linking
	// Epic 2 Story 2.2, Epic 3 Story 3.3). hostResolver is backed by the
	// Workspace Host Registry persisted under configDir — falls back to nil
	// (every cross-host lookup reports "not-registered") only if configDir
	// couldn't be determined.
	if deps.Storage != nil {
		var hostResolver federation.HostResolver
		if configErr == nil {
			hostResolver = federation.NewRegistryHostResolver(configDir, hostclaim.DefaultHostRegistryTTL)
		} else {
			log.Warn("Deep-link resolver falling back to unimplemented host resolver: config dir unavailable", "err", configErr)
		}
		deepLinkResolver := federation.NewDeepLinkResolver(deps.Storage, hostResolver)
		deepLinkResolver.RegisterRoutes(srv.mux)
		log.Info("Registered deep-link resolver at /api/deep-link/resolve")
	}

	registerE2EDebugRoutes(srv.mux, os.Getenv, deps)

	// Wire analytics provider: SQLite when DB client is available, log-only fallback otherwise.
	var analyticsProvider analytics.AnalyticsProvider
	if deps.AnalyticsEntClient != nil {
		analyticsProvider = analytics.NewSQLiteAnalyticsProvider(deps.AnalyticsEntClient)
		log.Info("Analytics: using SQLiteAnalyticsProvider")
	} else {
		analyticsProvider = analytics.NewLogAnalyticsProvider()
		log.Info("Analytics: using LogAnalyticsProvider (fallback)")
	}

	// Start analytics retention enforcer (hourly; exits when serverCtx is cancelled).
	cfg := config.LoadConfig()
	if deps.AnalyticsEntClient != nil {
		analytics.StartRetentionEnforcer(serverCtx, deps.AnalyticsEntClient,
			cfg.AnalyticsMaxRowsOrDefault(), cfg.AnalyticsMaxAgeDaysOrDefault(), &srv.backgroundTasksWG)
		log.Info("Analytics retention enforcer started", "maxRows", cfg.AnalyticsMaxRowsOrDefault(), "maxAgeDays", cfg.AnalyticsMaxAgeDaysOrDefault())
	}
	// Escape events have their own database and retention.
	var escapeDriver dialect.Driver // nil keeps escape analytics on raw rows only (tests wire a client without the DB handle)
	if deps.EscapeEventsDB != nil {
		escapeDriver = deps.EscapeEventsDB.Driver()
	}
	if deps.EscapeEventsClient != nil {
		escapedb.NewRetention(deps.EscapeEventsClient, escapeDriver, escapedb.RetentionConfig{
			RawRetentionDays:  cfg.EscapeAnalyticsRetentionDays,
			MaxRowsPerSession: cfg.EscapeAnalyticsMaxRowsPerSession,
		}).Start(serverCtx, &srv.backgroundTasksWG)
		srv.closeAfterJoin = append(srv.closeAfterJoin, func() {
			if err := deps.EscapeEventsClient.Close(); err != nil {
				log.Warn("escape events DB close failed", "err", err)
			}
		})
		srv.startEscapeEventsMigration(serverCtx, deps, cfg)
	}

	srv.startDBMaintenance(serverCtx, deps)

	// Start escape analytics batch writer and register it as the global writer.
	// New ResponseStream instances (created per session) will pick it up via GetGlobalEscapeWriter().
	if escapeDriver != nil && cfg.EscapeAnalyticsCaptureLevel != "off" {
		escapeWriter := escapedb.NewEscapeEventBatchWriter(escapeDriver)
		srv.goBackground(func() { escapeWriter.Start(serverCtx) })
		pkganalytics.SetGlobalEscapeWriter(escapeWriter)
		log.Info("Escape analytics batch writer started",
			"captureLevel", cfg.EscapeAnalyticsCaptureLevel,
			"maxRowsPerSession", cfg.EscapeAnalyticsMaxRowsPerSession,
		)
	} else {
		log.Info("Escape analytics disabled (no DB client or captureLevel=off)")
	}

	// Wire the escape-events ent client into SessionService for escape analytics RPC handlers.
	if deps.EscapeEventsClient != nil {
		deps.SessionService.SetEscapeEventsClient(deps.EscapeEventsClient)
		deps.SessionService.SetEscapeAggregateReader(escapedb.NewReader(deps.EscapeEventsClient, escapeDriver, escapedb.RollupTiers{RawDays: cfg.EscapeAnalyticsRetentionDays}, nil))
		log.Info("Wired escape events ent client into SessionService for escape analytics RPCs")
	}

	// Start EventBus analytics subscriber (maps session lifecycle events to analytics records).
	analyticsDone := analytics.StartAnalyticsSubscriber(serverCtx, deps.EventBus, analyticsProvider)
	srv.backgroundTasksWG.Go(func() { <-analyticsDone })
	log.Info("Analytics EventBus subscriber started")

	// Start EventBus GitHub forward-sync subscriber (closes the linked GitHub
	// issue when a backlog item transitions to done — AC3). Shares
	// BacklogService's plugin registry/key provider so behavior matches
	// TriggerSync; both are nil-safe when the backlog feature isn't wired.
	if deps.BacklogService != nil {
		forwardSyncDone := forwardsync.StartBacklogGitHubForwardSyncSubscriber(serverCtx, deps.EventBus, deps.BacklogService.Registry(), deps.BacklogService.SyncLoopForForwardSync(), deps.Storage)
		srv.backgroundTasksWG.Go(func() { <-forwardSyncDone })

		progressSyncDone := startProgressSyncSubscriber(serverCtx, deps.EventBus, githubProgressCommentsGate(deps.SessionService), deps.BacklogService.Registry(), deps.BacklogService.SyncLoopForForwardSync(), deps.Storage)
		srv.backgroundTasksWG.Go(func() { <-progressSyncDone })

		// Epic decomposition: re-evaluate an epic's siblings the moment one child reaches done.
		epicDone := deps.BacklogService.StartEpicSubscriber(serverCtx, deps.EventBus)
		srv.backgroundTasksWG.Go(func() { <-epicDone })

		// Completion reviewer (rollout flag backlog:completion-reviewer, default off): reads the
		// flag per event, so it is live-togglable from Settings > Feature Flags.
		completionReviewDone := completionreview.StartCompletionReviewerSubscriber(serverCtx, deps.EventBus, deps.Storage, completionreview.NewHeadlessCompletionReviewCall(), completionreview.NewFileMemoryStore(), &notify.EventBusNotifier{Bus: deps.EventBus})
		srv.backgroundTasksWG.Go(func() { <-completionReviewDone })
	}

	// Register analytics HTTP handler (POST /api/analytics, GET /api/analytics/summary).
	analyticsHandler := handlers.NewAnalyticsHandlerWithClient(analytics.WithQualityMetrics(analyticsProvider), deps.AnalyticsEntClient)
	analyticsHandler.RegisterRoutes(srv.mux)
	log.Info("Registered analytics handler at POST /api/analytics and GET /api/analytics/summary")

	// Register telemetry handler for frontend performance events
	telemetryHandler := handlers.NewTelemetryHandler(analyticsProvider)
	srv.mux.HandleFunc("POST /api/telemetry", telemetryHandler.HandleTelemetry)
	log.Info("Registered telemetry handler at POST /api/telemetry")

	// Relay browser OpenTelemetry spans/metrics to the same collector the Go
	// server exports to (see docs/how-to/enable-opentelemetry.md). Only
	// registered when telemetry is enabled, matching every other OTel surface.
	if telemetry.IsGloballyEnabled() {
		otelProxyHandler := handlers.NewOtelProxyHandler(telemetry.GlobalOTLPHTTPEndpoint())
		srv.mux.HandleFunc("POST /api/otel/v1/traces", otelProxyHandler.HandleTraces)
		srv.mux.HandleFunc("POST /api/otel/v1/metrics", otelProxyHandler.HandleMetrics)
		log.Info("Registered OTel browser-trace proxy at /api/otel/v1/{traces,metrics}", "collector", telemetry.GlobalOTLPHTTPEndpoint())
	}

	// Register raw file download endpoint.
	// Uses the FileService inside SessionService to validate paths against
	// the session worktree root (path traversal prevention).
	fileSvc := deps.SessionService.GetFileService()
	srv.mux.HandleFunc("/api/files/raw", fileSvc.ServeFileRaw)
	log.Info("Registered raw file download handler at /api/files/raw")

	// Local file browser and path pickers, bounded by browsePolicy.
	// Auth is provided by the existing middleware chain:
	// local HTTP = no auth; remote HTTPS = WebAuthn required.
	browsePolicy := newBrowsePolicy(cfg, liveInstances(deps))
	deps.SessionService.SetBrowsePolicy(browsePolicy)
	localFileSvc := searchrpc.NewLocalFileService(browsePolicy)
	// The prewarm starts directory walks that nothing else ends; join them so none touches the
	// state dir after Shutdown returns.
	srv.joinAfterCancel(serverCtx, func() {
		localFileSvc.WaitPrewarm()
		credfiles.StopAll()
	})
	srv.mux.HandleFunc("/api/local/files/list", localFileSvc.ListLocalDirectory)
	srv.mux.Handle("/api/local/serve/", http.StripPrefix("/api/local/serve", http.HandlerFunc(localFileSvc.ServeLocalFile)))
	log.Info("Registered local file browser at /api/local/files/list and /api/local/serve/")

	// pi-support (Epic 2.1, Story 2.1.2): reports whether the global pi approval
	// extension is installed, so the settings UI can gate its disable-flag warning.
	piExtensionStatusSvc := piextension.NewPiExtensionStatusService()
	srv.mux.HandleFunc("/api/pi-extension-status", piExtensionStatusSvc.HandlePiExtensionStatus)

	// Register backlog attachment upload endpoint — durable image attachments
	// for backlog item descriptions, served back via /api/local/serve/.
	if backlogAttachmentDir, err := cfg.BacklogAttachmentDirOrDefault(); err != nil {
		log.Error("[Server] cannot resolve backlog attachment dir", "err", err)
	} else if backlogAttachmentHandler, err := uploads.NewBacklogAttachmentUploadHandler(backlogAttachmentDir); err != nil {
		log.Error("[Server] cannot create backlog attachment upload handler", "dir", backlogAttachmentDir, "err", err)
	} else {
		srv.mux.HandleFunc("POST /api/v1/upload-backlog-attachment", backlogAttachmentHandler.HandleUpload)
		log.Info("Registered backlog attachment upload handler at POST /api/v1/upload-backlog-attachment", "dir", backlogAttachmentDir)
	}

	// Workflow-run image attachments: same validated uploader, own directory.
	// RunWorkflow only accepts paths inside this directory.
	if workflowAttachmentDir, err := cfg.WorkflowAttachmentDirOrDefault(); err != nil {
		log.Error("[Server] cannot resolve workflow attachment dir", "err", err)
	} else if workflowAttachmentHandler, err := uploads.NewWorkflowAttachmentUploadHandler(workflowAttachmentDir); err != nil {
		log.Error("[Server] cannot create workflow attachment upload handler", "dir", workflowAttachmentDir, "err", err)
	} else {
		srv.mux.HandleFunc("POST /api/v1/upload-workflow-attachment", workflowAttachmentHandler.HandleWorkflowUpload)
		log.Info("Registered workflow attachment upload handler at POST /api/v1/upload-workflow-attachment", "dir", workflowAttachmentDir)
	}

	// One-time best-effort sweep of the launch-prompt temp-file cache
	// (session/launch's promptArg). Instance.Destroy() and
	// promptFileCleanupDelay's timer both clean up individual files during
	// normal operation; this sweep catches orphans left behind by a crash or
	// an unclean shutdown.
	if promptCacheDir, err := cfg.PromptCacheDirOrDefault(); err != nil {
		log.Error("[Server] cannot resolve prompt cache dir", "err", err)
	} else if entries, err := os.ReadDir(promptCacheDir); err != nil {
		if !os.IsNotExist(err) {
			log.Warn("[Server] cannot read prompt cache dir for startup sweep", "dir", promptCacheDir, "err", err)
		}
	} else {
		removed := 0
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if err := os.Remove(filepath.Join(promptCacheDir, entry.Name())); err != nil {
				log.Warn("[Server] failed to remove orphaned prompt cache file", "path", entry.Name(), "err", err)
				continue
			}
			removed++
		}
		if removed > 0 {
			log.Info("Swept orphaned prompt cache files at startup", "dir", promptCacheDir, "count", removed)
		}
	}

	// Start hibernation sweeper (auto-hibernates idle sessions and prunes stale checkpoints).
	if cfg.Hibernation.Enabled {
		hibSweeper := sweeper.NewHibernationSweeper(deps.Storage, cfg, memory.NewGopsutilReader())
		if deps.ReviewQueuePoller != nil {
			hibSweeper.SetLiveProvider(deps.ReviewQueuePoller)
		}
		deps.SessionService.SetMemoryCacheReader(hibSweeper)
		srv.goBackground(func() { hibSweeper.Start(serverCtx) })
		log.Info("Hibernation sweeper started",
			"idle_timeout_minutes", cfg.Hibernation.IdleTimeoutMinutes)
	}

	// Start orphaned-tmux sweeper (periodic counterpart to the one-time startup
	// orphan sweep in BuildRuntimeDeps step 6d — see OrphanedTmuxSweeper doc comment).
	// Guarded the same way as the startup call: skip entirely for an isolated
	// instance (OrphanedTmuxSweeper.Start re-checks this itself; ReviewQueuePoller
	// nil-check here just avoids starting a sweeper that could never sweep).
	if deps.ReviewQueuePoller != nil {
		orphanSweeper := sweeper.NewOrphanedTmuxSweeper()
		orphanSweeper.SetLiveProvider(deps.ReviewQueuePoller)
		srv.goBackground(func() { orphanSweeper.Start(serverCtx) })
	}

	// Start leaked-control-mode-client sweeper, the periodic counterpart to
	// main.go's one-time startup cleanup — see StartLeakedControlModeSweeper's
	// doc comment. Gated on IsIsolatedInstance like OrphanedTmuxSweeper: a
	// named instance shares the real default tmux socket without its own, so
	// this would otherwise kill the production instance's own live clients.
	if !config.IsIsolatedInstance() {
		srv.goBackground(func() { tmux.StartLeakedControlModeSweeper(serverCtx, "") })
	}

	// Start session retention sweeper (deletes archived sessions past the retention
	// window once they pass safety checks — see SessionRetentionSweeper doc comment).
	var moveRepo *session.EntRepository
	if deps.Storage != nil {
		moveRepo = deps.Storage.Repository()
	}
	if moveRepo != nil && deps.SessionService != nil {
		// A moved-source tombstone refuses unarchive/resume; with no ownership rows (the default) it is a no-op.
		deps.SessionService.SetMoveTombstoneLookup(moveTombstoneAdapter{src: moveRepo})
	}
	if cfg.SessionRetention.EnabledOrDefault() {
		retentionSweeper := sessionretention.NewSessionRetentionSweeper(deps.Storage, cfg, deps.SessionService)
		if moveRepo != nil {
			retentionSweeper.SetMoveHold(sessionretention.NewMoveHoldAdapter(moveRepo))
		}
		srv.goBackground(func() { retentionSweeper.Start(serverCtx) })
		log.Info("Session retention sweeper started",
			"retention_days", cfg.SessionRetention.RetentionDaysOrDefault())
	}

	// Start stale session notifier (fires an operator-facing notification the first time an
	// ACTIVE session crosses the configured stale threshold — see StaleSessionNotifier doc
	// comment).
	if deps.ReviewQueuePoller != nil {
		staleNotifier := healthnotify.NewStaleSessionNotifier(deps.ReviewQueuePoller, deps.EventBus,
			healthnotify.Ports{DerivePriority: notify.DerivePriority})
		srv.goBackground(func() { staleNotifier.Start(serverCtx) })
		log.Info("Stale session notifier started",
			"threshold_minutes", cfg.StaleSession.ThresholdMinutesOrDefault(),
			"notify_enabled", cfg.StaleSession.NotifyEnabledOrDefault())
	}

	// Start stale creation sweeper (flips a Creating session whose persisted
	// creation-progress timestamp has exceeded the configured threshold to
	// Failed/Stale -- see StaleCreationSweeper doc comment, Epic 4.1).
	if deps.ReviewQueuePoller != nil && deps.Storage != nil {
		staleCreationSweeper := sessioncreate.NewStaleCreationSweeper(deps.ReviewQueuePoller, deps.Storage, deps.EventBus)
		srv.goBackground(func() { staleCreationSweeper.Start(serverCtx) })
		log.Info("Stale creation sweeper started",
			"threshold_minutes", cfg.CreationStale.ThresholdMinutesOrDefault())
	}

	// Start superseded-rework-round sweeper (archives a work/review session
	// once a newer round for the same backlog item exists -- see
	// SupersededSessionSweeper doc comment).
	if deps.Storage != nil && deps.SessionService != nil {
		supersededSessionSweeper := services.NewSupersededSessionSweeper(deps.Storage, deps.SessionService)
		srv.goBackground(func() { supersededSessionSweeper.Start(serverCtx) })
		log.Info("Superseded session sweeper started")
	}

	// Start memory pressure notifier (fires an operator-facing notification the first time
	// this process's own cgroup memory usage crosses its MemoryHigh ceiling — see
	// MemoryPressureNotifier doc comment). No-ops on non-Linux (telemetry.CgroupMemoryUsageRatio
	// always reports unavailable there).
	if deps.ReviewQueuePoller != nil {
		memNotifier := healthnotify.NewMemoryPressureNotifier(deps.ReviewQueuePoller, deps.EventBus,
			healthnotify.Ports{DerivePriority: notify.DerivePriority})
		srv.goBackground(func() { memNotifier.Start(serverCtx) })
		log.Info("Memory pressure notifier started")
	}
}

// WebDistFunc returns the web UI's static files. main passes web.GetDistFS: this package must not
// import server/web, or every web-only change rebuilds and retests it. nil serves no UI.
type WebDistFunc func() (fs.FS, error)

// registerStaticRoutes mounts routes that are always registered regardless of
// whether dependencies were successfully built (image upload, server-info, web UI).
func registerStaticRoutes(srv *Server, webDist WebDistFunc) {
	// Register file upload endpoint — saves clipboard files to a temp directory
	// so the terminal process can reference them by path (e.g. for Claude Code image paste).
	pasteDir := filepath.Join(os.TempDir(), "stapler-paste")
	fileHandler := uploads.NewFileUploadHandler(pasteDir)
	srv.mux.HandleFunc("/api/upload/file", fileHandler.HandleUpload)
	log.Info("Registered file upload handler at /api/upload/file", "dir", pasteDir)

	// Detect available programs once at startup so /api/server-info never runs
	// shell subprocesses on a live request (each detection spawns 5 shells).
	srv.availablePrograms = config.GetAvailablePrograms()

	// Register server-info endpoint for settings UI
	srv.registerServerInfoHandler()
	srv.registerUserThemesHandler()
	log.Info("Registered server-info handler at /api/server-info")

	// Serve web UI static files
	if webDist == nil {
		log.Warn("No web UI filesystem provided; not serving the web UI")
		return
	}
	distFS, err := webDist()
	if err != nil {
		log.Error("Failed to load web UI filesystem", "err", err)
	} else {
		staticHandler := middleware.StaticFileServer(distFS, "index.html")
		srv.mux.Handle("/", staticHandler)
		log.Info("Registered web UI static file server at /")
	}
}

// SetupTLS configures the server to use TLS with the provided tls.Config.
// Must be called before Start().
func (s *Server) SetupTLS(cfg *tls.Config) {
	s.tlsConfig = cfg
	s.httpServer.TLSConfig = cfg
	log.Info("TLS enabled", "addr", s.GetAddr())
}

// SetOwnerSessionValidator installs the sign-in session check behind owner-only actions.
// Unset, every owner-only action is refused.
func (s *Server) SetOwnerSessionValidator(valid func(token string) bool) {
	s.ownerSessions.Store(&valid)
}

func (s *Server) validOwnerSession(token string) bool {
	valid := s.ownerSessions.Load()
	return valid != nil && (*valid)(token)
}

// SetupAuth installs authentication middleware.  Must be called before Start().
// authMiddleware is a function that wraps an http.Handler; pass nil to disable.
// requiresAuth must be true only when the wrapper was built from a non-nil
// validator (middleware.AuthRequires); it feeds the request record's auth_mode.
func (s *Server) SetupAuth(authMiddleware func(http.Handler) http.Handler, requiresAuth bool) {
	s.authMiddleware = authMiddleware
	s.requiresAuth = requiresAuth
	if requiresAuth {
		s.requireSignedInPush()
	}
}

// RegisterConnectHandler registers a ConnectRPC service handler.
// This should be called before Start().
func (s *Server) RegisterConnectHandler(path string, handler http.Handler) {
	s.mux.Handle(path, handler)
	log.Info("Registered ConnectRPC handler", "path", path)
}

// RegisterHTTPHandler registers a standard HTTP handler.
// Useful for health checks, static files, etc.
func (s *Server) RegisterHTTPHandler(pattern string, handler http.Handler) {
	s.mux.Handle(pattern, handler)
	log.Info("Registered HTTP handler", "pattern", pattern)
}

// listenLoopbackAware binds addr for the HTTP server. When addr's host is
// "localhost", it binds both loopback address families (127.0.0.1 and ::1)
// explicitly instead of relying on net.Listen("tcp", "localhost:port"), which
// only ever binds whichever single address the resolver returns first. On
// dual-stack machines (macOS resolves "localhost" to both 127.0.0.1 and ::1)
// that gap means a browser WebSocket upgrade that resolves to the address we
// didn't bind gets ECONNREFUSED, even though plain HTTP requests succeed by
// falling back across addresses. Any other host is bound as before.
func listenLoopbackAware(addr string) (net.Listener, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host != "localhost" {
		return net.Listen("tcp", addr)
	}

	ln4, err := net.Listen("tcp4", "127.0.0.1:"+port)
	if err != nil {
		return nil, err
	}
	ln6, err := net.Listen("tcp6", "[::1]:"+port)
	if err != nil {
		log.Warn("IPv6 loopback listener unavailable, continuing on IPv4 only", "error", err)
		return ln4, nil
	}
	return &dualStackListener{ln4: ln4, ln6: ln6, accepted: make(chan acceptResult)}, nil
}

// acceptResult carries the outcome of one net.Listener.Accept call across a
// goroutine boundary.
type acceptResult struct {
	conn net.Conn
	err  error
}

// dualStackListener presents two underlying loopback listeners (IPv4 and
// IPv6) as a single net.Listener, so the http.Server can Serve() over both
// with one call.
type dualStackListener struct {
	ln4, ln6 net.Listener
	accepted chan acceptResult
	once     sync.Once
}

func (d *dualStackListener) relay(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		d.accepted <- acceptResult{conn: conn, err: err}
		if err != nil {
			return
		}
	}
}

func (d *dualStackListener) Accept() (net.Conn, error) {
	d.once.Do(func() {
		go d.relay(d.ln4)
		go d.relay(d.ln6)
	})
	res := <-d.accepted
	return res.conn, res.err
}

func (d *dualStackListener) Close() error {
	err4 := d.ln4.Close()
	err6 := d.ln6.Close()
	if err4 != nil {
		return err4
	}
	return err6
}

func (d *dualStackListener) Addr() net.Addr {
	return d.ln4.Addr()
}

// Start starts the HTTP server with middleware chain.
// This is a blocking call. Use Start() in a goroutine for concurrent operation.
func (s *Server) Start(ctx context.Context) error {
	// The server stays up without it. Meanwhile unpinned hooks defer to claude's own
	// prompt, and pinned ones (session_hook_pinning) refuse the call.
	s.hookIPC.startWithRetry(ctx, s.goBackground)

	// Register health check endpoint
	s.mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","service":"stapler-squad-web"}`)) //nolint:errcheck
	})
	s.registerActuatorRoutes()

	// Build middleware chain:
	// otelhttp -> logging -> CORS -> gzip -> [auth] -> mux
	localDispatcher := s.localDispatcherWith(guardedProcedures)
	s.setUnaryDispatcher(access.ListenerLocal, localDispatcher)
	handler := instrumentHTTP(wrapOuterMiddleware(localDispatcher, s.origins), "stapler-squad-http")
	s.httpServer.Handler = stampArrival(handler)

	scheme := "http"
	if s.tlsConfig != nil {
		scheme = "https"
	}

	errCh := make(chan error, 1)
	go func() {
		var err error
		if s.tlsConfig != nil {
			// TLS mode: cert/key are already in TLSConfig.Certificates; the
			// configured address is never rewritten, so it's safe to log now.
			log.Info("Starting server", "scheme", scheme, "addr", s.GetAddr())
			log.Info("Web UI", "url", scheme+"://"+s.GetAddr())
			log.Info("Health check", "url", scheme+"://"+s.GetAddr()+"/health")
			ln, lerr := net.Listen("tcp", s.GetAddr())
			if lerr != nil {
				errCh <- lerr
				return
			}
			markListenerUp()
			err = s.httpServer.ServeTLS(meterListener(listenerMain, ln), "", "")
		} else {
			ln, lerr := listenLoopbackAware(s.GetAddr())
			if lerr != nil {
				errCh <- lerr
				return
			}
			resolvedAddr := ln.Addr().String()
			s.addr.Store(&resolvedAddr)
			markListenerUp()
			// Log the real, OS-assigned address (never the pre-bind ":0"
			// request) now that the listener has actually bound.
			log.Info("Starting server", "scheme", scheme, "addr", resolvedAddr)
			log.Info("Web UI", "url", scheme+"://"+resolvedAddr)
			log.Info("Health check", "url", scheme+"://"+resolvedAddr+"/health")
			err = s.httpServer.Serve(meterListener(listenerMain, ln))
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		log.Info("Shutting down HTTP server...")
		return s.Shutdown()
	case err := <-errCh:
		return err
	}
}

// shutdownHooksTimeout bounds how long shutdown hooks (state persistence,
// pollers, etc.) may run before Shutdown proceeds to stop the HTTP server
// regardless. Prevents a stuck hook from causing a SIGKILL on restart/stop.
const shutdownHooksTimeout = 30 * time.Second

// defaultBackgroundTasksJoinTimeout bounds how long Shutdown waits for the
// background goroutines on backgroundTasksWG (wireDepsIntoServer's sweepers,
// pollers, watchers and subscribers, plus the fork-pressure logger, zombie
// watcher, and zombie reaper in session/tmux) to exit after being signaled via
// connCtxCancel, before proceeding regardless (backlog item
// 81e82fee-9528-4dc9-a513-1040b4dee2ec).
// zombie_detector.go's ScanZombies shells out to `ps` under its own 10s
// timeout, so this value is not generous headroom above that — a stuck `ps`
// call can consume the whole budget. Kept at 10s to match stopJoinTimeout's
// order of magnitude (session/ptydiscovery/pty_discovery.go) rather than guessing a larger
// number; revisit if the join-timeout warning fires in practice.
//
// This is the production default, set on Server.backgroundTasksJoinTimeout by
// newServerBase; tests override the field directly to avoid a real 10s wait.
const defaultBackgroundTasksJoinTimeout = 10 * time.Second

// Shutdown gracefully shuts down the HTTP server.
func (s *Server) Shutdown() error {
	// Deferred so the stats flush runs after httpServer.Shutdown returns, on its
	// error path too (an early return there must not skip it). Hooks and the
	// background join run before handlers stop, so a flush placed in either
	// would miss the last publishes.
	if s.finalStatsFlush != nil {
		defer s.finalStatsFlush()
	}
	// Return every pane the QoS hints boosted or demoted to Normal: tymuxd keeps hints until it
	// restarts, so a stopped squad must not leave one behind.
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		tymux.ResetPaneActivities(ctx)
	}()
	// Cancel the server's BaseContext first so active streaming connections
	// (ConnectRPC terminal streams) see a done context and close themselves,
	// preventing context deadline exceeded on the graceful shutdown below.
	if s.connCtxCancel != nil {
		s.connCtxCancel()
	}

	// Run registered hooks (e.g. capture pane paths, persist instance state) before
	// stopping the HTTP server so in-flight requests complete first. Bounded by an
	// overall deadline: a single slow/stuck hook must not be able to block process
	// exit past systemd's stop timeout, which would trigger a SIGKILL that skips
	// this cleanup entirely instead of just skipping whatever the slow hook was
	// doing (systemd's default TimeoutStopSec is ~90s but this app has many
	// sessions to persist under load, so give hooks a bounded but generous window).
	hooksDone := make(chan struct{})
	go func() {
		defer close(hooksDone)
		for _, hook := range s.shutdownHooks {
			hook()
		}
	}()
	select {
	case <-hooksDone:
	case <-time.After(shutdownHooksTimeout):
		log.Warn("[shutdown] shutdown hooks did not complete within deadline, proceeding anyway", "timeout", shutdownHooksTimeout)
	}

	// Join every goroutine registered on backgroundTasksWG (signaled above via
	// connCtxCancel) so Shutdown doesn't return
	// while they're still mid-tick (backlog item 81e82fee-9528-4dc9-a513-1040b4dee2ec).
	if !syncutil.WaitWithTimeout(&s.backgroundTasksWG, s.backgroundTasksJoinTimeout) {
		log.Warn("[shutdown] background tasks (sweepers, pollers, watchers, subscribers, tmux tickers) did not all exit within timeout", "timeout", s.backgroundTasksJoinTimeout)
	} else {
		// Writers have drained and stopped; close (and checkpoint) their databases once
		// in-flight RPC handlers are done too. Skipped on a join timeout, where a task
		// may still be writing; WAL replays on next open.
		defer func() {
			for _, closeFn := range s.closeAfterJoin {
				closeFn()
			}
		}()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := s.httpServer.Shutdown(ctx); err != nil {
		log.Error("HTTP server shutdown error", "err", err)
		return err
	}

	log.Info("HTTP server stopped gracefully")
	return nil
}

// GetAddr returns the server address.
func (s *Server) GetAddr() string {
	if p := s.addr.Load(); p != nil {
		return *p
	}
	return ""
}

// Mux returns the HTTP request multiplexer so callers can register additional
// routes before calling Start().
func (s *Server) Mux() *http.ServeMux {
	return s.mux
}

// SetHTTPSURL records the public HTTPS URL for this server (used by /api/server-info).
// Call this after remote access is configured in main.go.
func (s *Server) SetHTTPSURL(url string) {
	s.httpsURL.Store(&url)
}

// GetHTTPSURL returns the remote-access HTTPS origin, or "" if remote access
// is not enabled (yet).
func (s *Server) GetHTTPSURL() string {
	if p := s.httpsURL.Load(); p != nil {
		return *p
	}
	return ""
}

// SetHostnames merges hostnames into the previously published set and
// atomically publishes the result. It never shrinks the set — a hostname
// that drops out of a later detection cycle (e.g. a network interface goes
// away) stays visible, since a stale-but-reachable hostname is safer than a
// TLS SAN mismatch for a client that cached the old one. Order is
// deterministic: previously published entries first, then new entries in
// the order given.
func (s *Server) SetHostnames(hostnames []string) {
	var previous []string
	if p := s.hostnames.Load(); p != nil {
		previous = *p
	}

	seen := make(map[string]bool, len(previous)+len(hostnames))
	merged := make([]string, 0, len(previous)+len(hostnames))
	for _, h := range previous {
		if !seen[h] {
			seen[h] = true
			merged = append(merged, h)
		}
	}
	for _, h := range hostnames {
		if !seen[h] {
			seen[h] = true
			merged = append(merged, h)
		}
	}

	s.hostnames.Store(&merged)
}

// GetHostnames returns the currently published set of detected LAN
// hostnames, or nil if SetHostnames has never been called.
func (s *Server) GetHostnames() []string {
	p := s.hostnames.Load()
	if p == nil {
		return nil
	}
	return *p
}

// ReplaceVerifiedHostnames atomically replaces the verified hostname set. Unlike
// SetHostnames it is not add-only: the detector recomputes it from its
// ownership check every cycle. Empty names, IP literals and localhost are
// dropped (an IP literal is allowed by the verdict's own rule, not by
// membership), names are normalized, de-duplicated and sorted.
func (s *Server) ReplaceVerifiedHostnames(names []string) {
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, n := range names {
		h := middleware.NormalizeHost(n)
		if h == "" || h == "localhost" || net.ParseIP(h) != nil {
			continue
		}
		if _, dup := seen[h]; dup {
			continue
		}
		seen[h] = struct{}{}
		out = append(out, h)
	}
	sort.Strings(out)
	s.verifiedHostnames.Store(&out)
}

// GetVerifiedHostnames returns the verified hostname set, or nil before the
// first ReplaceVerifiedHostnames. The slice is immutable; do not modify it.
func (s *Server) GetVerifiedHostnames() []string {
	p := s.verifiedHostnames.Load()
	if p == nil {
		return nil
	}
	return *p
}

// LocalWriteVerdictConfig is the rebinding gate's live input set, read lazily so
// origins, the bound address and the verified hostnames published after
// construction are honored.
func (s *Server) LocalWriteVerdictConfig() middleware.VerdictConfig {
	return middleware.VerdictConfig{
		VerifiedHosts:  s.guardVerifiedHosts,
		ListenAddr:     s.GetAddr,
		AllowedOrigins: s.guardOrigins,
	}
}

// SetOrigins records the allowed CORS origins.
func (s *Server) SetOrigins(origins []string) {
	s.origins = origins
}

// GetOrigins returns the allowed CORS origins.
func (s *Server) GetOrigins() []string {
	return s.origins
}

// isE2EInstance reports whether this is the Playwright suite's server; it gates
// every test-only surface (debug seed handlers, the UI's e2e hooks).
func isE2EInstance() bool {
	return os.Getenv("STAPLER_SQUAD_INSTANCE") == "e2e-local"
}

// registerServerInfoHandler registers the /api/server-info endpoint which exposes
// the CA PEM file path and HTTPS URL for display in the settings UI.
func (s *Server) registerServerInfoHandler() {
	// Resolved once at registration time, not per-request: the running
	// executable's path never changes for the life of the process, so
	// there's no reason to repeat the os.Executable()/EvalSymlinks syscalls
	// on every /api/server-info hit.
	binaryPath, err := os.Executable()
	if err == nil {
		if resolved, evalErr := filepath.EvalSymlinks(binaryPath); evalErr == nil {
			binaryPath = resolved
		}
	} else {
		binaryPath = ""
	}

	s.mux.HandleFunc("/api/server-info", func(w http.ResponseWriter, r *http.Request) {
		type serverInfoResponse struct {
			CAPEMPath  string   `json:"ca_pem_path"`
			HTTPSURL   string   `json:"https_url"`
			TLSEnabled bool     `json:"tls_enabled"`
			Hostnames  []string `json:"hostnames"`
			Programs   []string `json:"programs"`
			// Version/Branch/Commit/Worktree let the settings UI show which
			// build is actually running — see pkg/buildinfo's doc comment for
			// why Branch/Commit/Worktree are only ever non-empty on a locally
			// built binary, not a GoReleaser release.
			Version  string `json:"version"`
			Branch   string `json:"branch,omitempty"`
			Commit   string `json:"commit,omitempty"`
			Worktree bool   `json:"worktree,omitempty"`
			// BinaryPath is the resolved, symlink-following path of the
			// running executable — lets a human confirm, from the UI, which
			// on-disk build this instance actually is (e.g. the repo's dev
			// build vs. a Homebrew install vs. a manual-builds/ scratch
			// binary — see docs/reference/state-isolation.md's multi-
			// instance layout for why more than one of these can be running
			// on the same machine at once).
			BinaryPath string `json:"binary_path,omitempty"`
			// E2EHooks lets the UI install its test-only triggers; absent in production.
			E2EHooks bool `json:"e2e_hooks,omitempty"`
		}

		configDir, err := config.GetConfigDir()
		var caPath string
		tlsEnabled := false
		if err == nil {
			caPath = filepath.Join(configDir, "tls-ca.pem")
			if _, statErr := os.Stat(caPath); statErr == nil {
				tlsEnabled = true
			}
		}

		info := serverInfoResponse{
			CAPEMPath:  caPath,
			HTTPSURL:   s.GetHTTPSURL(),
			TLSEnabled: tlsEnabled,
			Hostnames:  s.GetHostnames(),
			Programs:   s.availablePrograms,
			Version:    buildinfo.Version,
			Branch:     buildinfo.Branch,
			Commit:     buildinfo.Commit,
			Worktree:   buildinfo.Worktree == "true",
			BinaryPath: binaryPath,
			E2EHooks:   isE2EInstance(),
		}

		w.Header().Set("Content-Type", "application/json")
		if encErr := json.NewEncoder(w).Encode(info); encErr != nil {
			log.Error("server-info: encode error", "err", encErr)
		}
	})
}

// localExemptPaths skip the Host guard on :8543.
var localExemptPaths = []string{"/health"}

func (s *Server) hostGuardConfig() middleware.HostGuardConfig {
	return middleware.HostGuardConfig{
		AllowedOrigins: s.guardOrigins,
		AllowedHosts:   s.trustedProxyHostList,
		ExemptPaths:    localExemptPaths,
	}
}

// remoteChain is the :8444 chain. It never carries ProbeGuard: auth is the
// boundary there and its Host is a LAN/Tailscale name the guard would reject.
// A nil authMW leaves the chain open (existing posture, pinned by
// TestRemoteChain_should_LeaveNudgeReachable_When_AuthMiddlewareNil); main.go
// always passes middleware.Auth, so nil only occurs in tests.
func (s *Server) remoteChain(authMW func(http.Handler) http.Handler, requiresAuth bool) http.Handler {
	return wrapOuterMiddleware(s.remoteDispatcher(authMW, requiresAuth), s.origins)
}

// remoteDispatcher is remoteChain minus Logging/CORS/Compress (see localDispatcherWith).
func (s *Server) remoteDispatcher(authMW func(http.Handler) http.Handler, requiresAuth bool) http.Handler {
	inner := http.Handler(s)
	if authMW != nil {
		inner = authMW(inner)
	}
	return s.stampRequest(access.ListenerRemote, requiresAuth)(inner)
}

// setUnaryDispatcher publishes the listener's dispatcher for the unary WebSocket
// bridge; called from Start()/StartRemote() once the chain's inputs are final.
func (s *Server) setUnaryDispatcher(listener string, h http.Handler) {
	s.dispatchersMu.Lock()
	defer s.dispatchersMu.Unlock()
	next := make(map[string]http.Handler, len(s.dispatchers)+1)
	for k, v := range s.dispatchers {
		next[k] = v
	}
	next[listener] = h
	s.dispatchers = next
}

// unaryDispatcher returns the dispatcher for a listener, or nil when that
// listener has not started; the bridge treats nil as fail-closed.
func (s *Server) unaryDispatcher(listener string) http.Handler {
	s.dispatchersMu.RLock()
	defer s.dispatchersMu.RUnlock()
	return s.dispatchers[listener]
}

// stampRequest stamps the raw request record and the in-handler verdict's live
// inputs on the context for both chains.
func (s *Server) stampRequest(listener string, requiresAuth bool) func(http.Handler) http.Handler {
	record := access.WithRequestRecord(listener, requiresAuth)
	verdict := access.WithLocalWriteVerdictConfig(s.LocalWriteVerdictConfig())
	owner := middleware.WithOwnerSession(s.validOwnerSession)
	return func(next http.Handler) http.Handler { return record(verdict(owner(next))) }
}

// probeGuardConfig reads everything lazily: origins, hostnames and the bound
// address are all set or resolved after construction.
func (s *Server) probeGuardConfig() middleware.ProbeGuardConfig {
	return middleware.ProbeGuardConfig{
		LoopbackBound:  func() bool { return middleware.ListenAddrIsLoopback(s.GetAddr()) },
		AllowedOrigins: s.guardOrigins,
		AllowedHosts:   s.guardHosts,
	}
}

// StartRemote starts a second HTTPS server on remoteAddr, sharing the same
// route mux as the local server but protected by TLS and auth middleware.
// It binds eagerly (returns a bind error immediately if the port is in use),
// then runs the server in a background goroutine until ctx is cancelled.
func (s *Server) StartRemote(ctx context.Context, remoteAddr string, tlsCfg *tls.Config, authMW func(http.Handler) http.Handler, requiresAuth bool) error {
	if requiresAuth {
		s.requireSignedInPush()
	}
	remoteDispatcher := s.remoteDispatcher(authMW, requiresAuth)
	s.setUnaryDispatcher(access.ListenerRemote, remoteDispatcher)
	handler := instrumentHTTP(wrapOuterMiddleware(remoteDispatcher, s.origins), "stapler-squad-remote")

	remoteSrv := &http.Server{
		Addr:         remoteAddr,
		Handler:      stampArrival(handler),
		TLSConfig:    tlsCfg,
		ErrorLog:     serverErrorLog(listenerRemote),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 0,
		IdleTimeout:  60 * time.Second,
	}

	// Bind eagerly so the caller gets a port-in-use error immediately.
	ln, err := net.Listen("tcp", remoteAddr)
	if err != nil {
		return newRemoteBindError(remoteAddr, err)
	}
	log.Info("Remote HTTPS server listening", "addr", remoteAddr)

	go func() {
		// Shutdown when the main context is cancelled.
		go func() {
			<-ctx.Done()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if shutdownErr := remoteSrv.Shutdown(shutdownCtx); shutdownErr != nil {
				log.Error("Remote HTTPS server shutdown error", "err", shutdownErr)
			} else {
				log.Info("Remote HTTPS server stopped gracefully")
			}
		}()

		if serveErr := remoteSrv.ServeTLS(meterListener(listenerRemote, ln), "", ""); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			log.Error("Remote HTTPS server error", "err", serveErr)
		}
	}()

	return nil
}

// notificationDecisionListerAdapter adapts *notifications.NotificationHistoryStore.List
// to summaries.NotificationDecisionLister, which BuildDecisionsSnapshot
// (session/summaries/session_summary_snapshot.go) needs. session cannot import
// server/notifications directly (server/notifications -> server/events ->
// pkg/events -> session is a real import cycle — see summaries.DecisionRecord's doc
// comment), so this thin adapter lives here where both packages are already
// imported.
type notificationDecisionListerAdapter struct {
	store *notifications.NotificationHistoryStore
}

// ListDecisionRecords implements summaries.NotificationDecisionLister.
func (a *notificationDecisionListerAdapter) ListDecisionRecords(_ context.Context, sessionID string) ([]summaries.DecisionRecord, error) {
	records, _, err := a.store.List(notifications.ListOptions{
		SessionID: sessionID,
		Limit:     notifications.MaxNotifications, // unpaginated — need every record for this session
	})
	if err != nil {
		return nil, err
	}
	out := make([]summaries.DecisionRecord, len(records))
	for i, r := range records {
		out[i] = summaries.DecisionRecord{
			NotificationType: r.NotificationType,
			ApprovalDecision: r.Metadata["approval_decision"],
		}
	}
	return out, nil
}

// instanceDataLister is the narrow slice of *session.Storage that
// buildSessionExistenceLookup needs — defined here (the consuming package) rather
// than in session, per this repo's interface-pollution convention, so a fake with
// no real *session.Storage (and no ent-backed repository) can stand in for tests.
type instanceDataLister interface {
	ListInstanceData() ([]domain.InstanceData, error)
}

// pruneOrphanedMinUptime gates buildSessionExistenceLookup's returned func so a
// fresh server (before instance data has had a chance to load) never mistakes
// "haven't loaded yet" for "no sessions exist" and wipes legitimate
// session-scoped notification records.
const pruneOrphanedMinUptime = 5 * time.Minute

// buildSessionExistenceLookup builds the batch-fetch session-existence lookup wired
// onto NotificationHistoryStore.SetSessionExistenceLookup, consulted by the store's
// orphan-pruning sweep (enforceRetention → pruneOrphanedRecords).
//
// Return value contract (safety-critical — do not change without updating callers):
//   - nil: skip this prune pass entirely (either the uptime gate hasn't elapsed yet,
//     or ListInstanceData errored). This is the fail-closed, safe default.
//   - non-nil, possibly empty, map: authoritative — "these are all the sessions that
//     exist right now." An empty-but-non-nil map means zero live sessions, and tells
//     the pruning sweep it's safe to prune every session-scoped record.
//
// Conflating "haven't checked" (nil) with "checked, found nothing" (empty map) would
// cause the pruning sweep to delete every session-scoped notification record on a
// fresh start or after a transient ListInstanceData error — hence the explicit nil
// returns below rather than returning an empty map in those cases.
// forkPressureNotificationID is the stable notification-record ID used across a
// whole fork-pressure episode (fire, escalate, and clear), so repeated calls
// update one record in place instead of each becoming a new, separately-tracked
// notification. See server/notifications/store.go's Append, whose exact-ID-match
// branch now merges changed content into the existing record instead of
// silently no-op'ing (backlog item cfda07b7-73fb-42e1-a21b-7fdf8a052a14).
const forkPressureNotificationID = "fork-pressure-status"

// publishForkPressureNotification keeps fork-pressure alerts out of the e2e server's UI: the suite's own load
// raises them over whatever spec is running, where the toast covers controls and the banner resizes terminals.
func publishForkPressureNotification(publish func(*events.Event), getenv func(string) string, event *events.Event) {
	if getenv("STAPLER_SQUAD_INSTANCE") != "e2e-local" {
		publish(event)
	}
}

// buildForkPressureNotification builds the event and body for a fork-pressure alert or its clear. It is always
// urgent-but-not-important, so it never pushes: the pressure resolves once ForceReconcile stops dead sessions.
//
// NotificationType is intentionally held constant (WARNING) across every level,
// including the clear -- not swapped to ERROR at Critical as before -- so the
// store's (SessionID, NotificationType) dedup key keeps matching the same
// record through an escalation instead of a level change spawning a second
// one. Severity is instead conveyed via the title and the "fork_pressure_level"
// metadata key, which the frontend status banner reads.
func buildForkPressureNotification(level tmux.ForkPressureLevel, stats tmux.ForkPressureStats) (*events.Event, string) {
	title := fmt.Sprintf("Fork Pressure: %s", level)
	body := fmt.Sprintf(
		"Subprocess failures: %d/%ds | Spawns: %d/%ds | Zombies: %d | Level: %s",
		stats.FailuresInWindow, int(stats.WindowDuration.Seconds()),
		stats.SpawnsInWindow, int(stats.WindowDuration.Seconds()),
		stats.ZombiesInWindow, level,
	)
	if level == tmux.ForkPressureOK {
		title = "Fork Pressure: cleared"
		body = "Fork pressure has returned to normal."
	}
	event := events.NewNotificationEvent(
		"fork-pressure",
		"System",
		forkPressureNotificationID,
		int32(sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING),
		int32(sessionv1.NotificationPriority_NOTIFICATION_PRIORITY_MEDIUM), // urgent, important = true, false
		title,
		body,
		map[string]string{"fork_pressure_level": level.String()},
	)
	return event, body
}

// buildTmuxServerRecoveredNotification builds the event for a tmux-server-recovered
// toast. Extracted from SetServerRecoveryCallback's closure so it's unit-testable
// without spinning up the whole server. Neither urgent nor important — the recovery
// already happened and sessions resume automatically with no operator action needed.
func buildTmuxServerRecoveredNotification() *events.Event {
	return events.NewNotificationEvent(
		"tmux-server",
		"System",
		uuid.New().String(),
		int32(sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING),
		int32(sessionv1.NotificationPriority_NOTIFICATION_PRIORITY_LOW), // urgent, important = false, false
		"Tmux Server Recovered",
		"Connection to the tmux server has been restored. Sessions will resume automatically.",
		nil,
	)
}

// wireGuidanceCreatedNotifier tells the owner about every new question an agent
// or the platform raises: web and push through the bus, plus Slack.
func wireGuidanceCreatedNotifier(deps *ServerDependencies, dashboardBaseURL func() string) {
	if deps.Storage == nil || deps.EventBus == nil {
		return
	}
	deps.Storage.SetGuidanceCreatedHook(notify.NewGuidanceCreatedNotifier(deps.EventBus, deps.SlackNotifier, config.LoadConfig, dashboardBaseURL))
}

func buildSessionExistenceLookup(storage instanceDataLister, startedAt time.Time) func() map[string]struct{} {
	return func() map[string]struct{} {
		if time.Since(startedAt) < pruneOrphanedMinUptime {
			return nil
		}
		all, err := storage.ListInstanceData()
		if err != nil {
			log.Warn("SetSessionExistenceLookup: ListInstanceData failed; skipping this prune pass", "err", err)
			return nil
		}
		ids := make(map[string]struct{}, len(all)*2)
		for i := range all {
			ids[all[i].GetStableID()] = struct{}{}
			if all[i].Title != "" {
				ids[all[i].Title] = struct{}{}
			}
		}
		return ids
	}
}

// ConnectOptions returns standard ConnectRPC options with OpenTelemetry instrumentation
// and optional SQLite error recording.  Pass a non-nil registry to persist RPC errors.
func ConnectOptions(registry interceptors.ErrorRecorder) []connect.HandlerOption {
	otelInterceptor, err := otelconnect.NewInterceptor(
		otelconnect.WithTrustRemote(),
	)
	if err != nil {
		log.Warn("Failed to create otelconnect interceptor", "err", err)
		return []connect.HandlerOption{}
	}

	return []connect.HandlerOption{
		connect.WithInterceptors(
			interceptors.NewErrorRecorderInterceptor(registry),
			otelInterceptor,
			interceptors.NewClientGoneInterceptor(),
			interceptors.NewDBQueryCountInterceptor(),
			interceptors.NewRequestFlowInterceptor(),
		),
	}
}

// liveSessionStopper kills the pane of the in-memory instance with this title and workflow
// and marks it archived so it cannot be revived or write Active back over the archived row.
// An instance with output newer than staleBefore is left alone (the DB timestamp can lag).
// No matching in-memory instance means nothing to stop.
func liveSessionStopper(poller *session.ReviewQueuePoller) workflows.LiveSessionStopper {
	return func(title, workflowID string, staleBefore time.Time) error {
		if poller == nil {
			return nil
		}
		return stopStuckInstance(poller.GetInstances(), title, workflowID, staleBefore)
	}
}

func stopStuckInstance(insts []*instance.Instance, title, workflowID string, staleBefore time.Time) error {
	for _, inst := range insts {
		if snap := inst.Snapshot(); snap.Title != title || snap.WorkflowID != workflowID || inst.IsArchived() {
			continue
		}
		if t := inst.LastMeaningfulOutputTime(); t.After(staleBefore) {
			return workflows.ErrSessionStillActive
		}
		if err := inst.KillSessionAs(domain.ExitReasonIdleStop); err != nil {
			return err
		}
		inst.SetArchivedAtIfNilAndStop(time.Now()) // also flips in-memory Status so a later save cannot write Active over the Stopped row
		return nil
	}
	return nil
}
