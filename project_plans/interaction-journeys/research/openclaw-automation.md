# OpenClaw — scheduling, automation, approvals, sessions, agents, skills, memory
Source: https://github.com/openclaw/openclaw @ d881966a38787cd6afa4064c81b8c82c00aaeb14 (checked out locally; `path:line` below is relative to that tree) · Licence: MIT (LICENSE) · Surfaces: cli, web (Control UI), chat-app, api, mobile (approval apps), macOS app

Method note: docs read in `docs/automation/**`, `docs/tools/exec-approvals.md`, `docs/tools/permission-modes.md`, `docs/tools/subagents.md`, `docs/tools/swarm.md`, `docs/tools/goal.md`, `docs/tools/skill-workshop.md`, `docs/concepts/memory-architecture.md`, `docs/concepts/session-controller.md`, `docs/tools/steer.md`, plus headings of the rest. Code checked by grep/read for the constants and flags named below. Items marked UNVERIFIED were stated in docs but not located in code.

## Journeys

### openclaw-auto.create-scheduled-job — Create a scheduled automation (at / every / cron)
- category: schedule
- user: operator or the agent (via the `automations` tool) creating a recurring or timed job
- surface: cli | web | api
- trigger: `openclaw automations add ...` or the Control UI Automations page
- steps: 1. choose a schedule flag: `--at` (ISO or relative), `--every`, `--cron` (5/6-field) with optional `--tz` 2. choose payload (`--message`, `--system-event`, `--command`, `--script`) 3. choose session (`--session main|isolated|current|session:<key>`) 4. optional `--name`, `--timeout-seconds`
- result: job persisted in the Gateway; runs on schedule; history kept
- failure cases: offset-less `--at` is UTC; `--tz` rejected with `--every`/`--on-exit`; a DST-skipped local time is rejected by the Gateway for `at`; daily cron skips a day in a DST gap
- evidence: read-in-code (flags) / claimed-in-docs (schedule semantics)
- source: docs/automation/cron-jobs/schedules.md:14-33; docs/automation/cron-jobs.md:21-28; src/cli/cron-cli/register.cron-options.ts:39 (`--cron`), :116 (`--to`); src/cli/cron-cli/register.ts:30-31 (`cron` command, `automations` alias)
- distinctive: nothing unusual on its own; the schedule model is conventional (Vixie-style, see OR-logic below)

### openclaw-auto.one-shot-reminder — One-shot reminder that deletes itself
- category: schedule
- user: any user asking for a reminder at a time
- surface: cli | chat-app | api
- trigger: `openclaw automations create <time> --system-event ... --delete-after-run`
- steps: 1. create with an ISO time 2. job fires once 3. job deleted on success
- result: reminder delivered as a main-session system event; job removed
- failure cases: if a required delivery failed or is unknown, the job stays disabled for inspection (docs/automation/cron-jobs/how-it-works.md:36)
- evidence: claimed-in-docs
- source: docs/automation/cron-jobs.md:20-28; docs/automation/cron-jobs/how-it-works.md:36
- distinctive: nothing

### openclaw-auto.suggest-reminder-from-chat — Agent offers reminders after a trip/deadline mention
- category: setup
- user: chat user in Control UI, WebChat, TUI or native apps
- surface: chat-app | web
- trigger: user mentions a trip, deadline or price in a message typed in those surfaces
- steps: 1. agent answers 2. agent may offer reminders/checks 3. user ticks and submits (or Skip)
- result: only ticked items are saved
- failure cases: no offers in Talk, incognito, messaging apps, API, `openclaw agent`, Codex/Copilot/CLI runtimes; user can opt out by telling the agent
- evidence: claimed-in-docs
- source: docs/automation/cron-jobs/how-it-works.md:72-76
- distinctive: opt-in offers only; OpenClaw says it does not create follow-ups on its own (docs/automation/index.md:98-100)

### openclaw-auto.promote-repeated-job — Promote a repeated request into a schedule
- category: schedule
- user: user who keeps asking for the same recurring task
- surface: chat-app
- trigger: agent notices repetition and its automations tool has list/add/run/remove
- steps: 1. agent restates schedule in plain words 2. user confirms 3. job created enabled 4. agent runs it once as a visible test 5. job removed if the test fails
- result: enabled job delivering to the originating conversation
- failure cases: tool lacks list/add/run/remove → no offer
- evidence: claimed-in-docs
- source: docs/automation/cron-jobs/how-it-works.md:78-88
- distinctive: a visible test run is required before the job persists (self-validating promotion)

### openclaw-auto.list-inspect-history — List, inspect and read run history
- category: watch
- user: operator
- surface: cli | web
- trigger: `openclaw automations list|get|show|runs <id>`
- steps: 1. list (`--all` includes more) 2. get/show one job 3. runs shows history
- result: schedule, state, next run, per-run results
- failure cases: scratch is omitted from job lists and history (by design)
- evidence: claimed-in-docs
- source: docs/automation/cron-jobs.md:30-40; docs/automation/cron-jobs/payloads.md:135
- distinctive: nothing

### openclaw-auto.run-now-or-due — Run a job now, or only if due
- category: start
- user: operator
- surface: cli | web
- trigger: `openclaw automations run <id>` or **Run now**; `--due` runs only if due
- steps: 1. run requested 2. condition check runs first (both forced and `--due`) 3. quiet result recorded as skipped
- result: run starts; a run-now that targets the requesting conversation starts after that turn ends
- failure cases: outside activeHours, manual runs also respect the window; a job targeting `session:<key>` waits for idle
- evidence: claimed-in-docs
- source: docs/automation/cron-jobs/how-it-works.md:20-21; docs/automation/cron-jobs/schedules.md:41, 57, 281
- distinctive: nothing

### openclaw-auto.missed-run-catch-up — Catch-up after restart, sleep, or delayed wake
- category: recover
- user: operator (no action needed)
- surface: api (internal)
- trigger: Gateway start or host wake with overdue jobs
- steps: 1. up to five overdue jobs run now 2. the rest wait, then start 5 s apart 3. at startup, missed agent turns wait about two minutes 4. `cron.skipMissedJobs` skips missed recurring slots
- result: catch-up without a thundering herd
- failure cases: a long run can push later jobs past their displayed next-run time
- evidence: read-in-code
- source: src/cron/service/timer-constants.ts:9 (5 s stagger), :11 (5 per restart), :13 (2 min startup deferral); docs/automation/cron-jobs/schedules.md:41; docs/automation/cron-jobs/how-it-works.md:37
- distinctive: deliberate pacing of catch-up runs

### openclaw-auto.stagger-top-of-hour — Automatic stagger of top-of-hour cron jobs
- category: schedule
- user: operator (opt-out available)
- surface: cli | web
- trigger: recurring cron with minute `0` and wildcard hour
- steps: 1. offset up to 5 min 2. `--exact` sets stagger 0 3. `--stagger 30s` sets a window
- result: spreads load at the top of the hour
- failure cases: `--exact` needed for precise timing
- evidence: read-in-code (flag) / claimed-in-docs (5 min window)
- source: docs/automation/cron-jobs/schedules.md:35; src/cli/cron-cli/register.cron-options.ts:54 (`--exact`); src/cron/stagger.ts:26
- distinctive: nothing major

