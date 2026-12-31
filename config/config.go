package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/tstapler/stapler-squad/config/workspacepath"
	"github.com/tstapler/stapler-squad/log"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// NewConfigWithExecutor creates a Config with an explicit command executor.
// Pass nil to use the default timeout executor.
func NewConfigWithExecutor(exec CommandExecutor) *Config {
	if exec == nil {
		if IsTestMode() {
			exec = &lookPathOnlyExecutor{}
		} else {
			exec = newTimeoutCommandExecutor(5 * time.Second)
		}
	}
	return &Config{executor: exec, UnfinishedCaches: DefaultUnfinishedCaches()}
}

// NewConfig creates a Config with the default timeout executor.
func NewConfig() *Config {
	return NewConfigWithExecutor(nil)
}

const (
	ConfigFileName = "config.json"
	defaultProgram = "proxy-claude"
)

// isWithinStateDir reports whether workDir is baseDir itself or a descendant of it.
// A cwd inside stapler-squad's own state directory (e.g. a session worktree under
// ~/.stapler-squad/workspaces/.../worktrees/...) hashes to a workspace distinct from
// the one normally used from the project/home directory.
func isWithinStateDir(workDir, baseDir string) bool {
	return workspacepath.IsWithinStateDir(workDir, baseDir)
}

// IsTestMode detects if the application is running in test/benchmark mode
func IsTestMode() bool {
	return workspacepath.IsTestMode()
}

// IsNamedInstance reports whether this process is running as an explicitly
// named, non-default instance (STAPLER_SQUAD_INSTANCE set to anything other
// than "" or "shared" — see GetConfigDirForDir's priority hierarchy above).
// A named instance gets its own isolated DB/config directory but does NOT get
// its own tmux socket — it shares the default tmux server with every other
// instance on the machine, including the real production one. IsTestMode()
// alone doesn't catch this: this repo's own E2E harness (tests/e2e, per
// CLAUDE.md: "STAPLER_SQUAD_INSTANCE=e2e-local ./stapler-squad
// --tmux-keep-server") runs the real production binary, not a `go test`
// binary, so IsTestMode() returns false for it even though it has exactly the
// same "small, isolated instance list vs. the shared tmux socket" hazard a
// `go test` binary does. Confirmed live: an e2e-local run's orphan sweep
// killed 5 unrelated production tmux sessions it had never heard of,
// including the interactive session this very fix was written in.
func IsNamedInstance() bool {
	instanceID := os.Getenv("STAPLER_SQUAD_INSTANCE")
	return instanceID != "" && instanceID != "shared"
}

// IsIsolatedInstance reports whether this process's config/DB state is
// isolated from the shared default (~/.stapler-squad) directory by ANY known
// mechanism: a `go test` binary (IsTestMode), an explicit named instance
// (IsNamedInstance), or a STAPLER_SQUAD_TEST_DIR override (GetConfigDirForDir
// priority 1 — used by --test-mode harnesses like tests/demo/helpers.go's
// StartDemoServer). Isolated DB state does NOT imply an isolated tmux socket
// under any of these mechanisms — see IsNamedInstance's doc comment for the
// confirmed incident that motivated this check. Call sites that could
// otherwise touch shared, non-isolated resources (like the default tmux
// socket in ReconcileOrphanedTmuxSessions) must skip when this is true.
// STAPLER_SQUAD_TEST_DIR was the still-missing case: a demo/test-mode harness
// process gets a fully isolated DB via GetConfigDirForDir but, before this
// check existed, its startup orphan sweep still targeted the shared default
// tmux socket — killing every real production session it didn't recognize.
func IsIsolatedInstance() bool {
	return IsTestMode() || IsNamedInstance() || os.Getenv("STAPLER_SQUAD_TEST_DIR") != ""
}

// GetConfigDir returns the path to the application's configuration directory
// with hierarchical isolation for safe multi-instance and test execution.
//
// Priority hierarchy:
//  1. Test directory override via STAPLER_SQUAD_TEST_DIR (for --test-mode flag)
//  2. Explicit instance ID via STAPLER_SQUAD_INSTANCE environment variable
//  3. Test mode auto-detection (automatic isolation for tests/benchmarks)
//  4. Preferred workspace from preference file (explicit switch via SwitchDatabase RPC)
//  5. Per-directory workspace isolation, opt-in via STAPLER_SQUAD_WORKSPACE_MODE=true
//  6. Global shared state (default)
func GetConfigDir() (string, error) {
	return GetConfigDirForDir("")
}

// pruneStaleTestDirsOnce bounds workspacepath.PruneStaleTestDirs to a single
// run per process. Without it, every LoadConfig() call in test mode (i.e.
// every tmux subprocess spawn, ~every 2s via SessionDriver polling) re-scans
// and potentially os.RemoveAll's the entire shared ~/.stapler-squad/test/
// dir — a scan with no cancellation point, so it can stall a tight polling
// loop. See docs/bugs/fixed/BUG-099-*.md.
//
// Assumes one fixed testBaseDir per process (true for go test binaries
// today); a second distinct testBaseDir seen later in the same process
// won't get pruned.
var pruneStaleTestDirsOnce sync.Once //nolint:gochecknoglobals

// GetConfigDirForDir returns the path to the application's configuration directory
// using the provided directory for workspace-based isolation.
func GetConfigDirForDir(dir string) (string, error) {
	// Priority 1: Test directory override (from --test-mode flag)
	if testDir := os.Getenv("STAPLER_SQUAD_TEST_DIR"); testDir != "" {
		// Create the test directory if it doesn't exist
		if err := os.MkdirAll(testDir, 0750); err != nil {
			return "", fmt.Errorf("failed to create test directory: %w", err)
		}
		return testDir, nil
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to get config home directory: %w", err)
	}

	baseDir := filepath.Join(homeDir, ".stapler-squad")

	// One-time migration: if ~/.stapler-squad doesn't exist but ~/.claude-squad does, migrate automatically
	if _, err := os.Stat(baseDir); os.IsNotExist(err) {
		legacyDir := filepath.Join(homeDir, ".claude-squad")
		if _, legacyErr := os.Stat(legacyDir); legacyErr == nil {
			if migrateErr := os.Rename(legacyDir, baseDir); migrateErr == nil {
				log.Info("migrated data directory", "from", legacyDir, "to", baseDir)
			}
		}
	}

	// Priority 2: Explicit instance ID (tests, named instances, backward compat)
	if instanceID := os.Getenv("STAPLER_SQUAD_INSTANCE"); instanceID != "" {
		// Special value "shared" maintains backward compatibility
		if instanceID == "shared" {
			return baseDir, nil
		}
		return filepath.Join(baseDir, "instances", instanceID), nil
	}

	// Priority 3: Test mode auto-detection (automatic isolation)
	// Must be checked before the preferred workspace file so that a workspace
	// preference set by a production instance cannot leak into test runs.
	if IsTestMode() {
		// Each test/benchmark process gets its own isolated state
		testBaseDir := filepath.Join(baseDir, "test")
		pruneStaleTestDirsOnce.Do(func() { workspacepath.PruneStaleTestDirs(testBaseDir) })
		pid := os.Getpid()
		return filepath.Join(testBaseDir, fmt.Sprintf("test-%d", pid)), nil
	}

	return resolveDefaultConfigDir(dir, baseDir)
}

// resolveDefaultConfigDir implements Priority 4-6 of GetConfigDirForDir: preferred
// workspace file, opt-in per-directory workspace isolation, then shared state.
// Split out from GetConfigDirForDir so it can be tested directly — Priority 3
// (test mode auto-detection) is always true inside a `go test` binary, which
// would otherwise make this logic unreachable in tests.
func resolveDefaultConfigDir(dir, baseDir string) (string, error) {
	result := workspacepath.ResolveDefaultDir(dir, baseDir)
	if result.WithinStateDir {
		// Running with a cwd inside stapler-squad's own state directory (e.g. a
		// session worktree) hashes to a workspace distinct from the one the user
		// normally works from, silently landing on an empty database that looks
		// like all sessions vanished. Almost always means the binary was started
		// manually from within a worktree instead of via the installed service.
		log.Warn("cwd is inside stapler-squad state directory; this process will use a different workspace than usual and may appear to have no sessions",
			"cwd", result.WorkDir, "state_dir", baseDir)
	}
	if result.GetwdErr != nil {
		// If we can't get working directory, fall through to shared state
		log.Warn("failed to get working directory for workspace isolation", "err", result.GetwdErr)
	}
	return result.Dir, nil
}

// UnfinishedCaches are the rollback-unit flags of the unfinished-work scanner
// (project_plans/unfinished-scanner-dsa-perf ADR-008). Each unit can be turned
// off in config.json without a deploy; dependents are normalized by
// unfinished.EffectiveFlags.
type UnfinishedCaches struct {
	// SharedCommitState enables the per-repository shared commit state (graph,
	// reach, ahead/behind memos, shared HEAD tree maps).
	SharedCommitState bool `json:"shared_commit_state"`
	// DiffCounter enables the Myers diff counter and per-file diff memo.
	DiffCounter bool `json:"diff_counter"`
	// ScanSkip enables scan skipping (ref snapshot, scan signature, index cache,
	// untracked pruning, single stat pass).
	ScanSkip bool `json:"scan_skip"`
	// WatchWorktreeGitdirs enables Tier A linked-worktree gitdir watching.
	WatchWorktreeGitdirs bool `json:"watch_worktree_gitdirs"`
}

// DefaultUnfinishedCaches returns the shipped rollback-unit defaults. A unit is
// on here only after its own manual A/B passed (baseline.md "S2 A/B"); its
// config.json key stays the off-switch, and LoadConfigFromPath seeds this value
// before unmarshalling so an absent key keeps the default.
func DefaultUnfinishedCaches() UnfinishedCaches {
	return UnfinishedCaches{SharedCommitState: true, DiffCounter: true, ScanSkip: true, WatchWorktreeGitdirs: true}
}

