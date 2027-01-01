package featureflags

import (
	"github.com/tstapler/stapler-squad/config"
)

// sddDefaultPipelineFlagName is shared between the flag registry (feature_flag_specs.go) below and
// CreateBacklogItem's default-resolution branch (backlog_service_lifecycle.go)
// so the flag name can't drift between where it's declared and where it's
// read.
const SddDefaultPipelineFlagName = "backlog:sdd-default-pipeline"

// workspacePeersNudgeFlagName is shared between the flag registry (feature_flag_specs.go) below and
// workspacePeersBlockFor below so the flag name can't drift between where it's declared and
// where it's read.
const WorkspacePeersNudgeFlagName = "session:workspace-peers-nudge"

// CrossHostClaimDedupFlagName gates every cross-host claim check. Off by
// default: with it off, creation and dequeue behave exactly as they did before
// the claim substrate existed. Claim recording (Storage.CreateBacklogItem) is
// always on.
const CrossHostClaimDedupFlagName = "cross_host_claim_dedup"

// backlogFlagName gates every BacklogService RPC (server.go's feature-flag interceptor).
const BacklogFlagName = "backlog"

// terminalResyncCorrelationIDFlagName is shared between the flag registry (feature_flag_specs.go) below and
// handleCurrentPaneRequest's resync_id echo (connectrpc_websocket.go) so the flag name
// can't drift between where it's declared and where it's read.
const TerminalResyncCorrelationIDFlagName = "terminal:resync-correlation-id"

// terminalResyncSkipStaleDimensionSlowpathFlagName is shared between the flag registry (feature_flag_specs.go)
// below and handleCurrentPaneRequest's stale-dimension skip branch (connectrpc_websocket.go)
// so the flag name can't drift between where it's declared and where it's read.
const TerminalResyncSkipStaleDimensionSlowpathFlagName = "terminal:resync-skip-stale-dimension-slowpath"

// terminalResyncExecGateFastLaneFlagName is shared between the flag registry (feature_flag_specs.go) below and
// currentResyncOptions' UseFastLane field (wsconn/connectrpc_websocket.go) so the flag name can't
// drift between where it's declared and where it's read. session/pane/capture.go duplicates
// this literal (as terminalResyncExecGateFastLaneFlagName there too) rather than importing it,
// since session cannot import server/services without creating an import cycle — keep both
// in sync if this flag is ever renamed.
const TerminalResyncExecGateFastLaneFlagName = "terminal:resync-exec-gate-fast-lane"

// terminalResyncCompressionFlagName is shared between the flag registry (feature_flag_specs.go) below and
// writeCurrentPaneResponse's envelope-compression branch (connectrpc_websocket.go) so the
// flag name can't drift between where it's declared and where it's read.
const TerminalResyncCompressionFlagName = "terminal:resync-compression"

// terminalResyncVisibilityScopeFlagName, terminalResyncStaggerFlagName, and
// terminalResyncBatchingFlagName are pure client-side concerns (see
// connectrpc_websocket_test.go's allTerminalResyncFlagNames doc comment) with no Go
// production call site to share a constant with — they're named here purely for
// consistency with the other four terminal:resync-* flags above, and so
// the flag registry (feature_flag_specs.go)/allTerminalResyncFlagNames reference one declaration instead of a
// raw string literal.
const TerminalResyncVisibilityScopeFlagName = "terminal:resync-visibility-scope"

const TerminalResyncStaggerFlagName = "terminal:resync-stagger"

const TerminalResyncBatchingFlagName = "terminal:resync-batching"

// terminalAppScrollForwardingClaudeFlagName mirrors
// config.FeatureAppScrollForwardingClaude so the flag registry (feature_flag_specs.go) below doesn't
// duplicate the literal -- see config/config.go for the flag's full
// documentation and
// project_plans/app-scrollback-forwarding/implementation/plan.md, Epic 1.5.
const TerminalAppScrollForwardingClaudeFlagName = config.FeatureAppScrollForwardingClaude

// GithubIssueProgressCommentsFlagName gates the in_progress and review comments on the linked GitHub issue.
const GithubIssueProgressCommentsFlagName = "github_issue_progress_comments"

// UpdateCheckFlagName is opt-in: the check contacts api.github.com.
const UpdateCheckFlagName = "changelog:update-check"

// ChangelogFlagName gates the changelog route, API and update badge.
const ChangelogFlagName = "changelog"

const CompletionReviewerFlagName = "backlog:completion-reviewer"

// TerminalWriteLeaseFlagName is the flag behind the per-instance terminal write lease (global only, default on).
const TerminalWriteLeaseFlagName = "terminal_write_lease"

// HiddenSessionReadonlyGuardsFlagName is the live escape hatch for the unary write guards (global only, default on).
const HiddenSessionReadonlyGuardsFlagName = "hidden_session_readonly_guards"

const HiddenSessionReplyFlagName = "hidden_session_reply"

// EpicItemsFlagName gates epic items: creating them, running their planner and dispatching their
// children.
const EpicItemsFlagName = "epic_items_enabled"

// EpicIntegrationChildFlagName gates auto-creation of an epic's integration child.
const EpicIntegrationChildFlagName = "epic_integration_child_enabled"

// SSHCommandRemotesFlagName gates remotes of kind command and stdio. It is read from the config file only
// (Spec.ConfigOnly), so no listener caller can turn it on.
const SSHCommandRemotesFlagName = "ssh_command_remotes"

// SSHConfigRemotesFlagName gates remotes of kind sshconfig. Config file only, like SSHCommandRemotesFlagName.
const SSHConfigRemotesFlagName = "ssh_config_remotes"

// SessionMoveFlagName gates moving a session to a paired peer. Config file only (Spec.ConfigOnly).
const SessionMoveFlagName = "session_move"

// PeerWriteChannelFlagName gates the signed peer write channel: pairing and move endpoints answer 404
// while it is off. Config file only (Spec.ConfigOnly), so no listener caller can turn it on.
const PeerWriteChannelFlagName = "peer_write_channel"

// ReviewQueuePrefetchFlagName gates the server's prewarm stream (CurrentPaneRequest.prewarm) as well
// as the web client's neighbour warming, so a client cannot prewarm while the flag is off.
const ReviewQueuePrefetchFlagName = "review_queue_prefetch"

// ReviewQueueDenseLayoutFlagName selects the compact review queue layout. Read by the web client only.
const ReviewQueueDenseLayoutFlagName = "review_queue_dense_layout"

// PWAInstallPromptFlagName shows the install card and, on iOS, the install steps in push settings.
// Read by the web client only.
const PWAInstallPromptFlagName = "pwa_install_prompt"

// ReviewQueueSnapshotFirstFlagName is a deprecated no-op (ADR-042), kept registered so stored overrides
// do not break.
const ReviewQueueSnapshotFirstFlagName = "review_queue_snapshot_first"