### openclaw-auto.dynamic-pacing — Agent sets its own next check (pacing)
- category: schedule
- user: operator sets bounds; the agent picks the delay
- surface: api | chat-app
- trigger: paced recurring job (`--pacing-min`, `--pacing-max`) calls `automations` with `action: "next_check"` and `in: "30m"`
- steps: 1. job runs 2. agent requests next delay 3. delay counted from successful completion, clamped to bounds 4. failed run ignores the request and retries with backoff
- result: adaptive cadence without a fixed cron
- failure cases: request ignored on failure
- evidence: claimed-in-docs
- source: docs/automation/cron-jobs/schedules.md:177-181; docs/automation/cron-jobs/payloads.md:89 (`next_check` also used by a waiting `at` continuation)
- distinctive: the agent itself changes its schedule at run time; also used for `/loop` self-pacing

### openclaw-auto.loop-chat-shortcut — `/loop` recurring prompt bound to a chat
- category: schedule
- user: owner in chat
- surface: chat-app | cli
- trigger: `/loop [interval] <prompt>`; `/loop status`; `/loop stop [name]`
- steps: 1. optional interval (e.g. 5m), else self-paced between 1 min and 1 h 2. creates an agent-turn job bound to that conversation
- result: recurring turns in the same chat
- failure cases: owner-only
- evidence: claimed-in-docs
- source: docs/automation/cron-jobs/schedules.md:183-185
- distinctive: a chat-native cron with no config file

### openclaw-auto.stream-watcher — Stream schedule: a supervised command feeds the agent batched lines
- category: watch
- user: operator or agent
- surface: cli | api | chat-app
- trigger: `--stream-command '["cmd", ...]'` with `--stream-mode line|match`, `--stream-match <regex>`
- steps: 1. Gateway keeps argv command running 2. stdout/stderr lines batched (quiet 250 ms default) 3. batch appended to the agent turn or system event 4. `tools.exec.ask: "always"` requires operator approval to create
- result: long-lived event feed turned into agent turns (e.g. build failures, app errors)
- failure cases: changing command/cwd/matching needs fresh approval; quick-exiting command restarts with backoff; after five runs under 60 s in a row the job stops with an alert; command payloads cannot use streams; drops/merges counted (`streamDroppedBatches`)
- evidence: read-in-code (bounds) / claimed-in-docs (restart policy)
- source: docs/automation/cron-jobs/schedules.md:75-122, 124-148; src/cron/stream-schedule.ts:8-10 (batchMs 250 default, 50-5000; maxBatchBytes 16384, 1024-65536); restart-after-five-short-runs rule: UNVERIFIED, not located in src/cron
- distinctive: a process supervisor embedded in the scheduler, with per-change re-approval

### openclaw-auto.on-exit-watch — Fire once when a watched command exits
- category: watch
- user: operator
- surface: cli | api
- trigger: `--on-exit` (+ `--on-exit-cwd`)
- steps: 1. job waits for a command to exit 2. fires once 3. disables itself
- result: one-shot "tell me when X finishes"
- failure cases: if host-command permission lost, watch records error; if Gateway cannot confirm watched processes stopped, it refuses to rewatch until restart
- evidence: claimed-in-docs
- source: docs/automation/cron-jobs/schedules.md:14-22, 37
- distinctive: refuses to re-watch when the prior process cannot be confirmed stopped

### openclaw-auto.condition-watcher — Condition script gates a schedule (decide whether to fire)
- category: decide
- user: operator or agent who wants change-only notifications
- surface: cli | api
- trigger: `--trigger-script <file>` on an every/cron/stream schedule
- steps: 1. evaluate every interval (min 30 s) 2. script returns `{fire, message?, state?, checks?}` 3. `state` (≤16 KB) is passed back as `trigger.state` 4. payload runs only when `fire: true`
- result: e.g. a PR CI watcher that fires only when check states change
- failure cases: throwing on observation error is required (fire:false on failure looks healthy); if fired payload fails, state is not saved so it re-fires; saving code that would always fail is rejected; each eval 30 s budget, 5 tool calls, up to 3 concurrent
- evidence: read-in-code (limits) / claimed-in-docs (contract)
- source: docs/automation/cron-jobs/schedules.md:199-285; src/cron/trigger-script.ts:105-106 (30 s wall clock, tool budget 5); src/config/cron-limits.ts:5 (30 s min trigger interval); src/cron/service/jobs-validation.ts:216
- distinctive: the watcher is a sandboxed JS script with `exec()` and `MCP.<server>.<tool>()` access, dedupe state, and `checks` that can request repair; runs unattended with the agent's full tool policy

### openclaw-auto.mcp-tools-in-scripts — Script calls MCP servers as typed globals
- category: watch
- user: operator wiring an MCP source to a watcher
- surface: api | cli
- trigger: script uses `MCP.<server>.<tool>({...})`; `--tools` must allow the exact tool or server glob
- steps: 1. declare toolsAllow 2. script calls MCP tool 3. server started on demand
- result: watcher reads e.g. meeting search with a cursor
- failure cases: bare `*` or unprefixed glob starts no server; startup failure ends with `MCP server "<name>" is unavailable`
- evidence: claimed-in-docs
- source: docs/automation/cron-jobs/schedules.md:287-302
- distinctive: MCP reachable from a cron script, gated by per-job allowlist

### openclaw-auto.mcp-event-subscription — MCP server pushes signed events that run an automation
- category: watch
- user: operator with a remote MCP server supporting the OpenAI MCP-events profile
- surface: api | web
- trigger: `schedule.kind: "event"`, source `mcp-events`, server and event name
- steps: 1. enable `mcp-events` plugin with public HTTPS callbackOrigin 2. reverse-proxy only `/plugins/mcp-events/callback/` 3. OpenClaw subscribes, answers challenge, renews 4. signed webhook → event stored → automation runs
- result: e.g. "summarize each new review comment" in an isolated run
- failure cases: 2xx means stored, not run; duplicates by body `eventId`; `maxPendingEvents` default 10,000 then refuses; finished records kept 30 days / 20,000 per account; no delivery or exactly-once guarantee; personal connections are not swapped for shared credentials
- evidence: read-in-code (limits) / claimed-in-docs (lifecycle)
- source: docs/automation/mcp-events.md:15-24, 26-64, 66-107, 109-151; extensions/mcp-events/src/config.ts:32 (maxPendingEvents 10_000); extensions/mcp-events/src/protocol.ts:12 (256 KiB); extensions/mcp-events/src/http.ts:56
- distinctive: the spec is marked experimental in the doc; event content treated as untrusted data