// Config represents the application configuration
type Config struct {
	// executor is the command executor used for shell command discovery.
	// Set via NewConfigWithExecutor; defaults to a 5-second timeout executor.
	executor CommandExecutor
	// lazyMu guards the generate-on-first-use fields below (MachineEncryptionKey,
	// ClaimantHostID) against concurrent first-callers racing to generate and
	// persist their own value — see GetOrCreateEncryptionKey/GetOrCreateClaimantHostID.
	lazyMu sync.Mutex
	// inUpdate marks a config handed out by BeginUpdate: its holder owns the per-path update
	// lock, so the generate-on-first-use helpers must not persist through UpdateConfig (that
	// would wait on the lock the caller holds) and leave the save to Commit.
	inUpdate bool
	// slackWebhookURLOverride holds the SLACK_WEBHOOK_URL env var value, if
	// set at load time. Never persisted to config.json — see ADR-001. Not
	// serialized since the field is unexported; read via SlackWebhookURLOverride().
	slackWebhookURLOverride string
	// slackSigningSecretOverride holds the SLACK_SIGNING_SECRET env var value,
	// if set at load time. Never persisted to config.json — see ADR-001. Not
	// serialized since the field is unexported; read via SlackSigningSecretOverride().
	slackSigningSecretOverride string
	// ListenAddress is the address the HTTP server listens on.
	// Must be loopback (localhost, 127.0.0.1, ::1); startup rejects anything else.
	// Default: "localhost:8543". Remote access uses the separate HTTPS listener.
	ListenAddress string `json:"listen_address"`
	// GitBackendCohorts maps a git backend cohort name (refs, diffstatus, localwrite,
	// network, worktree) to a mode (cli, gogit, shadow). Raw on purpose: validation and
	// defaulting happen in session/gitwiring.ParseCohortMap. Absent key means cli.
	GitBackendCohorts GitBackendCohortsConfig `json:"git_backend_cohorts,omitempty"`
	// PasskeyRPID is the WebAuthn Relying Party ID (effective domain, no scheme/port).
	// Example: "192.168.1.42" or "myhost.local". Must match the hostname clients use.
	// Required when remote access is enabled.
	PasskeyRPID string `json:"passkey_rp_id"`
	// PasskeyEnabled controls whether passkey authentication is enforced.
	// Automatically set to true when non-localhost listen address is used.
	PasskeyEnabled bool `json:"passkey_enabled"`
	// RequireLocalAuth makes the :8543 listener demand credentials (a passkey
	// session cookie or the local API token) instead of trusting loopback
	// RemoteAddr. Off by default: a same-box reverse proxy or other local
	// process otherwise reaches every route. Non-browser clients read the token
	// from <config dir>/auth/local-api-token.
	RequireLocalAuth bool `json:"require_local_auth,omitempty"`
	// DefaultProgram is the default program to run in new instances
	DefaultProgram string `json:"default_program"`
	// AutoYes is a flag to automatically accept all prompts.
	AutoYes bool `json:"auto_yes"`
	// DaemonPollInterval is the interval (ms) at which the daemon polls sessions for autoyes mode.
	DaemonPollInterval int `json:"daemon_poll_interval"`
	// BranchPrefix is the prefix used for git branches created by the application.
	BranchPrefix string `json:"branch_prefix"`
	// HeadlessTriageMaxTurns / HeadlessTriageMaxSubagents cap one sdd-mode headless
	// triage call's assistant turns / subagent launches (ADR-029). 0 = use the
	// default; negative = no limit. Read via the *OrDefault accessors.
	HeadlessTriageMaxTurns     int `json:"headless_triage_max_turns,omitempty"`
	HeadlessTriageMaxSubagents int `json:"headless_triage_max_subagents,omitempty"`
	// DetectNewSessions is a flag to enable detection of new sessions from other windows
	DetectNewSessions bool `json:"detect_new_sessions"`
	// SessionDetectionInterval is the interval (ms) at which the daemon checks for new sessions
	SessionDetectionInterval int `json:"session_detection_interval"`
	// StateRefreshInterval is the interval (ms) at which the state is refreshed from disk
	StateRefreshInterval int `json:"state_refresh_interval"`
	// LogsEnabled is a flag to enable logging to files
	LogsEnabled bool `json:"logs_enabled"`
	// LogsDir is the directory where logs are stored (defaults to ~/.stapler-squad/logs)
	LogsDir string `json:"logs_dir"`
	// LogMaxSize is the maximum size of a log file in megabytes before it gets rotated
	LogMaxSize int `json:"log_max_size"`
	// LogMaxFiles is the maximum number of rotated log files to keep (not including the current log file)
	LogMaxFiles int `json:"log_max_files"`
	// LogMaxAge is the maximum number of days to keep rotated log files
	LogMaxAge int `json:"log_max_age"`
	// LogCompress is a flag to enable compression of rotated log files
	LogCompress bool `json:"log_compress"`
	// UseSessionLogs is a flag to enable per-session log files
	UseSessionLogs bool `json:"use_session_logs"`
	// TmuxSessionPrefix allows customizing the tmux session prefix for process isolation
	TmuxSessionPrefix string `json:"tmux_session_prefix"`
	// PerformBackgroundHealthChecks enables non-blocking health checks for session maintenance
	PerformBackgroundHealthChecks bool `json:"perform_background_health_checks"`
	// KeyCategories defines custom category mappings for key bindings in help system
	KeyCategories map[string]string `json:"key_categories"`
	// VCSPreference controls which version control system to prefer when both are available
	// Options: "auto" (prefer JJ if available), "jj" (always use JJ), "git" (always use Git)
	VCSPreference string `json:"vcs_preference"`
	// AvailablePrograms is a list of detected CLI programs
	AvailablePrograms []string `json:"available_programs"`
	// ConfigVersion tracks the schema version for future migrations (1 = session_defaults added)
	ConfigVersion int `json:"config_version,omitempty"`
	// SessionDefaults holds named profiles, directory rules, and global defaults for new sessions.
	SessionDefaults SessionDefaults `json:"session_defaults,omitempty"`
	// Notifications holds the user's notification delivery preferences.
	Notifications NotificationPrefs `json:"notifications,omitempty"`
	// Remotes is a named list of SSH-reachable remote hosts sessions can be
	// created against (ssh-remote-workspaces feature). Holds connection
	// coordinates only — no SSH key material; see RemoteConfig's doc
	// comment. Looked up by name via RemoteByName.
	Remotes []RemoteConfig `json:"remotes,omitempty"`
	// OneOffBaseDir is the base directory where one-off session directories are created.
	// Default: "~/oneoff". Tilde is expanded at runtime. Created automatically on first use.
	OneOffBaseDir string `json:"one_off_base_dir,omitempty"`
	// PyroscopeServerAddress is the Pyroscope server URL for continuous profiling.
	// Empty string (the default) disables continuous profiling.
	// Example: "http://localhost:4040"
	PyroscopeServerAddress string `json:"pyroscope_server_address,omitempty"`
	// UnfinishedCaches holds the rollback-unit flags for the unfinished-work
	// scanner's shared caches. Read once at startup (restart-only); defaults come
	// from DefaultUnfinishedCaches. See session/unfinished/flags.go for dependencies.
	UnfinishedCaches UnfinishedCaches `json:"unfinished_caches"`
	// NewProjectBaseDir is the base directory where new project directories are created.
	// Default: "~/Projects". Tilde is expanded at runtime. Created on first use.
	// Zero-value (empty string) is backwards-compatible — existing configs load without change.
	NewProjectBaseDir string `json:"new_project_base_dir,omitempty"`
	// MachineEncryptionKey is a base64-encoded 32-byte AES-256-GCM key for local data encryption.
	// Generated on first run and persisted here. Used to encrypt sensitive token data in ItemSource configs.
	MachineEncryptionKey string `json:"machine_encryption_key,omitempty"`
	// ClaimantHostID is a randomly generated identifier for THIS physical process/config
	// directory, generated on first use and persisted here. Recorded on backlog ItemSession
	// rows to show which host/process claimed or attached a session (see
	// GetOrCreateClaimantHostID). Stable across restarts of this same process/config dir;
	// distinct across different hosts and across different STAPLER_SQUAD_INSTANCE-namespaced
	// config dirs on the same machine, since each gets its own config.json. Unrelated to
	// STAPLER_SQUAD_INSTANCE (which only namespaces config/state directories on a single
	// machine) and unrelated to session/contexts.go's CloudContext.InstanceID (a cloud
	// provider's instance identifier, not populated for local/dev sessions).
	ClaimantHostID string `json:"claimant_host_id,omitempty"`
	// MaxAutoReworkIterations caps how many automated work sessions the backlog auto-reopen
	// loop will spawn for a single item before leaving it for manual review. 0 = use the
	// default (DefaultMaxAutoReworkIterations). Individual items can also override this via
	// BacklogItemData.ReworkCapOverride (0 = unlimited for that item, >0 = that item's own
	// cap) — see effectiveReworkCap in server/services/backlog_service_triage.go.
	MaxAutoReworkIterations int `json:"max_auto_rework_iterations,omitempty"`
	// TriageSplitMaxLines / TriageSplitMaxFiles are the per-item diff budget TriggerTriage
	// enforces: an item whose estimated scope exceeds either is split into sibling items
	// instead of triaged (see backlogsvc.splitOversizedItem). nil = default (300 lines, 8
	// files); a set value must be > 0 (ValidateTriageSplit), else load resets it to nil.
	TriageSplitMaxLines *int `json:"triage_split_max_lines,omitempty"`
	TriageSplitMaxFiles *int `json:"triage_split_max_files,omitempty"`
	// IntegrationAttributionThreshold is the minimum file-overlap confidence (0-1] for attributing an
	// epic integration failure to one sibling; below it the failure escalates. 0 = default (0.6).
	IntegrationAttributionThreshold float64 `json:"integration_attribution_threshold,omitempty"`
	// AutonomousMaxTurns caps how many turns a single AutonomousDriver run gets before
	// stopping without a DONE signal (session/autonomous/autonomous_driver.go). 0 = use the default
	// (30); values above autonomousMaxTurnsHardCeiling are clamped to it. Unlike
	// MaxAutoReworkIterations (caps respawned sessions), this caps turns within one session.
	AutonomousMaxTurns int `json:"autonomous_max_turns,omitempty"`
	// DiagnoseNudgeMaxAttempts caps how many times the Diagnose & Nudge feature
	// (BacklogStuckState.DiagnoseNudgeCount) will nudge the same stuck item before
	// further automatic nudging stops and the dispatched agent's action space is
	// narrowed to file-a-bug/post-a-note only. 0 = use the default (3); values
	// above diagnoseNudgeMaxAttemptsHardCeiling are clamped to it.
	DiagnoseNudgeMaxAttempts int `json:"diagnose_nudge_max_attempts,omitempty"`
	// NoopDispatchThreshold is how many consecutive work sessions on one PASS-verdict
	// item may end with no new commits before it is flagged repeated_noop_dispatch and
	// further dispatch is blocked. 0 = use the default (3).
	NoopDispatchThreshold int `json:"noop_dispatch_threshold,omitempty"`
	// HeadlessTriageMaxCostUSD aborts a headless triage call whose estimated spend
	// exceeds this many USD, independent of elapsed time. 0 = use the default ($25);
	// negative disables the ceiling.
	HeadlessTriageMaxCostUSD float64 `json:"headless_triage_max_cost_usd,omitempty"`
	// MaxConcurrentTriage caps simultaneous headless triage calls; extra runs queue.
	// 0 = default (8), clamped to [1, MaxConcurrentTriageCeiling].
	MaxConcurrentTriage int `json:"max_concurrent_triage,omitempty"`

	// WakeLimits overrides the defaults of the plan's "Wake limits" table for
	// agent wake triggers; zero values keep the defaults and every value is
	// clamped to the ceilings compiled into server/wakes.
	WakeLimits WakeLimitsConfig `json:"wake_limits,omitempty"`
	// InboxPRWatch configures the PR-watch inbox consumer (flag "inbox_pr_watch");
	// resolve with InboxPRWatchSettings.
	InboxPRWatch InboxPRWatchConfig `json:"inbox_pr_watch,omitempty"`
	// HeadlessTriageModel is the model for triage when the item's pipeline mode does
	// not pin one: a concrete ID or "family:<alias>". "" = family:sonnet; "none" = account default.
	HeadlessTriageModel string `json:"headless_triage_model,omitempty"`
	// MaxConcurrentBacklogWorkItems caps how many distinct backlog items may be
	// "in_progress" at the same time. 0 = use the default (2). Values above
	// maxConcurrentBacklogWorkItemsHardCeiling are clamped to the ceiling.
	MaxConcurrentBacklogWorkItems int `json:"max_concurrent_backlog_work_items,omitempty"`
	// BacklogCircuitBreaker tunes the triage/dequeue failure breaker; zero values keep
	// the defaults documented on BacklogCircuitBreakerConfig.
	BacklogCircuitBreaker BacklogCircuitBreakerConfig `json:"backlog_circuit_breaker,omitempty"`
	// AutoSpawnReadyItems controls whether "ready" backlog items (post-triage, plan
	// approved or SkipPlanning) automatically claim a free WIP slot and spawn a work
	// session — in priority order (P1 first) — the moment one is free, without a
	// human clicking "Spawn Session". A *bool, not bool: the zero value of bool
	// can't represent "unset" the way 0 does for the int settings above, and this
	// setting's default is true (unlike SkipReviewGate/AutoCreatePR's per-item
	// false-by-default opt-ins), so nil must mean "use the default", not "disabled".
	// Pass explicit false to require manual spawning instead.
	AutoSpawnReadyItems *bool `json:"auto_spawn_ready_items,omitempty"`

	// AnalyticsMaxRows is the maximum number of analytics events to retain in the database.
	// When exceeded, the oldest rows are deleted. 0 means no row-count limit.
	// Default: 100_000.
	AnalyticsMaxRows int `json:"analytics_max_rows,omitempty"`
	// AnalyticsMaxAgeDays is the maximum age in days of analytics events to retain.
	// Events older than this are deleted. 0 means no age limit.
	// Default: 90.
	AnalyticsMaxAgeDays int `json:"analytics_max_age_days,omitempty"`
	// BrowserPassthrough configures the per-session Xvfb + x11vnc virtual display feature.
	BrowserPassthrough BrowserPassthroughConfig `json:"browser_passthrough,omitempty"`
	// FeatureFlags stores the enabled/disabled state of named runtime feature flags.
	// Keys are machine names (e.g. "backlog"); values are booleans.
	// Absent key == disabled (false is the safe default for all flags).
	FeatureFlags map[string]bool `json:"feature_flags,omitempty"`
	// TCCEnrichmentConsent records app consent by opaque protected-root ID, not OS grants.
	TCCEnrichmentConsent map[string]bool `json:"tcc_enrichment_consent,omitempty"`
	// TCCEnrichmentDenied records roots whose probe hit EPERM, until the user re-checks.
	TCCEnrichmentDenied map[string]bool `json:"tcc_enrichment_denied,omitempty"`
	// FeatureFlagScopes holds per-scope overrides of a scopable flag, keyed by
	// flag name then scope ("kind:review"). A scope key is explicit when present;
	// deleting it returns the scope to the flag's global value. Today only
	// hidden_session_gate is scopable (see FeatureFlagService).
	FeatureFlagScopes map[string]map[string]bool `json:"feature_flag_scopes,omitempty"`
	// LLMBackends selects which backend serves headless (non-interactive) LLM
	// calls: a global default plus per-feature overrides. Edited live through the
	// LLM backend settings RPC; no environment variables.
	LLMBackends LLMBackendsConfig `json:"llm_backends,omitempty"`
	// Hibernation holds configuration for the session hibernation feature.
	Hibernation HibernationConfig `json:"hibernation,omitempty"`
	// Capacity holds configuration for the provider capacity monitoring and transition feature.
	Capacity CapacityConfig `json:"capacity,omitempty"`
	// ContextHealth holds the thresholds for the per-session ContextHealth signal.
	ContextHealth ContextHealthConfig `json:"context_health,omitempty"`
	// HandoffSummary holds configuration for the restart-with-handoff-summary feature.
	HandoffSummary HandoffSummaryConfig `json:"handoff_summary,omitempty"`
	// Quota holds configuration for the account-wide session-quota gate that
	// pauses/resumes backlog automation based on inferred quota headroom.
	Quota QuotaConfig `json:"quota,omitempty"`
	// QuotaConfiguredAt is stamped when the quota settings page (UpdateQuotaConfig)
	// saves. LoadConfig persists defaults into Quota, so the stored object alone
	// cannot tell "never configured" from "configured with default values".
	QuotaConfiguredAt *time.Time `json:"quota_configured_at,omitempty"`
	// TmuxExecGate bounds concurrent tmux subprocess execution across all processes.
	TmuxExecGate TmuxExecGateConfig `json:"tmux_exec_gate,omitempty"`
	// SessionRetention holds configuration for the automatic session-retention cleanup sweep.
	SessionRetention SessionRetentionConfig `json:"session_retention,omitempty"`
	// StaleSession holds configuration for stale-session detection (inactivity threshold
	// and notify-on-stale toggle).
	StaleSession StaleSessionConfig `json:"stale_session,omitempty"`
	// RetryPolicy holds the global default configurable crash/stall retry
	// policy (attempts, backoff, eligible failure reasons). May be overridden
	// per-session via session.Instance.RetryPolicyOverride.
	RetryPolicy RetryPolicyConfig `json:"retry_policy,omitempty"`
	// CreationStale holds configuration for the Stale-Creation Sweeper (Epic 4.1):
	// how long a session may sit in Creating status without a progress update
	// before it's automatically flipped to Failed/Stale.
	CreationStale CreationStaleConfig `json:"creation_stale,omitempty"`
	// Callbacks holds the global singleton outbound-callback URLs (webhook-triggers
	// Phase 5, FR7) fired by CallbackDispatcher on session-complete/session-stale/
	// queue-item-created lifecycle events.
	Callbacks CallbackConfig `json:"callbacks,omitempty"`
	// Slack holds configuration for the Slack review-queue notification
	// feature. Secret fields are ciphertext only — see ADR-001.
	Slack SlackConfig `json:"slack,omitempty"`
	// Jules holds configuration for the Google Jules dispatch-and-poll
	// integration. The API key itself is never stored here — it lives in the
	// OS keychain (see jules.KeyringTokenSource) — this struct only holds the
	// opt-in flag, per-repo egress acknowledgements, and spend guard caps.
	Jules JulesConfig `json:"jules,omitempty"`
	// TaggingClassifier holds the LLM model hierarchy for session-tag
	// classification (primary model plus ordered fallbacks).
	TaggingClassifier TaggingClassifierConfig `json:"tagging_classifier,omitempty"`
	// BackgroundModels pins model/effort for unattended LLM work (see background_models.go).
	BackgroundModels BackgroundModelsConfig `json:"background_models,omitempty"`

	// Escape analytics configuration

	// EscapeAnalyticsCaptureLevel controls the verbosity of escape sequence capture.
	// Valid values: "full" (store raw bytes + hash), "summary" (type/length only), "off" (disabled).
	// Default: "summary".
	EscapeAnalyticsCaptureLevel string `json:"escapeAnalyticsCaptureLevel,omitempty"`
	// EscapeAnalyticsSamplingRate is the fraction of sessions to capture, in [0.0, 1.0].
	// 1.0 captures all sessions; 0.0 captures none.
	// A nil pointer means "unset" and defaults to 1.0 at load time.
	// Using a pointer allows 0.0 (capture nothing) to be distinguished from the zero value.
	// Default: 1.0.
	EscapeAnalyticsSamplingRate *float64 `json:"escapeAnalyticsSamplingRate,omitempty"`
	// EscapeAnalyticsMaxRowsPerSession is the maximum number of escape event rows stored per session.
	// A session may briefly hold up to 10% more between trims; each trim returns it to this cap.
	// Default: 10000.
	EscapeAnalyticsMaxRowsPerSession int `json:"escapeAnalyticsMaxRowsPerSession,omitempty"`
	// EscapeAnalyticsDisableOSCRedaction disables OSC payload redaction when true.
	// By default (false), OSC payloads (clipboard, window title, CWD) are redacted for security.
	// Set to true only if you explicitly need to capture raw OSC payload content.
	EscapeAnalyticsDisableOSCRedaction bool `json:"escapeAnalyticsDisableOSCRedaction,omitempty"`
	// EscapeAnalyticsRetentionDays is the number of days raw escape event rows are kept; hourly/daily
	// rollups keep the counts beyond that. Default: 2.
	EscapeAnalyticsRetentionDays int `json:"escapeAnalyticsRetentionDays,omitempty"`
	// AnthropicAPIKey is the API key for the Anthropic AI API.
	// Used by the AI rule generation feature (GenerateSuggestedRule RPC).
	// Set via config.json or the ANTHROPIC_API_KEY environment variable.
	// Do not log this value.
	AnthropicAPIKey string `json:"anthropicApiKey,omitempty"`
	// ProcessManagerBackend selects the process manager implementation.
	// Valid values: "tmux" (default), "native" (Phase 2).
	// Empty string is backwards-compatible and defaults to "tmux".
	ProcessManagerBackend string `json:"process_manager_backend,omitempty"`
	// GitHubEnterpriseHosts registers GitHub Enterprise Server instances (beyond
	// github.com) with their own OAuth App client IDs, enabling device-flow login,
	// PR polling, and link detection against those hosts. Empty means github.com only.
	GitHubEnterpriseHosts []GitHubEnterpriseHost `json:"github_enterprise_hosts,omitempty"`
	// GitHubHostAliases maps an alternate hostname of a GitHub Enterprise instance to
	// its canonical one, e.g. {"github.example.com": "git.example.com"}, so pasted
	// links on either name resolve to the account stored under the canonical host.
	GitHubHostAliases map[string]string `json:"github_host_aliases,omitempty"`

	// StreamHubSessionOverrides forces the terminal-multi-connection-streaming
	// project's PathHubOwned resolution for specific named tmux sessions,
	// regardless of the global STAPLER_SQUAD_USE_STREAM_HUB default — the
	// per-session canary mechanism (Story 3.3.1). Keys are tmux session
	// names; an absent key means "no override, use the global default".
	// Consulted via streamhub.SetSessionOverrideLookup, wired at process
	// startup in server/services so package session/streamhub never imports
	// package config directly.
	StreamHubSessionOverrides map[string]bool `json:"stream_hub_session_overrides,omitempty"`
	// RollbackRehearsalCompletedAt records when Story 3.3.2's rollback
	// rehearsal (flip the stream-hub path on for a disposable session, use
	// it briefly, confirm a clean reconnect under the legacy path) was last
	// completed. Purely a historical record now — the global default no
	// longer gates on it (see EffectiveStreamHubEnabled; the "stream_hub"
	// feature flag defaults to true directly). Set via
	// RecordRollbackRehearsalCompleted.
	RollbackRehearsalCompletedAt *time.Time `json:"rollback_rehearsal_completed_at,omitempty"`
	// TymuxRollbackRehearsalCompletedAt records when the tymux backend's own
	// rollback rehearsal was last completed successfully. This is a distinct
	// field from RollbackRehearsalCompletedAt above — the two rehearsals
	// verify different things (ADR-002/ADR-003): streamhub's rollback means
	// "reconnect cleanly under the legacy path"; tymux's rollback cannot mean
	// that, since it means "new sessions honor the reverted default while
	// existing tymux-backed sessions stay pinned to tymux for their
	// lifetime". nil means "never completed". Purely a historical record now
	// — the global default no longer gates on it (see EffectiveTymuxEnabled;
	// SetTymuxGlobalOverride sets the "tymux" feature flag unconditionally).
	// Set via RecordTymuxRollbackRehearsalCompleted.
	TymuxRollbackRehearsalCompletedAt *time.Time `json:"tymux_rollback_rehearsal_completed_at,omitempty"`
	// TymuxSessionOverrides forces the tymux-bundled-integration project's
	// process-manager backend for specific named tmux sessions, regardless of
	// the global process-manager-backend default — the per-session override
	// mechanism (Phase 4, Epic 4.1). Keys are tmux session names; an absent
	// key means "no override, use the global default". Mirrors
	// StreamHubSessionOverrides's shape exactly (see that field's doc
	// comment above); consulted by ResolveSessionBackend
	// (session/backend_resolution.go).
	TymuxSessionOverrides map[string]bool `json:"tymux_session_overrides,omitempty"`
}

