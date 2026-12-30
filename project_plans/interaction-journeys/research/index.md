# Comparison index

Target: **stapler-squad** @ `e8a9cf167`. Built from the 12 specs in this folder (823 journeys). Every journey id appears below, in a comparison row or a novelty item. Specs were written by small models: treat any claim not listed under Verification as unverified.

Read in this order: priority digests, novelty list, comparison tables. Mockups are one per `N##` with `UI = yes`.

| Key | Product (spec) | Source @ commit | Licence | Evidence |
|---|---|---|---|---|
| sq | stapler-squad (stapler-squad.md) | this repo | own | read-in-code |
| cad | cadence | hacKarim/cadence @ c206c91 | MIT | code + docs |
| cov | covo | hmody1m/covo @ 082da7c | MIT | code + docs |
| fd | freeduet | MarcoDeliaBot/freeduet @ 0598c74 | MIT | mostly route tables and headers |
| hc, hk, hu | hermes-agent: chat, core, UI | NousResearch/hermes-agent @ abbce79b | MIT | code + docs; UI mostly docs |
| oa, ou, oc | openclaw: apps, automation, chat | openclaw/openclaw @ d881966a3 | MIT | mostly docs |
| om | openmausbot | Open-Maus-Bot/OpenMausBot @ 25dd16e | MIT | 4 source files + screenshots |
| sx | sagax | pulsatrixtechnologies/sagax @ ebfe94d | **Source-available, no commercial use** (LICENSING.md): ideas only, never code | code + docs |

Nothing was run: no row is `seen-running`. Status: **shipped**, **built-off** (code exists, flag off or not wired), **partial**, **missing**. Verdicts are recommendations, not decisions.

## Priority digests

### (a) Away-from-desk loop

**Target today** (read in code):
- Web push works (`server/push/`, `web-app/public/push-sw.js`). An approval push carries only **Review / Later** (`server/push/subscriber.go`, `buildApprovalDataMap`); a tap opens the session's terminal tab. The target spec has no journey for push.
- `web-app/public/manifest.json` exists but no page links it, and `web-app/build/__tests__/html-shell.test.ts:18` asserts `index.html` has none. So it is not installable as built (INFERRED for the running app).
- A pending approval expires after 4 minutes (`server/services/approvals/approval_handler.go:121`).
- Inline notification actions, structured AskUserQuestion and wake triggers are built-off (`sq:notification-inline-actions`, `ask-user-question`, `schedule-wake-and-reminders`). Single-select reply to hidden sessions is shipped. Tab title and favicon show unread count.

**What others do**
- *Answer where the alert is.* Buttons or a typed short code settle the card without opening the app (`sx:reach-me-answer-by-text`, `ios-approvals-and-car`; `cov:telegram-approval-buttons`; `hc:exec-approval-card`).
- *Never approve what you cannot read.* Untruncated scrolling command (`sx:approval-take-over-composer`); Deny-only when the whole command cannot be shown (`hc:exec-approval-card`); encrypted preview or content-free alert, never plaintext (`hu:mobile-push-notifications`).
- *Remote gets less power.* An unpaired browser may answer once, never create a rule (`fd:remote-answer-once`); some cards need the security key and can only be denied from outside (`sx:reach-me-answer-by-text`).
- *Do not buzz the person who is at the desk.* "Only when I'm away", but approvals and questions always notify (`hu:mobile-push-notifications`); route to the most recently used computer (`oa:active-computer-presence`); quiet hours with urgent bypass (`cov:quiet-hours`).
- *Questions are structured.* 1-3 questions with native buttons plus free text (`oa:ask-user`, `hc:clarify-question`, `om:ask-user-card`); the next typed message answers (`oc:pending-question-answer`).
- *Say what happens on silence.* Timeout means not run (`hc:exec-approval-card`, default 300 s); no reviewer means denied, with the reason in the run error (`ou:standing-grant-automation-exec`).

**Suggested order:** N01, N02 + N03 + N07 (one design), N08, N10, N20. Push approve needs an authenticated action path from the service worker; that design is not covered by any source read.

### (b) Busy-session composer

**Target today:** no queue or send-mode UI found (searched `web-app/src`, `server`, `session`, `proto`). `WriteToSession`/`sq:steer-session` write straight to the terminal under the write lease, so what happens while the agent is busy is the agent TUI's own behaviour (not checked). The phone toolbar has a Ctrl+C key; a phone compose box exists, flag `mobile_input_compose` off.

**What others do**
- *Three named modes,* set per send or per session: send now or steer (lands after the current tool call), queue (next turn), interrupt (`hc:busy-mode-choose`, `oc:queue-followup-collect-interrupt`, `hu:queue-steer-or-interrupt-turns`). Defaults differ: interrupt (hc), steer (oc).
- *Say what will happen.* Button label switches between "Send into the running turn" and "Queue message" by engine ability; a second Enter steers the queue (`sx:send-into-running-turn`).
- *The queue is server-side and editable:* edit, delete, reorder, "Next", steer one row; survives restart and shows in every window (`hu:queue-steer-or-interrupt-turns`, `hc:edit-or-steer-queued`).
- *Stop pauses the queue* until resumed (`hc:stop-holds-queue`).
- *Be honest about delivery.* Never resend an unacknowledged steer; show "lost during restart, Discard" (`hu`, `hc:discard-lost-turn`). Interrupt is silently demoted to queue while subagents run or context compacts (`hc:interrupt-redirect`).
- *Limits:* steering never stops a running tool; some states cannot be steered (`oc:queue-steer-default`); cap 20 with a summary of overflow (`oc:queue-cap-and-drop`).

**For planning:** a terminal-driven target cannot inject mid-turn except through what the agent TUI accepts, so a server-held queue released on detected idle is the safe first cut (INFERRED). Mock N23, N24, N25, N26, N27.

### (c) Per-session chat view

**Target today:** `web-app/src/components/backlog/SessionMonitor.tsx` already has a Terminal / History toggle, behind `backlog:conversation-view` (off): last 30 Claude history messages, polled every 5 s, truncated at 800 characters, tool blocks shown as `[tool: name]`, plus a one-line input and 1/2/3/y/n buttons. It is only on the backlog item page. The session page has no chat tab (`SessionDetail.tsx:37`). History search has its own message modal. The data is Claude history files, so other programs are not covered (INFERRED).

**What others do**
- *One continuous thread per agent,* with "New topic" to reset (`sx:chat-single-running-conversation`, `cov:send-chat-message`); the same conversation on every client (`hu:webapp-chat-embedded-terminal`, docs).
- *Fold the noise:* named tool chips (`om:bot-chat`); steps fold when the turn ends, long answers and files stay out (`hu:watch-work-log`); one editable status message (`oc:progress-draft`).
- *Pin live state by the composer:* task list, subagents, context meter (`hu:watch-task-progress`, `watch-live-subagents`, `sx:context-meter`).
- *Decisions take over the composer,* one at a time with "n of N" (`sx:approval-take-over-composer`).
- *Long-chat navigation:* find, per-prompt rail, reading position pinned to a message (`sx:message-find`, `hu:transcript-navigation`).
- *Keep the terminal:* `hu` Webapp chat is the embedded terminal; a chat tab should sit beside Terminal, not replace it.