### openclaw-auto.webhook-agent-hook — External service triggers an agent turn over HTTP
- category: start
- user: external system (CI, service) with a dedicated hook token
- surface: api
- trigger: `POST /hooks/agent`, `POST /hooks/wake`, or mapped `POST /hooks/<name>`
- steps: 1. set `hooks.enabled: true` and a dedicated `hooks.token` 2. POST with `Authorization: Bearer` and optional `Idempotency-Key` 3. Gateway routes to the named agent (`allowedAgentIds`) and optionally delivers
- result: agent turn started; HTTP 200
- failure cases: hooks disabled unless `enabled === true`; enabling without token is an error; request-supplied sessionKey refused unless `allowRequestSessionKey: true`
- evidence: read-in-code
- source: src/gateway/hooks.ts:88, 93, 159 (allowRequestSessionKey default false), 459-463 (idempotency headers); src/gateway/server/hooks-request-handler.ts:385 (wake), :407 (agent); docs/automation/cron-jobs/webhooks.md:14-60
- distinctive: separate from internal `HOOK.md` hooks; token must not be the Gateway token

### openclaw-auto.imap-email-trigger — Email arrival starts a sandboxed reader agent, gated by sender authentication
- category: alerted
- user: operator with an IMAP mailbox (Fastmail, iCloud, others)
- surface: api | chat-app
- trigger: new mail in watched mailbox (IDLE or poll)
- steps: 1. configure a restricted `mail_reader` agent (sandbox, minimal tools) 2. allowlist senders 3. set `senderAuth.min` (verified / asserted / unverified / mutable) 4. each accepted message → isolated reader session, no outbound effects
- result: one isolated agent run per allowed message, summary only
- failure cases: messages already present at start ignored; 3 failing attempts → skipped; >1 MiB skipped; 3 auth failures stop retries; poll minimum 15 s; `addressTokens` bypass auth and 48 h age limit (still needs allowlist)
- evidence: read-in-code (limits) / claimed-in-docs (policy table)
- source: docs/automation/imap.md:11-82, 84-104, 106-133, 146-163; extensions/imap/src/config.ts:93 (pollSeconds min 15); extensions/imap/src/watcher.ts:20 (1 MiB); extensions/imap/src/sender-gate.ts:12 (48 h freshness)
- distinctive: "a sender allowlist plus DMARC evidence levels plus an isolated tool-restricted agent" is a deliberate prompt-injection boundary for email

### openclaw-auto.automation-delivery — Deliver job output to chat, webhook, or nowhere
- category: alerted
- user: operator
- surface: chat-app | api
- trigger: any completed run with a delivery mode
- steps: 1. choose `--announce` (fallback delivery to chat), `--no-deliver`, or `--webhook` 2. set `--channel` and `--to` (or `last`) 3. failures produce notifications
- result: output posted once to the chosen destination
- failure cases: `--announce`/`--no-deliver` need agentTurn or non-main command/script jobs; mutually exclusive choice; `last` failing requires explicit `delivery.channel`/`delivery.to`
- evidence: read-in-code (flags) / claimed-in-docs (failure notifications)
- source: src/cli/cron-cli/register.cron-options.ts:102-104; src/cli/cron-cli/register.cron-add.ts:154, :299; docs/automation/cron-jobs/payloads.md:97; docs/automation/cron-jobs/delivery.md:29-45, 169 (not read in full)
- distinctive: delivery is "once in the destination chat or topic" rather than a stream

### openclaw-auto.job-scratch — Private per-job scratch memory the run reads and writes
- category: steer
- user: operator or the job's own run
- surface: cli | api
- trigger: `openclaw automations scratch <id> --set/--unset`; run uses `scratch_get`/`scratch_set`
- steps: 1. set scratch (≤256 KiB) 2. each run injects it into context 3. run may update with `expectedRevision` 4. `--skip-if-scratch-empty` skips turns with explicitly empty scratch
- result: a checklist or cursor that persists across runs
- failure cases: scratch is model prompt context, so secrets must not go there; revision conflict requires re-read
- evidence: claimed-in-docs
- source: docs/automation/cron-jobs/payloads.md:133-150; docs/automation/cron-jobs/schedules.md:47-53
- distinctive: a quiet-result pattern: reply `NO_REPLY` when nothing needs attention

### openclaw-auto.monitoring-window — Quiet hours and idle-only monitoring
- category: steer
- user: operator with a recurring monitor
- surface: cli | web
- trigger: `--active-hours-start/--end/--active-hours-timezone`, `--idle-only`
- steps: 1. window checked (end exclusive, overnight allowed) 2. `idleOnly` waits until whole agent is quiet 3. skipped occurrences show "Skipped" without history
- result: monitors that do not run at night or during foreground work
- failure cases: idle-only can defer indefinitely on a busy shared agent
- evidence: claimed-in-docs
- source: docs/automation/cron-jobs/schedules.md:47-73
- distinctive: "Skipped" state is recorded without history rows

### openclaw-auto.agent-turn-overrides — Per-job model, fallbacks, thinking, and tool allowlist
- category: setup
- user: operator
- surface: cli | web
- trigger: `--model`, `--fallbacks`, `--thinking`, `--tools`, `--light-context` on an agentTurn job
- steps: 1. set per-job model (`model@profile` pins an account) 2. optional fallbacks 3. restrict tools (`--tools ""` disables all)
- result: a cheap or specific model/tool set for one job
- failure cases: unresolved or disallowed model fails the run; pinned profile missing stops before inference; a job created by an agent can use only tools available at creation; `read-only` owner session stays read-only
- evidence: claimed-in-docs
- source: docs/automation/cron-jobs/payloads.md:27-68, 105-123
- distinctive: a job's tool policy is capped by its creator's access and cannot be widened by manual run

### openclaw-auto.command-and-script-payloads — Run a shell command or a headless script without a model call
- category: start
- user: operator
- surface: cli | api
- trigger: `--command <shell>` / `--command-argv <json>` or `--script <file|->`
- steps: 1. choose command or script 2. Gateway host runs it 3. output recorded (or delivered)
- result: deterministic job output with no tokens spent on the command itself
- failure cases: default timeouts 10 min (command), 5 min (script); script uses owning agent's tools; denied command reported as failed run
- evidence: read-in-code (timeouts) / claimed-in-docs (behaviour)
- source: src/cron/command-runner.ts:17 (10 min); src/cron/script-payload.ts:3 (300 s); docs/automation/cron-jobs/payloads.md:157-226
- distinctive: a "code mode" headless script payload with the owner agent's tools

### openclaw-auto.operator-continuation — Schedule a later turn back into the same conversation
- category: schedule
- user: signed-in operator
- surface: chat-app | api
- trigger: agent creates an `agentTurn` with `sessionTarget: "session:<key>"`, or a linked isolated/current job
- steps: 1. operator asks for a follow-up 2. job re-enters the conversation later 3. each run rechecks access and disables the job if revoked
- result: e.g. merge a PR later without another message
- failure cases: cannot exceed original scopes; token/password secret rotation disables jobs; removing conversation pauses job; guests and `cron.add` CLI jobs do not get this link
- evidence: claimed-in-docs
- source: docs/automation/cron-jobs/payloads.md:78-91
- distinctive: a stored future turn that inherits the operator's authority only while that authority remains valid