// StreamHubFeatureFlag is the config.FeatureFlags key backing
// EffectiveStreamHubEnabled — the global stream-hub default. Defaults to on
// (see GetFeatureFlagWithDefault); an explicit false opts back out.
const StreamHubFeatureFlag = "stream_hub"

// TymuxFeatureFlag is the config.FeatureFlags key backing
// EffectiveTymuxEnabled — the global tymux process-manager-backend default.
// Defaults to off (unlike StreamHubFeatureFlag): no rollback rehearsal has
// vouched for tymux as the global default yet, so an explicit opt-in is
// still required, same as the STAPLER_SQUAD_USE_TYMUX env var it replaces.
const TymuxFeatureFlag = "tymux"

// EscapeEventsDBMigrateFeatureFlag gates the background copy of escape_events rows
// from analytics.db into db/escape_events.db. Off leaves the new database empty
// and the old table untouched (nothing reads it).
const EscapeEventsDBMigrateFeatureFlag = "escape_events_db_migrate"

// EscapeEventsDBMigrateDefault is the registry default for the flag above.
const EscapeEventsDBMigrateDefault = true

// EscapeEventsDBMigrateEnabled reports whether the escape_events copy should run.
func (c *Config) EscapeEventsDBMigrateEnabled() bool {
	return c.GetFeatureFlagWithDefault(EscapeEventsDBMigrateFeatureFlag, EscapeEventsDBMigrateDefault)
}

// HiddenSessionGateFeatureFlag is the config.FeatureFlags key backing the
// hidden-session delivery gate (server/deliverygate). On by default; setting it
// false (globally or per hidden-session kind) is the live rollback: hidden
// sessions then deliver everything and the gate only counts what it would drop.
const HiddenSessionGateFeatureFlag = "hidden_session_gate"

// HiddenSessionGateDefault is the registry default, shared by the flag service
// and the gate's FlagCache so flipping it cannot leave them disagreeing.
const HiddenSessionGateDefault = true

// DriverPaneActivityGateDefault is the registry default of the session driver's
// pane-activity gate (paneactivity.FeatureFlagDriverPaneActivityGate), shared by the
// flag service and the driver's reader so they cannot disagree.
const DriverPaneActivityGateDefault = true

// TriageGuidanceHaltFeatureFlag is the config.FeatureFlags key backing
// EffectiveTriageGuidanceHaltEnabled — gates whether automated triage halts
// and asks via a durable GuidanceRequest instead of guessing on a genuinely
// ambiguous item (durable-guidance-request AC2). Defaults to off: no rollback
// rehearsal has vouched for this as the global default yet, same posture as
// TymuxFeatureFlag.
const TriageGuidanceHaltFeatureFlag = "triage_guidance_halt"

// TriageGuidanceHaltDefault is the registry default, shared by the flag service
// and EffectiveTriageGuidanceHaltEnabled.
const TriageGuidanceHaltDefault = false

// EffectiveTriageGuidanceHaltEnabled reports whether automated triage should
// halt and create a GuidanceRequest on ambiguity rather than guess. Callers
// must read this fresh at the exact halt-decision instant, not cache it at
// pass start — triage is a long-running background call, not a
// request/response RPC, so staleness at the decision point is the risk that
// matters (mirrors EffectiveTymuxEnabled's live-read contract).
func EffectiveTriageGuidanceHaltEnabled(cfg *Config) bool {
	return cfg.GetFeatureFlagWithDefault(TriageGuidanceHaltFeatureFlag, TriageGuidanceHaltDefault)
}

// DiagnoseNudgeFeatureFlag is the config.FeatureFlags key backing
// EffectiveDiagnoseNudgeEnabled — the kill switch for autonomous
// diagnose_nudge_session writes (Diagnose & Nudge, backlog item 68964304).
// Shipped with no way to disable short of a code change/redeploy; this flag
// closes that gap. Defaults to off, same posture as TymuxFeatureFlag/
// TriageGuidanceHaltFeatureFlag: no rollback rehearsal has vouched for
// autonomous nudging as the default yet.
const DiagnoseNudgeFeatureFlag = "diagnose_nudge_enabled"

// DiagnoseNudgeDefault is the registry default, shared by the flag service and
// EffectiveDiagnoseNudgeEnabled.
const DiagnoseNudgeDefault = false

// EffectiveDiagnoseNudgeEnabled reports whether a dispatched Diagnose & Nudge
// agent may actually perform a nudge write. Callers must read this fresh at
// the exact write instant (diagnose_nudge_session's MCP handler), not cache
// it at dispatch start — an in-flight diagnostic session that already
// decided to nudge before the flag flips off must still be blocked at the
// write call site.
func EffectiveDiagnoseNudgeEnabled(cfg *Config) bool {
	return cfg.GetFeatureFlagWithDefault(DiagnoseNudgeFeatureFlag, DiagnoseNudgeDefault)
}

// AutonomousStallNudgeFeatureFlag gates the in-process nudge the autonomous
// stall path may type into an idle work session instead of respawning it.
// It is AND-ed with DiagnoseNudgeFeatureFlag, which stays the kill switch for
// every autonomous pane write.
const AutonomousStallNudgeFeatureFlag = "autonomous_stall_nudge_enabled"

// AutonomousStallNudgeDefault is the shipped default: off until soaked.
const AutonomousStallNudgeDefault = false

// EffectiveAutonomousStallNudgeEnabled reports whether the stall path may nudge.
// Read it at the decision instant, never cached.
func EffectiveAutonomousStallNudgeEnabled(cfg *Config) bool {
	return cfg.GetFeatureFlagWithDefault(AutonomousStallNudgeFeatureFlag, AutonomousStallNudgeDefault)
}

// AutonomousDriverReadoptionFeatureFlag keeps autonomous mode on a session whose
// driver stopped only because the server shut down, so it can be re-adopted.
const AutonomousDriverReadoptionFeatureFlag = "autonomous_driver_readoption"

// autonomousDriverReadoptionDefault is the shipped default: off (owner decision,
// project_plans/autonomous-stall-diagnosis ADR-001).
const autonomousDriverReadoptionDefault = false

// EffectiveAutonomousDriverReadoption reports the flag; read it at the decision instant.
func EffectiveAutonomousDriverReadoption(cfg *Config) bool {
	return cfg.GetFeatureFlagWithDefault(AutonomousDriverReadoptionFeatureFlag, autonomousDriverReadoptionDefault)
}

// BacklogAutoMergeHoldFeatureFlag is the owner's stop switch for backlog
// auto-merge. Off by default and live-settable.
const BacklogAutoMergeHoldFeatureFlag = "backlog:auto-merge-hold"

// lastMergeHold is the switch's last readable value, per config path.
var lastMergeHold sync.Map //nolint:gochecknoglobals // outlives any one read of config.json

// BacklogAutoMergeHold reads the switch from disk, so a flip needs no restart.
// It does not use LoadConfig, whose defaults would release the hold on a bad
// read: the last value stands instead, and a file never read means held.
func BacklogAutoMergeHold() bool {
	dir, err := GetConfigDir()
	if err != nil {
		log.Warn("auto-merge hold: no config directory, holding", "err", err)
		return true
	}
	path := filepath.Join(dir, ConfigFileName)
	cfg, err := LoadConfigFromPath(path)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		held := cfg.GetFeatureFlag(BacklogAutoMergeHoldFeatureFlag)
		lastMergeHold.Store(path, held)
		return held
	}
	log.Warn("auto-merge hold: config unreadable, keeping the last value", "err", err)
	last, ok := lastMergeHold.Load(path)
	return !ok || last == true
}

// WorkflowEngineShadowFeatureFlag and the per-class enforce flags select the
// backlog workflow engine mode (session.ModeFromFlags): shadow compares the
// configured engine against today's answer without changing anything; an
// enforce flag makes the configured graph and gates decide for its caller
// class (operator, agent, system). All are live-settable.
const (
	WorkflowEngineShadowFeatureFlag        = "backlog:workflow-engine-shadow"
	WorkflowEngineEnforceFeatureFlag       = "backlog:workflow-engine-enforce"
	WorkflowEngineEnforceAgentFeatureFlag  = "backlog:workflow-engine-enforce-agent"
	WorkflowEngineEnforceSystemFeatureFlag = "backlog:workflow-engine-enforce-system"

	// WorkflowEngineShadowDefault is on so the soak accrues evidence from the first boot.
	WorkflowEngineShadowDefault = true
	// WorkflowEngineEnforceDefault is off until the soak verdict is READY.
	WorkflowEngineEnforceDefault = false
	// WorkflowEngineEnforceAgentDefault is off until the agent class's soak is acknowledged.
	WorkflowEngineEnforceAgentDefault = false
	// WorkflowEngineEnforceSystemDefault is off until the system class's soak is
	// acknowledged and the Story 1.5.8 recovery guards are on the deployed binary.
	WorkflowEngineEnforceSystemDefault = false
)

// EffectiveWorkflowEngineShadow reports whether shadow comparison is on. Read
// with the registered default: a plain GetFeatureFlag returns false when unset
// and would silently switch shadow off.
func EffectiveWorkflowEngineShadow(cfg *Config) bool {
	return cfg.GetFeatureFlagWithDefault(WorkflowEngineShadowFeatureFlag, WorkflowEngineShadowDefault)
}

// EffectiveWorkflowEngineEnforce reports whether the configured engine decides.
func EffectiveWorkflowEngineEnforce(cfg *Config) bool {
	return cfg.GetFeatureFlagWithDefault(WorkflowEngineEnforceFeatureFlag, WorkflowEngineEnforceDefault)
}