Mock N39, N40, N43, N47, N48, N44.

## Comparison

### Start

| Capability | Target app | Others (journey ids, product prefix dropped) | Borrow / adapt / skip |
|---|---|---|---|
| Create a session or chat from the UI | shipped: create-session-web, create-session-omnibar, start-server | **cov** send-chat-message · **fd** start-chat-web, group-chat · **hu** start-new-chat, command-palette-jump, webapp-open-with-launch-link · **oa** control-ui-sidebar-sessions, command-palette, tui · **hk** new-session, tui-navigation · **hc** start-new-session, topic-dm-threads · **om** sidebar-roster, task-button · **sx** chat-single-running-conversation | skip (at parity) |
| Create from PR, issue or backlog item | shipped: create-session-from-pr, import-github-issue, backlog-dispatch-session, jules-dispatch, claim-dedup-cross-host | — | skip |
| Create from CLI, agent tool or API | shipped: create-session-cli, create-session-mcp, ssq-cli-generic | **sx** headless-sagax-cli, api-and-agent-api · **hc** api-openai-compatible, api-sessions, api-durable-runs · **oa** cli-attach-claude-code, cli-docs-search · **cov** api-token · **hk** prompt-in-editor | skip |
| Variants, subagents and parallel work | shipped: fanout-variants | **hk** delegate-task, delegate-batch, mixture-cost-strategy, side-question-background · **hc** background-run · **ou** sub-agent-delegate, sub-agent-depth-and-concurrency · **cov** background-task-create, task-steer, task-pause-resume-cancel, task-retry, task-report-and-complete, task-delete · **oa** search-page | skip; subagent visibility N42 |
| Adopt sessions started elsewhere; deep links | shipped: import-external-session, ssq-mux-wrap, open-deep-link | **hu** session-import, desktop-deep-link-open · **hc** handoff-to-chat, detached-conversation · **hk** handoff | skip |
| Worktrees and projects | shipped: workspace-and-database-switch, aliases | **hu** create-worktree-lane, repo-discovery-projects · **hk** branch-worktree · **cad** step-folder-workdir | skip |

### Watch

| Capability | Target app | Others (journey ids, product prefix dropped) | Borrow / adapt / skip |
|---|---|---|---|
| Session list, grouping, unread, board | shipped: watch-dashboard, watch-board-view, tag-and-group-sessions, rename-pin-archive, bulk-select-sessions, watch-workspace-peers | **hu** sessions-list-unread-archive · **hk** tui-session-switch, resume-session · **hc** agents-status, resume-session · **cov** topic-edit, orb-status · **cad** tui-open, tui-runs-list, tui-header, tui-help · **fd** who-is-working | skip |
| Live output stream | shipped: watch-terminal, terminal-touch-and-scroll, connection-resync, stream-hub-rollout | **hc** send-and-stream · **cov** live-updates-websocket · **hu** popout-session-window · **oa** offline-reconnect | skip |
| Chat / transcript view | built-off (backlog item page only); history search shipped: watch-history | **hk** context-status · **cov** progress-bubbles | add N39, N40, N44 |
| Progress, tasks and tool activity | partial: session-goal, session-events-and-timeline, watch-logs | **hu** watch-work-log, watch-task-progress, watch-live-subagents, watch-status-bar · **oc** progress-draft, verbose-tool-summaries, typing-indicator · **hc** notification-levels | adapt N40, N41, N15 |
| Diff, files and artifacts | shipped: watch-diff, watch-files, edit-files, watch-artifacts | **hu** browse-files, preview-rail-and-files, artifacts-gallery, hide-vs-close-stateful-pane, review-git-changes-and-commit · **oa** diffs-viewer, portals, systems-workspace · **fd** offer-file-download · **cov** open-artifact, artifact-download | adapt N50, N51 |
| Cost, usage and analytics | shipped: watch-insights, watch-analytics-escape, watch-backlog-flow, approval-analytics | **hu** webapp-logs-analytics, webapp-status-page · **oa** usage-page · **cov** usage-and-cost, logs-view · **fd** routines-page · **cad** runs-cli, logs-cli, tui-run-panes, tui-steps-and-legend, tui-workflows-view · **hk** usage-rate-limits | skip; meter N47 |
| Session summary, history and search | shipped: watch-session-summary, handoff-restart-with-summary | **hk** session-title-history-save · **ou** session-search-and-visibility · **hu** webapp-sessions-browse · **hc** platform-matrix | skip |
| Stranded work and next-up | shipped: watch-unfinished, watch-worktrees-up-next | **cov** make-filter · **fd** whiteboard-and-notebook | skip |
| Changelog, update badge, help | shipped: watch-changelog, changelog-and-upgrade, update-check-badge, onboarding-and-help, deep-links-and-changelog-links | **hu** mobile-app-announcement · **cov** check-for-updates, about-and-legal, feedback-and-bug-report · **cad** version, help · **sx** feedback-command · **hk** help-palette-quit · **oa** cli-docs-search | skip |

### Alerted

| Capability | Target app | Others (journey ids, product prefix dropped) | Borrow / adapt / skip |
|---|---|---|---|
| Web push to phone | shipped (Review / Later only; no journey in the target spec) | **cov** push-notification-lock-screen, notify-test · **hu** mobile-push-notifications · **oa** notifications-browser | add N02, N10, N11 |
| Installable web app | built-off (manifest present, not linked) | **cov** pwa-install, android-connect-server | add N01 |
| In-app toasts, tray, history | shipped: notification-tray, notification-history, attention-inbox, hidden-session-gate | **cov** in-app-toast, delete-feed-item · **hu** notifications-tray, inbox · **cad** menubar-notifications · **hc** completion-notifications, home-channel-alerts · **oc** chat-app-notifications, reaction-notifications, error-policy · **oa** mention-alerts | skip |
| Slack, webhook and chat-app delivery | shipped: notification-slack, settings-slack-callbacks | **cad** notify-webhook · **ou** automation-delivery · **cov** ntfy-notification, telegram-mirror, quiet-hours · **sx** reach-me-answer-by-text, approval-held-signals · **hc** platform-event-callback, kanban-in-chat | adapt N12; maybe N16 |
| Stuck, stale and resource alerts | shipped: health-and-pressure-alerts, guidance-and-owner-alerts, backlog-stuck-items | **fd** colleague-quiet-notice · **oa** active-computer-presence | skip |
| Morning brief and proactive check-ins | missing | **cov** morning-brief, proactive-setting · **fd** morning-brief, check-in-and-suggestions · **sx** proactive-watches · **ou** standing-orders, standing-intent | adapt N96 |

### Decide