### openclaw-auto.standing-grant-automation-exec — Approve a command once for a scheduled job, persistently
- category: decide
- user: operator reviewing an automation's exec request
- surface: web (Control UI, macOS/iOS/Android apps, API with approvals capability)
- trigger: an automation's exec needs approval
- steps: 1. request goes to approval UI (not TUI or chat channels) 2. operator picks "Always allow" 3. grant bound to that job and exact command 4. later runs do not ask
- result: unattended automations can run an approved command repeatedly
- failure cases: no connected reviewer → denied; grant stops on job delete or definition change (even if reverted), command/cwd/env change, revocation, or expiry; changing-file, heredoc, inline-eval commands ask every time; scripts started via `bash -lc` only allow-once
- evidence: claimed-in-docs
- source: docs/tools/exec-approvals.md:494-529
- distinctive: a grant is a fingerprint of the exact command, invalidated by any edit to the job

### openclaw-auto.exec-policy-modes — Choose host exec permission mode (deny / allowlist / ask / auto / full)
- category: decide
- user: operator configuring agent host access
- surface: cli | web | config
- trigger: `openclaw config set tools.exec.mode auto` (or edit config / Control UI Devices → Command approvals)
- steps: 1. pick a mode 2. `openclaw approvals get` and `openclaw exec-policy show` to inspect requested vs effective policy 3. restart if needed
- result: deny blocks host exec; allowlist runs only allowlisted; ask prompts on miss; auto sends misses to an automatic reviewer; full runs without ordinary prompts
- failure cases: `tools.exec.mode` does not stop ACP harnesses (use `tools.deny: ["exec"]` or `acp.enabled: false`); stricter of config and host approvals file wins
- evidence: read-in-code (defaults) / claimed-in-docs (mode table)
- source: docs/tools/permission-modes.md:24-44, 87-106; docs/tools/exec-approvals.md:130-147; src/infra/exec-approvals-config.ts:103-104 (fallback DEFAULT_SECURITY `"full"`, DEFAULT_ASK `"off"`)
- distinctive: the code fallback when no policy is set is `security: full, ask: off` (no prompts), which is more permissive than the mode table's safer recommended modes; operators should set a mode explicitly (see Gaps)

### openclaw-auto.exec-approval-prompt — Approve or deny a host command at run time
- category: decide
- user: operator watching a pending command
- surface: web | mobile | macos | chat-app (forwarding)
- trigger: `exec.approval.requested` event for a command that needs review
- steps: 1. operator chooses Allow once / Deny / (if offered) Always 2. Gateway re-checks policy just before start 3. agent receives result or denial in the same turn
- result: command runs or is denied; denied subagent/cron denials are not posted to chat
- failure cases: approvals expire after 30 min; late approval does not start command; `askFallback` default `deny` when nobody can answer; `SYSTEM_RUN_DENIED` means node refused
- evidence: read-in-code (timeout, fallback) / claimed-in-docs (flow)
- source: docs/tools/exec-approvals.md:547-562, 73; src/infra/exec-approvals-core.ts:258 (`DEFAULT_EXEC_APPROVAL_TIMEOUT_MS = 1_800_000`); docs/tools/exec-approvals.md:183-190 (askFallback default deny)
- distinctive: the approval covers the prepared command; changing `command`/`cwd` after prepare is ignored for host=node and changed `env` is rejected (docs/tools/exec-approvals.md:561-562)

### openclaw-auto.approval-forwarding — Route approvals to chat channels, mobile apps, or the same chat
- category: decide
- user: operator away from the Control UI
- surface: chat-app | mobile
- trigger: pending approval with a forwarding target configured
- steps: 1. target chosen (accountId/threadId) 2. approval delivered natively or by plugin 3. reply resolves it
- result: approve from Slack/Discord/Telegram or a mobile app
- failure cases: only clients with `operator.approvals` scope may resolve; approval does not let the agent approve its own action
- evidence: claimed-in-docs (sections not read in full)
- source: docs/tools/exec-approvals.md:28-33, 587-636 (606-690 not read)
- distinctive: "an agent cannot approve its own action" stated as a rule (docs/tools/exec-approvals.md:33)

### openclaw-auto.mcp-tool-grant — Durable allow grant for an MCP tool
- category: decide
- user: operator
- surface: web | cli
- trigger: MCP tool asks for approval, operator chooses allow-always
- steps: 1. approve 2. grant stored under `mcpTools` in the approvals document 3. revoke via CLI/Control UI
- result: MCP tool runs without asking
- failure cases: `allowAlways: false` does not cover MCP tool grants; existing grants persist until revoked
- evidence: claimed-in-docs
- source: docs/tools/exec-approvals.md:474-493 (section headed "MCP tool grants"); :117-124 (example); :167-169 (allowAlways scope)
- distinctive: nothing

### openclaw-auto.allowlist-and-safe-bins — Allowlist, argument patterns, and stdin-only safe bins
- category: setup
- user: operator hardening an agent
- surface: cli | web
- trigger: `openclaw approvals` set/helpers; Control UI Command approvals editor
- steps: 1. add allowlist patterns (optionally `argPattern`) 2. enable safe bins (stdin-only) 3. auto-allow skill CLIs optionally
- result: known-safe commands run silently
- failure cases: changing files or interpreters still prompt; `autoAllowSkills` trusts skills' CLIs as much as the Gateway
- evidence: claimed-in-docs
- source: docs/tools/exec-approvals.md:282-300, 369-455, 531-537; defaults `autoAllowSkills: false` src/infra/exec-approvals-config.ts:150
- distinctive: argv-hash `argPattern` pins a command's arguments

### openclaw-auto.session-steer — Steer a running turn without changing queue mode
- category: steer
- user: chat user during an active turn
- surface: chat-app | web | tui
- trigger: `/steer <msg>` (alias `/tell`), or `/queue steer`
- steps: 1. message enters at next accepted input point 2. if idle, starts a normal turn 3. in shared session, steering others' turns is on unless disabled
- result: guidance folded into the active run
- failure cases: does not reach subagents; `/steer` needs Gateway (not local chat); ACP agents without steering run it as a follow-up; `/acp steer` runs after the turn finishes
- evidence: claimed-in-docs
- source: docs/tools/steer.md:19-82
- distinctive: collaborative steering in a shared session, with a per-config fallback to a separate turn