// EffectiveWorkflowEngineEnforceAgent reports whether the configured engine
// decides for agent (MCP tool) callers.
func EffectiveWorkflowEngineEnforceAgent(cfg *Config) bool {
	return cfg.GetFeatureFlagWithDefault(WorkflowEngineEnforceAgentFeatureFlag, WorkflowEngineEnforceAgentDefault)
}

// EffectiveWorkflowEngineEnforceSystem reports whether the configured engine
// decides for system (lifecycle, triage and dispatch) callers.
func EffectiveWorkflowEngineEnforceSystem(cfg *Config) bool {
	return cfg.GetFeatureFlagWithDefault(WorkflowEngineEnforceSystemFeatureFlag, WorkflowEngineEnforceSystemDefault)
}

// EffectiveTymuxEnabled reports whether the global tymux process-manager
// backend default is active. Resolved fresh on every call (session.getSelectedBackend)
// via SetTymuxGlobalOverride — live-settable, no process restart required.
// main.go's own startup-time read of this (via ResolveSessionBackend) is only
// for tymuxNeeded's supervision decision, not a cache of this value.
func EffectiveTymuxEnabled(cfg *Config) bool {
	return cfg.GetFeatureFlagWithDefault(TymuxFeatureFlag, false)
}

// RecordTymuxRollbackRehearsalCompleted persists the current time as
// TymuxRollbackRehearsalCompletedAt and saves the config — intended to be
// called exactly once, after manually verifying a tymux rollback rehearsal
// (new sessions honor the reverted default while existing tymux-backed
// sessions stay pinned) passed against a real disposable session.
// TymuxRollbackRehearsalCompletedAt's own doc comment covers why this is a
// historical record only, not an enforced gate.
func (c *Config) RecordTymuxRollbackRehearsalCompleted() error {
	now := time.Now()
	return c.persistChange(func(t *Config) { t.TymuxRollbackRehearsalCompletedAt = &now })
}

// EffectiveStreamHubEnabled is the single source of truth for whether the
// stream-hub path is active, so server/services.useStreamHub and
// session.effectiveStreamHubFlag can't diverge by each re-deriving it.
func EffectiveStreamHubEnabled(cfg *Config) bool {
	return cfg.GetFeatureFlagWithDefault(StreamHubFeatureFlag, true)
}

// RecordRollbackRehearsalCompleted persists the current time as
// RollbackRehearsalCompletedAt and saves the config — Story 3.3.2's Task
// 3.3.2c, intended to be called exactly once, after manually verifying a
// rollback rehearsal (flip on via the per-session override, use briefly,
// remove the override, confirm clean legacy reconnect) passed against a
// real disposable session. Unblocks ResolveGlobalStreamHubDefault from
// refusing to enable the global default.
func (c *Config) RecordRollbackRehearsalCompleted() error {
	now := time.Now()
	return c.persistChange(func(t *Config) { t.RollbackRehearsalCompletedAt = &now })
}

// GetStreamHubSessionOverride reports whether sessionName has a per-session
// StreamHubSessionOverrides entry recorded, and if so, what it forces.
// Mirrors GetFeatureFlag's nil-safe shape: a nil Config or nil map reports
// (false, false) — no override.
func (c *Config) GetStreamHubSessionOverride(sessionName string) (forceHub bool, ok bool) {
	if c == nil || c.StreamHubSessionOverrides == nil {
		return false, false
	}
	forceHub, ok = c.StreamHubSessionOverrides[sessionName]
	return forceHub, ok
}

// SetStreamHubSessionOverride sets or clears sessionName's per-session
// PathHubOwned override and persists the config to disk — Story 3.3.1's
// canary mechanism. forceHub follows this file's existing *bool convention
// for a tri-state field (see AutoSpawnReadyItems): nil removes any override
// for sessionName (falling back to the global default), a non-nil false
// explicitly pins the session to the legacy path regardless of the global
// default, and a non-nil true forces PathHubOwned.
func (c *Config) SetStreamHubSessionOverride(sessionName string, forceHub *bool) error {
	return c.persistChange(func(t *Config) {
		if forceHub == nil {
			delete(t.StreamHubSessionOverrides, sessionName)
			return
		}
		if t.StreamHubSessionOverrides == nil {
			t.StreamHubSessionOverrides = make(map[string]bool)
		}
		t.StreamHubSessionOverrides[sessionName] = *forceHub
	})
}

// SetStreamHubGlobalOverride sets or clears the "stream_hub" feature flag
// and persists the config to disk. forceHub follows this file's tri-state
// *bool convention: nil clears the flag (reverting to
// GetFeatureFlagWithDefault's on-by-default), non-nil sets it explicitly for
// every session connection resolved from now on.
func (c *Config) SetStreamHubGlobalOverride(forceHub *bool) error {
	if forceHub == nil {
		return c.DeleteFeatureFlag(StreamHubFeatureFlag)
	}
	return c.SetFeatureFlag(StreamHubFeatureFlag, *forceHub)
}

// GetStreamHubGlobalOverride reports the explicitly-persisted "stream_hub"
// feature flag value, if any — mirrors GetStreamHubSessionOverride's
// (value, ok) shape. ok is false when the flag has never been explicitly
// set (i.e. EffectiveStreamHubEnabled is resolving its default).
func (c *Config) GetStreamHubGlobalOverride() (value bool, ok bool) {
	return c.GetFeatureFlagOverride(StreamHubFeatureFlag)
}

// GetTymuxSessionOverride reports whether sessionName has a per-session
// TymuxSessionOverrides entry recorded, and if so, what it forces. Mirrors
// GetStreamHubSessionOverride's nil-safe shape: a nil Config or nil map
// reports (false, false) — no override.
func (c *Config) GetTymuxSessionOverride(sessionName string) (forceTymux bool, ok bool) {
	if c == nil || c.TymuxSessionOverrides == nil {
		return false, false
	}
	forceTymux, ok = c.TymuxSessionOverrides[sessionName]
	return forceTymux, ok
}

// SetTymuxSessionOverride sets or clears sessionName's per-session
// process-manager-backend override and persists the config to disk.
// forceTymux follows this file's existing *bool convention for a tri-state
// field (see SetStreamHubSessionOverride): nil removes any override for
// sessionName (falling back to the global default), a non-nil false
// explicitly pins the session to the tmux backend regardless of the global
// default, and a non-nil true forces the tymux backend. Unlike
// streamhub/ownership.go's resolveLocked (see research/features.md (b).5),
// this accessor is a plain map write with no combinator logic, so it has no
// directional bias toward either value.
func (c *Config) SetTymuxSessionOverride(sessionName string, forceTymux *bool) error {
	return c.persistChange(func(t *Config) {
		if forceTymux == nil {
			delete(t.TymuxSessionOverrides, sessionName)
			return
		}
		if t.TymuxSessionOverrides == nil {
			t.TymuxSessionOverrides = make(map[string]bool)
		}
		t.TymuxSessionOverrides[sessionName] = *forceTymux
	})
}

// SetTymuxGlobalOverride sets or clears the "tymux" feature flag and
// persists the config to disk. forceTymux follows this file's tri-state
// *bool convention: nil clears the flag (reverting to
// GetFeatureFlagWithDefault's off-by-default), non-nil sets it explicitly
// for every session created from now on. Mirrors
// SetStreamHubGlobalOverride exactly.
func (c *Config) SetTymuxGlobalOverride(forceTymux *bool) error {
	if forceTymux == nil {
		return c.DeleteFeatureFlag(TymuxFeatureFlag)
	}
	return c.SetFeatureFlag(TymuxFeatureFlag, *forceTymux)
}

// GetTymuxGlobalOverride reports the explicitly-persisted "tymux" feature
// flag value, if any. Mirrors GetStreamHubGlobalOverride's (value, ok) shape.
func (c *Config) GetTymuxGlobalOverride() (value bool, ok bool) {
	return c.GetFeatureFlagOverride(TymuxFeatureFlag)
}

// GetGitHubEnterpriseHosts returns the configured GHES hosts, or nil if c is nil.
func (c *Config) GetGitHubEnterpriseHosts() []GitHubEnterpriseHost {
	if c == nil {
		return nil
	}
	return c.GitHubEnterpriseHosts
}

// RemoteByName looks up a configured remote by its exact Name. Returns
// (nil, false) if c is nil or no remote with that name is registered.
// Consumed by session creation (Phase 4) and Settings UI validation (Phase 6).
func (c *Config) RemoteByName(name string) (*RemoteConfig, bool) {
	if c == nil {
		return nil, false
	}
	for i := range c.Remotes {
		if c.Remotes[i].Name == name {
			return &c.Remotes[i], true
		}
	}
	return nil, false
}

// DefaultConfig returns the default configuration
func DefaultConfig() *Config {
	return defaultConfigWithExecutor(nil)
}

// testModeSentinelProgram replaces the real default program whenever a Config is
// auto-constructed (no explicit executor) under `go test`. Without this,
// GetClaudeCommand's PATH fallback (lookPathOnlyExecutor.LookPath, which is a real
// exec.LookPath) finds and returns the genuine, locally-installed "claude" binary --
// so a test that forgets to isolate its config/cleanup doesn't just leak an idle
// process, it leaks a live, authenticated, tool-wielding Claude Code agent (with its
// own MCP server tree) running indefinitely. "true" exits immediately, so a leaked
// tmux pane closes itself instead of staying up forever.
const testModeSentinelProgram = "true"

// defaultConfigWithExecutor creates the default Config using the provided executor.
// Pass nil to use the default timeout executor.
func defaultConfigWithExecutor(exec CommandExecutor) *Config {
	cfg := NewConfigWithExecutor(exec)

	var program string
	if exec == nil && IsTestMode() {
		// Auto-constructed (DefaultConfig()/LoadConfig()) and running under go test:
		// never resolve to a real launchable program. Tests that intentionally need
		// real program resolution pass an explicit executor (see TestDefaultConfig).
		program = testModeSentinelProgram
	} else {
		var err error
		program, err = cfg.GetClaudeCommand()
		if err != nil {
			log.Error("failed to get claude command", "err", err)
			program = defaultProgram
		}
	}

	availablePrograms := cfg.GetAvailablePrograms()

	cfg.ListenAddress = "localhost:8543"
	cfg.DefaultProgram = program
	cfg.AutoYes = false
	cfg.DaemonPollInterval = 1000
	cfg.BranchPrefix = func() string {
		user, err := user.Current()
		if err != nil || user == nil || user.Username == "" {
			log.Error("failed to get current user", "err", err)
			return "session/"
		}
		return fmt.Sprintf("%s/", strings.ToLower(user.Username))
	}()
	cfg.DetectNewSessions = true
	cfg.SessionDetectionInterval = 5000
	cfg.StateRefreshInterval = 3000
	cfg.LogsEnabled = true
	cfg.LogsDir = "" // Empty string means use default location
	cfg.LogMaxSize = DefaultLogMaxSizeMB
	cfg.LogMaxFiles = DefaultLogMaxFiles
	cfg.LogMaxAge = DefaultLogMaxAgeDays
	cfg.LogCompress = true
	cfg.UseSessionLogs = true
	cfg.TmuxSessionPrefix = "staplersquad_"  // Default prefix for backward compatibility
	cfg.PerformBackgroundHealthChecks = true // Enabled by default for automated session maintenance
	cfg.KeyCategories = getDefaultKeyCategories()
	cfg.VCSPreference = "auto" // Default to auto-detection (prefer JJ if available)
	cfg.AvailablePrograms = availablePrograms
	cfg.TmuxExecGate = TmuxExecGateConfig{
		Slots: defaultTmuxExecGateSlots,
	}
	cfg.Hibernation = HibernationConfig{
		Enabled:                   true,
		IdleTimeoutMinutes:        20,
		ResourcePressureThreshold: 85,
		RetentionDays:             30,
	}
	cfg.Capacity = CapacityConfig{}.CapacityConfigOrDefault()
	cfg.ContextHealth = ContextHealthConfig{}.ContextHealthConfigOrDefault()
	cfg.HandoffSummary = HandoffSummaryConfig{}.HandoffSummaryConfigOrDefault()
	cfg.Quota = QuotaConfig{}.QuotaConfigOrDefault()
	// Initialize SessionDefaults maps so callers never encounter nil maps.
	// LoadConfigFromPath applies the same guards after JSON decode; DefaultConfig
	// must mirror them so the two code paths are equivalent.
	cfg.SessionDefaults.Profiles = make(map[string]ProfileDefaults)
	cfg.SessionDefaults.EnvVars = make(map[string]string)
	cfg.SessionDefaults.Tags = []string{}
	cfg.SessionDefaults.DirectoryRules = []DirectoryRule{}
	cfg.SessionDefaults.Aliases = []AliasConfig{}
	cfg.SessionDefaults.Programs = []ProgramConfig{}
	// Escape analytics defaults. LoadConfigFromPath applies the same defaults
	// after JSON decode (for fields absent from an existing config.json);
	// DefaultConfig must mirror them so the two code paths are equivalent.
	cfg.EscapeAnalyticsCaptureLevel = "summary"
	defaultEscapeSamplingRate := 1.0
	cfg.EscapeAnalyticsSamplingRate = &defaultEscapeSamplingRate
	cfg.EscapeAnalyticsMaxRowsPerSession = 10000
	cfg.EscapeAnalyticsRetentionDays = 2
	// Apply environment variable overrides (never log the value).
	if v := os.Getenv("ANTHROPIC_API_KEY"); v != "" {
		cfg.AnthropicAPIKey = v
	}
	if v := os.Getenv("SLACK_WEBHOOK_URL"); v != "" {
		cfg.slackWebhookURLOverride = v
	}
	if v := os.Getenv("SLACK_SIGNING_SECRET"); v != "" {
		cfg.slackSigningSecretOverride = v
	}
	return cfg
}

// OneOffBaseDirOrDefault returns the resolved one-off base directory.
// If OneOffBaseDir is empty, it returns "~/oneoff" with ~ expanded to the
// current user's home directory. The directory is NOT created here — call
// namegen.GenerateAndCreate to create it on first use.
func (c *Config) OneOffBaseDirOrDefault() (string, error) {
	dir := c.OneOffBaseDir
	if dir == "" {
		dir = "~/oneoff"
	}
	if strings.HasPrefix(dir, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot expand home dir: %w", err)
		}
		dir = filepath.Join(home, dir[2:])
	} else if dir == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot expand home dir: %w", err)
		}
		dir = home
	}
	return dir, nil
}

