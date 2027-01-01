package backend

import (
	"bufio"
	"os"
	"regexp"
	"time"
)

// BackendFeature represents a single backend endpoint discovered from proto or marker scanning.
// Proto-derived entries have ProtoFile set; HTTP handler entries have HTTPMethod and HTTPPath set.
type BackendFeature struct {
	ID           string    `json:"id"`
	Type         string    `json:"type"`
	Service      string    `json:"service"`
	Method       string    `json:"method"`
	ProtoFile    string    `json:"protoFile,omitempty"`
	HTTPMethod   string    `json:"httpMethod,omitempty"`
	HTTPPath     string    `json:"httpPath,omitempty"`
	MarkerFound  bool      `json:"markerFound"`
	HandlerFile  string    `json:"handlerFile,omitempty"`
	Tested       bool      `json:"tested"`
	TestIDs      []string  `json:"testIds"`
	LastModified time.Time `json:"lastModified"`
}

// methodToID maps proto RPC method names to their canonical feature IDs.
var methodToID = map[string]string{ //nolint:gochecknoglobals
	"CreateSession":             "session:create",
	"GetSession":                "session:get",
	"UpdateSession":             "session:update",
	"DeleteSession":             "session:delete",
	"ListSessions":              "session:list",
	"WatchSessions":             "session:watch",
	"StreamTerminal":            "session:stream-terminal",
	"GetSessionDiff":            "session:get-diff",
	"GetVCSStatus":              "session:get-vcs-status",
	"GetReviewQueue":            "review-queue:get",
	"AcknowledgeSession":        "session:acknowledge",
	"GetLogs":                   "logs:get",
	"WatchReviewQueue":          "review-queue:watch",
	"LogUserInteraction":        "interaction:log",
	"GetClaudeConfig":           "claude-config:get",
	"ListClaudeConfigs":         "claude-config:list",
	"UpdateClaudeConfig":        "claude-config:update",
	"ListClaudeHistory":         "history:list",
	"GetClaudeHistoryDetail":    "history:get-detail",
	"GetClaudeHistoryMessages":  "history:get-messages",
	"SearchClaudeHistory":       "history:search",
	"StreamSearchClaudeHistory": "history:stream-search",
	"GetPRInfo":                 "pr:get-info",
	"GetPRComments":             "pr:get-comments",
	"PostPRComment":             "pr:post-comment",
	"MergePR":                   "pr:merge",
	"ClosePR":                   "pr:close",
	"SendNotification":          "notification:send",
	"FocusWindow":               "window:focus",
	"RenameSession":             "session:rename",
	"RestartSession":            "session:restart",
	"RetrySession":              "session:retry",
	"GetWorkspaceInfo":          "workspace:get-info",
	"ListWorkspaceTargets":      "workspace:list-targets",
	"SwitchWorkspace":           "workspace:switch",
	"ResolveApproval":           "approval:resolve",
	"ListPendingApprovals":      "approval:list-pending",
	"CreateDebugSnapshot":       "debug:create-snapshot",
	"GetCaptureTap":             "debug:get-capture-tap",
	"SetCaptureTap":             "debug:set-capture-tap",
	"GetNotificationHistory":    "notification:get-history",
	"MarkNotificationRead":      "notification:mark-read",
	"ClearNotificationHistory":  "notification:clear-history",
	"ListApprovalRules":         "approval:list-rules",
	"UpsertApprovalRule":        "approval:upsert-rule",
	"DeleteApprovalRule":        "approval:delete-rule",
	"ReloadClaudeSettingsRules": "approval:reload-claude-settings-rules",
	"GetApprovalAnalytics":      "approval:get-analytics",
	"ListDatabases":             "database:list",
	"GetCurrentDatabase":        "database:get-current",
	"SwitchDatabase":            "database:switch",
	"MergeDatabase":             "database:merge",
	"CreateCheckpoint":          "checkpoint:create",
	"ListCheckpoints":           "checkpoint:list",
	"ForkSession":               "session:fork",
	"FanOutSession":             "session:fanout",
	"PickFanoutWinner":          "session:fanout-pick",
	"ListFiles":                 "file:list",
	"GetFileContent":            "file:get-content",
	"SearchFiles":               "file:search",
	"ListPathCompletions":       "path:list-completions",
	"ListWorktrees":             "worktree:list",
	// Project management RPCs
	"CreateProject":           "project:create",
	"ListProjects":            "project:list",
	"UpdateProject":           "project:update",
	"DeleteProject":           "project:delete",
	"AssignSessionsToProject": "project:assign-sessions",
	// Prompt history RPCs
	"ListPromptHistory":   "session:list-prompt-history",
	"DeletePromptHistory": "session:delete-prompt-history",
	// Session execution RPCs
	"RunOneShot":          "session:run-one-shot",
	"BatchCreateSessions": "session:batch-create",
	"GetTerminalSnapshot": "session:get-terminal-snapshot",
	"ListBranches":        "session:list-branches",
	// Profile and defaults RPCs
	"UpsertProfile":          "profile:upsert",
	"DeleteProfile":          "profile:delete",
	"GetSessionDefaults":     "defaults:get",
	"UpdateGlobalDefaults":   "defaults:update-global",
	"ResolveDefaults":        "defaults:resolve",
	"PreviewDestinationPath": "session:preview-destination-path",
	// Alias RPCs
	"UpsertAlias": "alias:upsert",
	"DeleteAlias": "alias:delete",
	"ListAliases": "alias:list",
	// Directory rules RPCs
	"UpsertDirectoryRule": "directory-rule:upsert",
	"DeleteDirectoryRule": "directory-rule:delete",
	// Detection RPCs
	"GetDetectionEvents": "session:get-detection-events",
	// Workflow session management RPCs
	"ArchiveWorkflowSessions":      "session:archive-workflow",
	"DeleteWorkflowFailedSessions": "session:delete-workflow-failed",
	// Unfinished work RPCs (UnfinishedWorkService in unfinished.proto)
	"ListUnfinishedWork":         "unfinished:list",
	"WatchUnfinishedWork":        "unfinished:watch",
	"ScanUnfinishedWork":         "unfinished:scan",
	"DismissWorktree":            "unfinished:dismiss",
	"UndismissWorktree":          "unfinished:undismiss",
	"SnoozeWorktree":             "unfinished:snooze",
	"GetWorktreeAISummary":       "unfinished:get-ai-summary",
	"QuickCommitPush":            "unfinished:commit-push",
	"GetUnfinishedWorkConfig":    "unfinished:get-config",
	"UpdateUnfinishedWorkConfig": "unfinished:update-config",
	"GetWorktreeDiff":            "unfinished:get-worktree-diff",
	// Error tracking RPCs
	"LogClientEvents":  "client-event:log",
	"ListErrors":       "error:list",
	"AcknowledgeError": "error:acknowledge",
	// Conversation state RPCs
	"ClearConversationState": "session:clear-conversation-state",
	// Backlog RPCs (BacklogService in backlog.proto)
	"CreateBacklogItem":           "backlog:create-item",
	"CreateBacklogItemFromChat":   "backlog:create-item-from-chat",
	"ParseBacklogItemIntent":      "backlog:parse-item-intent",
	"GetBacklogItem":              "backlog:get-item",
	"ListBacklogItems":            "backlog:list-items",
	"UpdateBacklogItem":           "backlog:update-item",
	"ArchiveBacklogItem":          "backlog:archive-item",
	"UnarchiveBacklogItem":        "backlog:unarchive-item",
	"TransitionBacklogItemStatus": "backlog:transition-status",
	"SpawnSessionFromItem":        "backlog:spawn-session",
	"AttachSessionToItem":         "backlog:attach-session",
	"TriggerTriage":               "backlog:trigger-triage",
	"CancelTriage":                "backlog:cancel-triage",
	"ApprovePlan":                 "backlog:approve-plan",
	"RejectPlan":                  "backlog:reject-plan",
	"SuggestNextItem":             "backlog:suggest-next",
	"OverrideVerdict":             "backlog:override-verdict",
	"TriggerReReview":             "backlog:trigger-re-review",
	"TriggerShipPR":               "backlog:trigger-ship-pr",
	"TriggerSync":                 "backlog:trigger-sync",
	"CreateItemSource":            "backlog:create-source",
	"ListItemSources":             "backlog:list-sources",
	"UpdateItemSource":            "backlog:update-source",
	"DeleteItemSource":            "backlog:delete-source",
	"GetSyncHistory":              "backlog:get-sync-history",
	"PreviewBackwardSyncImpact":   "backlog:preview-backward-sync-impact",
	"GetBacklogItemDiff":          "backlog:get-item-diff",
	"GetBacklogItemCost":          "backlog:get-item-cost",
	"GetBacklogItemShipStatus":    "backlog:get-item-ship-status",
	"GetSessionBacklogIndex":      "backlog:get-session-index",
	"SubmitManualReview":          "backlog:submit-manual-review",
	"ListStuckBacklogItems":       "backlog:list-stuck",
	"SnoozeStuckItem":             "backlog:snooze-stuck",
	"ResetStuckRemediation":       "backlog:reset-stuck-remediation",
	"BulkResetStuckRemediation":   "backlog:bulk-reset-stuck-remediation",
	"TriggerRemediationNow":       "backlog:trigger-remediation-now",
	"CreatePipelineMode":          "backlog:create-pipeline-mode",
	"UpdatePipelineMode":          "backlog:update-pipeline-mode",
	"DeletePipelineMode":          "backlog:delete-pipeline-mode",
	"GetPipelineMode":             "backlog:get-pipeline-mode",
	"ListPipelineModes":           "backlog:list-pipeline-modes",
	"CreateEpicIntegrationChild":  "backlog:create-epic-integration-child",
	"AddBacklogItemDependency":    "backlog:add-item-dependency",
	"RemoveBacklogItemDependency": "backlog:remove-item-dependency",
	"ListBacklogItemDependencies": "backlog:list-item-dependencies",
	"DispatchToJules":             "backlog:dispatch-to-jules",
	// Jules config RPCs (google-jules-integration Epic 2.4)
	"GetJulesConfig":       "jules:get-config",
	"UpdateJulesConfig":    "jules:update-config",
	"TestJulesConnection":  "jules:test-connection",
	"ConfirmEgressConsent": "jules:confirm-egress-consent",
	"RevokeEgressConsent":  "jules:revoke-egress-consent",
	// GitHub issue import RPCs (BacklogService) - mapped to the method name
	// itself, not a kebab-case backlog:* id: origin/main already has
	// committed registry files under docs/registry/features/backend/{method
	// name}.json (id: "SearchGitHubRepos" etc.), produced by ScanProto's own
	// fallback (id = method) from before these existed in methodToID at all.
	// A kebab-case id here would relocate those files to a new path/id on
	// every PR that touches methodToID, which register-generate's own git
	// diff (and the "Check new RPCs have tests" CI gate, which diffs
	// registry files against origin/main) would then flag as a brand new,
	// untested RPC - even though SearchGitHubRepos/ListGitHubIssues already
	// have real tests committed upstream (server/services/backlog_github_rpc_test.go).
	// Matching the existing fallback id keeps the generated file identical.
	"SearchGitHubRepos": "SearchGitHubRepos",
	"ListGitHubIssues":  "ListGitHubIssues",
	"ImportGitHubIssue": "ImportGitHubIssue",
	// Cross-host claim RPCs (#893): identity ids, matching the committed fallback-id registry files.
	"CheckCrossHostClaim": "CheckCrossHostClaim",
	"ListForeignClaims":   "ListForeignClaims",
	"OverrideClaimBlock":  "OverrideClaimBlock",
	"RecordClaimOverride": "RecordClaimOverride",
	"ResolveClaimDispute": "ResolveClaimDispute",
	// Launcher presets RPCs
	"GetLauncherPresets": "launcher_presets:get",
	// Identity ids: these RPCs already have committed fallback-id registry files
	// (docs/registry/features/backend/<Method>.json); a kebab-case id would relocate them.
	"ClosePRDirect":                "ClosePRDirect",
	"ConvertPRToDraft":             "ConvertPRToDraft",
	"GetFileTransportCapabilities": "GetFileTransportCapabilities",
	"GetQuotaConfig":               "GetQuotaConfig",
	"GetWorkflowEngineStatus":      "GetWorkflowEngineStatus",
	"InvokeNotificationAction":     "InvokeNotificationAction",
	"ListSavedGuidanceAnswers":     "ListSavedGuidanceAnswers",
	"MarkPRReady":                  "MarkPRReady",
	"MergePRDirect":                "MergePRDirect",
	"ReadFileRange":                "ReadFileRange",
	"SearchContent":                "SearchContent",
	"StatFile":                     "StatFile",
	"UpdateQuotaConfig":            "UpdateQuotaConfig",
	"WriteFile":                    "WriteFile",
	// Program config RPCs
	"ListProgramsConfig":  "program_config:list",
	"UpsertProgramConfig": "program_config:upsert",
	"DeleteProgramConfig": "program_config:delete",
	// Session lifecycle RPCs
	"ArchiveSession":            "session:archive",
	"UnarchiveSession":          "session:unarchive",
	"PinSession":                "session:pin",
	"UnpinSession":              "session:unpin",
	"HibernateSession":          "session:hibernate",
	"ResumeHibernatedSession":   "session:resume-hibernated",
	"ResumeCrashedSession":      "session:resume-crashed",
	"WriteToSession":            "session:write",
	"ClearTerminalStatusIfLive": "session:clear-terminal-status-if-live",
	// Async session creation cancel/retry RPCs (async-session-creation Epic 6.3,
	// Story 6.3.1) -- match the existing "// +api: session:cancel-creation" /
	// "// +api: session:retry-creation" markers in session_service.go verbatim,
	// or ScanProto's method-name fallback produces a second, non-marker-matching
	// id/file (see the SearchGitHubRepos comment above for the failure mode).
	"CancelSessionCreation": "session:cancel-creation",
	"RetrySessionCreation":  "session:retry-creation",
	// Diagnostic bundle RPCs: match the "// +api: session:export-bundle" /
	// "session:save-bundle" markers in session_bundle_service.go verbatim.
	"ExportSessionBundle": "session:export-bundle",
	"SaveSessionBundle":   "session:save-bundle",
	// Session PR set RPCs: match the "// +api: session:*-pr" markers in
	// session_service_pr_refs.go verbatim.
	"PinSessionPullRequest":      "session:pin-pr",
	"DetachSessionPullRequest":   "session:detach-pr",
	"AttachSessionPullRequest":   "session:attach-pr",
	"AskSessionToFixPullRequest": "session:ask-to-fix-pr",
	"DetachItemPullRequest":      "session:detach-item-pr",
	"RefreshSessionPullRequests": "session:refresh-prs",
	// Registry files predate these entries and carry the method name as their
	// feature ID; mapping to the same string keeps those IDs stable.
	"ListSessionArtifacts":      "ListSessionArtifacts",
	"RescanSessionArtifacts":    "RescanSessionArtifacts",
	"SearchSessionArtifacts":    "SearchSessionArtifacts",
	"FindSessionsByPullRequest": "FindSessionsByPullRequest",
	"GetTCCEnrichmentStatus":    "GetTCCEnrichmentStatus",
	"ContinueTCCEnrichment":     "ContinueTCCEnrichment",
	"WaiveAcceptanceCriterion":  "WaiveAcceptanceCriterion",
	"ListAcAuditEvents":         "ListAcAuditEvents",
	// Shell RPCs
	"SpawnShell":   "shell:spawn",
	"DeleteShell":  "shell:delete",
	"ListShells":   "shell:list",
	"RestartShell": "shell:restart",
	"StopShell":    "shell:stop",
	// Slash commands RPCs
	"ListSlashCommands": "slash-command:list",
	// Workflow RPCs
	"CreateWorkflow": "workflow:create",
	"DeleteWorkflow": "workflow:delete",
	"ListWorkflows":  "workflow:list",
	"UpdateWorkflow": "workflow:update",
	"RunWorkflow":    "workflow:run",
	"WatchWorkflows": "workflow:watch",
	// Trigger fire audit trail RPC (webhook-triggers Epic 1.2, Task 1.2.1d)
	"ListTriggerFireEvents": "workflow:list-trigger-fire-events",
	// Outbound callback config RPCs (webhook-triggers Phase 5, FR7)
	"GetCallbackConfig":    "callback-config:get",
	"UpdateCallbackConfig": "callback-config:update",
	// Stream Hub Rollout RPCs (terminal-multi-connection-streaming Story 3.3)
	"GetStreamHubRolloutStatus":          "stream-hub-rollout:get",
	"CompleteStreamHubRollbackRehearsal": "stream-hub-rollout:complete-rehearsal",
	"SetStreamHubSessionOverride":        "stream-hub-rollout:set-session-override",
	"SetStreamHubGlobalOverride":         "stream-hub-rollout:set-global-override",
	// Tymux Rollout RPCs (tymux-bundled-integration Epic 3.3)
	"GetTymuxRolloutStatus":          "tymux-rollout:get",
	"CompleteTymuxRollbackRehearsal": "tymux-rollout:complete-rehearsal",
	"SetTymuxSessionOverride":        "tymux-rollout:set-session-override",
	"SetTymuxGlobalOverride":         "tymux-rollout:set-global-override",
	"ReplaceTymuxd":                  "tymux-rollout:replace-daemon",
	// Approval rules RPCs
	"BulkUpsertRules":       "approval:bulk-upsert-rules",
	"ExportRules":           "approval:export-rules",
	"GenerateSuggestedRule": "approval:generate-suggested-rule",
	"ValidateRules":         "approval:validate-rules",
	// Analytics RPCs
	"GetEscapeAnalyticsSummary":       "analytics:get-escape-summary",
	"GetEscapeAnalyticsGlobalSummary": "analytics:get-escape-global-summary",
	"GetProgramAnalytics":             "analytics:get-program",
	"QueryEscapeAnalytics":            "analytics:query-escape",
	// Feature flags RPCs
	"GetFeatureFlags":   "feature-flag:get",
	"UpdateFeatureFlag": "feature-flag:update",
	// Hooks RPCs
	"GetHookStatus": "hooks:status",
	"InstallHooks":  "hooks:install",
	// GitHub user RPCs
	"ListUserPRs":               "github-user:list-prs",
	"WatchUserPRs":              "github-user:watch-prs",
	"NudgeSessionForPR":         "github-user:nudge-session-for-pr",
	"GetGitHubAuthState":        "github-user:get-auth-state",
	"AddGitHubAccountWithToken": "github-user:add-account-with-token",
	"ListGitHubCLIHosts":        "github-user:list-cli-hosts",
	"AddGitHubAccountFromCLI":   "github-user:add-account-from-cli",
	// Provider limits RPCs
	"GetProviderLimits": "session:get-provider-limits",
	// Config file rules RPCs (stub implementations in RulesService)
	"GetConfigFileRules":    "rules:get-config-file",
	"SaveRulesToConfigFile": "rules:save-to-config-file",
	// Backlog item lifecycle RPCs
	"DeleteBacklogItem":         "backlog:delete-item",
	"DismissWorkflowSuggestion": "backlog:dismiss-workflow-suggestion",
	// Backlog real-time streaming RPC (backlog-event-driven-updates Epic 1.1/3.1)
	"WatchBacklogItems": "backlog:watch",
	// Import external session RPCs (ImportService in import.proto)
	"PreviewImportExternalSession": "import:preview",
	"CommitImportExternalSession":  "import:commit",
	"ConfirmKillExternalSession":   "import:confirm_kill",
	"CancelPendingKill":            "import:cancel_pending_kill",
	// Slack notification config RPCs
	"GetSlackConfig":    "slack-config:get",
	"UpdateSlackConfig": "slack-config:update",
	"TestSlackWebhook":  "slack-config:test-webhook",
	// PR creation RPCs
	"DraftPullRequest":  "session:draft-pull-request",
	"CreatePullRequest": "session:create-pull-request",
	// Remote (SSH remote workspaces) RPCs (RemoteService in remote.proto).
	// remote.proto was omitted from registry-generate-backend's explicit proto
	// enumeration until this mapping was added (ssh-remote-workspaces Phase 6
	// Epic 6.3, Story 6.3.1) -- these RPCs' // +api: markers in
	// remote/remote_service.go already used these exact kebab-case ids, so the ids
	// here must match verbatim or ScanProto's method-name fallback would
	// produce a second, non-marker-matching id and file.
	"TestRemoteConnection":   "remote:test-connection",
	"TrustRemoteHostKey":     "remote:trust-host-key",
	"GenerateRemoteIdentity": "remote:generate-identity",
	"ListRemotes":            "remote:list",
	"CreateRemote":           "remote:create",
	"DeleteRemote":           "remote:delete",
	"UpdateRemote":           "remote:update",
	"ListSSHAliases":         "remote:list-ssh-aliases",
	"ResolveSSHAlias":        "remote:resolve-ssh-alias",
	// Session move RPCs (SessionMoveService in session_move.proto).
	"CheckSessionMove":  "session-move:check",
	"StartSessionMove":  "session-move:start",
	"GetSessionMove":    "session-move:get",
	"ListSessionMoves":  "session-move:list",
	"CancelSessionMove": "session-move:cancel",
	// Headless call RPC (HeadlessService in headless.proto). Found via
	// TestMethodToIDCompleteness after that test was switched from a hardcoded proto file
	// list to globbing proto/session/v1/*.proto -- headless.proto was invisible to every
	// hardcoded proto enumeration in this repo (Makefile's registry-generate-backend,
	// prune-stale-backend.sh, validate-registry.sh, AND this test's own old list), the same
	// bug class ssh-remote-workspaces Phase 6 Epic 6.3 found and fixed for remote.proto.
	// The other three enumerations now glob proto/session/v1/*.proto via
	// tools/scanner/list-backend-protos.sh instead of hand-enumerating, so headless.proto
	// (and any future service-bearing proto) is picked up automatically.
	"RunHeadlessCall": "headless:run-call",
	// Handoff summary RPCs (HandoffSummaryService in handoff_summary.proto,
	// added by #612 without a methodToID entry or a registry-generate-backend
	// Makefile enumeration — the same hardcoded-proto-list bug class as
	// remote.proto/headless.proto above, caught by TestMethodToIDCompleteness's
	// glob. Wired fully (map entry + Makefile enumeration) like remote.proto,
	// not left as a followup like headless.proto, since it was cheap here.
	// Tagging-classifier RPCs (session_service_escape_tagging.go delegates to taggingrules).
	"GetTaggingClassifierConfig":    "tagging-classifier:get-config",
	"UpdateTaggingClassifierConfig": "tagging-classifier:update-config",
	"GetBackgroundModels":           "background-models:get",
	"UpdateBackgroundModels":        "background-models:update",
	"ReclassifySessionTags":         "tagging-classifier:reclassify-session",
	"ListTaggingRules":              "tagging-rule:list",
	"UpsertTaggingRule":             "tagging-rule:upsert",
	"DeleteTaggingRule":             "tagging-rule:delete",
	"GetHandoffSummary":             "handoff-summary:get",
	"TriggerHandoffSummary":         "handoff-summary:trigger",
	// LivenessDefinition CRUD RPCs (Epic 1.3 of backlog-custom-workflow-stages)
	// -- pre-existing collateral debt found by TestMethodToIDCompleteness
	// while wiring Epic 2.7's own methodToID entries below: these markers
	// (now server/services/backlogsvc/workflowcfg/liveness.go) existed since Epic 1.3
	// but were never added here, so ScanProto's method-name fallback had
	// been producing flat, non-marker-matching files (CreateLivenessDefinition.json
	// etc.) instead of docs/registry/features/backend/backlog/*.json --
	// same bug class as the SearchGitHubRepos comment above documents.
	"CreateLivenessDefinition": "backlog:create-liveness-definition",
	"UpdateLivenessDefinition": "backlog:update-liveness-definition",
	"DeleteLivenessDefinition": "backlog:delete-liveness-definition",
	"GetLivenessDefinition":    "backlog:get-liveness-definition",
	"ListLivenessDefinitions":  "backlog:list-liveness-definitions",
	// Stage/StageTransition/TransitionGate CRUD RPCs (Epic 2.7 of
	// backlog-custom-workflow-stages) -- must match the "// +api:
	// backlog:*" markers in server/services/backlogsvc/workflowcfg/stages.go and
	// transitions.go verbatim, or ScanProto's method-name
	// fallback produces a second, non-marker-matching id and file (see the
	// SearchGitHubRepos comment above for the failure mode).
	"CreateStage":            "backlog:create-stage",
	"UpdateStage":            "backlog:update-stage",
	"DeleteStage":            "backlog:delete-stage",
	"GetStage":               "backlog:get-stage",
	"ListStages":             "backlog:list-stages",
	"CreateStageTransition":  "backlog:create-stage-transition",
	"UpdateStageTransition":  "backlog:update-stage-transition",
	"DeleteStageTransition":  "backlog:delete-stage-transition",
	"GetStageTransition":     "backlog:get-stage-transition",
	"ListStageTransitions":   "backlog:list-stage-transitions",
	"GetFlowSummary":         "backlog:get-flow-summary",
	"ListDeadlockCandidates": "backlog:list-deadlock-candidates",
	"ListThrashEpisodes":     "backlog:list-thrash-episodes",
	"GetItemFlowTimeline":    "backlog:get-item-flow-timeline",
	"CompareFlowWindows":     "backlog:compare-flow-windows",
	"ListFlowDrilldown":      "backlog:list-flow-drilldown",
	"CreateTransitionGate":   "backlog:create-transition-gate",
	"UpdateTransitionGate":   "backlog:update-transition-gate",
	"DeleteTransitionGate":   "backlog:delete-transition-gate",
	"GetTransitionGate":      "backlog:get-transition-gate",
	"ListTransitionGates":    "backlog:list-transition-gates",
	"RecordGateApproval":     "backlog:record-gate-approval",
	"GetPendingGates":        "backlog:get-pending-gates",
	// Tmux client/server version mismatch RPCs (session.proto) -- pre-existing
	// collateral debt found by TestMethodToIDCompleteness: must match the
	// "// +api: tmux:*" markers in server/services/tmuxadmin/service.go
	// verbatim, same failure mode as the SearchGitHubRepos comment above.
	"GetTmuxVersionStatus": "tmux:version-status",
	"RestartTmuxServer":    "tmux:restart-server",
	// Durable guidance-request RPCs (GuidanceRequestService in
	// guidance_request.proto, #809) -- must match the "// +api:
	// guidance-request:*" markers in server/services/guidance/guidance_request_service.go
	// verbatim, same failure mode as the SearchGitHubRepos comment above.
	"CreateGuidanceRequest":          "guidance-request:create",
	"AnswerGuidanceRequest":          "guidance-request:answer",
	"SubmitAsk":                      "guidance-request:submit-ask",
	"GetGuidanceRequest":             "guidance-request:get",
	"ListGuidanceRequests":           "guidance-request:list",
	"ListAllPendingGuidanceRequests": "guidance-request:list-all-pending",
	// WakeTriggerService (wake_trigger.proto): must match the "// +api:
	// wake-trigger:*" markers in server/services/wakerpc/wake_trigger_service.go.
	"ListWakeTriggers":       "wake-trigger:list",
	"CancelWakeTrigger":      "wake-trigger:cancel",
	"CreateOperatorReminder": "wake-trigger:remind",
	"ListPeerHelpRequests":   "wake-trigger:list-peer-help",
	"CreateWakeTrigger":      "wake-trigger:create",

	"GetApproval":            "approval:get",
	"GetApprovalSettings":    "approval:settings-get",
	"UpdateApprovalSettings": "approval:settings-update",

	// ComposerService (composer.proto) and TranscriptService (transcript.proto).
	"GetComposerQueue":     "composer:get-queue",
	"SendComposerMessage":  "composer:send",
	"EditQueuedMessage":    "composer:edit",
	"HoldQueuedMessage":    "composer:hold",
	"MoveQueuedMessage":    "composer:move",
	"CancelQueuedMessage":  "composer:cancel",
	"ResumeComposerQueue":  "composer:resume",
	"DiscardComposerQueue": "composer:discard",
	"StopSessionTurn":      "composer:stop",
	"GetTranscript":        "transcript:get",
	// DismissFinding (InsightsService in insights.proto) -- its
	// "// +api: DismissFinding" marker in server/services/insights_service.go
	// already uses the method-name-as-id convention (see the SearchGitHubRepos
	// comment above), so match it verbatim rather than a kebab-case id.
	"DismissFinding": "DismissFinding",
	// Diagnose & Nudge RPCs (DiagnosticService in diagnose.proto, backlog item
	// 68964304) -- must match the "// +api: session:diagnose-*" markers in
	// server/services/diagnosesvc/diagnostic_service.go verbatim, same failure mode as
	// the SearchGitHubRepos comment above.
	"AssembleDiagnosticBundle": "session:diagnose-assemble-bundle",
	"DispatchDiagnose":         "session:diagnose-dispatch",
	// ProbeProgram (SessionService in session.proto) -- pre-existing gap found
	// by TestMethodToIDCompleteness while adding the entries above (unrelated
	// to Diagnose & Nudge). No "// +api:" marker exists on
	// server/services/session_service.go's ProbeProgram handler, so
	// markerFound stays false for this entry until one is added separately.
	"ProbeProgram": "program:probe",
	// Gate RPCs match their "// +api:" markers; the rest keep the method-name id
	// ScanProto already produced, so committed registry files stay identical.
	"GetDeliveryGateStats":            "notification:gate-stats",
	"PruneHiddenSessionNotifications": "notification:prune-hidden",
	"ReplyToPendingQuestion":          "session:reply-to-question",
	"GetCompactionStats":              "GetCompactionStats",
	"GetContextHistory":               "GetContextHistory",
	"ListSessionsByCeilingTime":       "ListSessionsByCeilingTime",
	"GetLLMBackendSettings":           "GetLLMBackendSettings",
	"UpdateLLMBackendSettings":        "UpdateLLMBackendSettings",
}