| Capability | Target app | Others (journey ids, product prefix dropped) | Borrow / adapt / skip |
|---|---|---|---|
| Approve or deny a tool request | shipped: approval-decide, approval-hook-classify | **cov** approval-approve, approval-decline, request-approval-tool · **fd** approval-card · **hc** exec-approval-card, approve-deny-text · **hk** approval-prompt, gateway-approval-cards, background-subagent-approvals, approval-mode · **ou** exec-approval-prompt, approval-by-session-reviewer · **oc** exec-approval-buttons, approve-command-text, owner-command-private-approval · **cad** approve-reject-cli, approve-reject-tui, approve-menubar · **sx** approval-take-over-composer, approval-answer-choices · **om** gated-action-approval, approval-check | adapt N03, N43 |
| Approve from phone, chat or remote | partial: notification-inline-actions | **fd** approve-in-chat-app, remote-answer-once · **cov** telegram-approval-buttons · **ou** approval-forwarding · **sx** ios-approvals-and-car | add N02 |
| Approval policy, rules, auto-judging | shipped: approval-rules-manage, approval-rules-config-file | **cov** approval-policy · **hk** smart-approval, preapproved-only, yolo, tool-policy-rules, plugin-opt-in, skills-project-trust · **hc** approval-mode-yolo, destructive-slash-confirm · **ou** exec-policy-modes, allowlist-and-safe-bins, mcp-tool-grant, standing-grant-automation-exec · **fd** saved-rules, team-approval-settings, always-ask-cases, payments-words-floor, reviewer-model-check, full-access, host-commands, mail-standing-rule · **sx** approval-levels, approval-rules, approval-auto-verdict, ios-composer-modes | adapt N04, N57, N83 |
| Approvals inbox and audit | partial: review-queue | **sx** approvals-inbox, action-journal | adapt N58, N56, N06 |
| Approval expiry | partial | **cov** approval-expiry · **hk** denial-breaker | add N07 |
| Agent questions and guidance | built-off (structured path): ask-user-question, reply-hidden-session, backlog-triage-and-guidance-requests, owner-inbox | **hc** clarify-question, model-picker-telegram · **oa** ask-user · **oc** pending-question-answer · **om** ask-user-card, bot-onboarding · **cov** task-ask-user · **sx** decision-model-who-answers | add N08 |
| Plans and completion gates | shipped: backlog-plan-and-approve, backlog-workflow-engine | **hk** plan-mode, goal-quality-gate · **hc** plan-and-moa | skip |
| Email and outbound actions | missing | **cov** email-draft-send-smtp, email-send-from-telegram, email-dismiss, http-request · **hc** private-reply, mute-chat · **fd** passwords-sign-in-request | skip (agent capability) |

### Steer