// HibernationCheckpointDirOrDefault returns the resolved hibernation checkpoint directory.
// If CheckpointDir is empty, it defaults to "checkpoints" under GetConfigDir() (so it
// inherits the same test/instance/workspace isolation as config.json/sessions.json —
// see GetConfigDirForDir's priority list — rather than always writing to the real
// ~/.stapler-squad regardless of STAPLER_SQUAD_TEST_DIR/IsTestMode()). An explicit
// CheckpointDir override still expands "~" against the real home dir, since a
// user-configured absolute/tilde path is an intentional override of the state dir,
// not app state itself. The directory is NOT created here — the checkpoint writer
// creates it on first use.
func (c *Config) HibernationCheckpointDirOrDefault() (string, error) {
	dir := c.Hibernation.CheckpointDir
	if dir == "" {
		configDir, err := GetConfigDir()
		if err != nil {
			return "", fmt.Errorf("resolve config dir: %w", err)
		}
		return filepath.Join(configDir, "checkpoints"), nil
	}
	if strings.HasPrefix(dir, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot expand home dir: %w", err)
		}
		dir = filepath.Join(home, dir[2:])
	} else if dir == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot expand home dir: %w", err)
		}
		dir = home
	}
	return dir, nil
}

// TriageArtifactDirOrDefault returns the resolved triage artifact directory.
// Triage workers write their planning files here instead of into the item's repo.
// "triage-artifacts" under GetConfigDir() — see HibernationCheckpointDirOrDefault's
// doc comment for why this routes through GetConfigDir() rather than a hardcoded
// ~/.stapler-squad path.
func (c *Config) TriageArtifactDirOrDefault() (string, error) {
	configDir, err := GetConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve config dir: %w", err)
	}
	return filepath.Join(configDir, "triage-artifacts"), nil
}

// Defaults sit between a normal sdd triage call and the #882 incident (1,094
// turns, 262 subagent completions); re-tune from the logged per-call counters.
const (
	DefaultHeadlessTriageMaxTurns     = 600
	DefaultHeadlessTriageMaxSubagents = 120
)

// HeadlessTriageMaxTurnsOrDefault resolves the sdd triage turn ceiling: the
// default when unset, 0 (disabled in headless.CallOptions) when configured < 0.
func (c *Config) HeadlessTriageMaxTurnsOrDefault() int {
	if c == nil {
		return 0
	}
	return ceilingOrDefault(c.HeadlessTriageMaxTurns, DefaultHeadlessTriageMaxTurns)
}

// HeadlessTriageMaxSubagentsOrDefault resolves the sdd triage subagent ceiling
// (launches, not completions) with the same semantics as the turn ceiling.
func (c *Config) HeadlessTriageMaxSubagentsOrDefault() int {
	if c == nil {
		return 0
	}
	return ceilingOrDefault(c.HeadlessTriageMaxSubagents, DefaultHeadlessTriageMaxSubagents)
}

func ceilingOrDefault(configured, def int) int {
	switch {
	case configured < 0:
		return 0
	case configured == 0:
		return def
	default:
		return configured
	}
}

// HeadlessFailureCaptureDirOrDefault returns the resolved directory for durable
// headless (triage/review claude -p) failure captures — see
// backlogaux.WriteHeadlessFailureCapture. "headless-failures" under GetConfigDir() —
// see HibernationCheckpointDirOrDefault's doc comment for why this routes through
// GetConfigDir() rather than a hardcoded ~/.stapler-squad path. Previously hardcoded
// to os.UserHomeDir() regardless of test mode: every go test run that exercised a
// headless-failure capture wrote real files into the developer's actual
// ~/.stapler-squad/headless-failures (656+ accumulated on this maintainer's machine),
// and concurrent test processes competed with each other and the live production
// service for real disk I/O in that one shared directory — see BUG-103 item 2.
func (c *Config) HeadlessFailureCaptureDirOrDefault() (string, error) {
	configDir, err := GetConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve config dir: %w", err)
	}
	return filepath.Join(configDir, "headless-failures"), nil
}

// BacklogAttachmentDirName is the attachments directory's name under GetConfigDir().
const BacklogAttachmentDirName = "backlog-attachments"

// BacklogAttachmentDirOrDefault returns the resolved backlog attachment directory.
// Uploaded images referenced from backlog item descriptions are stored here,
// durably (unlike the 24h temp paste dir) since they're linked from persisted
// markdown text. "backlog-attachments" under GetConfigDir() — see
// HibernationCheckpointDirOrDefault's doc comment for why this routes through
// GetConfigDir() rather than a hardcoded ~/.stapler-squad path.
func (c *Config) BacklogAttachmentDirOrDefault() (string, error) {
	configDir, err := GetConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve config dir: %w", err)
	}
	return filepath.Join(configDir, BacklogAttachmentDirName), nil
}

// WorkflowAttachmentDirName is the workflow-run attachments directory's name under GetConfigDir().
const WorkflowAttachmentDirName = "workflow-attachments"

// WorkflowAttachmentDirOrDefault returns the directory holding images uploaded
// for Workflow runs ("workflow-attachments" under GetConfigDir()). RunWorkflow
// only accepts attachment paths that resolve inside it.
func (c *Config) WorkflowAttachmentDirOrDefault() (string, error) {
	configDir, err := GetConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve config dir: %w", err)
	}
	return filepath.Join(configDir, WorkflowAttachmentDirName), nil
}

// PromptCacheDirOrDefault returns the resolved directory for temp-file-backed
// session launch prompts (see session/launch's promptArg). "prompt-cache" under
// GetConfigDir() — see HibernationCheckpointDirOrDefault's doc comment for why
// this routes through GetConfigDir() rather than a hardcoded ~/.stapler-squad path.
func (c *Config) PromptCacheDirOrDefault() (string, error) {
	configDir, err := GetConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve config dir: %w", err)
	}
	return filepath.Join(configDir, "prompt-cache"), nil
}

// NewProjectBaseDirOrDefault returns the resolved new-project base directory.
// If NewProjectBaseDir is empty, it defaults to "~/Projects" with ~ expanded.
func (c *Config) NewProjectBaseDirOrDefault() (string, error) {
	dir := c.NewProjectBaseDir
	if dir == "" {
		dir = "~/Projects"
	}
	if strings.HasPrefix(dir, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot expand home dir: %w", err)
		}
		dir = filepath.Join(home, dir[2:])
	} else if dir == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot expand home dir: %w", err)
		}
		dir = home
	}
	return dir, nil
}

// AnalyticsMaxRowsOrDefault returns the configured max analytics rows, or 100_000
// if not set (zero value).
func (c *Config) AnalyticsMaxRowsOrDefault() int {
	if c.AnalyticsMaxRows <= 0 {
		return 100_000
	}
	return c.AnalyticsMaxRows
}

// HeadlessTriageMaxCostUSDDefault is the cost ceiling for one headless triage call
// when unconfigured: well above a normal multi-subagent triage, well below the
// $106.69 runaway that motivated it.
const HeadlessTriageMaxCostUSDDefault = 25.0

// HeadlessTriageMaxCostUSDOrDefault returns the triage cost ceiling in USD, or 0
// when it is disabled (negative config value). Falls back to the default if unset or c is nil.
func (c *Config) HeadlessTriageMaxCostUSDOrDefault() float64 {
	switch {
	case c == nil || c.HeadlessTriageMaxCostUSD == 0:
		return HeadlessTriageMaxCostUSDDefault
	case c.HeadlessTriageMaxCostUSD < 0:
		return 0
	}
	return c.HeadlessTriageMaxCostUSD
}

const (
	DefaultMaxConcurrentTriage = 8
	MaxConcurrentTriageCeiling = 64
	// DefaultHeadlessTriageModel is a cheaper tier than the account default; triage
	// output is structured planning, not deep code generation.
	DefaultHeadlessTriageModel = "family:sonnet"
	// HeadlessTriageModelAccountDefault opts out of the model pin.
	HeadlessTriageModelAccountDefault = "none"
)

// WakeLimitsConfig is the operator-settable half of the Wake limits table.
// Zero means "use the default"; server/wakes clamps each value to its hard
// ceiling, so config can lower a limit or raise it only up to that ceiling.
type WakeLimitsConfig struct {
	MinCronIntervalMinutes int `json:"min_cron_interval_minutes,omitempty"`
	PendingPerOwner        int `json:"pending_per_owner,omitempty"`
	MaxFiresCron           int `json:"max_fires_cron,omitempty"`
	ExpiresHorizonHours    int `json:"expires_horizon_hours,omitempty"`
	Generation             int `json:"generation,omitempty"`
	FiresPerOwnerHour      int `json:"fires_per_owner_hour,omitempty"`
	FiresGlobalHour        int `json:"fires_global_hour,omitempty"`
	PeerOpenPerAsker       int `json:"peer_open_per_asker,omitempty"`
	PayloadChars           int `json:"payload_chars,omitempty"`
	DebounceSeconds        int `json:"debounce_seconds,omitempty"`
	BusyHoldMinutes        int `json:"busy_hold_minutes,omitempty"`
	ReviveLockSeconds      int `json:"revive_lock_seconds,omitempty"`
}

// MaxConcurrentTriageOrDefault returns the triage concurrency cap, nil-safe.
func (c *Config) MaxConcurrentTriageOrDefault() int {
	switch {
	case c == nil || c.MaxConcurrentTriage <= 0:
		return DefaultMaxConcurrentTriage
	case c.MaxConcurrentTriage > MaxConcurrentTriageCeiling:
		return MaxConcurrentTriageCeiling
	}
	return c.MaxConcurrentTriage
}

// HeadlessTriageModelOrDefault returns the configured triage model ("" when the
// operator opted out via "none"), nil-safe.
func (c *Config) HeadlessTriageModelOrDefault() string {
	switch {
	case c == nil || c.HeadlessTriageModel == "":
		return DefaultHeadlessTriageModel
	case c.HeadlessTriageModel == HeadlessTriageModelAccountDefault:
		return ""
	}
	return c.HeadlessTriageModel
}

// NoopDispatchThresholdOrDefault returns the configured no-op dispatch threshold, or 3
// if unset or c is nil.
func (c *Config) NoopDispatchThresholdOrDefault() int {
	if c == nil || c.NoopDispatchThreshold <= 0 {
		return 3
	}
	return c.NoopDispatchThreshold
}

// DefaultMaxAutoReworkIterations is the rework cap applied when unset. It is
// served to the settings form via GetSessionDefaults, so the UI shows the value
// the server enforces. 20 never fired on live data (max 9 work sessions on any
// item, mostly zero-commit) while costing real spend; per-item ReworkCapOverride
// covers items that need more.
const DefaultMaxAutoReworkIterations = 5

// MaxAutoReworkIterationsOrDefault returns the configured rework-cap ceiling, or
// DefaultMaxAutoReworkIterations if not set (zero value) or c is nil
// (BacklogService's cfg is nil in some test setups).
func (c *Config) MaxAutoReworkIterationsOrDefault() int {
	if c == nil || c.MaxAutoReworkIterations <= 0 {
		return DefaultMaxAutoReworkIterations
	}
	return c.MaxAutoReworkIterations
}

// Starting heuristic, not measured: tune from the review-verdict data.
const (
	DefaultTriageSplitMaxLines = 300
	DefaultTriageSplitMaxFiles = 8
)

// TriageSplitMaxLinesOrDefault returns the line budget, or the default when unset, <= 0, or c is nil.
func (c *Config) TriageSplitMaxLinesOrDefault() int {
	if c == nil || c.TriageSplitMaxLines == nil || *c.TriageSplitMaxLines <= 0 {
		return DefaultTriageSplitMaxLines
	}
	return *c.TriageSplitMaxLines
}

// TriageSplitMaxFilesOrDefault returns the file budget, or the default when unset, <= 0, or c is nil.
func (c *Config) TriageSplitMaxFilesOrDefault() int {
	if c == nil || c.TriageSplitMaxFiles == nil || *c.TriageSplitMaxFiles <= 0 {
		return DefaultTriageSplitMaxFiles
	}
	return *c.TriageSplitMaxFiles
}

// ValidateTriageSplit rejects an explicitly configured zero or negative split budget.
func (c *Config) ValidateTriageSplit() error {
	if c == nil {
		return nil
	}
	if c.TriageSplitMaxLines != nil && *c.TriageSplitMaxLines <= 0 {
		return fmt.Errorf("triage_split_max_lines must be > 0, got %d", *c.TriageSplitMaxLines)
	}
	if c.TriageSplitMaxFiles != nil && *c.TriageSplitMaxFiles <= 0 {
		return fmt.Errorf("triage_split_max_files must be > 0, got %d", *c.TriageSplitMaxFiles)
	}
	return nil
}

// sanitizeTriageSplit drops a non-positive split budget so the default applies instead of
// failing startup.
func (c *Config) sanitizeTriageSplit() {
	err := c.ValidateTriageSplit()
	if err == nil {
		return
	}
	log.Warn("invalid triage split budget in config; using defaults", "err", err)
	if c.TriageSplitMaxLines != nil && *c.TriageSplitMaxLines <= 0 {
		c.TriageSplitMaxLines = nil
	}
	if c.TriageSplitMaxFiles != nil && *c.TriageSplitMaxFiles <= 0 {
		c.TriageSplitMaxFiles = nil
	}
}

// DefaultIntegrationAttributionThreshold is the file-overlap confidence at or above which an
// epic integration failure is attributed to one sibling (see backlogstore.AttributeByFileOverlap).
const DefaultIntegrationAttributionThreshold = 0.6

// IntegrationAttributionThresholdOrDefault returns the configured threshold, or the default when
// unset, out of (0,1], or c is nil.
func (c *Config) IntegrationAttributionThresholdOrDefault() float64 {
	if c == nil || c.IntegrationAttributionThreshold <= 0 || c.IntegrationAttributionThreshold > 1 {
		return DefaultIntegrationAttributionThreshold
	}
	return c.IntegrationAttributionThreshold
}

// autonomousMaxTurnsDefault is used when the config value is unset (0 or negative).
// 30 is ~1.8x the highest turn count seen in live driver logs (17); 60 was a
// generous ceiling that let non-converging runs burn billed turns.
// autonomousMaxTurnsHardCeiling guards against a
// runaway config value burning billed turns on a non-converging run.
const (
	autonomousMaxTurnsDefault     = 30
	autonomousMaxTurnsHardCeiling = 200
)

// AutonomousMaxTurnsOrDefault returns the configured autonomous-driver turn cap,
// clamped to [1, autonomousMaxTurnsHardCeiling]. Falls back to the default (30)
// if unset (<=0) or c is nil.
func (c *Config) AutonomousMaxTurnsOrDefault() int {
	if c == nil || c.AutonomousMaxTurns <= 0 {
		return autonomousMaxTurnsDefault
	}
	if c.AutonomousMaxTurns > autonomousMaxTurnsHardCeiling {
		return autonomousMaxTurnsHardCeiling
	}
	return c.AutonomousMaxTurns
}