### openclaw-auto.session-queue-and-stop — Queue modes, Stop, reset, delete and compact semantics
- category: steer
- user: chat user or operator
- surface: chat-app | web | api
- trigger: `/queue <mode>`, `/stop`, `/new`, `/reset`, `/compact`, `sessions.abort`, `sessions.delete`
- steps: 1. choose queue mode (steer, followup, collect, interrupt) 2. stop/reset/delete affects active run, waiting messages, command results and subagents differently 3. action waits up to 15 s for active turn to settle
- result: predictable effect per action (table in doc)
- failure cases: `Session <key> did not settle before <action> preemption timed out`; blocked session accepts no new turn until restart or `openclaw sessions force-kill`
- evidence: read-in-code (15 s, message) / claimed-in-docs (table)
- source: docs/concepts/session-controller.md:20-84; src/sessions/session-controller.contracts.ts:235 (`REPLY_RUN_IDLE_SETTLE_TIMEOUT_MS = 15_000`); src/sessions/session-controller.mutation-preemption.ts:65
- distinctive: a reset cancels waiting messages but keeps the stopped reply's streamed text; a subagent-stop scope is explicit per action

### openclaw-auto.session-reset-policy — Daily, idle, or manual session reset
- category: recover
- user: operator configuring session lifetime
- surface: config | chat-app (`/new`, `/reset`)
- trigger: `session.reset` mode `none|daily|idle` with `atHour` (default 4) or `idleMinutes`; `resetByType` and `resetByChannel`
- steps: 1. first policy to expire wins 2. the triggering message continues in the new session 3. heartbeat, cron and background commands do not count as activity for idle
- result: fresh conversation on schedule
- failure cases: `dm` and `session.idleMinutes` rejected (migrate with doctor)
- evidence: read-in-code (default hour) / claimed-in-docs (rules)
- source: docs/concepts/session.md:162-200; src/config/sessions/reset-policy.ts:52 (`DEFAULT_RESET_AT_HOUR`)
- distinctive: heartbeat and cron deliberately do not reset idle timers

### openclaw-auto.session-search-and-visibility — Search prior sessions from the agent or the Control UI
- category: review
- user: operator or agent looking back at past conversations
- surface: web | chat-app
- trigger: agent search tool or Control UI search
- steps: 1. query 2. results limited to visibility rules 3. indexed by language-specific DB
- result: past conversations surfaced
- failure cases: visibility depends on role (`sessions.others`)
- evidence: claimed-in-docs (not read in full)
- source: docs/concepts/session-search.md:23-75 (headings only read)
- distinctive: not explored in depth

### openclaw-auto.sub-agent-delegate — Delegate parallel work to sub-agents
- category: start
- user: chat user asking for parallel or long work
- surface: chat-app | web
- trigger: user asks; agent calls `sessions_spawn`
- steps: 1. agent splits work 2. each sub-agent runs in its own session without chat history 3. result reported back to parent 4. progress visible in Panels → Subagents
- result: combined answer in parent chat
- failure cases: finished helper with missing result; sub-agent cannot message channels
- evidence: claimed-in-docs
- source: docs/tools/subagents.md:14-40
- distinctive: "visible: true" creates a sidebar session the user can steer

### openclaw-auto.sub-agent-watch-and-stop — Watch, view and stop sub-agents from the parent chat
- category: watch
- user: chat user
- surface: web | chat-app
- trigger: Panels → Subagents; `/subagents list`
- steps: 1. list (100 working, 10 finished shown) 2. select to read transcript (view-only) 3. Stop
- result: visibility and cancellation of background helpers
- failure cases: stopping children cascades; child opened as its own chat keeps running
- evidence: claimed-in-docs
- source: docs/tools/subagents.md:38-40; docs/tools/subagents/operations.md:105; docs/concepts/session-controller.md:45
- distinctive: nothing

### openclaw-auto.sub-agent-depth-and-concurrency — Depth, fan-out and concurrency caps for sub-agents
- category: setup
- user: operator
- surface: config
- trigger: `agents.defaults.subagents.*`
- steps: 1. set `maxSpawnDepth` (1-5) 2. `maxChildrenPerAgent` (1-100) 3. `maxConcurrent` 4. `archiveAfterMinutes`
- result: bounded recursion and fan-out
- failure cases: at max depth a sub-agent loses spawn tools; changing depth changes existing sessions
- evidence: read-in-code (defaults)
- source: src/config/agent-limits.ts:19-22 (8 concurrent, 5 children, 60 min archive, depth 5); docs/tools/subagents/nesting.md:13-72; docs/tools/subagents/operations.md:16-22
- distinctive: the defaults support recursive orchestrator trees by default (depth 5)

### openclaw-auto.swarm-fan-out — Code Mode script fans out many collector children
- category: start
- user: agent writing a JS script (Code Mode)
- surface: api | chat-app
- trigger: Code Mode script with `agents.run`, `Promise.all`, `while`, `if`
- steps: 1. script spawns collector children (`collect: true`) with optional `outputSchema` and `groupId` 2. bounded concurrency 3. script collects results explicitly 4. observe in chat
- result: structured results from ~5+ parallel children, with decision gates and first-completion pipelines
- failure cases: collectors send no completion notice and cannot be steered; `agentId` must be allowed by `subagents.allowAgents`; needs Code Mode enabled
- evidence: read-in-code (defaults) / claimed-in-docs (API)
- source: src/agents/subagents/swarm/swarm-config.ts:4-12 (enabled true, 32 concurrent, 50 live/group, 200 total/group, 600 s wait max); docs/tools/swarm.md:12-63, 88-100
- distinctive: the fan-out is plain JavaScript control flow in a sandboxed Code Mode worker with a typed guest API, not a workflow DSL