| Capability | Target app | Others (journey ids, product prefix dropped) | Borrow / adapt / skip |
|---|---|---|---|
| Send input to a running session | shipped: steer-session, terminal-input-and-write-lease, run-command-in-session, phone-keyboard-input | **hu** webapp-chat-embedded-terminal, terminal-per-machine · **ou** session-steer · **oc** inbound-text-batching · **hc** discord-group-sessions | skip |
| Busy-time queue, steer, interrupt | missing (agent TUI's own behaviour only) | **hu** queue-steer-or-interrupt-turns · **hc** busy-mode-choose, interrupt-redirect, steer-mid-turn, queue-follow-ups, edit-or-steer-queued · **oc** queue-steer-default, queue-followup-collect-interrupt, followup-command, steer-command-and-tell-alias, queue-cap-and-drop · **hk** queue-steer-stop · **sx** send-into-running-turn · **ou** session-queue-and-stop | add N23, N24, N25 |
| Stop a turn | partial (Ctrl+C key, Pause All in bulk bar) | **cov** stop-turn · **hc** stop-hard, stop-holds-queue, pause-global · **oc** stop-and-cancel-queued · **sx** stop-running-turn · **fd** take-back-control | add N26, N62 |
| Composer helpers: attachments, commands, references, voice | partial | **cov** attach-files, dictate-text, telegram-upload · **hu** attach-files-and-images, suggested-next-prompt, pick-model-in-composer, voice-dictation-and-voice-chat · **hk** context-references, skills-invoke, model-switch, display-toggles, clipboard-attach · **sx** composer-keyboard-map, composer-attachments-and-plus, dictation-and-voice-note, slash-commands · **fd** slash-commands, voice-dictation · **oa** control-ui-dictation | add N35, N34; maybe N36 |
| Annotate preview or drive the agent's browser | partial: browser-passthrough | **hu** annotate-live-page, browser-pane-background-tabs, hud-tab-switch-without-model · **oa** computer-use, chrome-extension · **sx** computer-and-browser · **om** computer-panel · **hk** computer-use | maybe N89, N52 |
| Lessons, memory and feedback | partial: backlog-completion-reviewer, background-models | **fd** learn-from-mistakes · **hk** memory-agent-writes, refine-lessons · **cov** memory-manage | maybe N86 |

### Review

| Capability | Target app | Others (journey ids, product prefix dropped) | Borrow / adapt / skip |
|---|---|---|---|
| Ship, review and merge PRs | shipped: backlog-pr-ship, github-pr-actions, session-create-pr-modal, pr-fix-steering, backlog-review-verdict, backlog-send-back | **hk** kanban-pr-contract | skip |
| Second-opinion review | shipped (backlog items) | **hk** review-subagent, moa · **hc** review-and-refine · **fd** iron-rule-hand-off, reviewer-model-check | maybe N55 |
| Notes, artifacts, export, share | partial: session-notes | **hu** export-markdown-report, interactive-html-preview, memory-graph-star-map · **cov** export-thread-markdown, artifact-versions · **sx** message-share-export, pages-publish-and-comment, library-and-memory · **hk** deliverable-mode | maybe N60 |

### Recover

| Capability | Target app | Others (journey ids, product prefix dropped) | Borrow / adapt / skip |
|---|---|---|---|
| Resume, restart, hibernate | shipped: restart-or-retry-session, resume-session, hibernate-session, clear-dead-pane, tmux-server-recovery, tymux-backend | **hc** delivery-survives-crash, restart-when-idle, discard-lost-turn, telegram-cold-boot-queue, platform-reconnect-control · **oc** restart-resume, stalled-turn-continuation · **hu** desktop-recover-reconnect, webapp-system-restart, webapp-move-dashboard-to-gateway, renderer-memory-ceiling · **hk** quit-restart · **cad** dead-holder-recovery, graceful-stop, menubar-crash-guard, menubar-duplicate-guard, resume-failed-run | skip |
| Checkpoints, rewind, fork, clear | shipped (conversation forks; no file restore): checkpoints-and-clear | **hk** rewind-fork, undo-turns, rollback-checkpoints, retry-compress-context · **hc** undo-retry-rewind, branch-thread, resume-session · **oa** chat-rewind-fork · **ou** session-reset-policy · **cov** clear-conversation-approvals, reset-scopes · **sx** message-edit-regenerate-retry | maybe N54, N45 |
| Usage limits and engine failures | shipped: completion-and-quota-gates | **cad** usage-limit-park, usage-limit-config · **fd** engine-failover · **cov** mcp-reload | adapt N64 |
| Stall diagnosis and errors | shipped: diagnose-and-nudge, autonomous-driver, errors-and-debug-snapshot, terminal-capture-tap | **oa** cli-doctor-triage, custodian-agent, loop-guard · **hk** debug-report, cron-watchdog · **hc** update-and-debug, bot-loop-guard · **oc** bot-loop-protection · **cov** developer-mode · **cad** validate | maybe N66 |

### Schedule

| Capability | Target app | Others (journey ids, product prefix dropped) | Borrow / adapt / skip |
|---|---|---|---|
| Cron / timed workflows | shipped: schedule-triggers, workflows | **cad** run-now, run-flags, schedule-cron, daemon, daemon-once, daemon-service, daemon-uninstall, scheduler-toggle-tui, concurrency-policy, catchup, next, tui-calendar, resources, agent-step-claude, agent-step-opencode, agent-extract · **hk** cron-create, cron-schedule-formats, cron-tick-run, cron-catch-up, cron-inspect-control · **ou** create-scheduled-job, one-shot-reminder, list-inspect-history, run-now-or-due, missed-run-catch-up, stagger-top-of-hour, command-and-script-payloads, agent-turn-overrides, heartbeat-migration · **hc** cron-in-chat, api-jobs, cron-delivery-targets · **hu** webapp-cron-jobs, routines-recurring-tasks | adapt N68, N69, N70 |
| Event, webhook and watcher triggers | shipped: webhooks-github-and-generic | **hc** webhook-event-to-agent, webhook-direct-and-cron, webhook-dynamic-subscriptions, webhook-security · **hu** webapp-webhooks-manage · **ou** webhook-agent-hook, imap-email-trigger, on-exit-watch, stream-watcher, condition-watcher, mcp-tools-in-scripts, mcp-event-subscription, internal-hook-lifecycle · **fd** event-triggers · **hk** gateway-hooks, cron-script-prerun | adapt N21 |
| Agent wakes and reminders | built-off: schedule-wake-and-reminders | **ou** operator-continuation, dynamic-pacing · **cov** agent-schedules-routine, morning-brief | add N20 |
| Routines, loops, goals | partial (goal mode off) | **cov** routine-scheduled-run, routine-create-edit, routine-run-now, routine-delete · **fd** routine-create-in-chat, routine-runs-headless, routine-autonomy, demonstrate-a-task · **sx** routine-create-and-schedule, routine-only-when-changed, order-follow-up · **om** routines · **ou** loop-chat-shortcut, goal-mode, job-scratch, monitoring-window · **hk** loop-recurring, goal-standing, cron-chain-skills, cron-blueprint, cron-suggestions · **hc** goal-and-loop · **oa** goal-session, lobster-workflow | maybe N72 |
| Workflow steps and isolation | partial | **cad** shell-step, fan-out, dependencies-and-conditions, outputs, inputs, cache, retries-timeouts, approval-gate, sandbox-per-step, sandbox-force-backend, sandbox-opt-out, allow-paths, step-env, require-sandbox, env-vars, examples · **ou** swarm-fan-out | maybe N79 |
| Kanban / multi-agent board | shipped (backlog): backlog-board-and-items, backlog-create-and-refine, backlog-epics, backlog-dependencies, backlog-sources-and-sync | **hk** kanban-board, kanban-boards-multi · **hu** desktop-plugin-kanban | skip |

### Setup

| Capability | Target app | Others (journey ids, product prefix dropped) | Borrow / adapt / skip |
|---|---|---|---|
| Install, onboarding, first run | shipped: settings-defaults-and-programs, program-probe-and-detection, insights-and-escape-settings, goal-pilot-cli, cli-utilities, tcc-enrichment-consent | **cov** first-run-setup, server-start-and-port, docker-deploy, demo-scripted-story · **fd** start-local-install, desktop-first-run, first-day-team-proposal, update-with-go-back · **hk** setup-doctor, config-cli, update-uninstall, init-agents-md, provider-auth · **hu** first-run-setup-guide, desktop-auto-update, desktop-uninstall, mobile-connect-phone · **oa** onboard-cli-quickstart, onboard-custom-setup, setup-baseline, onboard-non-interactive, install-script, standalone-binary, docker-and-hosts, cli-environment-isolation, cli-database-migration · **sx** cli-and-self-host-setup · **cad** doctor · **om** settings | skip; maybe N85 |
| Models, engines, agent programs | shipped: llm-backends, pi-support | **cov** model-claude, model-openai-compatible · **fd** connect-claude-plan, engines-page-admin, local-model-engine · **hu** set-default-model-and-aux-models, provider-and-credentials-settings, webapp-models-page, webapp-config-and-keys · **sx** models-and-effort, local-models · **om** switch-model · **hc** model-and-reasoning-in-chat | skip |
| Remote access and sign-in | shipped: remote-access-passkey, login-and-token-sign-in, account-page, peer-pairing, remote-ssh-hosts, federation, session-move-to-peer, github-accounts | **cov** sign-in-password, session-password-change, session-list-and-revoke, desktop-phone-access, cli-reset-password · **fd** sign-in-exact-address, pair-phone-or-browser, mobile-app · **hu** connect-remote-backend, agents-across-machines, webapp-remote-access-oauth, webapp-password-and-oidc, webapp-sign-out · **oa** qr-mobile-pairing, pair-browser-code, control-ui-sign-in, remote-access, connect-headless-node · **oc** telegram-node-pair, node-device-approve-cli | skip |
| Integrations, MCP, plugins, skills | partial: start-mcp-mode | **cov** mcp-connect, builtin-tools-toggle · **fd** connect-app, github-link, learned-skills, settings-in-chat, memory-sources · **hk** mcp-add, mcp-oauth-login, mcp-enable-test, tools-toolsets, reload, plugins-manage, skills-search-install, skills-publish-tap, skills-progressive, curator, tool-search, memory-provider, secrets-vault, profiles, browser-connect · **hc** skills-tools-mcp-in-chat, platform-plugin-setup, relay-connector, telegram-local-bot-api, telegram-webhook-mode · **hu** capabilities-page, webapp-skills-plugins-mcp, webapp-channels, webapp-pairing-approve, quick-setup-messaging-qr, export-import-agent, webapp-profile-builder, webapp-plugin-dashboard-theme · **oa** mcp-settings, plugins-and-skills-manage, templates-clawhub · **ou** skills-load-and-gate, self-learning-review · **sx** connections-mcp-and-engines, skills-self-revise · **om** plugins-entry · **oc** telegram-join-intro, telegram-config-by-chat | skip mostly; maybe N88, N87 |
| Feature flags, appearance, language, shortcuts | partial (flags, themes): settings-features, settings-backlog-stages-and-pipelines, settings-unfinished-and-remotes-pages, dev-and-test-routes | **cov** theme-and-appearance, language-and-rtl, autonomy-and-steps, developer-mode · **hu** theme-and-appearance, rebind-shortcuts, interface-mode-simple-advanced, layout-presets, keep-computer-awake, pet-desktop-companion · **oa** locale-setup · **hk** display-toggles, pet · **sx** localization | skip |
| Backup and data portability | partial (session bundle, rules) | **cov** export-backup, import-backup · **hk** backup-restore · **fd** team-file-export | maybe N90 |

## Novelty list

### Away from desk

| # | Feature (one UI change) | Seen in | Value to target | Effort | Verdict | UI |
|---|---|---|---|---|---|---|
| N01 | Installable app: link the existing manifest, offer "Add to home screen" | **cov** pwa-install | High: the file exists but no page links it; iOS web push needs an installed app | S | add | yes |
| N02 | Approve / Deny buttons on the push notification itself | **sx** ios-approvals-and-car, reach-me-answer-by-text · **cov** push-notification-lock-screen, telegram-approval-buttons · **hu** mobile-push-notifications | High: today's push offers only Review / Later | M | add | yes |
| N03 | Approval sheet opened from a push: whole command, never truncated; Approve disabled if it cannot be shown | **sx** approval-take-over-composer · **hc** exec-approval-card · **fd** approval-card · **ou** exec-approval-prompt | High | M | add | yes |
| N04 | "Always allow" with scope picker (this command in this folder / this session / standing rule) | **sx** approval-answer-choices · **hk** approval-prompt · **fd** saved-rules · **ou** mcp-tool-grant | High; create-rule step exists inside off-by-default inline actions | M | add | yes |
| N05 | "I did it myself" answer on an approval: the agent continues, the action is never run for it | **fd** approval-card, approve-in-chat-app | Medium: useful when the fix was done by hand | S | maybe | yes |
| N06 | "Allow all read-only (N)" batch for waiting approvals | **sx** approval-answer-choices | Medium | M | add | yes |
| N07 | Expired approval stays listed with "answer in terminal" plus a configurable timeout | **cov** approval-expiry · **hc** exec-approval-card · **oa** ask-user | High: target waits 4 min by default, short for a phone | S | add | yes |
| N08 | Multi-question card (choices, "Other" free text, multi-select) from push or tray | **hc** clarify-question · **oa** ask-user · **om** ask-user-card, bot-onboarding · **cov** task-ask-user | High: target replies to single-select only; structured path off | M | add | yes |
| N09 | Composer says "Your next message answers this question" | **oc** pending-question-answer | Low-medium | S | maybe | yes |
| N10 | Push policy Always / Only when away / Never, approvals always through | **hu** mobile-push-notifications · **oa** active-computer-presence | High | M | add | yes |
| N11 | Per-event push toggles and a "Send test" button | **hu** mobile-push-notifications · **cov** notify-test | Medium: target has one on/off toggle | S | add | yes |
| N12 | Quiet hours with urgent bypass | **cov** quiet-hours · **ou** monitoring-window | Medium | S | add | yes |
| N13 | Mute one session's alerts | **hc** mute-chat · **hk** display-toggles | Medium | S | add | yes |
| N14 | Needs-you count on the installed app icon | **oa** notifications-browser | Medium: tab title badge already exists | S | add | yes |
| N15 | One updating status line per session (in-app and push tag) | **oc** progress-draft · **hu** mobile-live-activity, pet-desktop-companion | Medium | M | maybe | yes |
| N16 | Extra channels (ntfy, Telegram, SMS) with reply-by-short-code | **sx** reach-me-answer-by-text · **cov** ntfy-notification · **ou** approval-forwarding | Medium; Slack already covers one | L | maybe | yes |
| N17 | Start and talk to sessions from a chat app | **fd** chat-slack-teams, sms-link-and-chat · **cov** telegram-pair, telegram-chat-and-status · **hu** quick-setup-messaging-qr | Low while the web app is installable | L | no | yes |
| N18 | Unpaired remote browser may answer once, never make rules | **fd** remote-answer-once, pair-phone-or-browser | Medium: safety for phone approval | M | maybe | yes |
| N19 | "Private session": no content in push or external channels | **sx** confidential-thread · **hu** mobile-push-notifications | Low-medium | S | maybe | yes |
| N20 | Wake triggers page: create "when PR passes / session idles, steer or tell me" | **sx** routine-create-and-schedule · **ou** operator-continuation, standing-intent | High: engine built, flag off | M | add | yes |
| N21 | Trigger on a watched command, file or script result changing | **sx** routine-only-when-changed · **ou** condition-watcher, stream-watcher, on-exit-watch · **hk** cron-script-prerun | Medium-high | M | maybe | yes |
| N22 | Agent offers a reminder or schedule; accept / dismiss card | **ou** suggest-reminder-from-chat, promote-repeated-job · **hk** cron-suggestions · **cov** agent-schedules-routine | Medium | M | maybe | yes |

### Busy composer

| # | Feature (one UI change) | Seen in | Value to target | Effort | Verdict | UI |
|---|---|---|---|---|---|---|
| N23 | Composer with Send now / Queue / Interrupt modes | **hu** queue-steer-or-interrupt-turns · **hc** busy-mode-choose, interrupt-redirect, steer-mid-turn · **oc** queue-steer-default, queue-followup-collect-interrupt, followup-command, steer-command-and-tell-alias · **sx** send-into-running-turn | High | M | add | yes |
| N24 | Queue chips: edit, reorder, delete, send next, steer | **hu** queue-steer-or-interrupt-turns · **hc** queue-follow-ups, edit-or-steer-queued · **sx** send-into-running-turn · **hk** queue-steer-stop | High | L | add | yes |
| N25 | Stop pauses the queue; "Resume queue" banner | **hc** stop-holds-queue · **hu** queue-steer-or-interrupt-turns | High (safety) once a queue exists | S | add | yes |
| N26 | Visible Stop button, Esc with a fixed priority | **sx** stop-running-turn · **oc** stop-and-cancel-queued · **cov** stop-turn · **hc** stop-hard | High on phone: today it is a Ctrl+C key | S | add | yes |
| N27 | Delivery state per message (queued / steered / unconfirmed / lost, discard) | **hc** discard-lost-turn, delivery-survives-crash · **hu** queue-steer-or-interrupt-turns · **oc** restart-resume | Medium: no silent resend | M | add | yes |
| N28 | Queue cap with a "N messages summarized/dropped" notice | **oc** queue-cap-and-drop | Low | S | no | yes |
| N29 | "Ask on the side" without interrupting the run | **hc** btw-side-question · **oa** side-chat · **hk** side-question-background | Medium | M | maybe | yes |
| N30 | Suggested next prompt as ghost text, Tab to accept | **hu** suggested-next-prompt · **sx** composer-keyboard-map | Low: extra model cost | M | maybe | yes |
| N31 | Recall previous prompts (up arrow / history list) | **hu** queue-steer-or-interrupt-turns · **hk** resume-session | Medium: server RPC exists, no UI calls it | S | add | yes |
| N32 | Expanding full-height prompt editor | **hk** prompt-in-editor | Low-medium; phone compose box built, off | S | maybe | yes |
| N33 | Attachment chips and paste-screenshot in the composer | **hu** attach-files-and-images · **sx** composer-attachments-and-plus · **cov** attach-files · **oc** inbound-text-batching | Medium: upload exists in terminal toolbar only | S | add | yes |
| N34 | @ autocomplete for files and URLs | **hk** context-references | Medium | M | add | yes |
| N35 | Slash-command and skill picker | **sx** slash-commands · **fd** slash-commands · **hk** skills-invoke · **hc** skills-tools-mcp-in-chat | Medium-high on phone | M | add | yes |
| N36 | Dictation mic button | **oa** control-ui-dictation · **hu** voice-dictation-and-voice-chat · **sx** dictation-and-voice-note · **cov** dictate-text · **fd** voice-dictation | Medium on phone (OS keyboard mic already works) | S | maybe | yes |
| N37 | Hands-free voice conversation with the session | **cov** voice-mode · **hk** voice-realtime, voice-push-to-talk, voice-live-transcript · **oa** talk-mode · **sx** voice-call · **fd** voice-session-live · **hc** voice-messages, discord-voice-channel · **om** voice | Low | L | no | yes |
| N38 | Read a reply aloud | **fd** voice-read-aloud · **hk** voice-tts · **oa** talk-voice-select | Low | S | no | yes |

### Chat view

| # | Feature (one UI change) | Seen in | Value to target | Effort | Verdict | UI |
|---|---|---|---|---|---|---|
| N39 | Per-session Chat tab (bubbles from the transcript) beside Terminal | **cov** send-chat-message · **om** bot-chat · **hu** webapp-chat-embedded-terminal · **sx** chat-single-running-conversation · **oa** control-ui-sidebar-sessions | High: exists only in backlog item view, flag off | M | add | yes |
| N40 | Tool calls as named chips; work log folds when the turn ends | **om** bot-chat · **hu** watch-work-log · **oc** verbose-tool-summaries · **sx** working-line-and-activity · **cov** progress-bubbles | High | M | add | yes |
| N41 | Task list pinned above the composer | **hu** watch-task-progress · **fd** whiteboard-and-notebook | Medium: goal panel already has a task tree | S | add | yes |
| N42 | Subagent tray with elapsed time and Steer / Stop | **hu** watch-live-subagents · **ou** sub-agent-watch-and-stop · **fd** who-is-working · **hc** agents-status | Medium: target shows a count chip | M | maybe | yes |
| N43 | Pending approval or question takes over the composer, "n of N" | **sx** approval-take-over-composer | High | M | add | yes |
| N44 | Find in conversation and per-prompt jump rail | **sx** message-find · **hu** transcript-navigation, sessions-list-unread-archive | Medium | M | add | yes |
| N45 | Per-message rewind / fork here, edit and resend | **oa** chat-rewind-fork · **hk** rewind-fork · **sx** message-edit-regenerate-retry · **hc** undo-retry-rewind, branch-thread | Medium: ForkSession exists | M | maybe | yes |
| N46 | Reply-to, pin and react on messages | **sx** message-reply-pin-react · **oc** ack-reaction, reaction-notifications · **cov** delete-feed-item | Low | M | no | yes |
| N47 | Context and plan-limit meter in the composer | **sx** context-meter · **hu** watch-status-bar · **hk** context-status, usage-rate-limits | Medium-high | M | add | yes |
| N48 | Model / effort / permission mode switch in the composer | **hu** pick-model-in-composer · **sx** approval-levels, ios-composer-modes, models-and-effort · **om** switch-model · **hc** model-and-reasoning-in-chat, approval-mode-yolo | Medium-high | M | add | yes |
| N49 | Sandboxed agent-made HTML inline in chat | **oa** show-widget-chat, widget-permission-grants · **fd** components-in-chat · **hu** interactive-html-preview | Low | L | maybe | yes |

### Review

| # | Feature (one UI change) | Seen in | Value to target | Effort | Verdict | UI |
|---|---|---|---|---|---|---|
| N50 | "Last turn" scope in the diff view | **hu** review-git-changes-and-commit | High for phone review | M | add | yes |
| N51 | Stage, unstage and commit from the diff | **hu** review-git-changes-and-commit | Medium | M | maybe | yes |
| N52 | Comment on elements of a live preview and send to the agent | **hu** annotate-live-page | Medium | L | maybe | yes |
| N53 | Proxy the session's dev server so a phone can open it | **oa** portals | Medium-high away from desk | L | maybe | yes |
| N54 | Per-turn file checkpoints with diff and restore | **hk** rollback-checkpoints, undo-turns | Medium; target checkpoints are conversation forks | L | maybe | yes |
| N55 | "Get a second opinion" button that spawns a reviewer | **hc** review-and-refine · **hk** review-subagent, moa | Medium; backlog review already does this | M | maybe | yes |
| N56 | Decision journal: every auto and manual approval with the rule that decided it | **sx** action-journal, approval-auto-verdict | Medium: target has aggregate analytics | M | add | yes |
| N57 | Test a rule against recent history before saving | **sx** approval-rules · **fd** computer-policy | Medium | M | add | yes |
| N58 | Keyboard triage Y / N / S in the approvals list | **sx** approvals-inbox | Medium | S | add | yes |
| N59 | Show why the auto-reviewer allowed or asked, on the card | **fd** reviewer-model-check · **hk** smart-approval | Medium | S | maybe | yes |
| N60 | Export a conversation as Markdown / document | **hu** export-markdown-report · **cov** export-thread-markdown · **sx** message-share-export · **hk** session-title-history-save | Low-medium | S | maybe | yes |
| N61 | Publishable artifact pages with versions and comments | **sx** pages-publish-and-comment · **cov** artifact-versions, artifact-pin, make-from-template, make-filter, artifact-download, artifact-delete, open-artifact, artifact-ask-for-changes · **oa** session-dashboard, dashboard-gallery, build-widget-by-asking | Low for a session manager | L | no | yes |

### Recover and control

| # | Feature (one UI change) | Seen in | Value to target | Effort | Verdict | UI |
|---|---|---|---|---|---|---|
| N62 | One "Stop all agents" control | **fd** take-back-control · **hc** pause-global | High away from desk | S | add | yes |
| N63 | Backup program/engine when a limit is hit, announced | **fd** engine-failover, local-model-engine · **ou** agent-turn-overrides | Medium | L | maybe | yes |
| N64 | "Resume now" / "Cancel auto-resume" on the existing "Rate limited" card label | **cad** usage-limit-park, usage-limit-config | Low-medium: card already shows the reset time, auto-resume is on | S | maybe | yes |
| N65 | Stop asking after repeated denials; tell the agent to change approach | **hk** denial-breaker | Low-medium | S | maybe | yes |
| N66 | "Agent is repeating itself" warning with Stop | **oa** loop-guard · **hc** bot-loop-guard · **oc** bot-loop-protection | Medium | M | maybe | yes |
| N67 | Self-update with automatic go-back | **fd** update-with-go-back · **hu** desktop-auto-update · **hc** update-and-debug | Low | M | no | yes |

### Schedule

| # | Feature (one UI change) | Seen in | Value to target | Effort | Verdict | UI |
|---|---|---|---|---|---|---|
| N68 | Missed-run policy per workflow (skip / run once) | **cad** catchup · **ou** missed-run-catch-up · **hk** cron-catch-up | Medium: target only logs a warning | S | add | yes |
| N69 | Overlap policy per workflow (skip / queue / parallel) | **cad** concurrency-policy | Medium | S | add | yes |
| N70 | Next-fire list and week calendar | **cad** next, tui-calendar · **fd** routines-page | Medium: not shown for workflows | M | add | yes |
| N71 | Timezone on a workflow schedule | **cad** schedule-cron · **hk** cron-create | Low-medium | S | maybe | yes |
| N72 | Recurring prompt / standing goal bound to a live session ("every 20m until X") | **hk** loop-recurring, goal-standing, goal-quality-gate · **ou** loop-chat-shortcut, dynamic-pacing, goal-mode · **hc** goal-and-loop · **oa** goal-session | Medium-high: cron wake with steer text exists, flag off; no "until X" UI | M | add | yes |
| N73 | Workflow blueprint gallery | **hk** cron-blueprint, cron-chain-skills · **cad** examples | Low-medium | S | maybe | yes |
| N74 | "Always allow for this scheduled job" bound to the exact command | **ou** standing-grant-automation-exec · **fd** routine-autonomy, mail-standing-rule | Medium: unattended runs stall on approval | M | add | yes |
| N75 | "Notify only if something changed" toggle on a job | **ou** job-scratch · **cad** daemon-once | Low-medium | S | maybe | yes |
| N76 | Delivery target per job (notify, Slack, webhook, nowhere) | **ou** automation-delivery · **hc** cron-delivery-targets | Low-medium | M | maybe | yes |
| N77 | Email arrival as a trigger | **ou** imap-email-trigger · **fd** event-triggers | Low | L | no | yes |
| N78 | Record a browser task and schedule it | **fd** demonstrate-a-task | Low | L | no | yes |
| N79 | Multi-step workflow with approval gates, fan-out, cache, resume | **cad** shell-step, fan-out, dependencies-and-conditions, outputs, inputs, cache, approval-gate, resume-failed-run · **oa** lobster-workflow · **ou** swarm-fan-out | Medium; backlog pipeline covers part | L | maybe | yes |
| N80 | Retry, backoff and timeout fields per workflow | **cad** retries-timeouts | Low-medium | S | maybe | yes |
| N81 | Named resource locks across workflows | **cad** resources | Low | M | no | no UI |

### Setup and safety

| # | Feature (one UI change) | Seen in | Value to target | Effort | Verdict | UI |
|---|---|---|---|---|---|---|
| N82 | OS sandbox per session with status badge and allow-paths | **cad** sandbox-per-step, sandbox-force-backend, sandbox-opt-out, allow-paths, require-sandbox, doctor | Medium-high for unattended work | L | maybe | yes |
| N83 | "Always ask" categories (payments, credentials) that no allow rule overrides | **fd** always-ask-cases, payments-words-floor · **sx** approval-answer-choices · **hc** approval-mode-yolo | Medium | S | add | yes |
| N84 | Per-session level Ask / Auto-edits / Auto / Full / auto-deny prompts | **sx** approval-levels · **hk** preapproved-only, yolo, approval-mode · **fd** full-access · **cov** autonomy-and-steps, approval-policy | Medium; rules are global | M | maybe | yes |
| N85 | One setup/health page with fixes | **cad** doctor · **hk** setup-doctor · **oa** cli-doctor-triage · **hu** webapp-status-page | Medium: parts exist | S | maybe | yes |
| N86 | Memory and learnings viewer with pending-write review and forget | **hk** memory-pending-review, memory-agent-writes, refine-lessons, journey-timeline · **fd** learn-from-mistakes, memory-sources · **cov** memory-manage · **ou** memory-forget-session, memory-tiers-and-recall · **hu** memory-graph-star-map · **sx** library-and-memory | Medium: completion learnings have no viewer found | M | maybe | yes |
| N87 | Skills manager with learned-skill draft diffs and undo | **hk** skills-search-install, skills-project-trust, curator, skills-learn · **ou** skill-workshop-learn, skill-drafts-review, skill-workshop-undo, skill-unused-archive-and-diet · **oa** skill-workshop · **sx** skills-self-revise · **fd** learned-skills | Low-medium | L | maybe | yes |
| N88 | MCP server manager (add, test, enable) for agents | **hk** mcp-add, mcp-enable-test, mcp-oauth-login · **cov** mcp-connect, mcp-reload · **oa** mcp-settings · **hu** webapp-skills-plugins-mcp | Low-medium | L | maybe | yes |
| N89 | Take over the agent's browser (type a password) then hand back | **oa** computer-use · **sx** computer-and-browser · **fd** passwords-sign-in-request | Medium; Browser tab streams already | M | maybe | yes |
| N90 | Export / import settings and state | **cov** export-backup, import-backup, android-external-links-and-save · **hk** backup-restore · **hu** export-import-agent · **fd** team-file-export | Low-medium | M | maybe | yes |
| N91 | Pop a session into its own window | **hu** popout-session-window, hud-floating-bar | Low | S | maybe | yes |
| N92 | Simple / Advanced layout presets | **hu** interface-mode-simple-advanced, layout-presets | Low | M | maybe | yes |
| N93 | Rebindable keyboard shortcuts | **hu** rebind-shortcuts | Low | M | no | yes |
| N94 | Keep the host awake while agents run | **hu** keep-computer-awake | Low-medium | S | maybe | yes |
| N95 | Demo mode with fake data | **cov** demo-scripted-story | Low-medium (onboarding, screenshots) | M | maybe | yes |
| N96 | Daily "what happened while you were away" brief | **cov** morning-brief · **fd** morning-brief, check-in-and-suggestions · **sx** proactive-watches, approval-held-signals · **hu** inbox | Medium-high | M | add | yes |

### Scope outliers

| # | Feature (one UI change) | Seen in | Value to target | Effort | Verdict | UI |
|---|---|---|---|---|---|---|
| N97 | Group room where several agents answer and @mention each other | **sx** group-mention-and-goal, decision-model-who-answers, groups-and-team-sharing · **hu** group-chat-room, at-mention-agent-handoff · **cov** topic-threads · **fd** group-chat · **oc** agent-group-threads · **hc** discord-bot-handoff, handoff-hosted-rooms | Low: sessions plus backlog cover delegation | L | no | yes |
| N98 | Delegation board: who handed what to whom, "done when", quiet-colleague line | **fd** ask-iris-delegate, iron-rule-hand-off, colleague-words-reach-you, hand-off-done-when, colleague-quiet-notice · **hu** command-center | Low-medium | M | no | yes |
| N99 | Sidebar roster of named agents with persona and model | **om** sidebar-roster, roster-cli · **fd** team-roster-and-custom-member · **hu** keep-agents-in-roster · **cov** agent-rename, system-prompt-edit | Low | M | no | yes |
| N100 | First-run intake that proposes a setup from one message | **fd** first-day-team-proposal · **om** bot-onboarding | Low | M | no | yes |
| N101 | Native menu bar / tray with status and approve | **cad** menubar-status, menubar-menu, menubar-ready-folder, menubar-login-and-build · **cov** desktop-tray-background, desktop-tray-menu, desktop-start-at-login · **oa** macos-menu-bar, linux-tauri-desktop, windows-hub, omarchy-bar · **hu** minimize-to-tray | Low: web first | L | no | yes |
| N102 | Global hotkey quick-entry / wake word | **hu** quick-entry-global-hotkey, quick-entry-attach-window, quick-entry-hud-snap, hud-tap-to-summon, hud-tab-switch-without-model, wake-word-listen, desktop-window-invoke-hud-or-quick-entry · **hk** wake-word · **oa** voice-wake-global, swabble-wake-daemon | Low: web first | L | no | yes |
| N103 | Paired-devices page: what the agent may do on each computer | **cov** device-pair, device-allowlist, device-rename-and-revoke, run-command-on-device, file-read-write-on-device, device-screen-and-open, android-local-edition · **oa** desktop-view-on-phone, chrome-extension, android-node-app · **fd** host-access-grants, programs-on-your-computer, host-commands · **sx** remote-support-session, remote-desktop-from-phone-and-desktop · **hk** computer-use, browser-connect | Low, out of scope | L | no | yes |
| N104 | Phone data, camera, health, watch and telephony grants | **oa** node-device-commands, node-camera-and-ptz, voice-call-telephony, ios-talk-to-claw-watch, ios-healthkit-summary · **hu** mobile-device-access | None | L | no | yes |
| N105 | Multi-user admin console: SSO, allowed users, team rules, shared bots | **fd** admin-console, sign-in-exact-address, team-approval-settings, team-bots-sharing | Low: single-owner app | L | no | yes |
| N106 | Chat-channel sender pairing and group admission policy | **oc** dm-pairing-approve, dm-policy-modes, access-group-shared-senders, discord-channel-audience-group, owner-setup-wizard, group-policy-and-allowlist, group-mention-gating, bot-thread-mention-override, visible-replies-mode, ambient-room-events, context-visibility-filter, group-per-sender-tool-limits, activation-command, collaborative-steering · **hc** dm-pairing, slash-access-tiers, dm-pairing-and-admin-policy-note, discord-group-sessions | Low without a chat bridge | L | no | yes |
| N107 | Billing, subscriptions, hosted cloud, cost accounts | **hk** login-billing · **hc** account-and-billing-in-chat · **hu** hermes-cloud-sign-in, mobile-subscription-and-shop · **fd** dax-paper-trading · **sx** order-follow-up | None | L | no | yes |
| N108 | Pets, achievements, radio, collectibles | **hk** pet · **hu** desktop-plugin-radio · **oa** lobsterdex · **sx** achievements-and-mascots | None | M | no | yes |
| N109 | Languages and right-to-left layout | **cov** language-and-rtl · **oa** locale-setup · **sx** localization | Low for a single owner | L | no | yes |
| N110 | Meeting capture and notes library | **oa** meetings-library, meeting-capture | None | L | no | yes |
| N111 | Image/music generation, search providers, research tools, code mode, mail and HTTP tools | **oa** image-and-music-generation, agent-web-search-providers, deep-research, code-mode · **hk** tool-search, skills-progressive, clipboard-attach, deliverable-mode · **cov** builtin-tools-toggle, http-request | Agent capability, not session management | L | no | no UI |

## Verification

**Citations spot-checked** (opened the cited file and lines; at least 3 per spec):

| Spec | Checked |
|---|---|
| stapler-squad | `server/mcp/tool_modules.go:153`, `internal/ssqcli/command.go:93`, `lib/grouping/strategies.ts:8-20`, `main.go:925`, wake flag spec |
| cadence | `cmd_run.go:48-53`, `scheduler.go:101,130`, `tui/app.go:383` |
| covo | `notify.js:10,30-45`, `routes.js:357,388`, `scheduler.js:22-24` |
| freeduet | `approvals/types.ts:11-15`, `browser-pairing-routes.ts:1-12`, `remote-answer.ts:1-11` |
| hermes-chat | `session_queue_hold.py:1-15`, `run_busy.py:990-1024`, `platforms/base.py:1822,2639-2653` |
| hermes-core | `commands.py:147-151,208,308-310`, `approval_mode.py:8`, `sessions.mdx:227` |
| hermes-ui | `en.ts:3830`, `desktop.md:300,441`, `mobile.md:149` |
| openclaw-apps | `core-tool-facts.ts:156`, `ask-user.md:1-20`, `presence.md:1-20` |
| openclaw-automation | `exec-approvals.md:33,494`, `automation/index.md:98-100` |
| openclaw-chat | `zod-schema.messages.ts:35-40`, `queue.md:60-83,113-120`, `queue-steering.md:47,147`, `pairing.md:49` |
| openmausbot | `models.mjs`, `bots.mjs`, `cli.mjs`, `approvals.mjs` usage |
| sagax | `PendingApproval.tsx:1-10,683`, `ComposerQueuedMessages.tsx:10,59`, `inbox-keys.ts:9`, `approvals-inbox.ts:1`, `reach-me.md` |

**Corrections made to specs:** `openmausbot.md` said the Gemini 3.6 model was absent from `MODEL_CATALOG` (`gemini-3.6-flash-high` is there); `hermes-ui.md` cited `mobile.md:147` for text at line 149; `freeduet.md` omitted the fourth approval decision, `handled`.

**Gaps in the target spec** (not edited; add on the next Phase 1 re-run): no journey for web push, the PWA manifest, the backlog conversation view, `ForkSession`, or usage-limit auto-resume (`session/detection/ratelimit/`, per-session toggle `rate_limit_enabled`). Prompt-history RPCs have a client hook but no component calls it.

**"Missing" verdicts** rest on keyword searches of `server`, `session`, `web-app/src`, `proto`, `config`, not on using the app. A feature under another name could be missed.

**Not explored** (so coverage is not complete; details in each spec's "Not explored"):
- stapler-squad: most RPC handler bodies; macOS, desktop and website surfaces.
- cadence: sandbox implementations, engine internals. covo: agent loop, providers, most web UI, tests. freeduet: most server and agent files, mobile and desktop internals.
- hermes: most chat adapters, approval/goal/cron internals, desktop composer and queue code, mobile app (not in the repo).
- openclaw: most Control UI pages, native app sources, delivery and approval internals, several channel docs.
- openmausbot: the app it imitates is not in the checkout; runtime behaviour unknown. sagax: most server code, desktop shell, voice stack.

**Still unverified:** all `claimed-in-docs` journeys (most of openclaw and hermes-ui); runtime behaviour everywhere; value, effort and verdicts are judgement. Effort: S = one component or setting, M = UI plus server change, L = new subsystem.

## Found while mocking up (partly built already)
From searches of the code by the mockup agents; adjust effort and verdicts before planning these.
- N52: `BrowserTab.tsx` already inspects an element and sends it to the agent. New: per-element comments, batched send.
- N57: `RulePreview.tsx` already shows example matches. New: replaying a rule over approval history.
- N59: Review Queue rows already show `escalation_reason`.
- N60: the History page already exports a conversation as JSON.
- N68: `server/workflows/scheduler.go` detects missed cron fires but only logs them.
- N71: wake triggers accept `CRON_TZ`; the workflow scheduler does not.
- N86: learnings are written under `completion-reviews/`; no web UI reading them was found.
- N89: `CDPViewer.tsx` already forwards input to the agent's browser. New: takeover request, pause, hand-back.
- N93: the leader chord is recordable. New: per-action rebinding.
