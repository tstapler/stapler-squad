# Hermes Agent — messaging gateway and chat platforms

Source: https://github.com/NousResearch/hermes-agent @ [abbce79b](https://github.com/NousResearch/hermes-agent/tree/abbce79b180269ff5e683369772155d7f28d7a41) · Licence: MIT (`LICENSE:1`) · Surfaces: chat-app, api, desktop, cli, voice

Paths below are relative to the source root. Code citations link to the pinned commit.

## Journeys

### hermes-chat.platform-plugin-setup — Connect a chat platform through its plugin
- category: setup
- user: operator who wants Hermes to answer in a chat app
- surface: chat-app
- trigger: operator sets the platform's env vars or runs the interactive setup
- steps: 1. Each platform is a plugin with a `plugin.yaml` (`kind: platform`, env var list) 2. Telegram needs `TELEGRAM_BOT_TOKEN` and `TELEGRAM_ALLOWED_USERS` [plugins/platforms/telegram/plugin.yaml:1-20](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/plugins/platforms/telegram/plugin.yaml#L1-L20) 3. Built-in `Platform` enum lists local, telegram, discord, whatsapp, whatsapp_cloud, slack, signal, mattermost, matrix, email, sms, api_server, webhook, msgraph_webhook, bluebubbles, relay [gateway/config.py:241-256](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/config.py#L241-L256) 4. Out-of-tree platforms install from the plugin catalog (e.g. Feishu, DingTalk) [plugin-catalog/feishu.yaml](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/plugin-catalog/feishu.yaml), [plugin-catalog/dingtalk.yaml](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/plugin-catalog/dingtalk.yaml)
- result: gateway serves the platform's chat
- failure cases: not explored in depth (see Not explored)
- evidence: read-in-code
- source: plugins/platforms/telegram/plugin.yaml:1; gateway/config.py:241; plugin-catalog/feishu.yaml:1
- distinctive: the platform list is plugin-driven; Chinese and enterprise platforms ship as catalog plugins with their own repos, not in core

### hermes-chat.platform-matrix — Choose among ~30 chat surfaces with a feature matrix
- category: setup
- user: operator comparing platforms
- surface: chat-app
- trigger: reading the messaging overview
- steps: 1. Docs table gives voice, images, files, threads, reactions, typing, streaming per platform [apps/docs/content/en/user-guide/messaging/index.md:1-60](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/messaging/index.md) 2. Plugin directories in tree: a2a, bluebubbles, buzz, discord, email, google_chat, irc, line, matrix, mattermost, ntfy, photon, raft, signal, simplex, slack, sms, teams, telegram, whatsapp, whatsapp_cloud [plugins/platforms/](https://github.com/NousResearch/hermes-agent/tree/abbce79b180269ff5e683369772155d7f28d7a41/plugins/platforms)
- result: operator picks a platform
- failure cases: not found (no per-platform capability negotiation read)
- evidence: claimed-in-docs for the matrix; read-in-code for the directory list
- source: apps/docs/content/en/user-guide/messaging/index.md:1; plugins/platforms/
- distinctive: plus Home Assistant, DingTalk, Feishu, WeCom, Weixin, QQ, Yuanbao (catalog plugins)

### hermes-chat.dm-pairing — Approve unknown DM users with a one-time code
- category: setup
- user: owner who does not want a static allowlist
- surface: chat-app
- trigger: an unknown user messages the bot
- steps: 1. Unknown user receives a one-time code 2. Owner approves it from the CLI 3. Code limits: 8 chars, 1-hour expiry, max 3 pending per platform, one request per user per 10 minutes, lockout after 5 failed approvals [gateway/pairing.py:1-8](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/pairing.py#L1-L8)
- result: user is admitted
- failure cases: lockout after 5 failed approvals; expired code
- evidence: read-in-code (docstring); claimed-in-docs for the approval UX ([messaging/index.md:509](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/messaging/index.md#L509))
- source: gateway/pairing.py:1
- distinctive: codes are never logged; data files chmod 0600

### hermes-chat.slash-access-tiers — Limit which slash commands a non-admin may run
- category: setup
- user: owner in a group chat
- surface: chat-app
- trigger: an operator sets `allow_admin_from` / `user_allowed_commands` per scope
- steps: 1. Set admin IDs for DM or group scope 2. Non-admins only run names in `user_allowed_commands` plus a fixed floor 3. `/whoami` shows the caller's tier [gateway/slash_access.py:1-12](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_access.py#L1-L12), [hermes_cli/commands.py:173](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L173)
- result: commands gated at dispatch; plain chat never gated
- failure cases: a bot sender is gated in every scope; empty admin list gates everyone
- evidence: read-in-code
- source: gateway/slash_access.py:1
- distinctive: bots (`SessionSource.is_bot`) are gated by default even with no admin list

### hermes-chat.start-new-session — Start a fresh conversation with /new, /clear, /reset
- category: start
- user: any chat user
- surface: chat-app
- trigger: `/new` (also `/clear`, `/reset`)
- steps: 1. `/new` is interrupt-then-dispatch while busy 2. Starts fresh session ID and history [hermes_cli/commands.py:89-96](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L89-L96) 3. The chat's previous conversation is detached and keeps working in apps [gateway/session_detached.py:1-12](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/session_detached.py#L1-L12)
- result: new conversation on the chat route
- failure cases: not explored (reset handler at [slash_commands_session.py:345](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands_session.py#L345) only located)
- evidence: read-in-code
- source: hermes_cli/commands.py:89; gateway/session_detached.py:1
- distinctive: the old conversation stays live for apps; only the chat moves on

### hermes-chat.resume-session — Browse and resume previous sessions with /resume
- category: recover
- user: chat user returning to older work
- surface: chat-app
- trigger: `/resume`
- steps: 1. `/resume` lists or picks a previous session [hermes_cli/commands.py:178](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L178) 2. Handler at [gateway/slash_commands_session.py:1404](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands_session.py#L1404)
- result: chat route points at chosen session
- failure cases: not explored
- evidence: read-in-code (location only)
- source: gateway/slash_commands_session.py:1404
- distinctive: nothing

### hermes-chat.branch-thread — Branch a conversation into a new thread
- category: start
- user: chat user wanting a parallel line of work
- surface: chat-app
- trigger: `/branch` (`--here` stays in the current chat)
- steps: 1. Creates a new thread on Discord, Telegram, Slack or Matrix 2. Handler [gateway/slash_commands_session.py:1521](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands_session.py#L1521)
- result: new thread with a branched session
- failure cases: not explored
- evidence: read-in-code (registry text); thread creation not read
- source: hermes_cli/commands.py:113
- distinctive: the same verb works in four platforms' thread models

### hermes-chat.handoff-to-chat — Move a desktop session onto a messaging chat
- category: other
- user: desktop user who wants to continue on a phone
- surface: chat-app
- trigger: `/handoff` in desktop or CLI, or `/handoff` in chat
- steps: 1. Desktop writes a pending handoff row 2. Gateway watcher claims it and repoints the chat's home route at the session 3. Runs a synthetic turn there [gateway/session_handoff.py:1-9](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/session_handoff.py#L1-L9)
- result: session continues in the chat
- failure cases: `handoff.fail` state
- evidence: read-in-code
- source: gateway/session_handoff.py:1
- distinctive: the transfer is a DB row claimed by a watcher, not a message

### hermes-chat.topic-dm-threads — Telegram DM topic sessions
- category: start
- user: Telegram user
- surface: chat-app
- trigger: `/topic`
- steps: 1. Enables or inspects topic sessions in DMs 2. Handler [gateway/slash_commands_session.py:1141](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands_session.py#L1141) 3. Forum topics in groups documented [telegram.md:249](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/messaging/telegram.md#L249)
- result: topic-scoped session
- failure cases: not explored
- evidence: read-in-code (command) / claimed-in-docs (forum topics)
- source: hermes_cli/commands.py:93
- distinctive: Telegram-only topic model

### hermes-chat.send-and-stream — Send a prompt and watch the reply stream into one message
- category: watch
- user: chat user
- surface: chat-app
- trigger: any plain message
- steps: 1. Deltas queue from the agent thread 2. Consumer buffers, rate-limits and edits one platform message [gateway/stream_consumer.py:1-8](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/stream_consumer.py#L1-L8) 3. A fallback module exists (`gateway/stream_consumer_fallback.py`); its behaviour was not read
- result: progressively edited reply
- failure cases: not explored
- evidence: read-in-code
- source: gateway/stream_consumer.py:1
- distinctive: draft and native transports are optional per adapter

### hermes-chat.busy-mode-choose — Choose what a new message does while Hermes is busy (/busy)
- category: steer
- user: chat user
- surface: chat-app
- trigger: `/busy queue|steer|interrupt` (or `/busy` for status)
- steps: 1. Mode is persisted to `display.busy_input_mode` 2. Live session and adapter text mode are updated 3. Status card and confirmation text per mode [gateway/slash_commands.py:1430-1461](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands.py#L1430-L1461), [gateway/slash_commands.py:41-45](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands.py#L41-L45)
- result: later busy messages follow the chosen mode
- failure cases: save failure returns an ephemeral error
- evidence: read-in-code
- source: gateway/slash_commands.py:1430
- distinctive: the default adapter text mode is interrupt (`gateway/platforms/base.py:1822`)

### hermes-chat.interrupt-redirect — Message during a run interrupts it (default)
- category: steer
- user: chat user changing course
- surface: chat-app
- trigger: plain text while a turn runs, with mode interrupt
- steps: 1. Plain text on a live agent with redirect support is redirected 2. Interrupt demotes to queue if subagents are active or compression is running [gateway/run_busy.py:990-1024](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/run_busy.py#L990-L1024)
- result: turn ends early or is redirected; otherwise queued
- failure cases: demotion reasons #30170 and #56391 cited in code
- evidence: read-in-code
- source: gateway/run_busy.py:990
- distinctive: the gateway silently demotes interrupt to queue in two named cases

### hermes-chat.steer-mid-turn — Inject guidance after the next tool call
- category: steer
- user: chat user
- surface: chat-app
- trigger: `/steer <prompt>` (alias `/s`) or `/busy steer`
- steps: 1. Text is delivered to the running agent's `steer` verb 2. If no live agent or steer fails, it falls back to queue [gateway/run_busy.py:1000-1017](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/run_busy.py#L1000-L1017)
- result: message folded into the running turn
- failure cases: voice notes count as steerable only if transcribed (#58780 in code comment)
- evidence: read-in-code
- source: hermes_cli/commands.py:151; gateway/run_busy.py:1000
- distinctive: steer is a transfer, not a new turn

### hermes-chat.queue-follow-ups — Queue prompts for the next turn and manage the queue
- category: steer
- user: chat user
- surface: chat-app
- trigger: `/queue <prompt>` or `/queue list|edit|rm|move|clear`; busy mode `queue`
- steps: 1. Prompt enters the session's FIFO 2. Authorized prefix is batched only at a turn boundary [gateway/session_queue_batch.py:1-8](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/session_queue_batch.py#L1-L8) 3. Commands and API requests are FIFO boundaries
- result: queued prompts run in order
- failure cases: not explored (queue ledger/receipts)
- evidence: read-in-code
- source: hermes_cli/commands.py:147; gateway/session_queue_batch.py:1
- distinctive: batching of same-sender follow-ups happens at dispatch, not at edit time

### hermes-chat.edit-or-steer-queued — Edit, steer or send-next a still-queued message
- category: steer
- user: viewer client (desktop or web) with a queued row
- surface: desktop
- trigger: `prompt.steer_queued`, `prompt.replace_queued`, `prompt.send_queued_next`
- steps: 1. Steer consumes the queued row into the running claim 2. Edit replaces it 3. Send-next gives it interrupt priority, alone, before the FIFO [gateway/session_queued_controls.py:1-12](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/session_queued_controls.py#L1-L12)
- result: row transferred, replaced, or prioritised
- failure cases: steer outcome `steered` or `interrupted`; retries replay the recorded outcome
- evidence: read-in-code
- source: gateway/session_queued_controls.py:1
- distinctive: owner-side transactions make a steered row never also run as its own turn

### hermes-chat.stop-hard — Stop the running turn and its background work (/stop)
- category: steer
- user: chat user
- surface: chat-app
- trigger: `/stop`, or the stop action in the adapter
- steps: 1. Interrupt-then-dispatch; the adapter may cancel the turn 2. Hard-kill of the executor 3. Stops this session's background subagents and processes [hermes_cli/commands.py:127-129](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L127-L129), [gateway/run_busy.py:1438](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/run_busy.py#L1438)
- result: turn stopped, processes killed
- failure cases: not explored
- evidence: read-in-code
- source: gateway/run_busy.py:1436
- distinctive: a soft interrupt cannot reach a hung executor, so /stop is a hard kill

### hermes-chat.stop-holds-queue — A Stop pauses the queued messages behind it
- category: steer
- user: viewer or chat user who pressed Stop
- surface: desktop
- trigger: Stop from desktop
- steps: 1. Queued rows stay listed and held 2. None runs until the user resumes, sends new input, or edits/deletes 3. Input admitted after Stop (background wake) is not held [gateway/session_queue_hold.py:1-15](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/session_queue_hold.py#L1-L15)
- result: queue paused until released
- failure cases: none noted
- evidence: read-in-code (docstring)
- source: gateway/session_queue_hold.py:1
- distinctive: the hold lives in the owner, not in each client's panel

### hermes-chat.btw-side-question — Ask a side question without interrupting
- category: watch
- user: chat user
- surface: chat-app
- trigger: `/btw <question>`
- steps: 1. Question is dispatched alongside the running conversation 2. Answer returns without interrupting [hermes_cli/commands.py:140](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L140); handler [gateway/slash_commands.py:1239](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands.py#L1239)
- result: side answer
- failure cases: not explored
- evidence: read-in-code (location)
- source: gateway/slash_commands.py:1239
- distinctive: nothing

### hermes-chat.background-run — Run a prompt in a separate background session (/bg)
- category: schedule
- user: chat user
- surface: chat-app
- trigger: `/bg <prompt>` (alias `/tasks` for `/agents`)
- steps: 1. Starts a separate background session 2. Task appears in `/agents` [hermes_cli/commands.py:138-143](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L138-L143); handler [gateway/slash_commands.py:1225](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands.py#L1225)
- result: result returns to the chat when done
- failure cases: not explored
- evidence: read-in-code (location)
- source: gateway/slash_commands.py:1225
- distinctive: nothing

### hermes-chat.agents-status — See active agents, running tasks and session status
- category: watch
- user: chat user
- surface: chat-app
- trigger: `/agents`, `/status`, `/context`
- steps: 1. `/agents [--all]` lists agents and tasks 2. `/status` shows session, model, tokens, context 3. `/context` shows the window gauge and compression stats [hermes_cli/commands.py:142-172](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L142-L172)
- result: status text
- failure cases: history unreadable path in `slash_commands_status.py`
- evidence: read-in-code (registry)
- source: hermes_cli/commands.py:169
- distinctive: nothing

### hermes-chat.pause-global — Emergency-stop all new work (/pause)
- category: recover
- user: owner
- surface: chat-app
- trigger: `/pause [reason]`; `/pause off` to resume
- steps: 1. Engages the global emergency stop 2. The estop gate still lets slash commands through so a messaging-only operator is not locked out [gateway/run_busy.py:1422-1427](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/run_busy.py#L1422-L1427)
- result: new work refused until lifted
- failure cases: not explored
- evidence: read-in-code
- source: gateway/run_busy.py:1422
- distinctive: pause is global, not per chat

### hermes-chat.restart-when-idle — Restart the gateway after active work drains (/restart)
- category: recover
- user: owner or updater
- surface: chat-app
- trigger: `/restart`, SIGUSR1, `hermes gateway restart`, or the updater
- steps: 1. Gateway keeps serving normally while idle is awaited 2. Nothing in flight is refused 3. Restart happens when the gateway goes idle [gateway/restart_when_idle.py:1-12](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/restart_when_idle.py#L1-L12); command at [gateway/slash_commands.py:839](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands.py#L839)
- result: restart after drain
- failure cases: cap `agent.restart_after_turn_timeout` interrupts leftovers in the old design (docstring history)
- evidence: read-in-code
- source: gateway/restart_when_idle.py:1
- distinctive: replaced an earlier "draining" mode that refused every new turn

### hermes-chat.discard-lost-turn — Drop a turn lost to a restart so the queue runs (/discard)
- category: recover
- user: chat user
- surface: chat-app
- trigger: `/discard`
- steps: 1. Drops the turn lost when Hermes restarted 2. Chat's queue runs again [hermes_cli/commands.py:130](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L130); handler [gateway/slash_commands_session.py:328](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands_session.py#L328)
- result: queue unblocked
- failure cases: not explored
- evidence: read-in-code (location)
- source: gateway/slash_commands_session.py:328
- distinctive: a queue can stall behind a lost turn until this command

### hermes-chat.delivery-survives-crash — Final replies survive a crash before the platform ACK
- category: recover
- user: chat user
- surface: chat-app
- trigger: process crash between finalize and send
- steps: 1. Obligation recorded `pending` before send 2. `attempting` right before the await 3. `delivered` only on success; `failed` on definitive rejection 4. On restart: pending redelivered plainly; attempting redelivered with a visible recovered marker [gateway/delivery_ledger.py:1-12](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/delivery_ledger.py#L1-L12)
- result: reply delivered at least once, marked when recovered
- failure cases: ambiguous sends are never silently resent
- evidence: read-in-code
- source: gateway/delivery_ledger.py:1
- distinctive: explicit crash semantics for "attempting" sends

### hermes-chat.platform-reconnect-control — Pause or resume a failing platform's reconnects (/platforms)
- category: recover
- user: owner
- surface: chat-app
- trigger: `/platforms` (status), pause or resume a platform
- steps: 1. Shows messaging platform status 2. Pause or resume that platform's reconnect loop [hermes_cli/commands.py:318](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L318); handler [gateway/slash_commands.py:794](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands.py#L794)
- result: one platform quiet while the rest run
- failure cases: not explored
- evidence: read-in-code (registry/location)
- source: gateway/slash_commands.py:794
- distinctive: per-platform circuit breaker controlled from chat

### hermes-chat.exec-approval-card — Approve or deny a dangerous command from a button card
- category: decide
- user: owner in chat
- surface: chat-app
- trigger: the agent requests a dangerous command
- steps: 1. Adapter renders the card: what runs, why flagged, silence means not run after timeout [gateway/platforms/base_exec_approval.py:1-12](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/base_exec_approval.py#L1-L12) 2. Discord buttons: Allow Once, Allow Session, Always Allow, Deny [plugins/platforms/discord/adapter_exec_approval_view.py:20](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/plugins/platforms/discord/adapter_exec_approval_view.py#L20) 3. Approve buttons stay off until the full command is shown in the card [gateway/platforms/base.py:2639-2653](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/base.py#L2639-L2653)
- result: command runs or is refused
- failure cases: approval timeout (default 300 s, clamped to a platform maximum) means the command does not run [approval/context.py:469-485](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/approval/context.py#L469-L485)
- evidence: read-in-code
- source: gateway/platforms/base.py:2639
- distinctive: Deny-only card when the command is too long to show whole

### hermes-chat.approve-deny-text — Approve or deny pending commands by text (/approve, /deny)
- category: decide
- user: owner on any platform, including those without buttons
- surface: chat-app
- trigger: `/approve [all|session|always|N]` or `/deny [reason]`
- steps: 1. `/approve` picks choice once, session or always; `always` beats `session` 2. Job numbers answer batched scheduled-job cards 3. `/deny` refuses with optional reason [gateway/slash_commands.py:1674-1718](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands.py#L1674-L1718)
- result: blocked thread resumes or refuses
- failure cases: stale request id returns the expired message; `all` refused when job numbers given
- evidence: read-in-code
- source: gateway/slash_commands.py:1674
- distinctive: scheduled jobs get the same approval card with per-job numbering

### hermes-chat.approval-mode-yolo — Change the approval policy (/approvals, /yolo)
- category: decide
- user: owner
- surface: chat-app
- trigger: `/approvals` (persistent mode) or `/yolo` (skip dangerous-command approvals)
- steps: 1. `/approvals` shows or sets the persistent mode 2. `/yolo` toggles skipping all dangerous approvals [hermes_cli/commands.py:211-214](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L211-L214); handlers [gateway/slash_commands.py:1330-1391](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands.py#L1330-L1391)
- result: fewer or no prompts
- failure cases: hard floors run before yolo or `approvals.mode: off` [approval/floors.py:1-8](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/approval/floors.py#L1-L8)
- evidence: read-in-code
- source: approval/floors.py:5
- distinctive: some commands stay blocked even with yolo

### hermes-chat.clarify-question — Answer an agent question with buttons or free text
- category: decide
- user: chat user
- surface: chat-app
- trigger: the agent calls the `clarify` tool
- steps: 1. Discord renders one button per choice plus "Other (type answer)" 2. Open-ended questions capture the next message 3. Default timeout 90 s; `<= 0` is unlimited [approval/clarify_gateway.py:290-300](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/approval/clarify_gateway.py#L290-L300) [docs discord.md:783](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/messaging/discord.md#L783)
- result: answer returned to the tool
- failure cases: timeout; interrupt cancels the wait
- evidence: read-in-code (timeout) / claimed-in-docs (Discord layout)
- source: approval/clarify_gateway.py:290
- distinctive: messaging asks one card per question; a CLI viewer gets the whole batch at once ([gateway/session_clarify_batch.py:1-10](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/session_clarify_batch.py#L1-L10))

### hermes-chat.model-picker-telegram — Pick a model or choice from an inline picker
- category: decide
- user: Telegram user
- surface: chat-app
- trigger: `/model` (no args) or an agent choice prompt
- steps: 1. `/model` session-scoped; `--global` persists [hermes_cli/commands.py:184](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L184) 2. Telegram sends model and choice pickers [plugins/platforms/telegram/adapter.py:3932-3953](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/plugins/platforms/telegram/adapter.py#L3932-L3953)
- result: model or choice set
- failure cases: not explored
- evidence: read-in-code
- source: plugins/platforms/telegram/adapter.py:3932
- distinctive: Telegram-specific inline pickers and an "update prompt" card at [adapter.py:3811](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/plugins/platforms/telegram/adapter.py#L3811)

### hermes-chat.destructive-slash-confirm — Confirm a destructive slash command before it runs
- category: decide
- user: chat user
- surface: chat-app
- trigger: a destructive slash command (for example `/reset`)
- steps: 1. Bot sends a confirmation prompt (`send_slash_confirm`) 2. Command runs only after confirm (which commands count as destructive was not read) [gateway/run_busy.py:1-5](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/run_busy.py#L1-L5); Telegram sender at [adapter.py:3883](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/plugins/platforms/telegram/adapter.py#L3883)
- result: confirmed or cancelled
- failure cases: a Stop revokes the pending confirm (`_revoke_slash_confirm_for_stop`)
- evidence: read-in-code
- source: gateway/run_busy.py:1
- distinctive: a Stop cancels a pending confirmation

### hermes-chat.mute-chat — Silence one chat without stopping the bot (/mute)
- category: decide
- user: chat user or operator
- surface: chat-app
- trigger: `/mute [duration]`; `/mute` again to lift
- steps: 1. Ordinary messages are dropped with no agent turn 2. Slash commands still run 3. State survives restarts [gateway/chat_mute.py:1-18](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/chat_mute.py#L1-L18); command [gateway/slash_commands.py:1012](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands.py#L1012)
- result: chat silent
- failure cases: message judged by arrival time
- evidence: read-in-code
- source: gateway/chat_mute.py:1
- distinctive: mute is deterministic, not a model decision

### hermes-chat.bot-loop-guard — Stop two bots from replying to each other forever
- category: other
- user: operator running bots in a shared chat
- surface: chat-app
- trigger: bot-authored inbound messages
- steps: 1. Chain rules end an exchange after a few hops 2. Sliding-window budget drops bot messages during cooldown 3. A turn that fails on billing or auth holds bot replies [gateway/bot_loop_guard.py:1-18](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/bot_loop_guard.py#L1-L18)
- result: exchange ends
- failure cases: config `gateway.bot_loop_guard`
- evidence: read-in-code
- source: gateway/bot_loop_guard.py:1
- distinctive: hop counting per conversation, not only a rate limit

### hermes-chat.discord-group-sessions — Per-user sessions in a busy Discord channel
- category: steer
- user: Discord channel members
- surface: chat-app
- trigger: several people talking in one channel
- steps: 1. Default `group_sessions_per_user: true`: each user has their own running slot 2. Setting false shares one slot per channel/thread [apps/docs/content/en/user-guide/messaging/discord.md:69-84](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/messaging/discord.md#L69-L84)
- result: one user's interrupt does not hit others
- failure cases: shared slot lets others interrupt
- evidence: claimed-in-docs
- source: apps/docs/content/en/user-guide/messaging/discord.md:69
- distinctive: interrupt scope follows the speaker, not only the chat

### hermes-chat.discord-bot-handoff — Let one bot hand work to another in Discord
- category: other
- user: operator with two bots
- surface: chat-app
- trigger: bot posts a tagged `<@BOT_ID>` message
- steps: 1. Bot input is opt-in (`DISCORD_ALLOW_BOTS=none` default) 2. Starting a handoff needs a literal tag, not just a reply ping 3. Untagged follow-ups from that bot are accepted for about 2 s and batched [apps/docs/content/en/user-guide/messaging/discord.md:340-350](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/messaging/discord.md#L340-L350)
- result: second bot answers the burst as one request
- failure cases: untagged text outside the window is ignored
- evidence: claimed-in-docs
- source: apps/docs/content/en/user-guide/messaging/discord.md:340
- distinctive: the admission window is re-armed by each continuation chunk

### hermes-chat.discord-voice-channel — Talk to Hermes live in a Discord voice channel
- category: start
- user: Discord user in a voice channel
- surface: voice
- trigger: `/voice` toggle and wake name in a voice channel
- steps: 1. Gateway hands the channel to a live speech-to-speech session (Grok Voice) 2. Wake-name gate and speaker-ownership checks 3. Each hand-off becomes a gateway turn [gateway/voice_realtime/__init__.py:1-12](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/voice_realtime/__init__.py#L1-L12); voice docs [discord.md:838](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/messaging/discord.md#L838)
- result: spoken turns with transcript attribution
- failure cases: fallback note when the live session fails
- evidence: read-in-code (module) / claimed-in-docs (audio effects)
- source: gateway/voice_realtime/__init__.py:1
- distinctive: live speech-to-speech, not just transcribe-then-reply

### hermes-chat.voice-messages — Send and receive voice notes (/voice, STT/TTS)
- category: start
- user: chat user
- surface: chat-app
- trigger: `/voice on|off|tts` or sending a voice note
- steps: 1. `/voice` sets voice_only, off or tts-all [gateway/slash_commands.py:1064](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands.py#L1064) 2. Incoming voice is transcribed (`gateway/run_inbound_transcription.py`, not read) 3. Telegram docs describe STT and TTS [telegram.md:514](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/messaging/telegram.md#L514)
- result: spoken input and spoken replies
- failure cases: not explored
- evidence: read-in-code (command) / claimed-in-docs (STT/TTS)
- source: gateway/slash_commands.py:1064
- distinctive: voice in steer mode is folded into the running turn once transcribed

### hermes-chat.telegram-local-bot-api — Send files larger than 20 MB through a local Bot API server
- category: other
- user: operator
- surface: chat-app
- trigger: setup of local bot API server
- steps: 1. Run the Telegram Bot API server locally 2. Log the bot out of the public API 3. Point Hermes at it; `local_mode` gives on-disk file access [telegram.md:564-696](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/messaging/telegram.md#L564-L696)
- result: large files deliverable
- failure cases: not explored
- evidence: claimed-in-docs
- source: apps/docs/content/en/user-guide/messaging/telegram.md:564
- distinctive: a bot-side file-size workaround

### hermes-chat.telegram-webhook-mode — Receive Telegram updates by webhook instead of polling
- category: setup
- user: operator
- surface: chat-app
- trigger: config `webhook` mode
- steps: 1. Configure webhook section 2. Deploy (Fly.io example) [telegram.md:393-455](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/messaging/telegram.md#L393-L455)
- result: updates pushed to the gateway
- failure cases: not explored
- evidence: claimed-in-docs
- source: apps/docs/content/en/user-guide/messaging/telegram.md:393
- distinctive: nothing

### hermes-chat.telegram-cold-boot-queue — Telegram messages sent while the bot was down
- category: recover
- user: chat user
- surface: chat-app
- trigger: bot restart with pending updates
- steps: 1. Pending updates are queued at cold boot 2. Concurrent updates handled 3. Repeated inbound updates de-duplicated [telegram.md:106-205](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/messaging/telegram.md#L106-L205)
- result: messages not lost
- failure cases: not explored
- evidence: claimed-in-docs
- source: apps/docs/content/en/user-guide/messaging/telegram.md:106
- distinctive: explicit album and repeated-update handling

### hermes-chat.completion-notifications — Background jobs and delegations report back to the chat
- category: alerted
- user: chat user who started background work
- surface: chat-app
- trigger: a process, watch or async delegation finishes
- steps: 1. Watch and completion events drain into a queue [gateway/run_notifications.py:711](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/run_notifications.py#L711) 2. Completions for the same route are coalesced into one message [run_notifications.py:1387](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/run_notifications.py#L1387) 3. Delegation groups delivered [run_notifications.py:1536](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/run_notifications.py#L1536)
- result: one message per batch
- failure cases: completions already delivered are dedup'd by identity
- evidence: read-in-code
- source: gateway/run_notifications.py:1387
- distinctive: completion batching by route key

### hermes-chat.home-channel-alerts — Startup and warning notices go to the home channel
- category: alerted
- user: operator
- surface: chat-app
- trigger: gateway start, or a session-DB warning
- steps: 1. `/sethome` makes this chat the home channel [hermes_cli/commands.py:176](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L176) 2. Startup notifications sent there [run_notifications.py:545](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/run_notifications.py#L545) 3. DB warnings sent there [run_notifications.py:588](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/run_notifications.py#L588)
- result: operator sees health in one chat
- failure cases: not explored
- evidence: read-in-code
- source: gateway/run_notifications.py:545
- distinctive: notices are routed to a chosen chat rather than logs

### hermes-chat.notification-levels — Control how much tool and footer detail the chat shows
- category: alerted
- user: chat user
- surface: chat-app
- trigger: `/verbose`, `/footer`, `/timestamps`, `/statusbar`
- steps: 1. `/verbose` cycles tool progress off -> new -> all -> verbose 2. `/footer` toggles runtime metadata on final replies 3. `/timestamps` and `/statusbar` toggle display [hermes_cli/commands.py:190-205](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L190-L205)
- result: display changed
- failure cases: none noted
- evidence: read-in-code (registry)
- source: hermes_cli/commands.py:200
- distinctive: four-step cycle for tool progress

### hermes-chat.webhook-event-to-agent — Turn a signed GitHub, GitLab, Linear or Svix event into an agent run
- category: alerted
- user: repo maintainer
- surface: api
- trigger: signed POST to a configured route
- steps: 1. Verify HMAC for the route's family 2. Render the prompt template 3. Run the agent, reply via GitHub comment or another platform [gateway/platforms/webhook.py:1-10](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/webhook.py#L1-L10); docs GitHub PR review [webhooks.mdx:276](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/messaging/webhooks.mdx#L276)
- result: reply posted or delivered
- failure cases: bad signature; stale timestamp; duplicate delivery (idempotency)
- evidence: read-in-code
- source: gateway/platforms/webhook.py:1
- distinctive: for GitHub, Linear and GitLab the replay identity is a content id derived from the body ([gateway/platforms/webhook.py:107-116](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/webhook.py#L107-L116)), not a provider header

### hermes-chat.webhook-direct-and-cron — Webhook payloads fire a cron job or deliver without the agent
- category: schedule
- user: operator
- surface: api
- trigger: route option `deliver_only` or `cron_job`
- steps: 1. `deliver_only` sends the rendered prompt as the message 2. `cron_job` fires an existing cron job per event with the prompt as transient context 3. `mirror_to_session` writes the reply into the target chat transcript [gateway/platforms/webhook.py:4-9](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/webhook.py#L4-L9); docs [webhooks.mdx:343-452](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/messaging/webhooks.mdx#L343-L452)
- result: message or scheduled run
- failure cases: `deliver_only` and `cron_job` are mutually exclusive
- evidence: read-in-code (docstring)
- source: gateway/platforms/webhook.py:4
- distinctive: webhook can drive scheduling without an LLM turn

### hermes-chat.webhook-dynamic-subscriptions — Add webhook subscriptions from the CLI
- category: setup
- user: operator
- surface: cli
- trigger: CLI subscription command
- steps: 1. Create a route at runtime [webhooks.mdx:522](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/messaging/webhooks.mdx#L522) 2. Per-route toolsets [webhooks.mdx:581](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/messaging/webhooks.mdx#L522)
- result: route active without restart
- failure cases: not explored
- evidence: claimed-in-docs
- source: apps/docs/content/en/user-guide/messaging/webhooks.mdx:522
- distinctive: per-route toolset restriction

### hermes-chat.webhook-security — Reject forged, replayed or unauthenticated webhook calls
- category: setup
- user: operator
- surface: api
- trigger: any inbound webhook POST
- steps: 1. Secret is required; `INSECURE_NO_AUTH` is loopback only 2. Generic HMAC V2 binds a timestamp for replay; body-only V1 rejected 3. Per-route rate limit and body-size caps before read [gateway/platforms/webhook.py:1-10](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/webhook.py#L1-L10), [webhook.py:73](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/webhook.py#L73)
- result: forged or replayed requests refused
- failure cases: replay window; unparseable timestamp fails closed
- evidence: read-in-code
- source: gateway/platforms/webhook.py:73
- distinctive: V1 signatures rejected because they never expire

### hermes-chat.api-openai-compatible — Call Hermes through OpenAI-compatible endpoints
- category: start
- user: developer or app
- surface: api
- trigger: HTTP to `/v1/chat/completions`, `/v1/responses`, `/v1/models`
- steps: 1. Bearer `API_SERVER_KEY` checked on every request 2. Server refuses to start without the key 3. Routes: health, models, capabilities, skills, toolsets, chat/completions, responses [gateway/platforms/api_server.py:1368-1380](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/api_server.py#L1368-L1380), [api_server.py:1505-1527](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/api_server.py#L1505-L1527)
- result: completion or response
- failure cases: 401 `gateway_auth_error`
- evidence: read-in-code
- source: gateway/platforms/api_server.py:1368
- distinctive: profile-scoped routes at `/p/<profile>/...` under multiplexed profiles ([api_server.py:3825](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/api_server.py#L3825))

### hermes-chat.api-durable-runs — Start, watch, steer, approve and stop a durable run over HTTP
- category: review
- user: developer or orchestrator
- surface: api
- trigger: `POST /v1/runs`
- steps: 1. Create a run (durable admission; idempotency module `gateway/platforms/api_server_run_idempotency.py` exists, not read) 2. Poll status or stream events 3. Steer, answer approval, resolve unknown, stop or cancel [gateway/platforms/api_server.py:62-71](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/api_server.py#L62-L71); [gateway/platforms/api_server_runs.py:1](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/api_server_runs.py#L1)
- result: run result via events
- failure cases: undelivered steer text rides on terminal events ([api_server_runs.py:285](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/api_server_runs.py#L285))
- evidence: read-in-code
- source: gateway/platforms/api_server.py:62
- distinctive: approvals and steering are addressable per run over HTTP

### hermes-chat.api-sessions — Create, read, fork and chat in a session over HTTP
- category: start
- user: app developer
- surface: api
- trigger: `/api/sessions` family
- steps: 1. Create, list, get, patch, delete sessions 2. Read messages, fork 3. Chat (blocking or stream) and lock model [gateway/platforms/api_server.py:73-81](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/api_server.py#L73-L81), [api_server.py:1513-1523](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/api_server.py#L1513-L1523)
- result: session state and replies
- failure cases: not explored
- evidence: read-in-code (routes)
- source: gateway/platforms/api_server.py:1513
- distinctive: fork and per-session model lock

### hermes-chat.api-jobs — Manage scheduled jobs over HTTP and fire them from an external scheduler
- category: schedule
- user: operator or external scheduler
- surface: api
- trigger: `/api/jobs` routes or `/api/cron/fire`
- steps: 1. CRUD on jobs, pause, resume, run now 2. External scheduler fires via `/api/cron/fire` authenticated by a JWT [gateway/platforms/api_server.py:1531-1543](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/api_server.py#L1531-L1543)
- result: job created, run or paused
- failure cases: route only present when the cron module is available
- evidence: read-in-code
- source: gateway/platforms/api_server.py:1531
- distinctive: a NAS-minted JWT authenticates the scheduler, not the API key

### hermes-chat.platform-event-callback — Deliver a platform's events into the gateway over HTTP
- category: alerted
- user: platform connector
- surface: api
- trigger: `POST /api/platforms/{platform}/events`
- steps: 1. Target adapter's own verifier authenticates the request 2. Event is ingested [gateway/platforms/api_server.py:1528-1530](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/platforms/api_server.py#L1528-L1530)
- result: event processed by that platform's adapter
- failure cases: not explored
- evidence: read-in-code (route comment)
- source: gateway/platforms/api_server.py:1528
- distinctive: external platforms hold no API server key

### hermes-chat.relay-connector — Front a platform through an external relay connector (experimental)
- category: setup
- user: operator with a connector
- surface: chat-app
- trigger: `relay` platform configured
- steps: 1. One generic adapter receives a capability descriptor at handshake 2. Connector maps chat IDs to platform channels 3. Gateway sees ordinary events in and sends out [gateway/relay/adapter.py:1-10](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/relay/adapter.py#L1-L10); docs [relay.md](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/messaging/relay.md)
- result: platform reachable without per-platform gateway code
- failure cases: wire contract may change without deprecation (docs warning)
- evidence: read-in-code (docstring) / claimed-in-docs
- source: gateway/relay/adapter.py:1
- distinctive: the gateway has no per-platform code for relayed chats

### hermes-chat.handoff-hosted-rooms — Gateway-hosted Bot Mode rooms (not explored)
- category: other
- user: Desktop or Webapp user with agents
- surface: chat-app
- trigger: hosted room created
- steps: 1. Durable room identity and append-only event log [gateway/hosted_rooms.py:1-8](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/hosted_rooms.py#L1-L8) 2. Agents view is on by default in Desktop and Webapp [apps/docs/content/en/user-guide/bot-mode.md](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/apps/docs/content/en/user-guide/bot-mode.md)
- result: group chat among agents
- failure cases: not explored
- evidence: read-in-code (docstring) / claimed-in-docs
- source: gateway/hosted_rooms.py:1
- distinctive: agents as named teammates with group chats; surface is mostly desktop, so this journey is outside chat proper

### hermes-chat.private-reply — Answer a slash command privately
- category: other
- user: Slack user
- surface: chat-app
- trigger: a command whose answer is for the asker only
- steps: 1. Adapter's `reply_is_private` hook marks the lane 2. Turn keeps the private lane across owners 3. Without one, nothing is sent [gateway/session_private_reply.py:1-10](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/session_private_reply.py#L1-L10)
- result: reply reaches the asker only
- failure cases: unanswered command can be repeated; public answer never taken back
- evidence: read-in-code
- source: gateway/session_private_reply.py:1
- distinctive: a public answer is refused rather than leaked

### hermes-chat.detached-conversation — Keep an old conversation alive after the chat moves on
- category: recover
- user: desktop user with a chat conversation still open
- surface: desktop
- trigger: `/new`, `/resume`, `/branch` or a handoff in the chat
- steps: 1. Session moves to a detached key 2. Apps keep controlling it 3. Its replies reach apps only [gateway/session_detached.py:1-12](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/session_detached.py#L1-L12)
- result: no loss of the previous conversation
- failure cases: not explored
- evidence: read-in-code
- source: gateway/session_detached.py:1
- distinctive: the chat route and the desktop view can diverge safely

### hermes-chat.cron-delivery-targets — Send scheduled output to origin, home, a named chat, or a file
- category: schedule
- user: scheduled job owner
- surface: chat-app
- trigger: cron job completes
- steps: 1. Target `telegram:<id>` explicit 2. `telegram` home channel 3. `origin` back to the job's chat 4. `local` file [gateway/delivery.py:1-4](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/delivery.py#L1-L4)
- result: output delivered
- failure cases: not explored
- evidence: read-in-code
- source: gateway/delivery.py:1
- distinctive: "origin" routes results back to the originating chat

### hermes-chat.cron-in-chat — Manage scheduled jobs from chat (/cron, /suggestions, /blueprint)
- category: schedule
- user: chat user
- surface: chat-app
- trigger: `/cron`, `/suggestions`, `/blueprint`
- steps: 1. Bare `/cron` reads for every local session 2. Writes run only from the owner (classic CLI socket) 3. Suggestions accept or dismiss automations; blueprints set one up [gateway/session_cron_commands.py:1-10](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/session_cron_commands.py#L1-L10), [hermes_cli/commands.py:271-278](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L271-L278)
- result: job listed or changed
- failure cases: viewer writes refused
- evidence: read-in-code
- source: gateway/session_cron_commands.py:1
- distinctive: viewers can read the cron store but not write it

### hermes-chat.goal-and-loop — Set a standing goal or a recurring prompt for the session
- category: schedule
- user: chat user
- surface: chat-app
- trigger: `/goal <text>` or `/loop <interval> <prompt>`
- steps: 1. `/goal` persists a goal Hermes works on across turns [gateway/slash_commands_goals.py:34](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands_goals.py#L34) 2. `/loop` re-runs a prompt on an interval [gateway/slash_commands_goals.py:286](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands_goals.py#L286)
- result: repeated or standing work
- failure cases: not explored
- evidence: read-in-code (location)
- source: gateway/slash_commands_goals.py:34
- distinctive: goals and loops are session-scoped, not cron jobs

### hermes-chat.review-and-refine — Ask an independent subagent to review, or save lessons (/review, /refine)
- category: review
- user: chat user
- surface: chat-app
- trigger: `/review` or `/refine`
- steps: 1. `/review` spawns an independent subagent over the work just discussed 2. `/refine` reviews the conversation and saves lessons to memory or skills [hermes_cli/commands.py:157-159](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L157-L159); handlers [slash_commands_goals.py:175](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands_goals.py#L175), [233](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands_goals.py#L233)
- result: review text or saved lessons
- failure cases: not explored
- evidence: read-in-code (location)
- source: gateway/slash_commands_goals.py:233
- distinctive: a second-opinion subagent on demand from chat

### hermes-chat.plan-and-moa — Write a plan without executing, or run one prompt through a mixture of agents
- category: review
- user: chat user
- surface: chat-app
- trigger: `/plan <task>` or `/moa <prompt>`
- steps: 1. `/plan` writes a markdown plan under `.hermes/plans/` and runs nothing [hermes_cli/commands.py:165](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L165) 2. `/moa` runs the default Mixture-of-Agents preset then restores the model [hermes_cli/commands.py:167-168](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L167-L168)
- result: plan file or MoA answer
- failure cases: `/moa` is reject-while-busy
- evidence: read-in-code (registry)
- source: hermes_cli/commands.py:165
- distinctive: MoA is `reject` while busy, unlike most commands

### hermes-chat.model-and-reasoning-in-chat — Switch model, reasoning and fast mode from chat
- category: setup
- user: chat user
- surface: chat-app
- trigger: `/model`, `/reasoning`, `/fast`, `/personality`
- steps: 1. `/model` session-scoped, `--global` persists 2. `/reasoning` effort and display 3. `/fast` priority processing modes [hermes_cli/commands.py:182-219](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L182-L219); handler [slash_commands_model.py:607](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/slash_commands_model.py#L607)
- result: setting applied to session or globally
- failure cases: `/model` is reject-while-busy
- evidence: read-in-code (registry)
- source: gateway/slash_commands_model.py:607
- distinctive: the same handlers run for local CLI sessions ([gateway/session_setting_commands.py:1-8](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/session_setting_commands.py#L1-L8))

### hermes-chat.skills-tools-mcp-in-chat — Manage skills, tools and MCP servers from chat
- category: setup
- user: chat user
- surface: chat-app
- trigger: `/skills`, `/tools`, `/mcp`, `/reload`, `/reload-mcp`, `/reload-skills`
- steps: 1. Search, install, inspect skills 2. Enable or disable toolsets and tools 3. Reload MCP servers or skills list [hermes_cli/commands.py:239-293](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L239-L293)
- result: capability set changed
- failure cases: not explored
- evidence: read-in-code (registry)
- source: hermes_cli/commands.py:239
- distinctive: `/pet` (mascot) and `/bundles` (multi-skill aliases) are registry entries; their surfaces were not checked

### hermes-chat.kanban-in-chat — Kanban board from chat, with terminal-event notifications
- category: alerted
- user: chat user
- surface: chat-app
- trigger: `/kanban`, or a terminal task event
- steps: 1. `/kanban` tasks, links, comments [hermes_cli/commands.py:284](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L284) 2. Notifier claims terminal events per subscription and delivers them [gateway/kanban_watchers_notifier.py:1-6](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/gateway/kanban_watchers_notifier.py#L1-L6)
- result: task done alerts in chat
- failure cases: not explored
- evidence: read-in-code
- source: gateway/kanban_watchers_notifier.py:1
- distinctive: terminal events are claimed per subscription; duplicate-delivery behaviour was not tested

### hermes-chat.account-and-billing-in-chat — Nous account, usage and billing from chat
- category: setup
- user: chat user
- surface: chat-app
- trigger: `/login`, `/usage`, `/billing`, `/topup`
- steps: 1. Sign in with a Nous account 2. Show usage and rate limits, redeem a Codex reset 3. Balance, plan, top-up, upgrade [hermes_cli/commands.py:310-316](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L310-L316)
- result: account state shown or changed
- failure cases: not explored
- evidence: read-in-code (registry)
- source: hermes_cli/commands.py:312
- distinctive: billing top-up runs from chat

### hermes-chat.update-and-debug — Update Hermes and file a debug report from chat
- category: recover
- user: owner
- surface: chat-app
- trigger: `/update`, `/debug`, `/version`, `/restart`
- steps: 1. `/update` updates to latest [hermes_cli/commands.py:327](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L327) 2. `/debug` builds a report with no log text; `/debug upload` shares links [hermes_cli/commands.py:331](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L331)
- result: updated version or report
- failure cases: not explored
- evidence: read-in-code (registry)
- source: hermes_cli/commands.py:331
- distinctive: privacy notice is shown before upload

### hermes-chat.undo-retry-rewind — Undo, retry, rewind and compress the conversation from chat
- category: recover
- user: chat user
- surface: chat-app
- trigger: `/retry`, `/undo [N]`, `/rewind`, `/compress [here N]`, `/rollback`
- steps: 1. `/retry` resends the last message 2. `/undo` backs up N user turns and re-prompts 3. `/rewind` returns to an earlier prompt to edit and resend or fork 4. `/rollback` restores filesystem checkpoints keeping hand-edits [hermes_cli/commands.py:103-120](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L103-L120)
- result: conversation or files restored
- failure cases: restores keep hand-edits by default; `--all` overrides (registry text, [hermes_cli/commands.py:120](https://github.com/NousResearch/hermes-agent/blob/abbce79b180269ff5e683369772155d7f28d7a41/hermes_cli/commands.py#L120))
- evidence: read-in-code (registry)
- source: hermes_cli/commands.py:120
- distinctive: rollback preserves hand edits by default

### hermes-chat.dm-pairing-and-admin-policy-note — Admin vs user slash tiers (covered)
- category: setup
- user: n/a
- surface: chat-app
- trigger: n/a
- steps: 1. See hermes-chat.slash-access-tiers
- result: duplicate, kept for inventory
- failure cases: n/a
- evidence: read-in-code
- source: gateway/slash_access.py:1
- distinctive: nothing

## Inventory coverage
- Platform plugin directories (21) and built-in Platform enum -> hermes-chat.platform-plugin-setup, hermes-chat.platform-matrix
- Catalog-only platforms (Feishu, DingTalk, WeCom, Weixin, QQ, Yuanbao, Home Assistant, WeCom Callback) -> hermes-chat.platform-plugin-setup (named only; not read)
- DM pairing -> hermes-chat.dm-pairing
- Slash access tiers / /whoami -> hermes-chat.slash-access-tiers
- Mute -> hermes-chat.mute-chat
- Bot loop guard -> hermes-chat.bot-loop-guard
- /new, /clear, /reset -> hermes-chat.start-new-session
- /resume -> hermes-chat.resume-session
- /branch -> hermes-chat.branch-thread
- /handoff -> hermes-chat.handoff-to-chat
- /topic -> hermes-chat.topic-dm-threads
- Streaming reply -> hermes-chat.send-and-stream
- /busy -> hermes-chat.busy-mode-choose
- Interrupt default -> hermes-chat.interrupt-redirect
- /steer -> hermes-chat.steer-mid-turn
- /queue and FIFO batching -> hermes-chat.queue-follow-ups
- Queued edit/steer/send-next (viewer RPC) -> hermes-chat.edit-or-steer-queued
- /stop -> hermes-chat.stop-hard; Stop holds queue -> hermes-chat.stop-holds-queue
- /btw -> hermes-chat.btw-side-question
- /bg, /agents -> hermes-chat.background-run, hermes-chat.agents-status
- /pause -> hermes-chat.pause-global
- /restart, /platforms -> hermes-chat.restart-when-idle, hermes-chat.platform-reconnect-control
- /discard -> hermes-chat.discard-lost-turn
- Delivery ledger -> hermes-chat.delivery-survives-crash
- Exec approval card, /approve, /deny -> hermes-chat.exec-approval-card, hermes-chat.approve-deny-text
- /approvals, /yolo -> hermes-chat.approval-mode-yolo
- Clarify -> hermes-chat.clarify-question
- Telegram pickers, /model -> hermes-chat.model-picker-telegram
- Destructive slash confirm -> hermes-chat.destructive-slash-confirm
- Discord group sessions -> hermes-chat.discord-group-sessions
- Discord bot handoff -> hermes-chat.discord-bot-handoff
- Discord voice -> hermes-chat.discord-voice-channel
- Voice notes -> hermes-chat.voice-messages
- Telegram local Bot API, webhook mode, cold boot, albums -> hermes-chat.telegram-local-bot-api, hermes-chat.telegram-webhook-mode, hermes-chat.telegram-cold-boot-queue
- Completion and process notifications -> hermes-chat.completion-notifications
- Home channel and startup notices -> hermes-chat.home-channel-alerts
- /verbose, /footer, /timestamps, /statusbar -> hermes-chat.notification-levels
- Webhooks (GitHub, GitLab, Linear, Svix, generic) -> hermes-chat.webhook-event-to-agent
- Webhook deliver_only, cron_job, mirror_to_session -> hermes-chat.webhook-direct-and-cron
- Webhook subscriptions (CLI) -> hermes-chat.webhook-dynamic-subscriptions
- Webhook security -> hermes-chat.webhook-security
- API server OpenAI routes -> hermes-chat.api-openai-compatible
- API /v1/runs -> hermes-chat.api-durable-runs
- API /api/sessions -> hermes-chat.api-sessions
- API /api/jobs, /api/cron/fire -> hermes-chat.api-jobs
- API /api/platforms/{platform}/events -> hermes-chat.platform-event-callback
- Relay (experimental) -> hermes-chat.relay-connector
- Hosted rooms / Agents -> hermes-chat.handoff-hosted-rooms
- Private replies -> hermes-chat.private-reply
- Detached conversations -> hermes-chat.detached-conversation
- Cron delivery targets -> hermes-chat.cron-delivery-targets
- /cron, /suggestions, /blueprint -> hermes-chat.cron-in-chat
- /goal, /loop -> hermes-chat.goal-and-loop
- /review, /refine -> hermes-chat.review-and-refine
- /plan, /moa -> hermes-chat.plan-and-moa
- /model, /reasoning, /fast, /personality -> hermes-chat.model-and-reasoning-in-chat
- /skills, /tools, /mcp, /reload* -> hermes-chat.skills-tools-mcp-in-chat
- /kanban -> hermes-chat.kanban-in-chat
- /login, /usage, /billing -> hermes-chat.account-and-billing-in-chat
- /update, /debug, /version -> hermes-chat.update-and-debug
- /retry, /undo, /rewind, /compress, /rollback -> hermes-chat.undo-retry-rewind
- /help, /palette, /copy, /paste, /image, /profile, /sethome -> not separately journeyed (registry entries at hermes_cli/commands.py:173-325)
- /memory, /curator, /autoprune, /backup, /config, /mcp, /toolsets -> not journeyed (registry only)
- Discord slash command sync, Slack slash lane, Matrix E2EE, Teams meeting summaries, ntfy, Signal, WhatsApp, Email, SMS, IRC, Google Chat, LINE, Raft, SimpleX, Photon, BlueBubbles, Buzz, A2A, Microsoft Graph webhook -> listed in Not explored (adapter code paths not read beyond file names)

## Not explored
- Per-platform adapter internals for all but Telegram (partial) and Discord (partial): Slack (`plugins/platforms/slack/`), Matrix (`matrix/adapter_crypto.py`, `adapter_catch_up.py`), WhatsApp and WhatsApp Cloud, Signal, SMS, Email, Teams and Teams meetings, Google Chat, IRC, LINE, ntfy, Raft, SimpleX, Photon, BlueBubbles, Buzz, A2A, Microsoft Graph webhook. Only the directory names and docs tables were read.
- Out-of-tree plugins (Feishu, DingTalk, WeCom, WeCom Callback, Weixin, QQ, Yuanbao, Home Assistant): only the catalog entries were read, not their code.
- Gateway internals behind the chat surface: `run_turn*`, `session_worker*`, `session_authority`, `turn_lease`, and the owner-loop architecture. Not traced end to end.
- Hosted rooms internals, relay wire protocol and auth, Grok voice realtime bridge internals.
- Slash commands listed only by registry text (`hermes_cli/commands.py:88-336` has 91 lines matching `CommandDef(`): `/journey`, `/pet`, `/learn`, `/init`, `/browser`, `/plugins`, `/worktree`, `/backup`, `/prompt`, `/redraw`, `/palette`, `/whoami` handler, `/sethome` handler, `/copy`, `/paste`, `/image`, `/memory`, `/curator`, `/autoprune`, `/mcp`, `/toolsets`, `/tools`. Full CLI-only vs gateway-only split not computed.
- Notification delivery details: `run_notifications_restart.py`, `run_notifications_update.py`, `run_notifications_ledger.py`, `run_inbound_*.py` (media, transcription, MoA).
- Approval engine (`approval/gate.py`, `approval/context.py` beyond timeout, `approval/floors.py` beyond its header) and the scheduled-job approval cards (`approval/schedule_card.py`).
- Webhook route configuration (`webhook_filters.py`, `webhook_coalesce.py`, `webhook_batch.py`, `webhook_replay.py`), rate-limit numbers, and the webhook ingress path.
- API server internals: run admission and idempotency (`api_server_run_idempotency.py`), response store, room grants, authority runs.
- Tests were not used as evidence. No commands were run and no product code was executed.
- Docs in `zh-Hans` and the other language trees were not read.
- Discord and Telegram docs were read only at the sections listed; the remaining sections (setup steps, troubleshooting) were not read.