// rpcPattern matches lines like:   rpc MethodName(  (indented or not)
var rpcPattern = regexp.MustCompile(`^\s*rpc\s+(\w+)\s*\(`)

// servicePattern matches lines like:  service ServiceName {
var servicePattern = regexp.MustCompile(`^\s*service\s+(\w+)\s*\{`)

// ScanProto reads a proto file and returns BackendFeature entries for each RPC method found.
func ScanProto(protoFile string) ([]BackendFeature, error) {
	info, err := os.Stat(protoFile)
	if err != nil {
		return nil, err
	}
	lastMod := info.ModTime()

	f, err := os.Open(protoFile)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var features []BackendFeature
	currentService := "SessionService"
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if svcMatches := servicePattern.FindStringSubmatch(line); svcMatches != nil {
			currentService = svcMatches[1]
			continue
		}
		matches := rpcPattern.FindStringSubmatch(line)
		if matches == nil {
			continue
		}
		method := matches[1]
		id, ok := methodToID[method]
		if !ok {
			// Fallback: use method name as-is
			id = method
		}
		features = append(features, BackendFeature{
			ID:           id,
			Type:         "backend",
			Service:      currentService,
			Method:       method,
			ProtoFile:    protoFile,
			MarkerFound:  false,
			Tested:       false,
			TestIDs:      []string{},
			LastModified: lastMod,
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return features, nil
}