// diagnoseNudgeMaxAttemptsDefault is used when the config value is unset (0 or
// negative). diagnoseNudgeMaxAttemptsHardCeiling guards against a runaway
// config value letting the Diagnose & Nudge feature nudge a stuck session
// indefinitely.
const (
	diagnoseNudgeMaxAttemptsDefault     = 3
	diagnoseNudgeMaxAttemptsHardCeiling = 10
)

// DiagnoseNudgeMaxAttemptsOrDefault returns the configured Diagnose & Nudge
// attempt cap, clamped to [1, diagnoseNudgeMaxAttemptsHardCeiling]. Falls back
// to the default (3) if unset (<=0) or c is nil.
func (c *Config) DiagnoseNudgeMaxAttemptsOrDefault() int {
	if c == nil || c.DiagnoseNudgeMaxAttempts <= 0 {
		return diagnoseNudgeMaxAttemptsDefault
	}
	if c.DiagnoseNudgeMaxAttempts > diagnoseNudgeMaxAttemptsHardCeiling {
		return diagnoseNudgeMaxAttemptsHardCeiling
	}
	return c.DiagnoseNudgeMaxAttempts
}

// maxConcurrentBacklogWorkItemsDefault is used when the config value is unset (0
// or negative — 0 concurrency would wedge the queue forever).
// maxConcurrentBacklogWorkItemsHardCeiling caps how high the setting can go even via a
// modified frontend request, to guard against reintroducing the 2026-07-12 OOM.
const (
	maxConcurrentBacklogWorkItemsDefault     = 2
	maxConcurrentBacklogWorkItemsHardCeiling = 10
)

// MaxConcurrentBacklogWorkItemsOrDefault returns the configured backlog work-item
// concurrency cap, clamped to [1, maxConcurrentBacklogWorkItemsHardCeiling]. Falls back
// to the default (2) if unset (<=0) or c is nil.
func (c *Config) MaxConcurrentBacklogWorkItemsOrDefault() int {
	if c == nil || c.MaxConcurrentBacklogWorkItems <= 0 {
		return maxConcurrentBacklogWorkItemsDefault
	}
	if c.MaxConcurrentBacklogWorkItems > maxConcurrentBacklogWorkItemsHardCeiling {
		return maxConcurrentBacklogWorkItemsHardCeiling
	}
	return c.MaxConcurrentBacklogWorkItems
}

// maxConcurrentJulesSessionsDefault is used when JulesConfig.MaxConcurrentJulesSessions
// is unset (<=0). maxConcurrentJulesSessionsHardCeiling caps how high the setting can
// go even via a modified frontend request — the blast-radius guard from Risk Control
// (ADR-004): a retry-loop bug costs at most this many concurrent billed sessions.
const (
	maxConcurrentJulesSessionsDefault     = 2
	maxConcurrentJulesSessionsHardCeiling = 10
)

// MaxConcurrentJulesSessionsOrDefault returns the configured Jules concurrency
// cap, clamped to [1, maxConcurrentJulesSessionsHardCeiling]. Falls back to the
// default (2) if unset (<=0) or c is nil.
func (c *Config) MaxConcurrentJulesSessionsOrDefault() int {
	if c == nil || c.Jules.MaxConcurrentJulesSessions <= 0 {
		return maxConcurrentJulesSessionsDefault
	}
	if c.Jules.MaxConcurrentJulesSessions > maxConcurrentJulesSessionsHardCeiling {
		return maxConcurrentJulesSessionsHardCeiling
	}
	return c.Jules.MaxConcurrentJulesSessions
}

// maxJulesSessionsPerDayDefault is used when JulesConfig.MaxJulesSessionsPerDay is
// unset (<=0). maxJulesSessionsPerDayHardCeiling is the same blast-radius guard as
// maxConcurrentJulesSessionsHardCeiling, applied to creation rate instead of
// concurrency (ADR-004).
const (
	maxJulesSessionsPerDayDefault     = 15
	maxJulesSessionsPerDayHardCeiling = 300
)

// MaxJulesSessionsPerDayOrDefault returns the configured Jules daily-dispatch
// cap, clamped to [1, maxJulesSessionsPerDayHardCeiling]. Falls back to the
// default (15) if unset (<=0) or c is nil.
func (c *Config) MaxJulesSessionsPerDayOrDefault() int {
	if c == nil || c.Jules.MaxJulesSessionsPerDay <= 0 {
		return maxJulesSessionsPerDayDefault
	}
	if c.Jules.MaxJulesSessionsPerDay > maxJulesSessionsPerDayHardCeiling {
		return maxJulesSessionsPerDayHardCeiling
	}
	return c.Jules.MaxJulesSessionsPerDay
}

// taggingClassifierModelDefault is the primary classification model when
// TaggingClassifierConfig.Model is unset.
const taggingClassifierModelDefault = "haiku"

// TaggingClassifierModelOrDefault returns the configured primary classification model,
// falling back to "haiku" when unset or c is nil. Whitespace is trimmed; an empty result
// also falls back to the default (an all-spaces model name would otherwise reach --model).
func (c *Config) TaggingClassifierModelOrDefault() string {
	if c == nil {
		return taggingClassifierModelDefault
	}
	if model := strings.TrimSpace(c.TaggingClassifier.Model); model != "" {
		return model
	}
	return taggingClassifierModelDefault
}

// TaggingClassifierFallbacks returns the configured fallback model hierarchy with blanks
// dropped, or nil when none is configured. Never returns a slice containing the primary —
// a fallback equal to the primary is silently dropped (retrying the identical model twice
// in a row only doubles cost without new information).
func (c *Config) TaggingClassifierFallbacks() []string {
	if c == nil {
		return nil
	}
	primary := c.TaggingClassifierModelOrDefault()
	var out []string
	for _, m := range c.TaggingClassifier.FallbackModels {
		if m = strings.TrimSpace(m); m != "" && m != primary {
			out = append(out, m)
		}
	}
	return out
}

// AutoSpawnReadyItemsOrDefault reports whether "ready" items should be automatically
// dequeued and spawned — in priority order, respecting the WIP cap — the moment a
// slot frees up, without a human manually clicking "Spawn Session". Defaults to true
// (nil or c == nil); pass explicit false to require manual spawning instead.
func (c *Config) AutoSpawnReadyItemsOrDefault() bool {
	if c == nil || c.AutoSpawnReadyItems == nil {
		return true
	}
	return *c.AutoSpawnReadyItems
}

// AnalyticsMaxAgeDaysOrDefault returns the configured max analytics age in days,
// or 90 if not set (zero value).
func (c *Config) AnalyticsMaxAgeDaysOrDefault() int {
	if c.AnalyticsMaxAgeDays <= 0 {
		return 90
	}
	return c.AnalyticsMaxAgeDays
}

// OSCPayloadsAreRedacted returns true when OSC payload redaction is enabled (the default).
// Redaction prevents PII (clipboard contents, window titles, CWD paths) from being stored
// in escape event records. Set EscapeAnalyticsDisableOSCRedaction=true in config to opt out.
func (c *Config) OSCPayloadsAreRedacted() bool {
	return !c.EscapeAnalyticsDisableOSCRedaction
}

// GetClaudeCommand attempts to find the "claude" command in the user's shell
// It checks in the following order:
// 1. Shell alias resolution (proxy-claude, then claude)
// 2. PATH lookup
//
// If both fail, it returns an error.
func (c *Config) GetClaudeCommand() (string, error) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash" // Default to bash if SHELL is not set
	}

	// Try to resolve aliases for both proxy-claude and claude
	candidates := []string{"proxy-claude", "claude", "claude-code", "gemini", "agy"}

	for _, candidate := range candidates {
		// Attempt to get the alias definition from the shell
		var shellCmd string
		if strings.Contains(shell, "zsh") {
			// For zsh, use 'alias <name>' to get the full definition
			shellCmd = fmt.Sprintf("source ~/.zshrc &>/dev/null || true; alias %s 2>/dev/null || which %s 2>/dev/null", candidate, candidate)
		} else if strings.Contains(shell, "bash") {
			// For bash, use 'alias <name>' to get the full definition
			shellCmd = fmt.Sprintf("source ~/.bashrc &>/dev/null || true; alias %s 2>/dev/null || which %s 2>/dev/null", candidate, candidate)
		} else {
			shellCmd = fmt.Sprintf("which %s", candidate)
		}

		cmd := c.executor.Command(shell, "-c", shellCmd)
		output, err := c.executor.Output(cmd)
		if err == nil && len(output) > 0 {
			result := strings.TrimSpace(string(output))
			if result != "" {
				// Check if it's an alias definition
				// Formats:
				// 1. "claude: aliased to /path/to/command" (zsh alias output)
				// 2. "alias proxy-claude='command'" (bash/zsh alias definition)
				// 3. "proxy-claude='command'" (simplified alias format)
				// 4. "/path/to/command" (direct path from which)

				if strings.Contains(result, "aliased to ") {
					// Format: "name: aliased to /path/to/command"
					// Extract everything after "aliased to "
					parts := strings.SplitN(result, "aliased to ", 2)
					if len(parts) == 2 {
						return strings.TrimSpace(parts[1]), nil
					}
				} else if strings.Contains(result, "alias ") {
					// Extract the command from alias definition
					// Pattern: alias name='command' or alias name="command"
					aliasRegex := regexp.MustCompile(`alias\s+\S+\s*=\s*['"](.+?)['"]`)
					matches := aliasRegex.FindStringSubmatch(result)
					if len(matches) > 1 {
						return matches[1], nil
					}
				} else if strings.Contains(result, "=") && (strings.Contains(result, "'") || strings.Contains(result, "\"")) {
					// Format: proxy-claude='command'
					aliasRegex := regexp.MustCompile(`\S+\s*=\s*['"](.+?)['"]`)
					matches := aliasRegex.FindStringSubmatch(result)
					if len(matches) > 1 {
						return matches[1], nil
					}
				} else {
					// It's just a path from 'which'
					return result, nil
				}
			}
		}
	}

	// Fallback: try to find in PATH directly
	for _, candidate := range candidates {
		path, err := c.executor.LookPath(candidate)
		if err == nil {
			return path, nil
		}
	}

	return "", fmt.Errorf("claude command not found in aliases or PATH")
}

// GetAvailablePrograms returns a list of all detected CLI programs.
func (c *Config) GetAvailablePrograms() []string {
	programs := []string{}
	seen := make(map[string]bool)

	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}

	candidates := []string{"proxy-claude", "claude", "claude-code", "gemini", "agy", "aider"}

	for _, candidate := range candidates {
		var shellCmd string
		if strings.Contains(shell, "zsh") {
			shellCmd = fmt.Sprintf("source ~/.zshrc &>/dev/null || true; which %s 2>/dev/null", candidate)
		} else if strings.Contains(shell, "bash") {
			shellCmd = fmt.Sprintf("source ~/.bashrc &>/dev/null || true; which %s 2>/dev/null", candidate)
		} else {
			shellCmd = fmt.Sprintf("which %s", candidate)
		}

		cmd := c.executor.Command(shell, "-c", shellCmd)
		if output, err := c.executor.Output(cmd); err == nil {
			path := strings.TrimSpace(string(output))
			if path != "" && !seen[path] {
				programs = append(programs, path)
				seen[path] = true
			}
		}
	}
	return programs
}

// GetClaudeCommand is a package-level convenience wrapper using the default executor.
// Callers that need a custom executor should use NewConfigWithExecutor(exec).GetClaudeCommand().
func GetClaudeCommand() (string, error) {
	return NewConfig().GetClaudeCommand()
}

// GetAvailablePrograms is a package-level convenience wrapper using the default executor.
// Callers that need a custom executor should use NewConfigWithExecutor(exec).GetAvailablePrograms().
func GetAvailablePrograms() []string {
	return NewConfig().GetAvailablePrograms()
}

func LoadConfig() *Config {
	configDir, err := GetConfigDir()
	if err != nil {
		log.Error("failed to get config directory", "err", err)
		return DefaultConfig()
	}

	configPath := filepath.Join(configDir, ConfigFileName)
	cfg, err := LoadConfigFromPath(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return loadConfigWithDefaultFallback(configPath)
		}
		log.Warn("failed to load config file", "err", err)
		return DefaultConfig()
	}

	return cfg
}

// loadConfigWithDefaultFallback handles a not-yet-created configPath by writing
// DefaultConfig() as the initial file. It takes the same per-path lock saveConfig
// uses (see saveConfigMu's doc comment) and re-checks existence under that lock
// before writing: without the re-check, a caller that observed os.IsNotExist an
// instant before a concurrent, legitimate config.SaveConfig() call (e.g. a test
// seeding a profile) could still land its default-config write *after* that
// real save, silently clobbering it back to defaults. Re-checking under the
// same lock the real save also uses makes the two calls mutually exclusive and
// ordered, so whichever wins the race, the file reflects that decision instead
// of two writers reordering across the check-then-write gap.
func loadConfigWithDefaultFallback(configPath string) *Config {
	pathLock := saveConfigLockFor(configPath)
	pathLock.Lock()
	defer pathLock.Unlock()

	if cfg, err := LoadConfigFromPath(configPath); err == nil {
		return cfg
	}

	defaultCfg := DefaultConfig()
	if saveErr := saveConfigLocked(defaultCfg, configPath); saveErr != nil {
		log.Warn("failed to save default config", "err", saveErr)
	}
	return defaultCfg
}

// saveConfigMu serializes the write-tmp-then-rename sequence in saveConfig,
// keyed per configPath. Without it, two concurrent callers targeting the same
// tmpPath (e.g. two goroutines independently calling
// GetOrCreateEncryptionKey/SaveConfig) can interleave: both os.WriteFile the
// shared tmpPath, then both os.Rename it — the first rename succeeds and
// consumes tmpPath, so the second fails with "no such file or directory" and,
// in tighter interleavings, a torn write leaves config.json holding malformed
// JSON that the next LoadConfig call silently falls back to DefaultConfig()
// over (losing whatever was there). Keyed per path (rather than one global
// mutex) so concurrent saves to different configPaths — e.g. distinct
// per-instance state dirs under state-isolation, see docs/reference/state-isolation.md
// — aren't needlessly serialized against each other.
var saveConfigMu sync.Map //nolint:gochecknoglobals // per-configPath *sync.Mutex, serializes concurrent saveConfig callers sharing the same tmpPath

