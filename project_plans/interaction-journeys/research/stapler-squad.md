# Stapler Squad — whole product
Source: https://github.com/tstapler/stapler-squad @ e8a9cf16759ab46149918b1c8e8486ad145429c3 · Licence: AGPL-3.0 (LICENSE.md) · Surfaces: web, cli, api (ConnectRPC + MCP over stdio), chat-app (Slack), mobile (phone browser via web UI), desktop (macOS/Linux registration code only, not explored)

Conventions used below. Paths are relative to the source root above. Status comes from the registered default in `server/services/flagsvc/feature_flag_specs.go` (`Default` field; a missing field means false) and the config constants it names. `shipped` means no gating flag or a flag whose registered default is true. `built-off (flag)` means the registered default is false. Evidence is `read-in-code` for every journey: each one is tied to a route, RPC, MCP tool, CLI command or flag that I opened or grepped. Step-level detail comes from the registry descriptions and the names of those handlers, not from reading each handler body (see Not explored).

## Journeys

### ssq.start-server — Start the server and open the web UI
- category: start
- status: shipped
- user: operator on a workstation
- surface: cli
- trigger: run `stapler-squad` (or `ssq`) with no subcommand
- steps: 1. start the server on localhost:8543 (`--listen` overrides) 2. open the web UI 3. create sessions from there
- result: dashboard served by the Go server with the React SPA
- failure cases: port conflict; the remote-access listener (default 8444) is separate and off unless `--remote-access`
- evidence: read-in-code
- source: main.go:901-953 (flags), README.md:237-260 (usage), CLAUDE.md "Build and Run"
- distinctive: nothing

### ssq.start-mcp-mode — Run as an MCP server over stdio
- category: setup
- status: shipped
- user: an AI agent client (Claude Code and similar)
- surface: api
- trigger: `stapler-squad --mcp`
- steps: 1. launch with `--mcp` 2. client calls the registered tools over stdio
- result: MCP session; tool set depends on feature flags (backlog family is only registered when the `backlog` flag is on)
- failure cases: backlog tools absent from tools/list when flag off (server/mcp/tool_modules.go:153-165)
- evidence: read-in-code
- source: main.go:901 (`--mcp`); server/mcp/tool_modules.go:153-165; server/mcp/feature_flag_test.go:48-64
- distinctive: tool registration is flag-gated at MCPServer construction, and handlers re-check the flag per call

### ssq.create-session-web — Create a session from the new-session page
- category: start
- status: shipped
- user: developer
- surface: web
- trigger: /sessions/new
- steps: 1. pick program (claude, aider, gemini, agy and others detected on PATH) 2. pick repo/path, optional worktree and branch 3. submit (CreateSession; BatchCreateSessions for several)
- result: new session with its own tmux pane, and a git worktree when isolation is chosen
- failure cases: CreateSession error, program not found (ProbeProgram), cancelled creation (CancelSessionCreation / RetrySessionCreation)
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:38 (`/sessions/new`); proto/session/v1/session.proto (CreateSession, BatchCreateSessions, PreviewDestinationPath, ProbeProgram); config/config.go:1566-1657 (program names)
- distinctive: path preview before create (PreviewDestinationPath)

### ssq.create-session-omnibar — Launch from the omnibar command bar
- category: start
- status: shipped
- user: keyboard-first operator
- surface: web
- trigger: omnibar input, or `?` query-param launch (`useOmnibarQueryParamLaunch`)
- steps: 1. type or paste input 2. a detector (DetectorRegistry) classifies it (repo URL, path, GitHub URL, action) 3. action dispatched (OmnibarAction union)
- result: session or navigation triggered from one input
- failure cases: unrecognised input falls through to search
- evidence: read-in-code
- source: web-app/src/app/useOmnibarQueryParamLaunch.ts; web-app/src/components/command-bar/; CLAUDE.md "New Omnibar Capabilities"
- distinctive: detector registry plus action union kept in sync by a documented 3-file rule

### ssq.create-session-from-pr — Start a session from an open GitHub PR
- category: start
- status: shipped
- user: reviewer or fixer
- surface: web
- trigger: PR list or `create_session_for_pr`
- steps: 1. list PRs (ListGitHubPRs, list_github_prs) 2. choose one 3. CreateSession bound to the PR branch
- result: session tracking that PR; PR state fields kept in sync
- failure cases: GitHub auth missing (see ssq.github-accounts)
- evidence: read-in-code
- source: proto/session/v1/session.proto (ListGitHubPRs-class RPCs, CreatePullRequest, DraftPullRequest, FindSessionsByPullRequest); server/mcp (create_session_for_pr)
- distinctive: nothing

### ssq.create-session-cli — Create or script sessions from the shell
- category: start
- status: shipped
- user: script or CI author
- surface: cli
- trigger: `stapler-squad create-session --title <t> --path <p>`, or `ssq create-session`
- steps: 1. run the command against a running server 2. receive the session ID (`--wait` for CI)
- result: printed session ID
- failure cases: no running server; wrong `--server` target
- evidence: read-in-code
- source: main.go:971-977 (AddCommand); cmd/commands/create_session.go; README.md:286-316
- distinctive: `ssq` binary builds its subcommands from proto service descriptors at runtime (internal/ssqcli/command.go:93-97)

### ssq.create-session-mcp — Create sessions as an agent tool
- category: start
- status: shipped
- user: parent agent
- surface: api
- trigger: MCP `create_session`
- steps: 1. call with title and path 2. receive session info
- result: child session that can be steered and watched
- failure cases: flag or policy refusal
- evidence: read-in-code
- source: server/mcp (tool `create_session`, verified by grep); README.md "Scripting a running server"
- distinctive: dispatched agents can start children, so sessions can nest