### openclaw-auto.goal-mode — Session goal: keep working until complete or blocked
- category: steer
- user: chat user with a multi-turn objective
- surface: chat-app | web | tui
- trigger: `/goal <objective>` (or `/goal start`), `/goal pause|resume|complete|block|clear`, agent `create_goal`/`update_goal`
- steps: 1. one goal per session 2. after each normal turn, OpenClaw queues another turn while active 3. stop on error/timeout/refusal/Stop or a turn with no tool calls 4. optional token budget → `budget_limited`
- result: long objectives continue unattended in the session until done
- failure cases: `/new` and `/reset` clear goal; heartbeat and scheduled work do not start goal turns; completed goals not editable; Stop pauses nothing (next normal turn continues)
- evidence: read-in-code (agent-side blocker rule) / claimed-in-docs (control flow)
- source: docs/tools/goal.md:14-148; src/agents/tools/goal-tools.ts:146 (completion and blocker rules: "same blocker recurs on at least three consecutive goal turns", enforced by the model's instructions, not code); src/config/sessions/goals.ts:107
- distinctive: auto-continuation keeps turns going without a human message, and the three-turn blocker rule is a prompt contract, not a runtime check

### openclaw-auto.skills-load-and-gate — Skills loaded from several roots, gated by metadata
- category: setup
- user: operator or agent author
- surface: cli | config | chat-app
- trigger: skill directories on disk; `metadata.openclaw.requires` frontmatter
- steps: 1. precedence: workspace > project agent > personal agent > managed > workshop > bundled > extra dirs 2. a skill is eligible only when its bins/env/config requirements are met 3. per-agent allowlists
- result: only eligible skills appear in the prompt
- failure cases: Codex CLI's own `$CODEX_HOME/skills` is not an OpenClaw root; `~/.agents/skills` not loaded when state dir differs
- evidence: claimed-in-docs (precedence loader not located in code)
- source: docs/tools/skills.md:30-61, 236-250
- distinctive: skill lookup stays inside the agent's workspace; parent repositories are not searched

### openclaw-auto.skill-workshop-learn — Agent writes and updates its own skills
- category: other
- user: agent (and owner through `/learn`)
- surface: chat-app | web | cli
- trigger: agent corrects a misleading skill, saves a lesson after hard work, background review, `/learn`, or Control UI "Learn from history"
- steps: 1. agent changes a learned skill (applied immediately) 2. notice "Learned" row in chat with Undo 3. optional `propose` mode saves drafts instead
- result: learned skills per agent
- failure cases: read-only sessions cannot change skills; a Gateway with the plugin off stops loading learned skills; `Undo` restores pre-review version and archives created skill
- evidence: claimed-in-docs
- source: docs/tools/skill-workshop.md:12-44, 46-58; docs/tools/self-learning.md:31-42
- distinctive: the agent edits its own skill library, but every change is reversible and attributable

### openclaw-auto.skill-workshop-undo — Undo or restore a learned skill version
- category: recover
- user: operator or owner
- surface: web | chat-app | cli
- trigger: **Undo** on Learned row; "undo" in chat; `/learn undo <id>` (owner + `operator.admin`); `openclaw skills workshop restore <name> [--version]`
- steps: 1. choose undo or restore 2. current copy saved first 3. `node_modules` skipped on restore
- result: previous skill version back; a new skill is archived not restored
- failure cases: scripts with npm deps need reinstall after restore
- evidence: claimed-in-docs
- source: docs/tools/skill-workshop.md:48-72
- distinctive: restore is itself undoable

### openclaw-auto.skill-drafts-review — Review drafts before a learned skill applies
- category: review
- user: owner
- surface: web | chat-app
- trigger: `autonomous.mode: "propose"`; Plugins → Skill workshop → Drafts; `/learn drafts [skill] [focus]`
- steps: 1. reviews save full-SKILL.md drafts with a reason 2. owner applies or discards 3. drafts not loaded by agents until applied
- result: human gate on self-authored skills
- failure cases: 50 waiting drafts per agent, then reviews save nothing
- evidence: read-in-code (cap) / claimed-in-docs (flow)
- source: docs/tools/skill-workshop.md:74-89; extensions/skill-workshop/src/drafts.ts:39 (`MAX_DRAFTS = 50`)
- distinctive: the `/learn drafts` command has the agent compare drafts and ask before saving

### openclaw-auto.skill-unused-archive-and-diet — Automatic archive of unused learned skills and size diet
- category: other
- user: operator (background)
- surface: web | cli
- trigger: auto mode, daily/weekly background run
- steps: 1. skill unread for 30 observed days → archived (restorable) 2. oversized skill (>12 KB body) trimmed into `references/` once per day, verified by second model call
- result: smaller, relevant skill library
- failure cases: off for sandboxed and non-OpenClaw/Codex harnesses; observation restarts when a turn runs elsewhere; diet sends skill text to provider (2-4 model calls)
- evidence: read-in-code (30 days, 12 KB) / claimed-in-docs (rules)
- source: extensions/skill-workshop/src/unused-archive.ts:19 (30 days); extensions/skill-workshop/src/skill-lint.ts:5 (`MAX_BODY_BYTES = 12_000`, applied to body without frontmatter at extensions/skill-workshop/src/skill-diet.ts:506); docs/tools/skill-workshop.md:94-132
- distinctive: "observed days" counter means archiving is not based on wall-clock time alone

### openclaw-auto.self-learning-review — Background review of a conversation after 10 model calls
- category: other
- user: none (background)
- surface: api (internal)
- trigger: session makes 10 model calls since last review; Gateway idle 30 s
- steps: 1. review uses same provider/model/auth 2. only `skill_workshop` tool 3. at most one change per review
- result: a lesson saved, or nothing (most reviews change nothing)
- failure cases: cron, heartbeat, hook, subagent, memory and Incognito sessions do not count; restart resets the count
- evidence: read-in-code (thresholds) / claimed-in-docs (rules)
- source: extensions/skill-workshop/src/experience-review-scheduler.ts:16 (threshold 10), :17 (30 s idle); docs/tools/self-learning.md:31-54
- distinctive: the reviewer can only write skills and cannot run commands or send messages

### openclaw-auto.memory-tiers-and-recall — Memory tiers: MEMORY.md, USER.md, daily notes, triggers
- category: other
- user: any user with a workspace and memory enabled
- surface: chat-app | api
- trigger: session start; `memory_search`; trigger phrases in MEMORY.md/USER.md comments
- steps: 1. eligible sessions load MEMORY.md and USER.md within size limits 2. search ranks by relevance, age (half weight in 30 days) and importance 3. matching trigger adds ≤3 hidden memories per turn 4. escalation (active memory) when message asks about past
- result: recall without extra model calls
- failure cases: anyone who can edit the workspace can plant memories, and these files are not checked for planted instructions (docs warning); daily notes and transcripts never trigger
- evidence: read-in-code (half-life formula) / claimed-in-docs (tiers, cap of three)
- source: docs/concepts/memory-architecture.md:24-34, 77-108, warning at :65-70; extensions/memory-core/src/memory/temporal-decay.ts:21-28 (exponential decay with `halfLifeDays`; the default value of 30 not located)
- distinctive: origin tags (owner / agent / untrusted / system) recorded per memory and cannot be rewritten by memory text

### openclaw-auto.memory-forget-session — Remove memories derived from a session
- category: review
- user: operator
- surface: cli
- trigger: `openclaw memory forget --agent <id> --session <id-or-key>` on the Gateway host
- steps: 1. preview or forget by session 2. indexed memories derived from it removed 3. deletion of transcripts is separate
- result: memory no longer surfaces content from that session
- failure cases: archived deleted-session transcripts can remain search-eligible until forgotten; `--url` does not forward to a remote Gateway
- evidence: read-in-code (CLI help text) / claimed-in-docs (scope)
- source: src/cli/program/register.status-health-sessions.ts:159 (help text); extensions/memory-core/src/memory-forget-kernel.ts; docs/concepts/memory-provenance.md:21-106
- distinctive: forgetting is by origin session, not by string match

### openclaw-auto.standing-intent — Event-triggered reminder stored with cooldown and fire budget
- category: alerted
- user: channel owner (create, list, cancel); admins can inspect and cancel
- surface: chat-app
- trigger: keyword match on a whole word in a later message (no model involved)
- steps: 1. create by chat ("when X is mentioned, remind me…") 2. default scope current channel and sender 3. on match, hidden note added to the reply 4. cooldown then re-arm, up to fire budget, then done/expired
- result: a reminder the agent carries into a future reply
- failure cases: runtime without prompt-hook support skips matching without using fires; clock times should use scheduled tasks
- evidence: read-in-code (defaults) / claimed-in-docs (matching rules)
- source: extensions/memory-core/src/standing-intents-model.ts:1-3 (cooldown 24 h, max fires 3, expiry 90 days); extensions/memory-core/src/standing-intents.ts:256-258; docs/concepts/standing-intents.md:10-80
- distinctive: matching is keyword-only and deliberately does not call a model

### openclaw-auto.standing-orders — Permanent operating authority in AGENTS.md, paired with a schedule
- category: steer
- user: operator writing agent instructions
- surface: config (files)
- trigger: `AGENTS.md` (or a referenced `standing-orders.md`) injected into every session; scheduled job references it
- steps: 1. write program: scope, trigger, approval gate, escalation 2. automation fires the prompt "execute per standing orders" 3. agent reports and escalates
- result: an autonomous program without per-task prompts
- failure cases: a separate standing-orders file is not loaded automatically; `agents.defaults.contextInjection: "never"` disables injection
- evidence: claimed-in-docs
- source: docs/automation/standing-orders.md:14-77; example command with `--channel`/`--to` at :66-74 (`--channel` flag not located in register.cron-options.ts; see Gaps)
- distinctive: authority lives in prose files, not in config, and the schedule is a separate object

### openclaw-auto.internal-hook-lifecycle — Internal event hooks on lifecycle, compaction, startup, and message flow
- category: steer
- user: operator writing HOOK.md scripts
- surface: cli | config
- trigger: events such as `command:new`, `command:reset`, `command:stop`, `session:compact:before/after`, `gateway:startup`, `gateway:shutdown`, `message:received|sent`
- steps: 1. `HOOK.md` handler discovered in hook dirs 2. event fires (awaited or notification) 3. managed by `openclaw hooks`
- result: scripts run on session reset, compaction, startup, and message events
- failure cases: notification events do not block; shutdown hooks wait only ~1 s
- evidence: read-in-code (event names) / claimed-in-docs (timings)
- source: docs/automation/hooks/event-types.md:12-38; src/hooks/internal-hook-types.ts:20-32; bundled hooks: src/hooks/bundled/*/HOOK.md
- distinctive: awaited vs notification classification is part of each event's contract

### openclaw-auto.heartbeat-migration — Heartbeat monitors become ordinary automation jobs
- category: setup
- user: upgrading operator
- surface: cli
- trigger: `openclaw doctor --fix`
- steps: 1. doctor converts `heartbeat` config, `HEARTBEAT.md` and tasks into editable agentTurn jobs 2. keeps IDs, history, schedule, disabled state 3. review delivery and model allowlist
- result: monitors now visible in `openclaw automations list --all`
- failure cases: DB change means older Gateway cannot read it afterward; `HEARTBEAT.md` no longer read, copy saved under backups; blocked conversions reported by `doctor --lint`
- evidence: claimed-in-docs
- source: docs/gateway/heartbeat.md:18-33; docs/automation/cron-jobs/schedules.md:43-45; default job `src/cron/default-proactive-job.ts`
- distinctive: heartbeat is no longer a separate mechanism; one "Proactive check" job is created disabled at setup (docs/automation/index.md:92-93)

### openclaw-auto.approval-by-session-reviewer — Who can review session approvals
- category: decide
- user: collaborator in a shared Gateway
- surface: web
- trigger: approval requested in a session with collaborators
- steps: 1. collaborator with `sessions.others: "invited"` sees approvals only from own turns 2. creators, admins, and role-wide teammates see all 3. the agent never approves its own action
- result: scoped review in shared sessions
- failure cases: none listed
- evidence: claimed-in-docs
- source: docs/tools/exec-approvals.md:28-33
- distinctive: explicit rule that an agent cannot approve its own action

## Inventory coverage
- Scheduling: at / every / cron / on-exit / stream schedule types -> openclaw-auto.create-scheduled-job, openclaw-auto.one-shot-reminder, openclaw-auto.on-exit-watch, openclaw-auto.stream-watcher
- Stagger / exact timing -> openclaw-auto.stagger-top-of-hour
- Monitoring policies (activeHours, idleOnly, skipIfScratchEmpty) -> openclaw-auto.monitoring-window, openclaw-auto.job-scratch
- Job scratch, quiet NO_REPLY results -> openclaw-auto.job-scratch
- Dynamic pacing / next_check -> openclaw-auto.dynamic-pacing
- /loop chat shortcut -> openclaw-auto.loop-chat-shortcut
- Condition watchers / trigger scripts -> openclaw-auto.condition-watcher
- MCP tools in scripts -> openclaw-auto.mcp-tools-in-scripts
- MCP events (subscription, callback) -> openclaw-auto.mcp-event-subscription
- Command and script payloads -> openclaw-auto.command-and-script-payloads
- Agent-turn overrides (model, fallbacks, thinking, tools) -> openclaw-auto.agent-turn-overrides
- Operator continuations / linked jobs -> openclaw-auto.operator-continuation
- Delivery (chat, webhook, announce, no-deliver) -> openclaw-auto.automation-delivery
- Run now / --due / manual run -> openclaw-auto.run-now-or-due
- List / get / runs / history -> openclaw-auto.list-inspect-history
- Missed runs, restart reconciliation, timeouts, token budget -> openclaw-auto.missed-run-catch-up
- Promote repeated job; suggested reminders -> openclaw-auto.promote-repeated-job, openclaw-auto.suggest-reminder-from-chat
- Webhooks (POST /hooks/agent, /hooks/wake, mapped) -> openclaw-auto.webhook-agent-hook
- IMAP email trigger -> openclaw-auto.imap-email-trigger
- Gmail PubSub -> NOT EXPLORED (listed in Not explored)
- Heartbeat migration -> openclaw-auto.heartbeat-migration
- Hooks (internal HOOK.md events) -> openclaw-auto.internal-hook-lifecycle
- Standing orders -> openclaw-auto.standing-orders
- Standing intents -> openclaw-auto.standing-intent
- Exec permission modes -> openclaw-auto.exec-policy-modes
- Approval prompt and timeouts -> openclaw-auto.exec-approval-prompt
- Approval forwarding (chat, mobile) -> openclaw-auto.approval-forwarding (partial)
- Standing grants for automations -> openclaw-auto.standing-grant-automation-exec
- MCP tool grants -> openclaw-auto.mcp-tool-grant
- Allowlist, argPattern, safe bins, autoAllowSkills -> openclaw-auto.allowlist-and-safe-bins
- Session approval reviewers -> openclaw-auto.approval-by-session-reviewer
- Sessions: lifecycle, reset policies -> openclaw-auto.session-reset-policy
- Session queue modes, Stop, reset, compact -> openclaw-auto.session-queue-and-stop
- Steer / followup -> openclaw-auto.session-steer
- Session search -> openclaw-auto.session-search-and-visibility (partial)
- Session pruning, session tool, session-project -> NOT EXPLORED
- Sub-agents (delegate, watch, stop) -> openclaw-auto.sub-agent-delegate, openclaw-auto.sub-agent-watch-and-stop
- Sub-agent depth / concurrency -> openclaw-auto.sub-agent-depth-and-concurrency
- Swarm -> openclaw-auto.swarm-fan-out
- Goal mode -> openclaw-auto.goal-mode
- Multi-agent (multi-agent.md, bindings, templates) -> NOT EXPLORED
- Skills: load order and gating -> openclaw-auto.skills-load-and-gate
- Skill Workshop learn / undo / drafts -> openclaw-auto.skill-workshop-learn, openclaw-auto.skill-workshop-undo, openclaw-auto.skill-drafts-review
- Skill archive and diet -> openclaw-auto.skill-unused-archive-and-diet
- Self-learning review -> openclaw-auto.self-learning-review
- Custodian skills, ClawHub install, skill security -> NOT EXPLORED
- Memory tiers and recall -> openclaw-auto.memory-tiers-and-recall
- Memory forget -> openclaw-auto.memory-forget-session
- Memory search, memory engines, PostgreSQL memory, active memory, Dreaming, memory-honcho, memory-lancedb, memory-wiki -> NOT EXPLORED
- Code Mode, btw, loop-detection, Lobster, ACP -> NOT EXPLORED (outside core area or only linked)
- Heartbeat configuration (per-agent, active hours examples) -> partial in openclaw-auto.heartbeat-migration only

## Not explored
- Gmail PubSub (docs/automation/cron-jobs/gmail.md, 189 lines) — not read.
- Delivery detail (docs/automation/cron-jobs/delivery.md): targets, owner DM, failure notification text and owner-conversation repair — only headings read.
- Managing jobs CLI reference and config keys (docs/automation/cron-jobs/managing-jobs.md) and troubleshooting.md — not read.
- Webhook authentication and verify/troubleshoot sections (docs/automation/cron-jobs/webhooks.md:101-187) — not read.
- Exec approvals: YOLO / no-approval setups (docs/tools/exec-approvals.md:210-281), local shortcut, Node host, argPattern, safe-bin detail (lines 297-455), native delivery and mobile apps (592-690) — not read.
- Exec tool itself (docs/tools/exec.md, 441 lines), elevated mode (docs/tools/elevated.md) and sandbox-vs-policy (docs/gateway/sandbox-vs-tool-policy-vs-elevated.md) — headings only.
- Session internals: session-pruning, session-tool (517 lines; cross-session messages, spawn), session-project (move a conversation), main-session, session-share plugin — not read.
- Multi-agent (docs/concepts/multi-agent.md, 604 lines), agent bindings, agents-and-templates, Team preset — not read.
- Sub-agent nesting announce chain, tool-policy by depth, thread-bound sessions, sub-agent operations and recovery beyond the table — not read.
- Memory: memory-search, memory-builtin, memory-honcho, memory-lancedb, memory-wiki, active-memory, memory-provenance (beyond forget) and the Dreaming data path — not read.
- Self-learning remaining sections (cost and privacy, troubleshooting) and skill-workshop `/learn` section (lines 134+) — not read.
- Custodian skills (docs/tools/custodian-skills.md), skills install from ClawHub and security (docs/tools/skills.md:340-404) — not read.
- Code Mode, btw, loop-detection, goal Control UI/TUI sections (goal.md:150-253) — not read.
- Source paths not traced end to end: stream process supervisor restart logic, skill precedence loader, memory temporal-decay default, cron run lifecycle, approval resolver flow beyond constants.
- No code was run; all verification was by reading constants and flags in source via grep.

## Gaps and discrepancies found
1. CLI naming inverted: docs say `openclaw automations` is the command and `openclaw cron` an alias (docs/automation/cron-jobs.md:14). Code registers `cron` as the primary command with `automations` as its alias (src/cli/cron-cli/register.ts:30-31).
2. Standing orders example uses `--channel imessage` (docs/automation/standing-orders.md:66-74). A `--channel` option was not found in src/cli/cron-cli/register.cron-options.ts; the `--to` option exists (:116). Treat the example as possibly stale (UNVERIFIED).
3. Exec default posture: with no policy set, the code fallback is `security: full`, `ask: off` (src/infra/exec-approvals-config.ts:103-104). The docs describe `full` as the default for gateway/node hosts and `off` for `ask` (docs/tools/exec-approvals.md:149-155, 171-181), so this is documented. The mode table in docs/tools/permission-modes.md recommends `auto` and `allowlist` as safer choices. Whether a fresh install with no policy document resolves to these fallbacks end to end was not traced (UNVERIFIED).
4. The goal blocker rule ("same blocker on three consecutive goal turns") is enforced only by the model's tool description (src/agents/tools/goal-tools.ts:146), not by code. The docs state it as a behaviour (docs/tools/goal.md:127-129).
5. Skill diet threshold: docs say SKILL.md over 12 KB (docs/tools/skill-workshop.md:123-124). Code measures the body without frontmatter against 12,000 bytes (extensions/skill-workshop/src/skill-diet.ts:506; skill-lint.ts:5).
6. Stream restart policy ("after five runs shorter than 60 s the job stops") is documented (docs/automation/cron-jobs/schedules.md:120) and was not located in src/cron. UNVERIFIED.
7. Memory half-life "30 days" (docs/concepts/memory-architecture.md:84-85) — the decay function takes `halfLifeDays` (extensions/memory-core/src/memory/temporal-decay.ts:21-28), but the default was not located. UNVERIFIED.
8. Skill precedence list (docs/tools/skills.md:30-44) — loader not located. UNVERIFIED.

## Five most distinctive features
1. Condition watchers: a JS trigger script gates a schedule and keeps dedupe state, with `exec()` and `MCP.<server>.<tool>()`; it runs unattended with the agent's tool policy (docs/automation/cron-jobs/schedules.md:199-306; src/cron/trigger-script.ts:105-106).
2. Stream schedules: a supervised long-lived command feeds batched stdout lines into agent turns, and creating or changing one needs operator approval (docs/automation/cron-jobs/schedules.md:75-148; src/cron/stream-schedule.ts:8-10).
3. Standing grants for automation exec: "Always allow" binds to the job and exact command and is voided by any edit to the job (docs/tools/exec-approvals.md:494-529).
4. Swarm: Code Mode JavaScript fans out bounded collector sub-agents with structured `outputSchema` results (docs/tools/swarm.md:12-63; src/agents/subagents/swarm/swarm-config.ts:4-12).
5. Goal mode plus Skill Workshop: goals auto-continue turns without a human message until complete or blocked (docs/tools/goal.md:133-148); the agent edits its own learned skills with undo and 30-day archival (docs/tools/skill-workshop.md:48-119).