// saveConfigLockFor returns the *sync.Mutex guarding writes to configPath,
// creating it on first use. LoadOrStore's atomicity is what makes this safe
// under concurrent callers racing to lock the same never-before-seen path.
func saveConfigLockFor(configPath string) *sync.Mutex {
	lock, _ := saveConfigMu.LoadOrStore(configPath, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

// saveConfig saves the configuration to disk atomically via a temp-file rename.
// Accepts an optional explicit path; when omitted the path is derived from GetConfigDir().
func saveConfig(config *Config, paths ...string) error {
	var configPath string
	if len(paths) > 0 && paths[0] != "" {
		configPath = paths[0]
	} else {
		configDir, err := GetConfigDir()
		if err != nil {
			return fmt.Errorf("failed to get config directory: %w", err)
		}
		if err := os.MkdirAll(configDir, 0750); err != nil {
			return fmt.Errorf("failed to create config directory: %w", err)
		}
		configPath = filepath.Join(configDir, ConfigFileName)
	}

	pathLock := saveConfigLockFor(configPath)
	pathLock.Lock()
	defer pathLock.Unlock()

	return saveConfigLocked(config, configPath)
}

// saveConfigLocked performs the marshal + write-tmp-then-rename sequence.
// Callers must hold saveConfigLockFor(configPath) — factored out so
// loadConfigWithDefaultFallback can share the same critical section as
// saveConfig without re-entering (and deadlocking on) the same mutex.
func saveConfigLocked(config *Config, configPath string) (saveErr error) {
	start := time.Now()
	var fsyncTook time.Duration
	// Only successful saves are recorded: a failure before the fsync would add a 0ms sample.
	defer func() {
		if saveErr == nil {
			recordSave(time.Since(start), fsyncTook)
			notifySaved()
		}
	}()
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	// Write to a uniquely-named temp file in the same directory, then rename
	// for atomicity. The name must be unique per call (os.CreateTemp's random
	// suffix) rather than a fixed "config.json.tmp": two concurrent saveConfig
	// calls targeting the same directory previously raced on that shared name,
	// each truncating the other's in-progress write via O_TRUNC, corrupting the
	// JSON, and racing os.Rename against a tmpPath the other had already moved.
	// The pathLock above still serializes callers so the final rename order
	// matches call order instead of being left to goroutine scheduling.
	tmpFile, err := os.CreateTemp(filepath.Dir(configPath), filepath.Base(configPath)+".*.tmp")
	if err != nil {
		return fmt.Errorf("failed to create temp config file: %w", err)
	}
	tmpPath := tmpFile.Name()
	// os.CreateTemp creates the file 0600; match the previous os.WriteFile mode
	// so the renamed config.json keeps its historical permissions.
	chmodErr := tmpFile.Chmod(0644)
	_, writeErr := tmpFile.Write(data)
	// Sync before rename so a power loss cannot leave a zero-length config.json.
	syncStart := time.Now()
	syncErr := syncFile(tmpFile)
	fsyncTook = time.Since(syncStart)
	closeErr := tmpFile.Close()
	if chmodErr != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to chmod temp config: %w", chmodErr)
	}
	if writeErr != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to write temp config: %w", writeErr)
	}
	if syncErr != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to sync temp config: %w", syncErr)
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to write temp config: %w", closeErr)
	}
	backupUnparsableConfig(configPath)
	if err := os.Rename(tmpPath, configPath); err != nil {
		_ = os.Remove(tmpPath) // best-effort cleanup
		return fmt.Errorf("failed to rename config: %w", err)
	}
	return nil
}

// backupUnparsableConfig copies an existing config.json that is not valid JSON to a
// timestamped sibling before it is replaced, so a save can never silently destroy
// the only copy of a hand-edited file that failed to parse.
func backupUnparsableConfig(configPath string) {
	// #nosec G304 -- configPath is built from GetConfigDir() and ConfigFileName.
	data, err := os.ReadFile(configPath)
	if err != nil || len(data) == 0 || json.Valid(data) {
		return
	}
	backup := fmt.Sprintf("%s.unparsable-%020d", configPath, time.Now().UnixNano())
	if err := os.WriteFile(backup, data, 0o600); err != nil {
		log.Warn("failed to back up unparsable config", "path", configPath, "err", err)
		return
	}
	log.Warn("config.json did not parse; saved a backup before overwriting", "backup", backup)
	pruneUnparsableBackups(configPath, maxUnparsableBackups)
}

// maxUnparsableBackups bounds how many config.json.unparsable-* copies are kept.
const maxUnparsableBackups = 5

// pruneUnparsableBackups deletes all but the newest keep backups (names sort by timestamp).
func pruneUnparsableBackups(configPath string, keep int) {
	matches, err := filepath.Glob(configPath + ".unparsable-*")
	if err != nil || len(matches) <= keep {
		return
	}
	sort.Strings(matches)
	for _, old := range matches[:len(matches)-keep] {
		_ = os.Remove(old)
	}
}

var (
	saveObserversMu sync.Mutex //nolint:gochecknoglobals // guards saveObservers
	saveObservers   []func()   //nolint:gochecknoglobals // process-wide config.json save hooks
)

// OnSaved registers fn to run after every successful config.json save. fn runs
// on the saving goroutine under the save lock, so it must be fast and must not save config.
func OnSaved(fn func()) {
	saveObserversMu.Lock()
	defer saveObserversMu.Unlock()
	saveObservers = append(saveObservers, fn)
}

func notifySaved() {
	saveObserversMu.Lock()
	fns := append([]func(){}, saveObservers...)
	saveObserversMu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// SaveConfig exports the saveConfig function for use by other packages.
func SaveConfig(config *Config) error {
	return saveConfig(config)
}

// updateConfigMu holds one *sync.Mutex per config path. It is the OUTER lock of
// UpdateConfig and must stay distinct from saveConfigMu: saveConfig takes that
// one itself and sync.Mutex is not reentrant.
var updateConfigMu sync.Map //nolint:gochecknoglobals // per-configPath *sync.Mutex

// UpdateConfig is an atomic read-modify-write of config.json: it holds a per-path
// lock across LoadConfig, fn and the save, so two UpdateConfig callers cannot lose
// each other's change. fn must not call anything that saves through UpdateConfig on its
// own (SetFeatureFlag and the other persisting setters, a fresh UpdateConfig): the
// per-path lock is not reentrant, so that waits forever. Use the in-memory Apply* methods;
// GetOrCreateEncryptionKey and GetOrCreateClaimantHostID are safe on fn's config because
// they defer the save to this call.
func UpdateConfig(fn func(*Config) error) error {
	txn, cfg, err := BeginUpdate()
	if err != nil {
		return err
	}
	defer txn.Close()
	if err := fn(cfg); err != nil {
		return err
	}
	return txn.Commit()
}

// persistChange applies one edit to c in memory and to the config.json on disk under
// UpdateConfig, so it merges with concurrent writers and never replaces an
// unparsable file. apply must be idempotent and touch only the fields it owns.
func (c *Config) persistChange(apply func(*Config)) error {
	apply(c)
	return UpdateConfig(func(f *Config) error {
		apply(f)
		return nil
	})
}

// ConfigUpdate is a held read-modify-write of config.json; see BeginUpdate.
type ConfigUpdate struct {
	mu         *sync.Mutex
	configPath string
	cfg        *Config
	done       bool
}

// BeginUpdate loads config.json under the per-path update lock and returns it with a
// transaction that holds the lock until Commit or Close. Only a missing file starts
// from defaults; an unreadable or half-written one is refused, so a save after a parse
// error can never replace the file with defaults. Close is safe to defer after Commit.
func BeginUpdate() (*ConfigUpdate, *Config, error) {
	configDir, err := GetConfigDir()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get config directory: %w", err)
	}
	if err := os.MkdirAll(configDir, 0750); err != nil {
		return nil, nil, fmt.Errorf("failed to create config directory: %w", err)
	}
	configPath := filepath.Join(configDir, ConfigFileName)

	lock, _ := updateConfigMu.LoadOrStore(configPath, &sync.Mutex{})
	mu := lock.(*sync.Mutex)
	mu.Lock()

	cfg, err := LoadConfigFromPath(configPath)
	if err != nil && configFileIsBlank(configPath) {
		// A zero-byte (or whitespace-only) file holds nothing to lose; treat it like a missing one.
		err = os.ErrNotExist
	}
	if err != nil {
		if !os.IsNotExist(err) {
			mu.Unlock()
			return nil, nil, fmt.Errorf("refusing to update %s because it cannot be read or parsed (%v); fix the JSON, or move the file aside to start from defaults, then retry", configPath, err)
		}
		cfg = DefaultConfig()
	}
	cfg.inUpdate = true
	return &ConfigUpdate{mu: mu, configPath: configPath, cfg: cfg}, cfg, nil
}

// configFileIsBlank reports whether path exists and holds only whitespace.
func configFileIsBlank(path string) bool {
	// #nosec G304 -- path is built from GetConfigDir() and ConfigFileName.
	data, err := os.ReadFile(path)
	return err == nil && len(strings.TrimSpace(string(data))) == 0
}

// Commit saves the config this update returned and releases the lock.
func (u *ConfigUpdate) Commit() error {
	if u.done {
		return fmt.Errorf("config update already finished")
	}
	defer u.Close()
	return saveConfig(u.cfg, u.configPath)
}

// Close releases the lock without saving; a no-op after Commit.
func (u *ConfigUpdate) Close() {
	if u.done {
		return
	}
	u.done = true
	u.cfg.inUpdate = false
	u.mu.Unlock()
}

// QuotaIsConfigured reports whether the operator has set quota values: the page
// stamped QuotaConfiguredAt, or a hand edit made Quota differ from the defaults.
func (c *Config) QuotaIsConfigured() bool {
	if c.QuotaConfiguredAt != nil {
		return true
	}
	return !reflect.DeepEqual(c.Quota, QuotaConfig{}.QuotaConfigOrDefault())
}

// GitBackendCohortsConfig is the raw cohort-name -> mode map from config.json. Decoding is
// tolerant so one malformed entry cannot fail the whole config load (which would reset
// every other setting to defaults): non-string values keep their key with the raw JSON text
// as the value, which session/gitwiring.ParseCohortMap rejects with a WARN naming the key,
// and a null or non-object value decodes to an empty map.
type GitBackendCohortsConfig map[string]string

// UnmarshalJSON implements json.Unmarshaler; it never returns an error.
func (g *GitBackendCohortsConfig) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil || len(raw) == 0 {
		*g = nil
		return nil
	}
	out := make(GitBackendCohortsConfig, len(raw))
	for k, v := range raw {
		var str string
		if err := json.Unmarshal(v, &str); err != nil {
			str = string(v)
		}
		out[k] = str
	}
	*g = out
	return nil
}

// LoadConfigFromPath loads and parses a config file from an explicit path.
// Returns the config and any error encountered.
func LoadConfigFromPath(path string) (*Config, error) {
	countConfigRead(path)
	// #nosec G304 -- all callers pass paths built from config.GetConfigDir() plus a
	// fixed "config.json" filename, not caller/user-controlled input.
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	cfg := Config{UnfinishedCaches: DefaultUnfinishedCaches()}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}

	upgradeLegacyLogRotation(&cfg)

	// Apply zero-value defaults for newly-added fields.
	if cfg.KeyCategories == nil {
		cfg.KeyCategories = getDefaultKeyCategories()
	}
	if cfg.SessionDefaults.Profiles == nil {
		cfg.SessionDefaults.Profiles = make(map[string]ProfileDefaults)
	}
	if cfg.SessionDefaults.EnvVars == nil {
		cfg.SessionDefaults.EnvVars = make(map[string]string)
	}
	if cfg.SessionDefaults.Tags == nil {
		cfg.SessionDefaults.Tags = []string{}
	}
	if cfg.SessionDefaults.DirectoryRules == nil {
		cfg.SessionDefaults.DirectoryRules = []DirectoryRule{}
	}
	if cfg.SessionDefaults.Aliases == nil {
		cfg.SessionDefaults.Aliases = []AliasConfig{}
	}
	if cfg.SessionDefaults.Programs == nil {
		cfg.SessionDefaults.Programs = []ProgramConfig{}
	}
	if cfg.ConfigVersion == 0 {
		cfg.ConfigVersion = 1
	}

	// Apply defaults for escape analytics fields.
	if cfg.EscapeAnalyticsCaptureLevel == "" {
		cfg.EscapeAnalyticsCaptureLevel = "summary"
	}
	if cfg.EscapeAnalyticsSamplingRate == nil {
		defaultRate := 1.0
		cfg.EscapeAnalyticsSamplingRate = &defaultRate
	}
	if cfg.EscapeAnalyticsMaxRowsPerSession == 0 {
		cfg.EscapeAnalyticsMaxRowsPerSession = 10000
	}
	if cfg.EscapeAnalyticsRetentionDays == 0 {
		cfg.EscapeAnalyticsRetentionDays = 2
	}

	// Validate escape analytics fields.
	switch cfg.EscapeAnalyticsCaptureLevel {
	case "full", "summary", "off":
		// valid
	default:
		cfg.EscapeAnalyticsCaptureLevel = "summary"
	}
	if *cfg.EscapeAnalyticsSamplingRate < 0 {
		zero := 0.0
		cfg.EscapeAnalyticsSamplingRate = &zero
	}
	if *cfg.EscapeAnalyticsSamplingRate > 1.0 {
		one := 1.0
		cfg.EscapeAnalyticsSamplingRate = &one
	}

	cfg.sanitizeTriageSplit()

	// Normalize RetryPolicy.Backoff at load time: an illegal/typo'd value would
	// otherwise silently behave identically to "exponential" forever with no
	// signal that the field doesn't do anything.
	cfg.RetryPolicy.Backoff = cfg.RetryPolicy.BackoffOrWarn()

	// Unmarshaling produces a zero Config with no executor; initialize it now
	// so GetClaudeCommand / GetAvailablePrograms don't panic on nil executor.
	cfg.executor = newTimeoutCommandExecutor(5 * time.Second)

	cfg.Capacity = cfg.Capacity.CapacityConfigOrDefault()
	cfg.ContextHealth = cfg.ContextHealth.ContextHealthConfigOrDefault()
	cfg.HandoffSummary = cfg.HandoffSummary.HandoffSummaryConfigOrDefault()
	cfg.Quota = cfg.Quota.QuotaConfigOrDefault()

	// Apply environment variable overrides (never log the value).
	if v := os.Getenv("ANTHROPIC_API_KEY"); v != "" {
		cfg.AnthropicAPIKey = v
	}
	if v := os.Getenv("SLACK_WEBHOOK_URL"); v != "" {
		cfg.slackWebhookURLOverride = v
	}
	if v := os.Getenv("SLACK_SIGNING_SECRET"); v != "" {
		cfg.slackSigningSecretOverride = v
	}

	return &cfg, nil
}