### ssq.fanout-variants — Run the same prompt as variants and pick a winner
- category: start
- status: shipped
- user: operator comparing approaches
- surface: web
- trigger: /fanout ("Compare Variants" title)
- steps: 1. FanOutSession creates N variants 2. page polls every 5 s 3. PickFanoutWinner chooses one; the server rejects an active session still producing output
- result: one kept variant, the rest removable
- failure cases: winner ineligible (status rule mirrored from server)
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:24; web-app/src/app/fanout/page.tsx:1-20; proto/session/v1/session.proto (FanOutSession, PickFanoutWinner)
- distinctive: winner eligibility is mirrored on both client and server (the page comment names the server's fanoutWinnerEligibility; the server source was not located)

### ssq.import-external-session — Adopt sessions started outside the UI
- category: setup
- status: shipped (discovery of external instances is opt-in via `--discover-external` / `--discovery-mode`, default managed-only)
- user: operator with terminals started by hand
- surface: web
- trigger: /sessions/import; `--discover-external`
- steps: 1. discover external instances 2. preview (PreviewImportExternalSession) 3. commit (CommitImportExternalSession) 4. optional ConfirmKillExternalSession
- result: managed session from an external one
- failure cases: cancel a pending kill (CancelPendingKill)
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:37; main.go:910-913; proto/session/v1/import.proto
- distinctive: kill of the original process is a separate confirmed step

### ssq.import-github-issue — Import a GitHub issue as a backlog item
- category: start
- status: built-off (backlog) for the UI; the MCP/RPC path is also in the backlog family (server/mcp/tool_modules.go:153-165)
- user: planner
- surface: web, api
- trigger: import from the backlog page, `import_github_issue`, `import_jira_issue`, `import_linear_issue`
- steps: 1. search or paste URL (SearchGitHubRepos, ListGitHubIssues) 2. ImportGitHubIssue 3. item created
- result: backlog item linked to the issue
- failure cases: cross-host duplicate block (built-off: `cross_host_claim_dedup`, specs:82)
- evidence: read-in-code
- source: proto/session/v1/backlog.proto (ImportGitHubIssue, SearchGitHubRepos, ListGitHubIssues); server/mcp/backlogtools/tools_backlog_import_tracker.go
- distinctive: Jira and Linear importers exist as MCP tools; the RPC side was not checked for them

### ssq.watch-dashboard — Watch every session on the dashboard
- category: watch
- status: shipped
- user: operator
- surface: web, mobile
- trigger: /
- steps: 1. live list (WatchSessions) 2. search and filter 3. group by one of 11 strategies 4. bulk select
- result: at-a-glance status, approvals and last activity
- failure cases: none seen
- evidence: read-in-code
- source: web-app/src/app/page.tsx; web-app/src/lib/grouping/strategies.ts:8-20 (11 members: category, tag, branch, path, program, status, session_type, project, workflow, stale, none); web-app/src/app/routes.tsx:13
- distinctive: 11 grouping strategies in code. CLAUDE.md:187 says 8 and omits project, workflow, stale. README.md:26 says 11, which matches code. CLAUDE.md is stale.

### ssq.watch-board-view — Board view of sessions
- category: watch
- status: shipped
- user: operator
- surface: web
- trigger: board toggle
- steps: 1. view sessions as columns
- result: kanban-style status view
- failure cases: none seen
- evidence: read-in-code
- source: docs/registry/features/frontend/session-board-view.json
- distinctive: nothing

### ssq.watch-terminal — Watch a session's live terminal
- category: watch
- status: shipped (xterm.js path); built-off (ghostty_renderer) for the ghostty renderer
- user: operator
- surface: web, mobile
- trigger: open a session
- steps: 1. StreamTerminal opens the pane stream 2. output renders 3. resize and scroll
- result: full terminal per session with no SSH
- failure cases: stream drop; resync on visibility change (flags terminal:resync-* are built-off except exec-gate fast lane, default on)
- evidence: read-in-code
- source: proto/session/v1/session.proto (StreamTerminal, GetTerminalSnapshot); docs/registry/features/frontend/terminal-jump-to-latest.json; web-app; specs:179 (ghostty_renderer, default false), specs:90-116 (resync flags), specs:150 (request_coalescing default true)
- distinctive: ghostty-web VT parser behind a flag; pooled WebSockets behind `terminal_ws_pool` (built-off, specs:163)

### ssq.terminal-touch-and-scroll — Scroll and jump to latest in the terminal
- category: watch
- status: shipped
- user: phone or desktop user reading history
- surface: web, mobile
- trigger: scroll or the jump-to-latest button
- steps: 1. drag or page-key scroll 2. jump-to-latest 3. adjust touch scroll settings
- result: back to live output
- failure cases: Claude fullscreen PageUp forwarding applies only to eligible sessions and otherwise falls back to tmux scrollback
- evidence: read-in-code
- source: docs/registry/features/frontend/terminal-scroll-settings.json; specs:136-139 (Claude scroll forwarding, default true)
- distinctive: page keys forwarded into Claude Code's own fullscreen view

### ssq.watch-diff — See a session's diff and VCS state
- category: watch
- status: shipped
- user: reviewer
- surface: web
- trigger: diff viewer, VCS widget
- steps: 1. GetSessionDiff 2. GetVCSStatus 3. see mergeability pill, file and commit lists, CI badge
- result: review-ready view of changes
- failure cases: no worktree, empty diff
- evidence: read-in-code
- source: proto/session/v1/session.proto (GetSessionDiff, GetVCSStatus); docs/registry/features/frontend/vcs-widget.json; docs/registry/features/frontend/ci-status-badge.json
- distinctive: worktree change detection to widen cache TTL is built-off (specs:132)

### ssq.watch-files — Browse and read a session's files
- category: watch
- status: shipped (viewer v2 and phone merge, default on); built-off for editing and large files (see ssq.edit-files)
- user: operator
- surface: web
- trigger: /files
- steps: 1. ListFiles 2. GetFileContent or ReadFileRange 3. SearchFiles / SearchContent 4. open tabs
- result: read-only file view
- failure cases: files over 1 MiB cap (unless `files:edit-large`)
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:25; proto/session/v1/session.proto (ListFiles, GetFileContent, ReadFileRange, SearchContent); specs:333 (files:viewer-v2, default true), specs:338 (files:merge-phone, default true)
- distinctive: tabs for preview and pinned files (files-tabs.json)

### ssq.edit-files — Save edits from the Files tab
- category: steer
- status: built-off (files:editing), with ranged reads and delta writes also built-off (files:range-read, files:delta-write, files:edit-large)
- user: operator
- surface: web
- trigger: edit then save in /files
- steps: 1. WriteFile 2. server checks hidden-session and archived guards
- result: file written to the worktree
- failure cases: hidden or archived session refused
- evidence: read-in-code
- source: proto/session/v1/session.proto (WriteFile, StatFile, GetFileTransportCapabilities); specs:329-351
- distinctive: ADR-036 ranged read and delta write for large files

### ssq.watch-logs — Tail application logs
- category: watch
- status: shipped
- user: operator debugging
- surface: web
- trigger: /logs
- steps: 1. live tail 2. filter by level and time range 3. export
- result: log lines visible in UI
- failure cases: none seen
- evidence: claimed-in-docs
- source: README.md:37 (Logs viewer); web-app/src/app/routes.tsx:31; proto/session/v1/session.proto (GetLogs)
- distinctive: nothing

### ssq.watch-insights — Cost, tokens and findings
- category: watch
- status: shipped
- user: operator tracking spend
- surface: web
- trigger: /insights and /insights/session-detail
- steps: 1. GetInsightsSummary and WatchInsights 2. session table, daily spend, model over time 3. open a session detail drawer 4. dismiss findings (DismissFinding)
- result: spend and token view per session
- failure cases: pricing unavailable indicator when no price is known
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:28-29; proto/session/v1/insights.proto (8 RPCs); docs/registry/features/frontend/insights-*.json
- distinctive: projected-cost card and compaction stats

### ssq.watch-analytics-escape — Escape-sequence analytics
- category: watch
- status: shipped
- user: operator debugging terminals
- surface: web
- trigger: /analytics/escape
- steps: 1. QueryEscapeAnalytics 2. global or all-session summary 3. per-session breakdown
- result: escape-code counts per session
- failure cases: none seen
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:15; proto/session/v1/session.proto (QueryEscapeAnalytics, GetEscapeAnalyticsSummary, GetEscapeAnalyticsGlobalSummary); specs:230 (escape_events_db_migrate, default true)
- distinctive: escape events move to a dedicated database with a background copy

### ssq.watch-history — Search past Claude conversations
- category: watch
- status: shipped (unary search); built-off for streaming results (`history_search_streaming`, specs:171)
- user: operator recalling earlier work
- surface: web
- trigger: /history
- steps: 1. filter by date, model, branch 2. full-text search 3. open a conversation
- result: list and messages from history.jsonl
- failure cases: branch filter uses the project directory's current branch (README)
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:27; proto/session/v1/session.proto (ListClaudeHistory, SearchClaudeHistory, StreamSearchClaudeHistory, GetClaudeHistoryMessages); README.md:36
- distinctive: history can be turned into a backlog item or session context

### ssq.watch-artifacts — Browse session artifacts
- category: watch
- status: shipped (artifact scan v2 rescans are built-off: `artifact_scan_v2`, specs:280)
- user: operator
- surface: web
- trigger: /artifacts
- steps: 1. ListSessionArtifacts 2. SearchSessionArtifacts 3. RescanSessionArtifacts (gated)
- result: list of artifacts per session
- failure cases: none seen
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:16; proto/session/v1/session.proto (ListSessionArtifacts, SearchSessionArtifacts, RescanSessionArtifacts)
- distinctive: nothing

### ssq.watch-unfinished — Find unfinished worktrees (Up Next)
- category: watch
- status: shipped (page); built-off for the mmap index loader (`unfinished:mmap-index`, specs:54)
- user: operator
- surface: web
- trigger: /unfinished (titled "Up Next"), /settings/unfinished
- steps: 1. ScanUnfinishedWork 2. view worktrees with AI summary and diff 3. dismiss, snooze or quick commit and push
- result: triaged list of stranded work
- failure cases: scanner caches (see docs/how-to/tune-unfinished-scanner-caches.md)
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:61, web-app/src/app/route-meta.ts ("/unfinished" title "Up Next"); proto/session/v1/unfinished.proto (11 RPCs)
- distinctive: AI summary of a stranded worktree plus one-click commit and push

### ssq.watch-worktrees-up-next — Up Next tabs (PRs, Stuck, Worktrees, Queue)
- category: watch
- status: shipped
- user: operator
- surface: web
- trigger: /unfinished tab strip
- steps: 1. choose tab 2. URL and localStorage keep state
- result: one place for PRs, stuck items, worktrees and queue
- failure cases: none seen
- evidence: read-in-code
- source: docs/registry/features/frontend/up-next-tabs.json; docs/how-to/use-up-next-pr-tabs-and-ask-to-fix.md
- distinctive: "Ask to fix" on PR tabs

### ssq.watch-session-summary — Session summary and handoff text
- category: watch
- status: shipped
- user: operator catching up
- surface: web
- trigger: /sessions/summary or summary tab
- steps: 1. GetSessionSummary 2. RegenerateSessionSummary
- result: AI summary of a session
- failure cases: background model unavailable (see ssq.settings-background-models)
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:39; proto/session/v1/session_summary.proto (2 RPCs); docs/registry/features/frontend/session-summary-tab.json
- distinctive: nothing

### ssq.watch-workspace-peers — See other sessions in the same workspace
- category: watch
- status: shipped (panel); built-off for the auto-injected nudge (`session:workspace-peers-nudge`, specs:74)
- user: operator running several agents in one repo
- surface: web, api
- trigger: workspace peers panel; MCP `list_workspace_peers`
- steps: 1. ListWorkspaceTargets 2. see peers and collisions
- result: awareness of parallel sessions
- failure cases: false collisions were fixed by comparing ActiveDir (.claude/rules/instance-lock-free-reads.md)
- evidence: read-in-code
- source: docs/registry/features/frontend/workspace-peers-panel.json; server/mcp (list_workspace_peers); specs:74-76
- distinctive: auto-nudge is off so the tool is on demand

### ssq.watch-changelog — Read the built-in changelog
- category: watch
- status: shipped (page, `changelog` default on); the update badge is built-off (`changelog:update-check`, specs:38)
- user: operator
- surface: web
- trigger: /changelog
- steps: 1. read release notes in the app
- result: changelog view
- failure cases: update check contacts api.github.com only when opted in
- evidence: read-in-code
- source: web-app/src/app/route-meta.ts ("/changelog" guard "changelog"); specs:33-40; changelog_embed.go
- distinctive: changelog embedded in the binary; update badge is opt-in

### ssq.watch-backlog-flow — Backlog flow health
- category: watch
- status: built-off (backlog)
- user: planner
- surface: web
- trigger: /backlog/flow
- steps: 1. GetFlowSummary 2. ListFlowDrilldown, ListThrashEpisodes, ListDeadlockCandidates 3. CompareFlowWindows
- result: funnel, rework causes, PR health, stuck tiles
- failure cases: flag off hides the page
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:19; route-meta.ts:32 (guard backlog); proto/session/v1/backlog_flow.proto (6 RPCs)
- distinctive: thrash and deadlock detection over item history

### ssq.backlog-board-and-items — Backlog list, board and item detail
- category: setup
- status: built-off (backlog)
- user: planner
- surface: web, api
- trigger: /backlog, /backlog/board, ?item=<id>
- steps: 1. list and filter items (ListBacklogItems) 2. open an item (GetBacklogItem) 3. edit, archive, dependencies, sessions 4. transition status (TransitionBacklogItemStatus)
- result: item lifecycle managed in one place
- failure cases: MCP tools absent when flag off; status transitions gated by the workflow engine when enforce flags are on (built-off)
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:17-18; route-meta.ts:30-31; proto/session/v1/backlog.proto (82 RPCs); docs/reference/backlog-dependencies.md; docs/reference/backlog-completion-gate-and-cleanup.md
- distinctive: backlog items drive session dispatch and PR shipping

### ssq.backlog-create-and-refine — Create, triage and refine a backlog item
- category: setup
- status: built-off (backlog); triage results panels built-off (backlog-triage-results-panel, specs:62); triage halt built-off (triage_guidance_halt, specs:210)
- user: planner
- surface: web, api
- trigger: create_backlog_item, CreateBacklogItemFromChat, chat refinement panel
- steps: 1. CreateBacklogItem or chat intent parse 2. TriggerTriage 3. SubmitTriageResult 4. answer triage questions
- result: triaged item with priority and estimates
- failure cases: ambiguous item halts to a guidance request when `triage_guidance_halt` on (built-off)
- evidence: read-in-code
- source: proto/session/v1/backlog.proto (CreateBacklogItem, ParseBacklogItemIntent, TriggerTriage); server/mcp/backlogtools; docs/registry/features/frontend/backlog-chat-refinement-panel.json
- distinctive: conversational create

### ssq.backlog-plan-and-approve — Plan a backlog item and approve or reject the plan
- category: decide
- status: built-off (backlog)
- user: reviewer
- surface: web
- trigger: plan verdict box
- steps: 1. planner produces plan 2. ApprovePlan or RejectPlan 3. request changes or regenerate
- result: plan gate passed or sent back
- failure cases: reject loops (see ssq.backlog-send-back)
- evidence: read-in-code
- source: proto/session/v1/backlog.proto (ApprovePlan, RejectPlan); docs/registry/features/frontend/plan-verdict-box.json
- distinctive: plan review is a first-class gate

### ssq.backlog-send-back — Send a backlog item back with feedback
- category: steer
- status: built-off (backlog)
- user: reviewer
- surface: web
- trigger: send-back box at in_progress/review/pr_pending/done
- steps: 1. write feedback 2. item returns to ready
- result: rework dispatched with feedback
- failure cases: none seen
- evidence: read-in-code
- source: docs/registry/features/frontend/backlog-send-back-feedback.json
- distinctive: feedback is posted as backlog notes

### ssq.backlog-dispatch-session — Dispatch a backlog item to a session
- category: start
- status: built-off (backlog)
- user: planner
- surface: web, api
- trigger: SpawnSessionFromItem, queue dequeue, pipeline mode
- steps: 1. SpawnSessionFromItem 2. session linked with LinkSessionToItem 3. pipeline mode decides stages
- result: session working the item
- failure cases: cross-host claim block (built-off, specs:82); WIP cap of concurrent work (operator memory note)
- evidence: read-in-code
- source: proto/session/v1/backlog.proto (SpawnSessionFromItem, AttachSessionToItem); proto/session/v1/session.proto (LinkSessionToItem-class RPCs); web-app/src/app/settings/pipeline-modes/page.tsx
- distinctive: sdd pipeline mode (research, plan, validate, implement, verify) optional via `backlog:sdd-default-pipeline` (built-off, specs:58)

### ssq.backlog-pr-ship — Ship a backlog item as a PR
- category: review
- status: built-off (backlog)
- user: owner
- surface: web, api
- trigger: TriggerShipPR, auto-merge
- steps: 1. TriggerShipPR 2. PR opened 3. auto-merge armed unless held
- result: PR merged on green checks
- failure cases: auto-merge held by `backlog:auto-merge-hold` (default off, specs:392); red required check holds repo
- evidence: read-in-code
- source: proto/session/v1/backlog.proto (TriggerShipPR, GetBacklogItemShipStatus); specs:392-393
- distinctive: a repo-level red required check blocks auto-merge on its own

### ssq.backlog-stuck-items — Find and fix stuck backlog items
- category: recover
- status: built-off (backlog)
- user: owner
- surface: web, api
- trigger: /unfinished stuck tab, get_backlog_stuck_report
- steps: 1. ListStuckBacklogItems 2. snooze, reset remediation or trigger remediation now 3. bulk reset
- result: stuck items unblocked or snoozed
- failure cases: transition_denied stuck item when enforcement is on (built-off)
- evidence: read-in-code
- source: proto/session/v1/backlog.proto (ListStuckBacklogItems, SnoozeStuckItem, ResetStuckRemediation, BulkResetStuckRemediation, TriggerRemediationNow); server/mcp (get_backlog_stuck_report)
- distinctive: stuck report is also an MCP tool

### ssq.backlog-epics — Epic items and integration children
- category: setup
- status: built-off (epic_items_enabled, epic_integration_child_enabled)
- user: planner
- surface: web, api
- trigger: create epic item, create_epic_integration_child
- steps: 1. create epic 2. planner runs 3. children dispatched 4. integration child gates done
- result: grouped delivery with an end-to-end check
- failure cases: epic refused while flag off
- evidence: read-in-code
- source: specs:25-32; server/mcp (create_epic_integration_child); proto/session/v1/backlog.proto (CreateEpicIntegrationChild)
- distinctive: the epic's end-to-end check gates its done transition

### ssq.backlog-sources-and-sync — Connect external sources and sync
- category: setup
- status: built-off (backlog) for the settings page; GitHub progress comments built-off (github_issue_progress_comments, specs:21)
- user: planner
- surface: web, api
- trigger: /settings/backlog-sources, TriggerSync
- steps: 1. create item source 2. TriggerSync 3. review sync history 4. preview backward sync impact
- result: two-way sync with GitHub issues
- failure cases: backward sync can change items (PreviewBackwardSyncImpact first)
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:44; route-meta.ts:56; proto/session/v1/backlog.proto (CreateItemSource, TriggerSync, GetSyncHistory, PreviewBackwardSyncImpact)
- distinctive: preview of backward-sync impact before it applies

### ssq.backlog-dependencies — Link items by dependency
- category: setup
- status: built-off (backlog)
- user: planner
- surface: web, api
- trigger: AddBacklogItemDependency, dependency chip
- steps: 1. add dependency 2. items wait on blockers
- result: ordered dispatch
- failure cases: cycles (see docs/reference/backlog-dependencies.md)
- evidence: read-in-code
- source: proto/session/v1/backlog.proto (AddBacklogItemDependency, RemoveBacklogItemDependency, ListBacklogItemDependencies); docs/reference/backlog-dependencies.md
- distinctive: nothing

### ssq.backlog-review-verdict — Agent review verdict and re-review
- category: review
- status: built-off (backlog)
- user: reviewer agent or owner
- surface: api, web
- trigger: submit_review_verdict, TriggerReReview, OverrideVerdict
- steps: 1. reviewer submits verdict 2. owner may override 3. re-review on request
- result: item moves to done or back to rework
- failure cases: review results panel built-off (backlog-review-results-panel, specs:66)
- evidence: read-in-code
- source: proto/session/v1/backlog.proto (OverrideVerdict, TriggerReReview, SubmitManualReview); server/mcp (submit_review_verdict)
- distinctive: override is audited

### ssq.backlog-completion-reviewer — Distil learnings after a backlog item is done
- category: other
- status: built-off (backlog:completion-reviewer, specs:78)
- user: owner
- surface: api
- trigger: item reaches done
- steps: 1. one-shot tool-less model call 2. append learnings to per-repo file
- result: learnings file under config dir
- failure cases: failures logged, never surfaced
- evidence: read-in-code
- source: specs:78-80; server/services (completionreview leaf)
- distinctive: writes memory for future sessions

### ssq.backlog-workflow-engine — Stage graph and transition gates
- category: decide
- status: shadow on (backlog:workflow-engine-shadow, default true, specs:289); enforce built-off for operator, agent and system classes (specs:294-304)
- user: owner
- surface: api, web
- trigger: status transitions
- steps: 1. shadow compares configured graph to today's answer 2. when enforce on, stage graph and gates decide transitions 3. denials become transition_denied stuck items
- result: shadow counts only, or enforced transitions
- failure cases: transition_denied
- evidence: read-in-code
- source: specs:289-307; proto/session/v1/backlog.proto (Stage/Gate RPCs, GetWorkflowEngineStatus, RecordGateApproval, GetPendingGates)
- distinctive: rollout is per caller class with soak evidence (docs/how-to/flip-workflow-engine-enforcement.md)

### ssq.backlog-triage-and-guidance-requests — Answer a guidance request
- category: decide
- status: shipped (guidance requests are not gated by a flag in the spec table); triage halt built-off
- user: operator or agent
- surface: web, api, chat-app
- trigger: guidance panel, create_guidance_request, answer_help
- steps: 1. CreateGuidanceRequest 2. operator AnswerGuidanceRequest or peer answers via answer_help 3. answers reused (ListSavedGuidanceAnswers)
- result: agent unblocked
- failure cases: pending requests listed in ListAllPendingGuidanceRequests
- evidence: read-in-code
- source: proto/session/v1/guidance_request.proto (6 RPCs); docs/registry/features/frontend/guidance-request-panel.json; server/mcp (create_guidance_request, answer_help)
- distinctive: a durable question queue that outlives the session

### ssq.owner-inbox — Owner action requests
- category: decide
- status: shipped
- user: owner
- surface: web
- trigger: /owner-inbox
- steps: 1. agents call request_owner_action 2. item lands in inbox 3. owner acts
- result: owner-only decisions collected
- failure cases: none seen
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:33; server/mcp (request_owner_action); web-app/src/app/owner-inbox/page.tsx
- distinctive: a dedicated inbox for decisions only the owner can make

### ssq.approval-decide — Approve or deny a pending tool request
- category: decide
- status: shipped
- user: operator
- surface: web, mobile, chat-app
- trigger: pending approval appears
- steps: 1. see pending approval (ListPendingApprovals) 2. approve, deny or escalate (ResolveApproval) 3. optional approve-anyway
- result: tool request allowed or refused
- failure cases: CI-failure block on approve (built-off: review:block-approval-on-ci-failure, specs:70)
- evidence: read-in-code
- source: proto/session/v1/session.proto (ListPendingApprovals, ResolveApproval); web-app/src/app/review-queue/page.tsx; server/services/approvals; specs:70-72
- distinctive: "Approve anyway" is audited when the CI block is on

### ssq.approval-hook-classify — Classify tool requests through the Claude Code hook
- category: decide
- status: shipped
- user: operator (set and forget)
- surface: cli
- trigger: Claude Code tool call routed through `ssq-hooks`
- steps: 1. `ssq-hooks install claude` registers hooks 2. each tool call runs `check` or `serve` 3. classifier decides allow, block or escalate
- result: routine commands pass without a prompt; others escalate
- failure cases: service mode for remote classification (`serve`)
- evidence: read-in-code
- source: cmd/ssq-hooks/main.go:38-66 (subcommands and install targets claude, gemini, agy, open-code, pi, service); pkg/classifier/classifier.go
- distinctive: hook classifier shared across Claude, Gemini and Antigravity

### ssq.approval-rules-manage — Manage approval rules
- category: decide
- status: shipped
- user: operator
- surface: web, api
- trigger: /rules
- steps: 1. list rules 2. upsert or delete 3. validate, export, bulk upsert 4. GenerateSuggestedRule from history
- result: rules engine updated
- failure cases: invalid rule, ValidateRules
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:36; proto/session/v1/session.proto (ListApprovalRules, UpsertApprovalRule, DeleteApprovalRule, ValidateRules, ExportRules, BulkUpsertRules, GenerateSuggestedRule); server/mcp (upsert_approval_rule, list_approval_rules, delete_approval_rule)
- distinctive: rules can be suggested from past decisions and reloaded from Claude settings

### ssq.approval-rules-config-file — Save rules to a file or import YAML
- category: setup
- status: shipped
- user: operator
- surface: web
- trigger: rules page actions
- steps: 1. GetConfigFileRules 2. SaveRulesToConfigFile 3. import YAML
- result: rules persisted to config file
- failure cases: none seen
- evidence: read-in-code
- source: proto/session/v1/session.proto (GetConfigFileRules, SaveRulesToConfigFile); docs/registry/features/rules-yaml-import.json
- distinctive: nothing

### ssq.approval-analytics — Approval analytics
- category: review
- status: shipped
- user: operator
- surface: web
- trigger: analytics panel
- steps: 1. GetApprovalAnalytics 2. view reason and risk breakdown, which rules fire most
- result: decision history
- failure cases: none seen
- evidence: read-in-code
- source: proto/session/v1/session.proto (GetApprovalAnalytics); docs/registry/features/frontend/approval-analytics-*.json; README.md:33
- distinctive: rule fire counts

### ssq.review-queue — Review queue of sessions waiting on you
- category: review
- status: shipped (dense layout built-off: review_queue_dense_layout, specs:380; prefetch built-off: review_queue_prefetch, specs:384)
- user: reviewer
- surface: web, mobile
- trigger: /review-queue
- steps: 1. WatchReviewQueue 2. filter and sort by severity 3. open a session and act
- result: one list of waiting sessions
- failure cases: queue snapshot-first is a deprecated no-op (specs:388)
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:35; proto/session/v1/session.proto (GetReviewQueue, WatchReviewQueue); docs/registry/features/frontend/review-queue-severity-sort-filter.json; specs:380-388
- distinctive: severity sort default

### ssq.attention-inbox — Unified attention list
- category: alerted
- status: built-off (attention_inbox_consolidation, specs:376); the attention prose-question detection and idle-clock flags are also built-off (specs:355, 368, 372)
- user: operator
- surface: web
- trigger: attention flag on
- steps: 1. replaces separate review queue views with one list 2. prose questions count as asks when detected
- result: single attention list
- failure cases: prose detection off by default
- evidence: read-in-code
- source: specs:355-378
- distinctive: attention ack bypass fix is on (specs:363)

### ssq.reply-hidden-session — Answer a background session's question from the toast or tray
- category: steer
- status: shipped (default on, specs:246)
- user: operator
- surface: web, mobile
- trigger: hidden session asks a single-select question
- steps: 1. pick an option digit from the toast, tray or read-only view 2. ReplyToPendingQuestion writes one digit to the terminal 3. the reply is audited
- result: question answered without opening the session
- failure cases: write guards still apply
- evidence: read-in-code
- source: proto/session/v1/session.proto (ReplyToPendingQuestion); docs/registry/features/frontend/session-reply-card.json; specs:246-248
- distinctive: audited reply before every write

### ssq.hidden-session-gate — Notify only for failures and human-needed events
- category: alerted
- status: shipped (default on, specs:235)
- user: operator
- surface: web, chat-app
- trigger: hidden session (review, diagnose) emits an event
- steps: 1. routine completions dropped 2. failures and needs-human events delivered
- result: quieter notifications
- failure cases: turning it off is the rollback; the gate counts what it would suppress
- evidence: read-in-code
- source: specs:235-238; proto/session/v1/session.proto (GetDeliveryGateStats); docs/reference/notification-delivery-gate.md
- distinctive: gate status is reported as counters

### ssq.notification-tray — Notification tray and toasts
- category: alerted
- status: shipped
- user: operator
- surface: web, mobile
- trigger: any notification
- steps: 1. toast stack appears 2. move all to tray 3. tray groups and background activity tab
- result: nothing missed
- failure cases: toast cap
- evidence: read-in-code
- source: docs/registry/features/frontend/notification-tray.json; notification-toast-stack.json; notification-background-activity.json; specs:251 (background_activity_feed, default true)
- distinctive: background activity feed shows what each background session did

### ssq.notification-history — Notification history page
- category: alerted
- status: shipped
- user: operator
- surface: web, api
- trigger: /notifications
- steps: 1. GetNotificationHistory 2. mark read or clear 3. prune hidden-session notifications
- result: history list
- failure cases: none seen
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:32; proto/session/v1/session.proto (GetNotificationHistory, MarkNotificationRead, ClearNotificationHistory, PruneHiddenSessionNotifications)
- distinctive: nothing

### ssq.notification-inline-actions — Act from the notification row
- category: decide
- status: built-off (notification_inline_actions, specs:256; scopes channel:remote, tierB, action:<kind>)
- user: operator
- surface: web, mobile, chat-app
- trigger: notification row
- steps: 1. Approve, Deny, answer or decide inline 2. InvokeNotificationAction checks on every call
- result: decision from the notification
- failure cases: off reduces actions to Open session and the legacy approve/deny path
- evidence: read-in-code
- source: specs:256-258; proto/session/v1/session.proto (InvokeNotificationAction); docs/registry/features/frontend/notification-inline-actions.json
- distinctive: per-channel and per-kind scopes

### ssq.notification-slack — Slack notifications and interactive approvals
- category: alerted
- status: shipped (Slack config and webhook test are not flag-gated in the spec table)
- user: operator away from the desk
- surface: chat-app
- trigger: notification event
- steps: 1. configure Slack (UpdateSlackConfig) 2. TestSlackWebhook 3. receive message 4. interactive buttons handled by slack_interactive_handler
- result: decisions from Slack
- failure cases: signature and replay checks (slack_signature.go, slack_replay_guard.go)
- evidence: read-in-code
- source: proto/session/v1/session.proto (GetSlackConfig, UpdateSlackConfig, TestSlackWebhook); server/services/notify/slack_interactive_handler.go; docs/how-to/expose-slack-interactive-endpoint.md
- distinctive: signed and replay-guarded interactive callbacks

### ssq.health-and-pressure-alerts — Stale-session and memory-pressure alerts
- category: alerted
- status: shipped
- user: operator
- surface: web, chat-app
- trigger: session stale or memory pressure
- steps: 1. healthnotify emits operator notification 2. fork-pressure banner shows status
- result: awareness of stalls
- failure cases: none seen
- evidence: read-in-code
- source: server/services/healthnotify; docs/registry/features/frontend/stale-session-indicator.json; fork-pressure-status-banner.json
- distinctive: nothing

### ssq.guidance-and-owner-alerts — See blocked-work alerts
- category: alerted
- status: shipped
- user: owner
- surface: web
- trigger: guidance request created
- steps: 1. guidance_request notifier fires 2. item in notification list
- result: alert
- failure cases: none seen
- evidence: read-in-code
- source: server/services/notify/guidance_created_notifier.go
- distinctive: nothing

### ssq.ask-user-question — Answer Claude's AskUserQuestion prompts
- category: decide
- status: shipped (baseline); built-off for the structured path (askuserquestion_structured, specs:261)
- user: operator
- surface: web, mobile
- trigger: agent asks a multi-choice question
- steps: 1. question delivered 2. answer by live keystroke, hook reply or stored answer
- result: question answered
- failure cases: structured stage writes refused when stage off
- evidence: read-in-code
- source: docs/explanation/askuserquestion-answer-routing.md; specs:261-264; cmd/ssq-hooks/ask_user_question.go
- distinctive: answer routing has three paths

### ssq.steer-session — Steer a running session
- category: steer
- status: shipped
- user: operator
- surface: web, cli, api
- trigger: steer control, `steer`, MCP steer_session
- steps: 1. send steering text 2. text sanitised before typing 3. delivered to terminal
- result: agent receives the message
- failure cases: hidden-session readonly guard refuses (specs:284, default on)
- evidence: read-in-code
- source: cmd/commands/steer.go; proto/session/v1/session.proto (WriteToSession, SendControl); session/steertext (sanitising, per CLAUDE.md leaf list); specs:284-286
- distinctive: untrusted text sanitised before terminal input

### ssq.terminal-input-and-write-lease — Type into a terminal safely
- category: steer
- status: shipped (terminal write lease, specs:241, default on)
- user: operator
- surface: web, mobile
- trigger: typing in terminal
- steps: 1. keystrokes queued behind the per-session write lease 2. driver, nudge and MCP writes take turns
- result: no interleaved writes
- failure cases: turning lease off restores unserialised writes
- evidence: read-in-code
- source: specs:241-244; session/ (write lease)
- distinctive: one lease shared by human and automated writers

### ssq.phone-keyboard-input — Type on an Android phone
- category: steer
- status: shipped (mobile_input_layer default on, specs:183-188); queue, compose, diagnostics, edit-context sub-features built-off (specs:190-203)
- user: phone user
- surface: mobile
- trigger: touch-primary Android device
- steps: 1. hidden textarea feeds the terminal 2. soft keyboard, autocorrect and suggestions work
- result: typing on a phone
- failure cases: iOS and desktop unchanged
- evidence: read-in-code
- source: specs:183-204; docs/reference/mobile-input-layer.md
- distinctive: Android-specific input path

### ssq.run-command-in-session — Run a command in a session
- category: steer
- status: shipped
- user: agent or operator
- surface: api
- trigger: MCP run_command, send_control
- steps: 1. send command or control key 2. read output (read_session_output, wait_for_output)
- result: command output
- failure cases: none seen
- evidence: read-in-code
- source: server/mcp (run_command, send_control, read_session_output, wait_for_output)
- distinctive: wait_for_output blocks until output appears

### ssq.session-goal — Set a goal for a session
- category: steer
- status: shipped for the web goal panel; MCP set_session_goal and get_session_goal are in the backlog family and built-off (backlog); goal mode pilot built-off (goal_mode, specs:276)
- user: operator
- surface: web, api
- trigger: goal panel, set_session_goal
- steps: 1. set goal 2. goal shown in panel
- result: goal recorded for the session
- failure cases: goal mode pilot off
- evidence: read-in-code
- source: docs/registry/features/session-goal-panel.json; server/mcp/tools_goal.go; server/mcp/feature_flag_test.go:56-64
- distinctive: goal mode runs chore items through Claude Code /goal (cmd/goal-pilot, off)

### ssq.rename-pin-archive — Rename, pin, archive or unarchive a session
- category: steer
- status: shipped
- user: operator
- surface: web, api
- trigger: session menu
- steps: 1. RenameSession, PinSession 2. ArchiveSession or UnarchiveSession
- result: session reorganised or hidden
- failure cases: archived sessions are never auto-revived (.claude/rules/noarchivedrevival.md)
- evidence: read-in-code
- source: proto/session/v1/session.proto (RenameSession, PinSession, UnpinSession, ArchiveSession, UnarchiveSession); .claude/rules/noarchivedrevival.md
- distinctive: archived sessions are protected from automated revival

### ssq.tag-and-group-sessions — Tags, tagging rules and classifier
- category: setup
- status: shipped
- user: operator
- surface: web, api
- trigger: /settings/tagging-classifier, tag editor
- steps: 1. create tagging rules (UpsertTaggingRule) 2. classifier config 3. ReclassifySessionTags
- result: sessions tagged and groupable
- failure cases: none seen
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:51; proto/session/v1/session.proto (ListTaggingRules, UpsertTaggingRule, DeleteTaggingRule, ReclassifySessionTags, UpdateTaggingClassifierConfig); docs/reference/tag-organization.md
- distinctive: classifier can be LLM-backed

### ssq.bulk-select-sessions — Bulk select and act on sessions
- category: steer
- status: shipped
- user: operator
- surface: web
- trigger: checkboxes in row mode
- steps: 1. select, range select 2. act 3. undo toast
- result: batch action
- failure cases: undo window
- evidence: read-in-code
- source: docs/registry/features/session-bulk-select.json; README.md:27
- distinctive: range select with undo

### ssq.aliases — Save command aliases
- category: setup
- status: shipped
- user: operator
- surface: web, api
- trigger: alias manager
- steps: 1. ListAliases 2. UpsertAlias or DeleteAlias
- result: shorthand commands
- failure cases: none seen
- evidence: read-in-code
- source: proto/session/v1/session.proto (ListAliases, UpsertAlias, DeleteAlias); docs/registry/features/alias-manager.json
- distinctive: nothing

### ssq.workspace-and-database-switch — Switch workspace or database
- category: setup
- status: shipped
- user: operator with several state sets
- surface: web, cli
- trigger: workspace menu, `ssq workspace enroll`, SwitchDatabase
- steps: 1. ListWorkspaceTargets or ListDatabases 2. SwitchWorkspace or SwitchDatabase 3. MergeDatabase to combine
- result: different state loaded
- failure cases: hidden-session guard on workspace switch
- evidence: read-in-code
- source: proto/session/v1/session.proto (SwitchWorkspace, ListDatabases, SwitchDatabase, MergeDatabase); cmd/commands/workspace_enroll.go
- distinctive: workspace enrol from the CLI

### ssq.session-move-to-peer — Move a session to another paired host
- category: other
- status: built-off (session_move and peer_write_channel, both config-file-only and default false, specs:319-325)
- user: operator with two machines
- surface: api, cli
- trigger: StartSessionMove, `ssq peer enable-moves`
- steps: 1. CheckSessionMove 2. StartSessionMove 3. receive on peer 4. cancel if needed
- result: session on another host
- failure cases: peer write channel off answers 404
- evidence: read-in-code
- source: specs:319-325; proto/session/v1/session_move.proto (5 RPCs); cmd/commands/peer_enable_moves.go
- distinctive: signed peer pairing

### ssq.peer-pairing — Pair and approve peer hosts
- category: setup
- status: built-off (peer_write_channel, specs:324, config-only)
- user: operator with two machines
- surface: cli
- trigger: `ssq peer pair-offer`, `pair`, `approve`, `revoke`, `trust`
- steps: 1. offer 2. pair 3. approve 4. trust name
- result: trusted peer
- failure cases: revoke
- evidence: read-in-code
- source: cmd/commands/peer.go:181; cmd/commands/peer_pair.go; cmd/commands/remote_trust.go
- distinctive: QR code offer

### ssq.remote-ssh-hosts — Add SSH remotes
- category: setup
- status: shipped for kind ssh; built-off for kinds command and sshconfig (ssh_command_remotes, ssh_config_remotes, specs:309-316, config-only)
- user: operator
- surface: web
- trigger: /settings/remotes
- steps: 1. CreateRemote 2. TestRemoteConnection 3. TrustRemoteHostKey on first connect 4. ListSSHAliases to reuse ssh config
- result: remote host used for sessions
- failure cases: host key not yet trusted
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:50; proto/session/v1/remote.proto (9 RPCs); docs/registry/features/frontend/settings-remotes.json; specs:309-316
- distinctive: trust-on-first-use host key flow

### ssq.remote-access-passkey — Reach the UI from a phone or LAN
- category: setup
- status: built-off (`--remote-access` CLI flag, default false, main.go:925)
- user: operator
- surface: mobile, web
- trigger: `stapler-squad --remote-access`, `print-qr-codes`
- steps: 1. run with `--remote-access` (port 8444) 2. scan QR (print-qr-codes) 3. sign in with passkey (WebAuthn) or sign-in command
- result: UI reachable on the LAN over HTTPS
- failure cases: `--rp-id` mismatch; RP ID must match hostname
- evidence: read-in-code
- source: main.go:925-932, 964-965; web-app/src/app/login/page.tsx; docs/how-to/sign-in-through-a-trusted-proxy.md
- distinctive: WebAuthn passkeys with QR setup

### ssq.login-and-token-sign-in — Sign in with a token or passkey
- category: setup
- status: shipped (token mode); passkey proxy login and register shown when the login_methods setting lists them
- user: operator
- surface: web, mobile
- trigger: /login (expiry banner and overlay when session ends)
- steps: 1. run the sign-in command 2. open or paste the link 3. check again 4. session expiry banner and overlay
- result: authenticated session
- failure cases: session expired overlay
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:30; docs/registry/features/frontend/auth-*.json; docs/how-to/sign-in-through-a-trusted-proxy.md
- distinctive: sign-in command built from allow-listed origin

### ssq.account-page — Account and passkey management
- category: setup
- status: shipped
- user: operator
- surface: web
- trigger: /account
- steps: 1. view sign-in method and time left 2. add passkey for the proxy address
- result: account state
- failure cases: specific messages on passkey failure
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:14; docs/registry/features/frontend/auth-header-indicator.json; auth-passkey-proxy-register.json
- distinctive: nothing

### ssq.github-accounts — Connect GitHub accounts
- category: setup
- status: shipped
- user: operator
- surface: web, cli
- trigger: settings or GitHub auth prompt
- steps: 1. StartGitHubDeviceAuth 2. user approves on GitHub 3. PollGitHubDeviceAuth 4. or AddGitHubAccountWithToken or AddGitHubAccountFromCLI
- result: GitHub account available
- failure cases: RevokeGitHubToken removes it
- evidence: read-in-code
- source: proto/session/v1/github_user.proto (15 RPCs)
- distinctive: device flow, token, or import from gh CLI

### ssq.github-pr-actions — Merge, close, draft and comment on PRs
- category: review
- status: shipped (multi-PR tracking built-off: session_multi_pr, specs:271)
- user: reviewer
- surface: web, api
- trigger: PR panel, MCP
- steps: 1. view PR info and comments 2. PostPRComment 3. MergePR or MergePRDirect 4. ClosePR, ConvertPRToDraft, MarkPRReady
- result: PR state changed
- failure cases: CI red and protected branch rules
- evidence: read-in-code
- source: proto/session/v1/session.proto (GetPRInfo, GetPRComments, PostPRComment, MergePR, ClosePR); proto/session/v1/github_user.proto (MergePRDirect, ConvertPRToDraft, MarkPRReady)
- distinctive: merge from the app, not only from GitHub

### ssq.pr-fix-steering — Ask a session to fix a PR
- category: steer
- status: shipped
- user: reviewer
- surface: web, api
- trigger: Ask to fix on a PR tab; GitHub PR-fix webhook
- steps: 1. AskSessionToFixPullRequest 2. session steered with failing checks or comments 3. webhook can trigger the same
- result: fix attempted
- failure cases: webhook reopen rules (webhooktrigger github_webhook_reopened.go)
- evidence: read-in-code
- source: proto/session/v1/session.proto (AskSessionToFixPullRequest); server/services/webhooktrigger/github_webhook_pr_fix.go; docs/how-to/expose-github-webhook-endpoint.md
- distinctive: nudges from CI and review events

### ssq.restart-or-retry-session — Restart or retry a session
- category: recover
- status: shipped
- user: operator
- surface: web, api
- trigger: session menu, retry badge
- steps: 1. RestartSession or RetrySession 2. retry history recorded
- result: fresh process in same worktree
- failure cases: retry cap
- evidence: read-in-code
- source: proto/session/v1/session.proto (RestartSession, RetrySession); docs/registry/features/frontend/retry-badge.json, retry-history.json
- distinctive: retry history visible

### ssq.resume-session — Resume a hibernated or crashed session
- category: recover
- status: shipped
- user: operator
- surface: web, api
- trigger: /sessions card, resume_session, useResumeSessionFlow
- steps: 1. ResumeHibernatedSession or ResumeCrashedSession 2. conversation continues
- result: session live again
- failure cases: archived sessions stay archived (see ssq.rename-pin-archive)
- evidence: read-in-code
- source: proto/session/v1/session.proto (ResumeHibernatedSession, ResumeCrashedSession); web-app/src/app/useResumeSessionFlow.ts; server/mcp (resume_session, resume_work)
- distinctive: resume_work is a separate agent path

### ssq.hibernate-session — Hibernate and wake idle sessions
- category: recover
- status: shipped (hibernation enabled by default, config/types.go:39)
- user: operator saving resources
- surface: web, api
- trigger: HibernateSession or idle sweep
- steps: 1. HibernateSession 2. sweep 3. ResumeHibernatedSession
- result: process stopped, state kept
- failure cases: crash vs hibernate identity checks
- evidence: read-in-code
- source: proto/session/v1/session.proto (HibernateSession); config/types.go:39; server/services/session_service_hibernation_identity_test.go
- distinctive: nothing

### ssq.handoff-restart-with-summary — Restart into a fresh session with a summary
- category: recover
- status: shipped (handoff-summary default on, specs:86-88)
- user: operator at a context limit
- surface: web, api
- trigger: TriggerHandoffSummary
- steps: 1. AI handoff summary 2. restart into fresh session with it
- result: continuity with a clean context
- failure cases: summary model unavailable
- evidence: read-in-code
- source: proto/session/v1/handoff_summary.proto (GetHandoffSummary, TriggerHandoffSummary); specs:86-88
- distinctive: summary carries context forward

### ssq.checkpoints-and-clear — Checkpoint or clear conversation state
- category: recover
- status: shipped
- user: operator
- surface: web, api
- trigger: CreateCheckpoint, ClearConversationState
- steps: 1. checkpoint 2. list checkpoints 3. clear conversation
- result: saved point, or fresh context
- failure cases: none seen
- evidence: read-in-code
- source: proto/session/v1/session.proto (CreateCheckpoint, ListCheckpoints, ClearConversationState); server/services/checkpointrpc
- distinctive: nothing

### ssq.clear-dead-pane — Recover a session whose pane died
- category: recover
- status: shipped
- user: operator
- surface: web, api
- trigger: pane gone; health checker
- steps: 1. health checker detects dead pane 2. recovers unless archived 3. ClearTerminalStatusIfLive for a live pane
- result: pane restarted or status cleared
- failure cases: orphaned tmux sweeper
- evidence: read-in-code
- source: proto/session/v1/session.proto (ClearTerminalStatusIfLive); server/services/session_service_clear_terminal.go; .claude/rules/noarchivedrevival.md
- distinctive: archived sessions never revived

### ssq.connection-resync — Resync a terminal after reconnect
- category: recover
- status: shipped (base resync and exec-gate fast lane, default on); correlation ID, skip-stale slowpath, stagger, compression and batching built-off (specs:90-116)
- user: operator on flaky network
- surface: web, mobile
- trigger: visibility change or reconnect
- steps: 1. resync request 2. reply applied 3. optional batching or compression
- result: terminal state caught up
- failure cases: stale replies if correlation off
- evidence: read-in-code
- source: specs:90-117
- distinctive: flags exist for thundering-herd protection

### ssq.tmux-server-recovery — Restart the tmux server
- category: recover
- status: shipped
- user: operator
- surface: web, api
- trigger: tmux version status banner, RestartTmuxServer
- steps: 1. GetTmuxVersionStatus 2. RestartTmuxServer
- result: tmux server restarted, sessions kept per tmux-keep-server
- failure cases: old tmux versions
- evidence: read-in-code
- source: proto/session/v1/session.proto (GetTmuxVersionStatus, RestartTmuxServer); main.go:935 (`--tmux-keep-server` default true)
- distinctive: nothing

### ssq.errors-and-debug-snapshot — Read errors and capture a debug snapshot
- category: recover
- status: shipped
- user: operator
- surface: web, api
- trigger: /errors, CreateDebugSnapshot, /debug/escape-codes
- steps: 1. ListErrors 2. acknowledge 3. CreateDebugSnapshot
- result: error list and snapshot file
- failure cases: none seen
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:23, 22; proto/session/v1/session.proto (ListErrors, AcknowledgeError, CreateDebugSnapshot)
- distinctive: nothing

### ssq.terminal-capture-tap — Capture the raw terminal stream
- category: recover
- status: shipped (debug)
- user: operator diagnosing garbled output
- surface: api
- trigger: SetCaptureTap
- steps: 1. enable tap 2. reproduce 3. read capture
- result: raw stream file (records secrets)
- failure cases: secrets in capture
- evidence: read-in-code
- source: proto/session/v1/session.proto (SetCaptureTap, GetCaptureTap); docs/how-to/capture-terminal-stream-tap.md
- distinctive: nothing

### ssq.schedule-triggers — Triggers: cron, webhook, PR and CI events
- category: schedule
- status: shipped (page has no guard in route-meta; trigger types are stored in the wake trigger domain)
- user: owner
- surface: web, api
- trigger: /triggers
- steps: 1. create trigger (type cron, at, webhook, pr_event, ci_event, backlog_event, guidance_answered or session_state) 2. enable or disable 3. view execution history
- result: workflow runs on event or time
- failure cases: 5 outcome states in history
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:60; session/domain/wake_trigger.go (TriggerType constants); docs/registry/features/frontend/triggers-panel.json, trigger-form-modal.json, trigger-execution-history.json
- distinctive: the same trigger types serve wakes and workflows

### ssq.webhooks-github-and-generic — Receive GitHub or generic webhooks
- category: schedule
- status: shipped
- user: owner
- surface: api
- trigger: POST to /webhooks/github or a registered generic endpoint
- steps: 1. verify signature 2. deliver claim 3. trigger workflow or PR fix
- result: event-driven runs
- failure cases: SSRF guard on outbound callbacks; auth failure limiter
- evidence: read-in-code
- source: server/services/webhooktrigger/github_webhook_handler.go, generic_webhook_handler.go; server/services/webhooks/webhook_ssrf.go; docs/how-to/expose-github-webhook-endpoint.md
- distinctive: credential-authenticated webhook registration API with SSRF guard

### ssq.workflows — Define and run workflows
- category: schedule
- status: shipped
- user: owner
- surface: web, api
- trigger: /workflows, run_workflow
- steps: 1. create workflow 2. RunWorkflow (optionally with attachments) 3. WatchWorkflows 4. archive or delete failed sessions
- result: workflow sessions running
- failure cases: failed session cleanup
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:62; proto/session/v1/session.proto (CreateWorkflow, RunWorkflow, WatchWorkflows, ArchiveWorkflowSessions, DeleteWorkflowFailedSessions, ListTriggerFireEvents); server/mcp (run_workflow, suggest_workflow_action)
- distinctive: input attachments on workflow runs (docs/how-to/attach-images-to-workflow-runs.md)

### ssq.schedule-wake-and-reminders — Schedule an agent wake or reminder
- category: schedule
- status: built-off (agent_wake_triggers, specs:266)
- user: agent or owner
- surface: api
- trigger: schedule_wake, CreateOperatorReminder, request_help
- steps: 1. schedule wake 2. dispatcher runs at time 3. cancel_wake to stop
- result: agent resumed later
- failure cases: tools return flag_off when off; rows kept
- evidence: read-in-code
- source: specs:266-268; proto/session/v1/wake_trigger.proto (4 RPCs); server/mcp (schedule_wake, list_wakes, cancel_wake, request_help)
- distinctive: wake dispatcher scoped per trigger type

### ssq.autonomous-driver — Run a session autonomously
- category: schedule
- status: shipped (driver and pane-activity gate, default on, specs:145); re-adoption on restart built-off (autonomous_driver_readoption, specs:225); stall nudge built-off (autonomous_stall_nudge_enabled, specs:220); Diagnose & Nudge built-off (diagnose_nudge_enabled, specs:215)
- user: owner
- surface: api, web
- trigger: autonomous mode on a session or item
- steps: 1. driver loop sends prompts 2. stall detection 3. respawn or nudge on stall 4. quota gate can pause
- result: work continues without the operator
- failure cases: stalls respawn unless nudge flags on
- evidence: read-in-code
- source: session/driver; session/autonomous; specs:145-147, 215-228; docs/explanation/autonomous-stall-causes.md
- distinctive: nudges are a separate kill-switch chain

### ssq.diagnose-and-nudge — Diagnose a stuck session and nudge it
- category: recover
- status: built-off (diagnose_nudge_enabled, specs:215; diagnose-session-panel built-off, specs:175)
- user: owner
- surface: api, web
- trigger: DispatchDiagnose, diagnose_nudge_session
- steps: 1. AssembleDiagnosticBundle 2. dispatched agent investigates 3. when on, it nudges a linked stuck session 4. SubmitDiagnosisResult
- result: diagnosis and optional nudge
- failure cases: without the flag the agent can only file a bug or post a note
- evidence: read-in-code
- source: proto/session/v1/diagnose.proto (2 RPCs); specs:215-218, 175-177; server/mcp (diagnose_nudge_session, submit_diagnosis_result, diagnose_reset_remediation)
- distinctive: a nudge is a write into the pane, gated by a flag read at write time

### ssq.completion-and-quota-gates — Quota gate pauses work
- category: schedule
- status: shipped (quota config RPCs have no flag gate in the spec table)
- user: owner
- surface: web, api
- trigger: /settings/backlog-quota; GetQuotaConfig
- steps: 1. set quota 2. gate pauses dispatch when headroom is low 3. provider limits shown
- result: work held under a quota
- failure cases: pause visible in UI
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:42; proto/session/v1/quota.proto (GetQuotaConfig, UpdateQuotaConfig); proto/session/v1/session.proto (GetProviderLimits); server/services/quota
- distinctive: account-wide quota gate

### ssq.background-models — Pin the model for background LLM work
- category: setup
- status: shipped
- user: owner
- surface: web, api
- trigger: /settings/background-models
- steps: 1. GetBackgroundModels 2. UpdateBackgroundModels
- result: triage, summary and classifier calls use pinned model
- failure cases: none seen
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:41; proto/session/v1/session.proto (GetBackgroundModels, UpdateBackgroundModels); docs/registry/features/backend/background-models
- distinctive: per-task model pinning

### ssq.llm-backends — Choose LLM backends
- category: setup
- status: shipped
- user: owner
- surface: web, api
- trigger: /settings/llm-backends
- steps: 1. GetLLMBackendSettings 2. UpdateLLMBackendSettings
- result: backend selection
- failure cases: none seen
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:48; proto/session/v1/llm_backend.proto (2 RPCs)
- distinctive: nothing

### ssq.jules-dispatch — Dispatch backlog work to Google Jules
- category: start
- status: shipped (Jules settings and dispatch RPCs not gated in the spec table)
- user: owner
- surface: web, api
- trigger: /settings/jules; DispatchToJules
- steps: 1. configure Jules (UpdateJulesConfig) 2. test connection 3. consent to egress 4. dispatch
- result: work sent to Jules
- failure cases: egress consent required (ConfirmEgressConsent)
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:47; proto/session/v1/backlog.proto:1076-1081 (DispatchToJulesRequest); proto/session/v1/session.proto (TestJulesConnection, ConfirmEgressConsent); docs/how-to/dispatch-work-to-google-jules.md
- distinctive: egress consent is a separate audited step

### ssq.settings-features — Feature flag settings
- category: setup
- status: shipped (the page itself)
- user: owner
- surface: web, api
- trigger: /settings/features
- steps: 1. GetFeatureFlags 2. UpdateFeatureFlag (global or scoped) 3. some flags config-file-only
- result: flags flipped live
- failure cases: restart-required flags (TCC consent)
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:46; proto/session/v1/session.proto (GetFeatureFlags, UpdateFeatureFlag); server/services/flagsvc/feature_flag_specs.go
- distinctive: per-flag scopes and kill switches

### ssq.settings-defaults-and-programs — Global defaults, launcher presets and program config
- category: setup
- status: shipped (ProbeProgram default on, specs:16-18)
- user: owner
- surface: web, api
- trigger: /settings (defaults), /config redirect
- steps: 1. GetSessionDefaults and UpdateGlobalDefaults 2. ListProgramsConfig, UpsertProgramConfig 3. ProbeProgram 4. launcher presets
- result: defaults and programs set
- failure cases: program fails probe
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:21,45; proto/session/v1/session.proto (GetSessionDefaults, UpdateGlobalDefaults, GetLauncherPresets, ListProgramsConfig, UpsertProgramConfig, ProbeProgram); specs:16
- distinctive: `/config` and `/settings/defaults` redirect to Settings

### ssq.settings-slack-callbacks — Slack and outbound callback settings
- category: setup
- status: shipped
- user: owner
- surface: web, api
- trigger: /settings
- steps: 1. set Slack webhook 2. set callback URL (masked, never returned)
- result: outbound notifications configured
- failure cases: none seen
- evidence: read-in-code
- source: proto/session/v1/session.proto (GetCallbackConfig, UpdateCallbackConfig); docs/registry/features/frontend/callback-settings.json
- distinctive: callback URL never round-trips

### ssq.settings-backlog-stages-and-pipelines — Stages and pipeline modes
- category: setup
- status: built-off (backlog) for /settings/backlog-stages and /settings/backlog-sources; /settings/pipeline-modes is shipped (route not guarded in route-meta)
- user: owner
- surface: web, api
- trigger: /settings/backlog-stages, /settings/pipeline-modes
- steps: 1. create stage, transition, gate 2. create pipeline mode 3. set liveness definition
- result: custom workflow stages
- failure cases: workflow engine enforcement built-off
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:43-44,49; route-meta.ts:55-56; proto/session/v1/backlog.proto (CreateStage, CreateStageTransition, CreateTransitionGate, CreatePipelineMode, CreateLivenessDefinition)
- distinctive: custom stage graph with transition gates

### ssq.settings-unfinished-and-remotes-pages — Unfinished-scanner and remotes settings
- category: setup
- status: shipped
- user: owner
- surface: web
- trigger: /settings/unfinished, /settings/remotes
- steps: 1. GetUnfinishedWorkConfig, UpdateUnfinishedWorkConfig 2. remotes list
- result: scanner tuned
- failure cases: none seen
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:52,50; proto/session/v1/unfinished.proto
- distinctive: nothing

### ssq.insights-and-escape-settings — Unfinished and rules hook status pages
- category: setup
- status: shipped
- user: owner
- surface: web
- trigger: /rules, Rules page hook panel
- steps: 1. GetHookStatus 2. InstallHooks 3. see status
- result: Claude hooks installed
- failure cases: hook not installed
- evidence: read-in-code
- source: docs/registry/features/frontend/rules-hook-status.json; proto/session/v1/session.proto (GetHookStatus, InstallHooks); onboarding-hook-install.json
- distinctive: installing hooks from the UI

### ssq.onboarding-and-help — Onboarding and help pages
- category: setup
- status: shipped
- user: new user
- surface: web
- trigger: /help, onboarding
- steps: 1. read features and tours 2. install hooks in onboarding
- result: oriented user
- failure cases: none seen
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:26; docs/registry/features/onboarding-hook-install.json; README.md:7-15 (tours)
- distinctive: tours link to hosted clips

### ssq.tcc-enrichment-consent — macOS protected-folder consent
- category: setup
- status: shipped on Darwin (tcc:enrichment-pre-consent default on, specs:127-130; restart required)
- user: macOS user
- surface: desktop, web
- trigger: first run on macOS
- steps: 1. explain protected-root access 2. consent or defer 3. ContinueTCCEnrichment
- result: enrichment allowed or deferred
- failure cases: restart required
- evidence: read-in-code
- source: specs:127-130; config/tcc_consent.go; proto/session/v1/session.proto (GetTCCEnrichmentStatus, ContinueTCCEnrichment)
- distinctive: consent screen before background access

### ssq.ssq-cli-generic — Call any API method from the ssq CLI
- category: other
- status: shipped
- user: scripter
- surface: cli
- trigger: `ssq <group> <method>`
- steps: 1. commands built from proto descriptors 2. aliases 3. `--json`
- result: API output
- failure cases: timeouts
- evidence: read-in-code
- source: cmd/ssq/main.go; internal/ssqcli/command.go:93-97; internal/ssqcli/aliases.go; docs/how-to/use-ssq-cli.md
- distinctive: CLI generated from proto at runtime

### ssq.ssq-mux-wrap — Stream an IDE terminal through ssq-mux
- category: other
- status: shipped
- user: IntelliJ or VS Code user
- surface: cli
- trigger: `ssq-mux claude` alias
- steps: 1. wrap the AI CLI with a PTY multiplexer 2. output streamed to web UI
- result: external terminal visible in UI
- failure cases: see docs
- evidence: claimed-in-docs
- source: README.md:341-352; cmd/ssq-mux/main.go; docs/how-to/monitor-external-terminal-sessions.md
- distinctive: wraps any AI CLI transparently

### ssq.goal-pilot-cli — Run a goal-pilot subprocess
- category: other
- status: built-off (goal_mode, specs:276)
- user: owner
- surface: cli
- trigger: goal-pilot binary
- steps: 1. run with cost ceiling 2. heartbeat
- result: goal run
- failure cases: flag off
- evidence: read-in-code
- source: cmd/goal-pilot/main.go:25; specs:276-278
- distinctive: cost ceiling and heartbeat

### ssq.cli-utilities — Version, debug, reset, test-pty, print-qr, ensure-ports-free, get-diff, list-sessions
- category: other
- status: shipped
- user: operator or scripter
- surface: cli
- trigger: subcommands
- steps: 1. run subcommand
- result: printed output or action
- failure cases: reset wipes stored instances
- evidence: read-in-code
- source: main.go:967-985 (AddCommand list); cmd/commands/ensure_ports_free.go; cmd/commands/get_diff.go
- distinctive: reset is destructive

### ssq.open-deep-link — Open an ssq:// link
- category: start
- status: shipped (`/resolve` page not guarded in route-meta; backlog targets land on built-off backlog)
- user: operator
- surface: desktop, web
- trigger: `--open-url ssq://...` or in-app link to /resolve?url=
- steps: 1. resolve link 2. navigate to item or session
- result: opened in local UI
- failure cases: cross-host deep link resolves through GET /api/deep-link/resolve
- evidence: read-in-code
- source: main.go:942 (`--open-url`); web-app/src/app/resolve/page.tsx; web-app/src/app/sessionDeepLink.ts
- distinctive: custom ssq:// scheme with OS handler registration

### ssq.federation — Mirror sessions across hosts
- category: other
- status: built-off (`--enable-federation` CLI flag default false, main.go:928)
- user: operator with several hosts
- surface: web, api
- trigger: `--enable-federation`
- steps: 1. mirror remote sessions 2. federated watch 3. read-only, never starts a session
- result: cross-host view
- failure cases: read-only guard
- evidence: read-in-code
- source: main.go:928; server/services/federation; .claude/rules/noarchivedrevival.md
- distinctive: federation is read-only by rule

### ssq.claim-dedup-cross-host — Prevent duplicate work across hosts
- category: start
- status: built-off (cross_host_claim_dedup, specs:82); claim chip and conflict banner shipped as display
- user: owner with several hosts
- surface: web, api
- trigger: import or dequeue with external URL
- steps: 1. check claim 2. block with Import anyway override (audited) 3. claims recorded regardless
- result: duplicate work avoided
- failure cases: override audited
- evidence: read-in-code
- source: specs:82-84; proto/session/v1/backlog.proto (CheckCrossHostClaim, ListForeignClaims, OverrideClaimBlock, RecordClaimOverride, ResolveClaimDispute); docs/registry/features/frontend/claim-chip.json
- distinctive: claim records shared between hosts

### ssq.update-check-badge — Opt-in update badge
- category: alerted
- status: built-off (changelog:update-check, specs:38)
- user: operator
- surface: web
- trigger: poll GitHub Releases
- steps: 1. poll at most every 6 h 2. show badge
- result: newer release notice
- failure cases: never on source builds
- evidence: read-in-code
- source: specs:38-40
- distinctive: ETag-conditional polling

### ssq.program-probe-and-detection — Detect installed agent CLIs and probe flags
- category: setup
- status: shipped (ProbeProgram, specs:16-18, default on)
- user: operator
- surface: web, api
- trigger: program picker, program config
- steps: 1. detect programs on PATH 2. probe `--help` flags
- result: picker lists installed programs
- failure cases: program missing
- evidence: read-in-code
- source: config/config.go:1566-1657; config/clihelp; specs:16-18
- distinctive: reads each CLI's --help

### ssq.pi-support — pi coding agent support
- category: setup
- status: built-off (pi support flag, specs:141-143, default off)
- user: pi user
- surface: web, cli
- trigger: program picker entry; `ssq-hooks install pi`
- steps: 1. enable flag 2. pick pi 3. approval extension installed
- result: pi sessions with approval parity
- failure cases: disabling does not remove installed extension
- evidence: read-in-code
- source: specs:141-143; cmd/ssq-hooks/main.go:65; docs/how-to/enable-pi-support.md
- distinctive: approval-rule parity for pi

### ssq.tymux-backend — Tymux process backend and rollout
- category: other
- status: built-off (tymux flag; default off per config/config.go:577-580, not in the spec table)
- user: operator
- surface: api
- trigger: TymuxRolloutService, `tymux-snapshot`
- steps: 1. rollout status 2. per-session or global override 3. ReplaceTymuxd
- result: alternate process backend
- failure cases: rollback rehearsal
- evidence: read-in-code
- source: proto/session/v1/tymux_rollout.proto (5 RPCs); config/config.go:575-580; tymux_snapshot_cmd.go
- distinctive: graceful daemon handoff

### ssq.stream-hub-rollout — Stream hub rollout
- category: other
- status: shipped (stream_hub default true via config/config.go:782; not in the spec table)
- user: operator
- surface: api
- trigger: StreamHubRolloutService RPCs
- steps: 1. status 2. session or global override 3. complete rollback rehearsal
- result: stream hub on or off per scope
- failure cases: rollback rehearsal
- evidence: read-in-code
- source: proto/session/v1/session.proto (GetStreamHubRolloutStatus, SetStreamHubSessionOverride, SetStreamHubGlobalOverride); config/config.go:570-573, 782
- distinctive: rollout by scope

### ssq.browser-passthrough — Stream Chrome into the Browser tab
- category: other
- status: built-off (browser-passthrough, specs:46)
- user: developer previewing a web app
- surface: web
- trigger: Browser tab
- steps: 1. stream via CDP 2. inspect elements
- result: browser in the UI
- failure cases: Chrome not installed (README graceful degradation)
- evidence: claimed-in-docs
- source: specs:46-47; README.md:138-196
- distinctive: CDP passthrough

### ssq.changelog-and-upgrade — Check for and read updates
- category: other
- status: shipped (changelog page); built-off (update check)
- user: operator
- surface: web
- trigger: /changelog
- steps: 1. read notes 2. optional badge
- result: version awareness
- failure cases: none seen
- evidence: read-in-code
- source: see ssq.watch-changelog and ssq.update-check-badge
- distinctive: nothing

### ssq.session-notes — Attach a markdown note to a session
- category: other
- status: shipped
- user: operator
- surface: web
- trigger: notes panel
- steps: 1. attach or edit note 2. badge on card
- result: note visible on card
- failure cases: none seen
- evidence: read-in-code
- source: docs/registry/features/frontend/session-notes-panel.json; session-notes-card-indicator.json
- distinctive: nothing

### ssq.session-create-pr-modal — Create or draft a PR from a session
- category: review
- status: shipped
- user: owner
- surface: web
- trigger: Create PR action on session card or review queue
- steps: 1. CreatePullRequest or DraftPullRequest 2. PR opened
- result: PR exists
- failure cases: none seen
- evidence: read-in-code
- source: docs/registry/features/frontend/session-create-pr.json; proto/session/v1/session.proto (CreatePullRequest, DraftPullRequest)
- distinctive: nothing

### ssq.session-events-and-timeline — Attention and session event timeline
- category: watch
- status: built-off (session_event_log, specs:359)
- user: operator
- surface: web, api
- trigger: timeline view
- steps: 1. records turn ends and state changes 2. timeline shown
- result: event history
- failure cases: flag off
- evidence: read-in-code
- source: specs:359-361; proto/session/v1/backlog_flow.proto (GetItemFlowTimeline)
- distinctive: nothing

### ssq.dev-and-test-routes — Internal and test routes
- category: other
- status: shipped (no guard in route-meta; whether a production build includes them was not checked)
- user: developer
- surface: web
- trigger: /spike-files, /spike-lazydoc, /test/*
- steps: 1. open route 2. view harness
- result: internal page
- failure cases: none seen
- evidence: read-in-code
- source: web-app/src/app/routes.tsx:53-59; web-app/src/app/route-meta.ts
- distinctive: test harness pages shipped as routes

### ssq.deep-links-and-changelog-links — Help-page link to features with screenshots
- category: other
- status: shipped
- user: prospective user
- surface: web
- trigger: /help
- steps: 1. open feature highlights
- result: feature list
- failure cases: none seen
- evidence: claimed-in-docs
- source: README.md:9 (feature highlights link)
- distinctive: nothing

## Inventory coverage

Inventory counts were taken with commands at this commit. Each line maps an inventory item to a journey.

- Routes (`web-app/src/app/routes.tsx:13-62`, 49 page routes plus 3 redirects; titles in `route-meta.ts`):
  - `/` -> ssq.watch-dashboard
  - `/account` -> ssq.account-page
  - `/analytics/escape` -> ssq.watch-analytics-escape
  - `/artifacts` -> ssq.watch-artifacts
  - `/backlog`, `/backlog/board` -> ssq.backlog-board-and-items
  - `/backlog/flow` -> ssq.watch-backlog-flow
  - `/changelog` -> ssq.watch-changelog
  - `/config` (redirect), `/settings/defaults` (redirect) -> ssq.settings-defaults-and-programs
  - `/debug/escape-codes` -> ssq.errors-and-debug-snapshot
  - `/errors` -> ssq.errors-and-debug-snapshot
  - `/fanout` -> ssq.fanout-variants
  - `/files` -> ssq.watch-files
  - `/help` -> ssq.onboarding-and-help
  - `/history` -> ssq.watch-history
  - `/insights`, `/insights/session-detail` -> ssq.watch-insights
  - `/login` -> ssq.login-and-token-sign-in
  - `/logs` -> ssq.watch-logs
  - `/notifications` -> ssq.notification-history
  - `/owner-inbox` -> ssq.owner-inbox
  - `/resolve` -> ssq.open-deep-link
  - `/review-queue` -> ssq.review-queue
  - `/rules` -> ssq.approval-rules-manage, ssq.insights-and-escape-settings
  - `/sessions/import` -> ssq.import-external-session
  - `/sessions/new` -> ssq.create-session-web
  - `/sessions/summary` -> ssq.watch-session-summary
  - `/settings`, `/settings/features` -> ssq.settings-features
  - `/settings/background-models` -> ssq.background-models
  - `/settings/backlog-quota` -> ssq.completion-and-quota-gates
  - `/settings/backlog-sources` -> ssq.backlog-sources-and-sync
  - `/settings/backlog-stages`, `/settings/pipeline-modes` -> ssq.settings-backlog-stages-and-pipelines
  - `/settings/jules` -> ssq.jules-dispatch
  - `/settings/llm-backends` -> ssq.llm-backends
  - `/settings/remotes` -> ssq.remote-ssh-hosts
  - `/settings/tagging-classifier` -> ssq.tag-and-group-sessions
  - `/settings/unfinished` -> ssq.settings-unfinished-and-remotes-pages
  - `/spike-files`, `/spike-lazydoc`, `/test/escape-codes`, `/test/layout-overlap`, `/test/modal-frame`, `/test/modal-cluster-a`, `/test/terminal-stress` -> ssq.dev-and-test-routes
  - `/triggers` -> ssq.schedule-triggers
  - `/unfinished` -> ssq.watch-unfinished
  - `/workflows` -> ssq.workflows
- CLI (`main.go:967-985` AddCommand list; `cmd/ssq`, `cmd/ssq-hooks`, `cmd/ssq-mux`, `cmd/goal-pilot`):
  - create-session, list-sessions, list, get-session, get-diff, steer -> ssq.create-session-cli, ssq.steer-session
  - debug, version, reset, test-pty, tymux-snapshot, integration-credential, contract-bundle, print-qr-codes, ensure-ports-free -> ssq.cli-utilities, ssq.remote-access-passkey, ssq.tymux-backend
  - remote, peer, peer-bridge, workspace -> ssq.remote-ssh-hosts, ssq.peer-pairing, ssq.workspace-and-database-switch
  - ssq (generic) -> ssq.ssq-cli-generic
  - ssq-hooks (check, serve, proxy, install, export-rules, version) -> ssq.approval-hook-classify, ssq.pi-support
  - ssq-mux -> ssq.ssq-mux-wrap
  - goal-pilot -> ssq.goal-pilot-cli
  - main flags (`--mcp`, `--listen`, `--remote-access`, `--enable-federation`, `--discover-external`, `--open-url`, `--tmux-keep-server`, `--profile`, `--trace`, `--test-mode`) -> ssq.start-server, ssq.start-mcp-mode, ssq.remote-access-passkey, ssq.federation, ssq.import-external-session, ssq.open-deep-link, ssq.tmux-server-recovery, ssq.errors-and-debug-snapshot (profiling and trace flags not separately journeyed)
- MCP tools (79, all confirmed by name in `server/mcp`): every tool maps to a journey -> create_session, create_session_for_pr (ssq.create-session-mcp, ssq.create-session-from-pr); get_session, get_session_diff, list_sessions, search_sessions, read_session_output, wait_for_output (watch and steer journeys); pause_session, resume_session, stop_session, update_session, update_session_task (ssq.restart-or-retry-session, ssq.resume-session, ssq.rename-pin-archive); write_to_session, send_control, run_command, steer_session (ssq.run-command-in-session, ssq.steer-session); list_github_prs, list_session_branches, report_pr_created, request_review (ssq.github-pr-actions, ssq.session-create-pr-modal, ssq.backlog-review-verdict); backlog family (ssq.backlog-*, ssq.watch-backlog-flow); guidance family (ssq.backlog-triage-and-guidance-requests); tagging and approval rules (ssq.tag-and-group-sessions, ssq.approval-rules-manage); schedule_wake, list_wakes, cancel_wake, request_help (ssq.schedule-wake-and-reminders); request_owner_action (ssq.owner-inbox); search_claude_history (ssq.watch-history); list_workspace_peers (ssq.watch-workspace-peers); check_cross_host_claim (ssq.claim-dedup-cross-host); get_notification_history (ssq.notification-history); diagnose_nudge_session, submit_diagnosis_result, diagnose_reset_remediation (ssq.diagnose-and-nudge); run_workflow, suggest_workflow_action, reload_claude_settings_rules (ssq.workflows, ssq.approval-rules-config-file)
- Feature flags (`feature_flag_specs.go:14-395`, 86 specs): each default-false flag is a `built-off` status in the journeys above; default-true flags are shipped (see status lines). Flags not in the spec table and checked: `stream_hub` (default true, config/config.go:782) -> ssq.stream-hub-rollout; `tymux` (default off, config/config.go:577-580) -> ssq.tymux-backend.
- Proto services (19 services, 350 RPCs by `grep -c '^\s*rpc '` across `proto/session/v1`): SessionService 182 RPCs, BacklogService 82, UnfinishedWorkService 11, GitHubUserService 15, RemoteService 9, InsightsService 8, BacklogFlowService 6, GuidanceRequestService 6, ImportService 4, SessionMoveService 5, TymuxRolloutService 5, WakeTriggerService 4, DiagnosticService 2, HandoffSummaryService 2, HeadlessService 1, LLMBackendService 2, QuotaService 2, SessionSummaryService 2, SessionBundleService 2. Groups are covered by the journeys above; RPCs not individually journeyed include the SessionService `Project*`, `Database*`, `Shell*`, `Slack*`, `Jules*`, `Callback*`, `PromptHistory*`, `Worktree*` and `Checkpoint*` sets, which are mapped to their nearest journey by name only (ssq.settings-slack-callbacks, ssq.jules-dispatch, ssq.checkpoints-and-clear, ssq.workspace-and-database-switch).
- Frontend registry (93 files in `docs/registry/features/frontend/`, 13 JSON files at the registry root): covered by area, not one-by-one. Examples: `auth-*` -> ssq.login-and-token-sign-in, ssq.account-page; `insights-*` -> ssq.watch-insights; `notification-*` -> ssq.notification-tray; `approval-*` -> ssq.approval-analytics, ssq.approval-rules-manage. Entries not named in any journey's source line: `approval-rule-min-session-idle-minutes`, `approval-rules-risk-column`, `backlog-category-selector`, `backlog-origin-badge`, `backlog-sort-group-repo-path`, `backlog-pipeline-mode-selector`, `backlog-pipeline-mode-management`, `backlog-diagnose-nudge`, `backlog-jump-to-session`, `backlog-activity-log`, `backlog-triage-question-answer`, `backlog-session-steer`, `backlog-stuck-items`, `confirm-kill-dialog`, `escalation-reasoning-display`, `escape-analytics-global-view`, `session-escape-breakdown-table`, `estimated-value`, `import-*` (4), `insights-*`, `launcher-presets-*` (2), `notification-*` (remaining), `remote-connection-indicator`, `remote-host-badge`, `retry-*` (covered), `severity-badge`, `settings-remotes` (covered), `slack-notification-settings`, `stale-grouping-strategy`, `stream-hub-rollout`, `terminal-*` (covered), `trigger-*` (covered), `workflow-cron-schedule-input`, `workspace-peers-panel` (covered). These are component-level and fall under the journey named in the same area above; they were not individually traced.
- Backend registry (`docs/registry/features/backend/`, 103 entries: 46 JSON files and 57 subdirectories): each subdirectory is a backend feature area (alias, analytics, approval, backlog, browser, claude-config, ..., workspace, worktree). Areas are mapped to the journeys above by name; the per-RPC JSON files were not opened individually.
- Rules and docs: `.claude/rules/*.md` and `CLAUDE.md` describe guards (noarchivedrevival, instance-lock-free-reads, leaf-packages) and were used as evidence only for those journeys named.

## Not explored

- Handler bodies: I opened route pages' entry points, flag specs, the route table, and the MCP and CLI registrations, but not the RPC handler implementations behind most of the 350 RPCs. Step-level detail is inferred from RPC names, registry descriptions and flag descriptions.
- The frontend registry component-level entries (93 files in `frontend/`, 13 at the root) and the backend registry (46 JSON files, 57 subdirectories) were listed or sampled, not read one by one. Several frontend entries lack a description field.
- Runtime behaviour: nothing was run, built or launched (read-only brief). No claim is verified by execution.
- Desktop and mobile native surfaces: `macos/`, `desktop_registration.go`, the Homebrew `Formula/`, and `website/` were not explored. The Android phone path is taken from flag descriptions only.
- Slack Phase 2 and GitHub webhook exposure docs: only cited by path, not read.
- Trigger-type execution semantics (`session/domain/wake_trigger.go`), workflow engine enforcement logic and autonomous stall causes: cited by path, not traced.
- Built-in approval rule count: README.md:30 claims "100+"; `pkg/classifier/classifier.go` was not counted, so the claim is unverified.
- Feature-flag gating of individual RPCs (which RPCs check which flags): only the MCP backlog gate was traced (server/mcp/tool_modules.go:153-165). The UI route gates (route-meta.ts) were traced; RPC-level gating was not.
- The `tests/`, `docs/` tours, `website/` and `project_plans/` content, and the 79 MCP tools' individual schemas.
- Per-platform behaviour (Windows, Linux `register-linux-scheme`, macOS codesigning, TCC) beyond the flag descriptions.
- Doc drift: CLAUDE.md:187 says 8 grouping strategies; code has 11 (web-app/src/lib/grouping/strategies.ts:8-20). Only the grouping count was checked against code for drift.