// getDefaultKeyCategories returns the default key category mappings
func getDefaultKeyCategories() map[string]string {
	return map[string]string{
		// Session Management
		"n":     "Session Management",
		"D":     "Session Management",
		"enter": "Session Management",
		"c":     "Session Management",
		"r":     "Session Management",

		// Git Integration
		"g": "Git Integration",
		"P": "Git Integration",

		// Navigation
		"up":    "Navigation",
		"down":  "Navigation",
		"left":  "Navigation",
		"right": "Navigation",
		"j":     "Navigation",
		"k":     "Navigation",
		"h":     "Navigation",
		"l":     "Navigation",
		"/":     "Navigation",
		"s":     "Navigation",

		// Organization
		"f":     "Organization",
		"C":     "Organization",
		"space": "Organization",

		// System
		"tab": "System",
		"?":   "System",
		"q":   "System",
		"esc": "System",
	}
}

// GetKeyCategoryForKey returns the category for a specific key, or empty string if not found
func (c *Config) GetKeyCategoryForKey(key string) string {
	if c.KeyCategories == nil {
		return ""
	}
	return c.KeyCategories[key]
}

// SetKeyCategory updates the category for a specific key
func (c *Config) SetKeyCategory(key, category string) {
	if c.KeyCategories == nil {
		c.KeyCategories = make(map[string]string)
	}
	c.KeyCategories[key] = category
}

// RemoveKeyCategory removes the category mapping for a specific key
func (c *Config) RemoveKeyCategory(key string) {
	if c.KeyCategories != nil {
		delete(c.KeyCategories, key)
	}
}

// GetOrCreateEncryptionKey returns the 32-byte AES-256-GCM key for local data encryption.
// Generates and persists a new key on first call. Non-fatal errors during save are logged.
func (c *Config) GetOrCreateEncryptionKey() ([]byte, error) {
	c.lazyMu.Lock()
	defer c.lazyMu.Unlock()

	if c.MachineEncryptionKey != "" {
		data, err := base64.StdEncoding.DecodeString(c.MachineEncryptionKey)
		if err == nil && len(data) == 32 {
			return data, nil
		}
		// If existing key is invalid, regenerate
		log.WarningLog().Printf("[Config] existing encryption key is invalid, regenerating")
	}

	// Generate new 32-byte key
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("generate encryption key: %w", err)
	}

	c.MachineEncryptionKey = base64.StdEncoding.EncodeToString(key)

	if c.inUpdate {
		return key, nil // BeginUpdate's Commit saves it
	}
	// Persist to disk; non-fatal if it fails. A valid key another writer stored
	// first wins, so data encrypted by either process stays readable.
	if err := UpdateConfig(func(f *Config) error {
		if data, derr := base64.StdEncoding.DecodeString(f.MachineEncryptionKey); derr == nil && len(data) == 32 {
			c.MachineEncryptionKey = f.MachineEncryptionKey
			key = data
			return nil
		}
		f.MachineEncryptionKey = c.MachineEncryptionKey
		return nil
	}); err != nil {
		log.WarningLog().Printf("[Config] failed to persist encryption key: %v", err)
	}

	return key, nil
}

// GetOrCreateClaimantHostID returns this process/config directory's stable ClaimantHostID,
// generating and persisting a new random UUID on first call. See the ClaimantHostID field
// doc comment for what this identifier is (and is not) used for.
func (c *Config) GetOrCreateClaimantHostID() (string, error) {
	c.lazyMu.Lock()
	defer c.lazyMu.Unlock()

	if c.ClaimantHostID != "" {
		return c.ClaimantHostID, nil
	}

	c.ClaimantHostID = uuid.New().String()
	if c.inUpdate {
		return c.ClaimantHostID, nil // BeginUpdate's Commit saves it
	}

	// Persist to disk; non-fatal if it fails. An ID another writer stored first wins.
	if err := UpdateConfig(func(f *Config) error {
		if f.ClaimantHostID != "" {
			c.ClaimantHostID = f.ClaimantHostID
			return nil
		}
		f.ClaimantHostID = c.ClaimantHostID
		return nil
	}); err != nil {
		log.WarningLog().Printf("[Config] failed to persist claimant host id: %v", err)
	}

	return c.ClaimantHostID, nil
}

// SlackWebhookURLOverride returns the SLACK_WEBHOOK_URL environment variable
// value captured at load time, or "" if it was unset. Exported because
// server/services (which resolves the effective Slack webhook URL per
// ADR-001: env override first, else decrypt the stored ciphertext) cannot
// read the unexported slackWebhookURLOverride field directly.
func (c *Config) SlackWebhookURLOverride() string {
	return c.slackWebhookURLOverride
}

// SlackSigningSecretOverride returns the SLACK_SIGNING_SECRET environment
// variable value captured at load time, or "" if it was unset. See
// SlackWebhookURLOverride for why this getter exists.
func (c *Config) SlackSigningSecretOverride() string {
	return c.slackSigningSecretOverride
}

// FeaturePiSupport gates pi-coding-agent-specific surfaces (program picker entry,
// resume-flag injection, approval-extension parity) behind an explicit opt-in.
// See project_plans/pi-support/implementation/plan.md, Epic 2.1.
const FeaturePiSupport = "pi-support"

// FeatureAppScrollForwardingClaude gates forwarding Claude Code's own PageUp
// scroll keybinding into its fullscreen conversation view (instead of relying
// solely on tmux-native scrollback capture) for eligible Claude Code sessions
// -- eligibility itself is AppScrollGate's job, this flag is the independent
// kill switch on top of it. On by default (flagsvc registry; Config.GetFeatureFlag
// returns only the raw persisted value, false when unset), live-settable, never an env var
// (Risk Control's "Feature flags" bullet). See
// project_plans/app-scrollback-forwarding/implementation/plan.md, Epic 1.5.
// Scoped per-adapter deliberately: the future pi/agy equivalents
// (":pi"/":agy") are separate flag keys, not covered by this one.
const FeatureAppScrollForwardingClaude = "terminal:app-scrollback-forwarding:claude"

// FeatureWebhookManagement gates the webhook-registration management API.
const FeatureWebhookManagement = "webhook_management"

// FeaturePasskeyProxy enables passkeys on the trusted-proxy origins listed in
// STAPLER_SQUAD_TRUSTED_PROXY_HOSTS: registration from a signed-in session only,
// one RP ID per proxy host, 12-hour sessions. Off by default and read once at
// startup (it is not in the live flag registry), so changing it needs a restart.
// See docs/how-to/sign-in-through-a-trusted-proxy.md.
const FeaturePasskeyProxy = "passkey_proxy_enabled"

// GetFeatureFlag returns the persisted enabled state of the named feature flag.
// Absent key returns false — all feature flags default to disabled.
// Currently recognized flags:
//
//	"backlog" — enables the Backlog tab and backlog lifecycle controller.
//	"webhook_triggers" — registers POST /webhooks/github and POST /webhooks/generic/{slug}.
//	"pr_event_webhooks" — reacts to check_run/workflow_run/pull_request_review/issue_comment
//	  GitHub deliveries on /webhooks/github by immediately reconciling a matching pr_pending
//	  item, instead of waiting for PRStatusPoller's next tick. Independently toggleable from
//	  "webhook_triggers", but has no effect unless "webhook_triggers" is also enabled (that
//	  flag gates whether the route is registered at all).
//	"inbox_pr_watch" (FeatureInboxPRWatch) — PR-watch inbox consumer: polls the gh-signal
//	  inbox and steers idle ad-hoc PR sessions on new PR activity. Off by default.
//	"passkey_proxy_enabled" (FeaturePasskeyProxy) — passkey sign-in on trusted proxy origins; read at startup.
//	"webhook_management" (FeatureWebhookManagement) — registers the credential-authenticated
//	  webhook-registration API under /api/integrations/webhooks/v1/. Off by default, and its
//	  reconcile refuses to create endpoints unless "webhook_triggers" is also on.
//	"pi-support" (FeaturePiSupport) — pi-coding-agent support, off by default.
//	"terminal:app-scrollback-forwarding:claude" (FeatureAppScrollForwardingClaude) —
//	  app-scrollback forwarding for Claude Code sessions, on by default in the registry (raw value here is false when unset).
func (c *Config) GetFeatureFlag(name string) bool {
	if c == nil || c.FeatureFlags == nil {
		return false
	}
	return c.FeatureFlags[name]
}

// GetFeatureFlagWithDefault returns the persisted enabled state of the named feature
// flag, or defaultValue if it has never been explicitly set. Unlike GetFeatureFlag
// (every absent flag defaults to false), this lets one flag graduate to "on by
// default" — e.g. terminal:resync-exec-gate-fast-lane (2026-08-25: an unset default
// left resync-triggered resizes contending on the shared 5s-timeout exec-gate pool,
// which can exceed the client's 4s stall watchdog and force a disconnect+reconnect;
// the fast lane's dedicated 3s-budget pool exists specifically to avoid this) —
// while every other flag keeps defaulting to false via GetFeatureFlag. An explicit
// persisted false still opts back out; only a genuinely absent key falls through to
// defaultValue.
func (c *Config) GetFeatureFlagWithDefault(name string, defaultValue bool) bool {
	if c == nil || c.FeatureFlags == nil {
		return defaultValue
	}
	v, ok := c.FeatureFlags[name]
	if !ok {
		return defaultValue
	}
	return v
}

// SetFeatureFlag sets the named feature flag and persists the config to disk.
func (c *Config) SetFeatureFlag(name string, value bool) error {
	return c.persistChange(func(t *Config) { t.ApplyFeatureFlag(name, value) })
}

// ApplyFeatureFlag sets the named flag in memory only. Use it inside
// UpdateConfig, which saves once itself; SetFeatureFlag there would fsync twice.
func (c *Config) ApplyFeatureFlag(name string, value bool) {
	if c.FeatureFlags == nil {
		c.FeatureFlags = make(map[string]bool)
	}
	c.FeatureFlags[name] = value
}

// DeleteFeatureFlag removes the named flag entirely — a reader using
// GetFeatureFlagWithDefault falls back to its default again — and persists
// the config to disk.
func (c *Config) DeleteFeatureFlag(name string) error {
	return c.persistChange(func(t *Config) { t.RemoveFeatureFlag(name) })
}

// RemoveFeatureFlag deletes the named flag in memory only (see ApplyFeatureFlag).
func (c *Config) RemoveFeatureFlag(name string) {
	delete(c.FeatureFlags, name)
}

// GetFeatureFlagOverride reports the explicitly-persisted value of the named
// feature flag: (value, true) when a key exists in FeatureFlags, (false,
// false) when it's never been set. Distinguishes "explicitly false" from
// "falling through to a default" for status/UI surfaces — GetFeatureFlag and
// GetFeatureFlagWithDefault collapse that distinction on purpose.
func (c *Config) GetFeatureFlagOverride(name string) (value bool, ok bool) {
	if c == nil || c.FeatureFlags == nil {
		return false, false
	}
	value, ok = c.FeatureFlags[name]
	return value, ok
}

// GetFeatureFlagScopedOverride reports the explicitly-persisted value of name at
// scope: (value, true) when that scope key exists, (false, false) otherwise.
func (c *Config) GetFeatureFlagScopedOverride(name, scope string) (value bool, ok bool) {
	if c == nil {
		return false, false
	}
	value, ok = c.FeatureFlagScopes[name][scope]
	return value, ok
}

// GetFeatureFlagScoped resolves name at scope: the scope's explicit value wins,
// then the explicit global value, then defaultValue.
func (c *Config) GetFeatureFlagScoped(name, scope string, defaultValue bool) bool {
	if v, ok := c.GetFeatureFlagScopedOverride(name, scope); ok {
		return v
	}
	return c.GetFeatureFlagWithDefault(name, defaultValue)
}

// FeatureFlagScopeOverrides returns a copy of every explicit scope value of name.
func (c *Config) FeatureFlagScopeOverrides(name string) map[string]bool {
	if c == nil || len(c.FeatureFlagScopes[name]) == 0 {
		return nil
	}
	out := make(map[string]bool, len(c.FeatureFlagScopes[name]))
	for k, v := range c.FeatureFlagScopes[name] {
		out[k] = v
	}
	return out
}

// SetFeatureFlagScope persists an explicit value of name at scope.
func (c *Config) SetFeatureFlagScope(name, scope string, value bool) error {
	return c.persistChange(func(t *Config) { t.ApplyFeatureFlagScope(name, scope, value) })
}

// ApplyFeatureFlagScope sets name at scope in memory only (see ApplyFeatureFlag).
func (c *Config) ApplyFeatureFlagScope(name, scope string, value bool) {
	if c.FeatureFlagScopes == nil {
		c.FeatureFlagScopes = make(map[string]map[string]bool)
	}
	if c.FeatureFlagScopes[name] == nil {
		c.FeatureFlagScopes[name] = make(map[string]bool)
	}
	c.FeatureFlagScopes[name][scope] = value
}

// DeleteFeatureFlagScope removes the explicit value of name at scope (inherit)
// and persists. An emptied flag entry, and then an emptied map, is dropped so
// the file returns to its previous-version shape.
func (c *Config) DeleteFeatureFlagScope(name, scope string) error {
	return c.persistChange(func(t *Config) { t.RemoveFeatureFlagScope(name, scope) })
}

// RemoveFeatureFlagScope deletes name at scope in memory only (see ApplyFeatureFlag).
func (c *Config) RemoveFeatureFlagScope(name, scope string) {
	delete(c.FeatureFlagScopes[name], scope)
	if len(c.FeatureFlagScopes[name]) == 0 {
		delete(c.FeatureFlagScopes, name)
	}
	if len(c.FeatureFlagScopes) == 0 {
		c.FeatureFlagScopes = nil
	}
}

// ImportSessionEnabled reports whether the import-external-session feature
// (Phase 1: ssq-mux single-session import) is enabled. Unlike GetFeatureFlag,
// this is a plain environment variable rather than a persisted config flag —
// the feature involves signaling live, unmanaged processes (SIGSTOP/SIGCONT)
// outside Stapler Squad's own supervision, so it defaults to a deliberate,
// explicit opt-in per deployment/session rather than a UI-toggleable
// persisted setting. Re-read on every call (not cached) so it can be flipped
// without a server restart, matching the re-read behavior of GetFeatureFlag.
func ImportSessionEnabled() bool {
	return os.Getenv("STAPLER_SQUAD_ENABLE_SESSION_IMPORT") == "true"
}

// TmuxLifecycleV2Enabled reports whether control_mode.go's consolidated
// classifyControlModeExit path is enabled. Defaults to false since
// control_mode.go is the default, systemd-deployed backend every running
// session uses — this migration ships as an opt-in for one release rather
// than switching every session's classification path on the next restart.
func TmuxLifecycleV2Enabled() bool {
	return os.Getenv("STAPLER_SQUAD_TMUX_LIFECYCLE_V2") == "true"
}
