# OpenClaw — chat channels and messaging
Source: https://github.com/openclaw/openclaw @ d881966a3 · Licence: MIT (`LICENSE`, `package.json`) · Surfaces: chat-app, cli, web (Control UI for approvals and pairing)

Paths are relative to the source root. `docs/...` pages are the product's own claims; `src/...` and `extensions/...` lines were read in code unless marked claimed-in-docs.

## Journeys

### openclaw-chat.dm-pairing-approve — Approve an unknown DM sender
- category: decide
- user: owner who wants a new person to DM the bot
- surface: chat-app | web | cli
- trigger: unknown sender DMs a bot whose `dmPolicy` is `pairing` (the default)
- steps: 1. Sender gets an 8-character code and is not processed. 2. Owner opens Settings → Channels → DM access requests (Control UI) or runs `openclaw pairing approve <channel> <CODE>`. 3. Optional `--notify` tells the requester; `--owner` also makes them first command owner.
- result: sender is admitted to DMs; approval does not grant group access or ownership by itself.
- failure cases: code expires after 1 hour; max 3 pending requests per channel account, then "try again later" and a `queue-full` warning; Dismiss is not a permanent block.
- evidence: read-in-code (constants) + claimed-in-docs (flow)
- source: docs/channels/pairing.md:17-84, :86-103; src/pairing/pairing-store-model.ts:7-11 (8 chars, 1 h TTL, cap 3); src/pairing/pairing-challenge.ts:36-37
- distinctive: approval is explicitly split from command ownership and from group access (pairing.md:49-50).

### openclaw-chat.dm-policy-modes — Choose a DM admission policy per channel
- category: setup
- user: owner configuring who may message the bot
- surface: chat-app | cli (config)
- trigger: set `channels.<channel>.dmPolicy`
- steps: 1. Pick `pairing` (default), `allowlist`, `open` (needs `"*"` in allowFrom), or `disabled`. 2. Fill `allowFrom` with stable sender IDs or `accessGroup:<name>`.
- result: inbound DMs admitted, challenged, or dropped per policy. Policy changes apply to new messages only.
- failure cases: `open` without `"*"` in effective allowFrom admits nobody new; `disabled` ignores DMs silently.
- evidence: claimed-in-docs
- source: docs/channels/pairing.md:22-51
- distinctive: "for a one-owner bot, prefer allowlist with your own ID over relying on an earlier pairing approval" (pairing.md:47-48).

### openclaw-chat.access-group-shared-senders — Share one sender set across channels
- category: setup
- user: owner with the same trusted people on Telegram, Discord, WhatsApp
- surface: cli (config)
- trigger: define `accessGroups.<name>` with `type: "message.senders"`
- steps: 1. Define members keyed by channel id plus `"*"`. 2. Reference as `accessGroup:<name>` in dmPolicy allowFrom or groupAllowFrom. 3. Run `openclaw doctor`.
- result: members are matched with each channel's normal allowFrom rules; no id translation between channels.
- failure cases: missing group name grants nothing; wrong key (member under wrong channel) silently fails to match.
- evidence: claimed-in-docs
- source: docs/channels/access-groups.md:14-39, :113-122, :178-181
- distinctive: groups "are allowlist aliases, not roles" and cannot create owners (access-groups.md:178).

### openclaw-chat.discord-channel-audience-group — Allow DM senders who can view a Discord channel
- category: setup
- user: Discord guild maintainers
- surface: chat-app
- trigger: `accessGroups.<name>.type = "discord.channelAudience"`
- steps: 1. Set guildId, channelId, optional membership (default `canViewChannel`). 2. Bot needs Server Members Intent.
- result: DM senders currently able to view that guild channel are admitted, checked live per sender.
- failure cases: `Missing Access`, unresolved member, or channel in another guild grants no access.
- evidence: claimed-in-docs
- source: docs/channels/access-groups.md:124-155
- distinctive: membership is dynamic, read from the chat platform's own permission model rather than a list OpenClaw maintains.

### openclaw-chat.owner-setup-wizard — Set the command owner without DM pairing
- category: setup
- user: admin installing a channel
- surface: cli | web
- trigger: `openclaw channels add` with no command owner yet
- steps: 1. Wizard offers "Set up my operator account" separately from chat access. 2. Enter personal user ID. 3. Optionally link to own profile when run from Control UI as admin.
- result: owner can run `/update`, restart Gateway, change config, approve commands. Ownership does not grant chat access.
- failure cases: CLI setup or shared Owner profile does not offer the profile link; "Skip for now" leaves ownership unchanged.
- evidence: claimed-in-docs
- source: docs/channels/pairing.md:105-121
- distinctive: owner is a separate authority axis from allowlisted senders (pairing.md:101-103).

### openclaw-chat.telegram-node-pair — Pair a phone to the Gateway from Telegram
- category: setup
- user: owner with a mobile OpenClaw app
- surface: chat-app | mobile
- trigger: `/pair` sent to the bot (needs `device-pair` plugin)
- steps: 1. Send `/pair`; bot replies with instructions and a setup code. 2. Scan `/pair qr` or paste the code in the app. 3. If `/pair pending` shows a request, review role and scopes, then approve.
- result: device paired as `role: node`; official iOS/Android apps auto-approve when metadata matches.
- failure cases: setup code expires after 10 minutes and works once; `/pair` requires `operator.admin` from a Gateway client; plaintext `ws://` only for loopback/private LAN.
- evidence: claimed-in-docs
- source: docs/channels/pairing.md:195-225
- distinctive: a chat message can mint a device-pairing secret when the sender is a verified command owner.

### openclaw-chat.node-device-approve-cli — Approve or reject a node device request
- category: decide
- user: admin
- surface: cli | web
- trigger: new `role: node` device connects
- steps: 1. `openclaw devices list`. 2. `openclaw devices approve <requestId>` or reject. 3. Or Control UI Settings → Devices → Connect a device (needs admin).
- result: node joins with approved role and scopes.
- failure cases: requests expire after 5 minutes; a retry with different role/scopes gets a new requestId; a paired device asking for broader scope keeps current access and creates a pending request.
- evidence: claimed-in-docs
- source: docs/channels/pairing.md:168-192, :247-260
- distinctive: a trusted-CIDR auto-approve exists but only for fresh node requests with no requested scopes (pairing.md:262-281).

### openclaw-chat.group-policy-and-allowlist — Decide which groups the bot may join
- category: setup
- user: owner of a bot in several groups
- surface: chat-app | cli
- trigger: group message arrives
- steps: 1. Check `groupPolicy` (`open`, `disabled`, `allowlist`). 2. Check group allowlist (`groups`, `groupAllowFrom`). 3. Apply mention gating.
- result: message is admitted, dropped, or stored as context only.
- failure cases: default is `allowlist`; if `channels.<provider>` is missing entirely, policy is `allowlist` even when defaults say otherwise; empty group allowlist blocks all groups.
- evidence: read-in-code (default) + claimed-in-docs (table)
- source: docs/channels/groups.md:14-32, :220-261; src/config/runtime-group-policy.ts:22
- distinctive: DM pairing approval never authorizes group senders (groups.md:261).

### openclaw-chat.group-mention-gating — Reply only when mentioned
- category: watch
- user: group member
- surface: chat-app
- trigger: group message
- steps: 1. Default `requireMention: true`. 2. Native mention, reply-to-bot, or a `mentionPatterns` regex triggers. 3. Unmentioned messages are kept as context up to `historyLimit`.
- result: agent replies only to addressed messages; skipped messages still enrich later context.
- failure cases: allowlisting a group does not disable mention gating; channels with neither patterns nor native mention support are not gated.
- evidence: claimed-in-docs
- source: docs/channels/groups.md:273-314
- distinctive: implicit mentions vary per channel (quote, reply, or thread-join), with per-channel off switches for only some (groups.md:306-314).

### openclaw-chat.bot-thread-mention-override — Require or relax mention inside bot-created threads
- category: watch
- user: group member in a thread the bot opened
- surface: chat-app
- trigger: thread created by the receiving bot
- steps: 1. Set `requireMentionInBotThreads` true or false per room. 2. Omitted keeps existing behaviour.
- result: follow-ups accepted without a mention (false) or demanded (true).
- failure cases: replies and quotes do not satisfy `true`; if the bot cannot verify it created the thread, normal rules apply.
- evidence: claimed-in-docs
- source: docs/channels/groups.md:34-40, :76
- distinctive: "Replying in someone else's thread does not make the bot its creator" (groups.md:76).

### openclaw-chat.visible-replies-mode — Post only via the message tool in groups
- category: decide
- user: owner of a group bot
- surface: chat-app
- trigger: group or ambient room reply
- steps: 1. Set `messages.groupChat.visibleReplies` to `automatic` (default) or `message_tool`. 2. Agent posts with `message(action=send)`.
- result: under `message_tool` final text stays private; slash commands always reply visibly.
- failure cases: if the message tool is unavailable under tool policy, OpenClaw falls back to automatic (doctor warns); `NO_REPLY` token silences a turn.
- evidence: claimed-in-docs
- source: docs/channels/groups.md:89-117
- distinctive: a silent-reply token and a per-group "message tool only" mode.

### openclaw-chat.ambient-room-events — Listen to a room without it speaking
- category: watch
- user: owner who wants an always-on room the agent summarises silently
- surface: chat-app
- trigger: unmentioned message in a room with `requireMention: false` and `unmentionedInbound: "room_event"`
- steps: 1. Set `messages.groupChat.unmentionedInbound: "room_event"` and `visibleReplies: "message_tool"`. 2. Disable mention gating for that room. 3. Add `message` to the agent's tools if the profile omits it.
- result: unmentioned chatter becomes quiet context; the room stays silent unless the agent calls the message tool. Typing indicators and status reactions off.
- failure cases: `requireMention: true` silently disables it; `tools.profile: "coding"` without `message` makes the agent listen but never speak; room events are dropped first when the queue is full.
- evidence: claimed-in-docs
- source: docs/channels/ambient-room-events.md:11, :33-59, :193-199
- distinctive: the agent updates memory and session state from chatter it is not allowed to answer aloud.

### openclaw-chat.context-visibility-filter — Filter quoted and thread context by sender
- category: other
- user: owner in a shared room
- surface: chat-app
- trigger: group reply context assembly
- steps: 1. Set `contextVisibility` to `all`, `allowlist`, or `allowlist_quote`.
- result: supplemental history, quote, and forwarded context come only from allowed senders.
- failure cases: allowlists still decide who can trigger; they do not filter context unless this key is set.
- evidence: claimed-in-docs
- source: docs/channels/groups.md:133-147
- distinctive: separates "who can trigger" from "whose text the model may read".

### openclaw-chat.group-per-sender-tool-limits — Restrict tools per room and per sender
- category: setup
- user: owner of a public group
- surface: chat-app (config)
- trigger: group message from a restricted sender
- steps: 1. Set group `tools` allow/deny. 2. Override with `toolsBySender` keyed `id:`, `e164:`, `username:`, `name:`, or `"*"`. 3. Most specific wins; entries are never merged.
- result: denied tools are refused when called (usually still visible to the model).
- failure cases: members can change `username:` and `name:` matches; use `id:` for grants.
- evidence: claimed-in-docs
- source: docs/channels/groups.md:358-400
- distinctive: a restricted requester can only spawn hidden helpers of the same agent with the same restricted tools.

### openclaw-chat.activation-command — Switch a group between mention and always
- category: setup
- user: group owner
- surface: chat-app
- trigger: standalone `/activation mention` or `/activation always`
- steps: 1. Owner sends the command in the group.
- result: stored mode overrides that group's `requireMention` on Google Chat, QQBot, Telegram, WhatsApp.
- failure cases: "owner" means `commands.ownerAllowFrom`, not channel allowFrom.
- evidence: read-in-code (command registration) + claimed-in-docs (scope)
- source: src/auto-reply/commands-registry.shared.ts:496-499; docs/channels/groups.md:423-425
- distinctive: a chat-typed override that beats the config value per group.

### openclaw-chat.queue-steer-default — Inject a new message into the running turn
- category: steer
- user: person messaging while the agent is working
- surface: chat-app | web
- trigger: ordinary message while a session has an active run (default mode `steer`)
- steps: 1. Message joins the active run. 2. Agent reads it between steps, after the current model response and any already-running tool.
- result: agent changes course without restarting; if the run cannot take it, the message waits and runs next.
- failure cases: not steerable for Codex review, manual compaction, images the runtime rejects, different permissions or workspace, or an earlier chat message still waiting (Control UI). Steering never stops a running tool.
- evidence: claimed-in-docs (default) + read-in-code (mode schema)
- source: docs/concepts/queue.md:18-23; docs/concepts/queue-steering.md:30-75; src/config/zod-schema.messages.ts:35-40
- distinctive: skipped tool calls are shown as "Skipped to process an incoming message" (queue-steering.md:47-49).

### openclaw-chat.queue-followup-collect-interrupt — Choose another queue mode per session
- category: steer
- user: power user
- surface: chat-app | web | cli
- trigger: `/queue followup|collect|interrupt|steer`
- steps: 1. Send `/queue <mode>` alone. 2. Optionally add `debounce:`, `cap:`, `drop:` options. 3. `/queue default` clears.
- result: `followup` runs each message as its own turn; `collect` merges compatible messages after debounce; `interrupt` aborts then runs newest.
- failure cases: Slack DMs default to followup (claimed-in-docs, not confirmed in code); Discord server channels always separate turns; collect keeps Discord and Telegram separate.
- evidence: claimed-in-docs
- source: docs/concepts/queue.md:20-39, :85-97, :34-39, :38-39
- distinctive: `/queue` options combine in one line (e.g. `/queue collect debounce:0.5s cap:25 drop:summarize`).

### openclaw-chat.followup-command — Queue one message as a new turn
- category: steer
- user: person who wants an unrelated request after current work
- surface: chat-app | web
- trigger: `/followup <message>`
- steps: 1. Send `/followup <text>`. 2. Get an ack or a refusal.
- result: runs as a new turn without changing mode; stays out of collect batches; does not answer a pending question.
- failure cases: refused when `drop: "new"` hits cap (reply says not queued); if the turn ahead is stuck, the sender gets a notice.
- evidence: read-in-code (command definition) + claimed-in-docs
- source: src/auto-reply/commands-registry.shared.ts:445-449; docs/concepts/queue.md:99-111
- distinctive: a follow-up keeps its queue place, so a later normal message can overtake it.

### openclaw-chat.steer-command-and-tell-alias — Explicit guidance to the active run
- category: steer
- user: person steering a long run
- surface: chat-app | web
- trigger: `/steer <msg>` or `/tell <msg>`
- steps: 1. Send the command with guidance text.
- result: message is delivered as steering to the active run.
- failure cases: `/steer` not supported in `openclaw chat` or `tui --local` (queue.md:140-141); in Discord server channels other people's `/steer` still works but normal messages from them become separate turns.
- evidence: read-in-code (aliases) + claimed-in-docs
- source: src/auto-reply/commands-registry.shared.ts:434-443; docs/concepts/queue.md:140-141; docs/concepts/queue-steering.md:112
- distinctive: `/tell` is an alias of `/steer`.

### openclaw-chat.queue-cap-and-drop — Bound the backlog when the agent is busy
- category: recover
- user: person in a busy session
- surface: chat-app | web
- trigger: queued messages exceed `messages.queue.cap` (default 20)
- steps: 1. Oldest queued messages run together under a summary header (`summarize`), or are discarded (`old`, agent sees a count notice), or the newest is rejected (`new`).
- result: backlog bounded; discarded messages are not replayed.
- failure cases: `old` loses message text; a restart before the notice turn loses the notice; room events are dropped first.
- evidence: claimed-in-docs
- source: docs/concepts/queue.md:60-83
- distinctive: the agent sees a "Dropped N queued messages" notice rather than silent loss under `old`.

### openclaw-chat.collaborative-steering — Let other people steer your turn
- category: steer
- user: people in a shared conversation
- surface: chat-app | web
- trigger: another participant sends a message during someone else's active turn
- steps: 1. Default `allowCollaborativeSteering: true` lets them steer under the original requester's permissions. 2. With false, their message queues as its own turn; with `collaborativeSteeringFallback: "reject"` it is refused.
- result: steered text runs with the starter's authority, not the steerer's.
- failure cases: Discord server channels always separate turns; a message from another bot queues separately; a same-person steer from another linked channel is allowed.
- evidence: read-in-code (default true) + claimed-in-docs (table)
- source: src/config/defaults.ts:133-146; docs/concepts/queue-steering.md:96-128; schema text src/config/schema.help.automation.ts:338
- distinctive: explicit warning that Bob steering Alice's turn can trigger actions Bob may not take (queue-steering.md:101-106).

### openclaw-chat.pending-question-answer — Answer the agent's question in chat
- category: decide
- user: person the agent asked
- surface: chat-app | web
- trigger: agent asks a question during a turn
- steps: 1. Next plain-text message is treated as the answer before any queue handling. 2. OpenClaw checks it against the asking run's permissions.
- result: answer delivered to the waiting run.
- failure cases: refused if permissions changed or the run ended; if save cannot be confirmed, OpenClaw says so and does not resend.
- evidence: claimed-in-docs
- source: docs/concepts/queue.md:113-120; docs/concepts/queue-steering.md:88-89, :147-148
- distinctive: another person cannot answer or cancel someone else's pending question (queue-steering.md:147-148).

### openclaw-chat.stop-and-cancel-queued — Stop a run and withdraw waiting messages
- category: steer
- user: any allowed sender
- surface: chat-app | web
- trigger: `/stop`, `chat.abort`, Control UI remove or Steer action
- steps: 1. `/stop` cancels queued turns you control and aborts active runs. 2. `chat.abort({sessionKey, runId})` withdraws one pending steer. 3. Removing a queued message in UI hides it for good.
- result: run ends; withdrawn message does not run later.
- failure cases: a cancel after delivery started may arrive too late and is reported as uncertain; plain-language "stop" is not a stop; a canceled message never ends the active turn.
- evidence: claimed-in-docs
- source: docs/concepts/queue.md:128-138; docs/concepts/queue-steering.md:160-169, :149
- distinctive: a cancelled steer gets a cancellation error if re-sent with the old ID, so resend needs a new ID.

### openclaw-chat.restart-resume — Continue after a Gateway restart
- category: recover
- user: person whose reply was mid-flight during a restart
- surface: chat-app | web
- trigger: Gateway restart or crash during a turn
- steps: 1. Interrupted turn gets one resume message. 2. Queued messages run in order if senders still have access. 3. Already-recorded messages are not run twice.
- result: work continues; Telegram tells the user "Restarting. I'll finish this reply when I'm back."
- failure cases: stopped, reset, deleted, dropped messages do not return; unrecoverable source gives `restart-unrecoverable`; a channel message failing before start is set aside only after 8 attempts and 24 h; Codex thread busy waits up to 10 min.
- evidence: claimed-in-docs
- source: docs/concepts/queue.md:145-172; docs/channels/telegram/messaging.md:379
- distinctive: input is saved before the Gateway acknowledges it, so a client disconnect does not lose the turn.

### openclaw-chat.stalled-turn-continuation — Recover a stalled turn automatically
- category: recover
- user: person waiting on a stuck agent
- surface: chat-app | web
- trigger: `session.stalled` (active work, no progress) or `session.stuck`
- steps: 1. OpenClaw stops the stalled turn. 2. Makes one attempt to continue from the transcript. 3. If it stalls again, the sender gets a "stopped making progress" notice.
- result: work resumes or the user is told to resend.
- failure cases: time-out notice says the request took too long; user is told to check for completed work before resending.
- evidence: claimed-in-docs (diagnostics states)
- source: docs/concepts/queue.md:200-225
- distinctive: a next queued message from the same route takes over the stalled work.

### openclaw-chat.exec-approval-buttons — Approve a command from a chat message
- category: decide
- user: approver in Discord, Slack or Telegram
- surface: chat-app
- trigger: agent asks to run a command under an approval policy
- steps: 1. Prompt shows buttons Allow Once, Allow Always, Deny (only those allowed for the policy). 2. Approver clicks; only approvers can use buttons. 3. Target is DM, channel, or both.
- result: decision recorded for that exec request.
- failure cases: at least one approver needed (falls back to `commands.ownerAllowFrom`); `target: "channel"` shows command text to everyone; approvals expire after 30 min; Allow Always removed when policy is `always`; Slack does not re-prompt on a lost response.
- evidence: read-in-code (decision set) + claimed-in-docs (channel config)
- source: src/infra/exec-approval-reply.ts:113-126; src/infra/exec-approvals-policy.ts:54-66; docs/channels/discord/messaging.md:285-306; docs/channels/slack/messaging.md:364-396
- distinctive: buttons send literal `/approve <id> <decision>` text, so the same flow works where buttons do not render (exec-approval-reply.ts:124).

### openclaw-chat.approve-command-text — Approve or deny by typed command
- category: decide
- user: approver in any chat or gateway client
- surface: chat-app | cli | web
- trigger: `/approve <id> allow-once|allow-always|deny`
- steps: 1. Type the command shown in the prompt. 2. Gateway client needs `operator.approvals`.
- result: decision applied.
- failure cases: unauthorized senders are silently ignored (logged only); channel senders need an admitted owner unless the channel has reviewer custody; a different Telegram bot's `/approve` is rejected.
- evidence: read-in-code
- source: src/auto-reply/reply/commands-approve.ts:113, :118, :195-221; src/infra/exec-approval-reply.ts:223
- distinctive: silent drop for unauthorized approval attempts (commands-approve.ts:209-212).

### openclaw-chat.owner-command-private-approval — Route owner-only approvals privately
- category: decide
- user: owner running `/diagnostics` or `/export-trajectory` in a group
- surface: chat-app
- trigger: owner-only group command needs approval
- steps: 1. Prompt and result go to owner's Discord DM, else first route in `commands.ownerAllowFrom`.
- result: group does not see the approval or result.
- failure cases: none documented.
- evidence: claimed-in-docs
- source: docs/channels/discord/messaging.md:302
- distinctive: approval routing follows owner identity across channels, not the room.

### openclaw-chat.progress-draft — One status message that edits as work proceeds
- category: watch
- user: person in Discord or Telegram (default) or another channel set to `progress`
- surface: chat-app
- trigger: agent starts a turn
- steps: 1. One message shows headline, plan steps, approval requests. 2. Edited to final answer when done.
- result: no stream of "still working" messages.
- failure cases: failed tool calls hidden in progress mode unless `progress.toolProgress` is set; `streaming.mode: "off"` suppresses drafts but not approvals or errors.
- evidence: claimed-in-docs
- source: docs/concepts/progress-drafts.md:1-20; docs/channels/telegram/messaging.md:49-69
- distinctive: a Stop button on the live Telegram message that does the same as `/stop` (telegram/messaging.md:57).

### openclaw-chat.verbose-tool-summaries — Show or hide tool activity in chat
- category: watch
- user: power user
- surface: chat-app
- trigger: `/verbose on|full|off`
- steps: 1. `on` sends tool summaries; `full` adds tool output; `off` hides.
- result: tool and progress lines appear or disappear for this session.
- failure cases: explicit `toolProgress: false` or `mode: "off"` overrides it.
- evidence: read-in-code (command) + claimed-in-docs
- source: src/auto-reply/commands-registry.shared.ts:544 (verbose); docs/channels/groups.md:114; docs/channels/telegram/messaging.md:69
- distinctive: verbosity is set by a chat command, per session.

### openclaw-chat.typing-indicator — Show the bot is working
- category: watch
- user: any chat participant
- surface: chat-app
- trigger: message queued
- steps: 1. Typing starts when queued, where the channel supports it.
- result: visible typing while queued or running.
- failure cases: off for ambient room events.
- evidence: claimed-in-docs
- source: docs/concepts/queue.md:15-16; docs/channels/ambient-room-events.md:59; docs/concepts/typing-indicators.md (headings only)
- distinctive: nothing.

### openclaw-chat.ack-reaction — Acknowledge a message with a reaction
- category: watch
- user: group member
- surface: chat-app
- trigger: message accepted for processing
- steps: 1. Reaction added per `messages.ackReactionScope`.
- result: visible acknowledgement without a reply.
- failure cases: `"all"` still acks in ambient rooms; `"off"` for silence.
- evidence: read-in-code (default) + claimed-in-docs
- source: src/config/defaults.ts:138-144 (default `group-mentions`); docs/channels/slack/messaging.md:18-30; docs/channels/ambient-room-events.md:59
- distinctive: none beyond scope setting.

### openclaw-chat.error-policy — Control whether provider errors reach the chat
- category: alerted
- user: owner
- surface: chat-app
- trigger: provider or delivery error
- steps: 1. Set `errorPolicy`: `always` (default), `once` (cooldown dedupe), or `silent`. 2. Override per account, group, or topic.
- result: error message sent, sent once per cooldown, or suppressed.
- failure cases: `silent` hides provider errors entirely; group default for generic copy via `messages.providerErrorDetails.group`.
- evidence: claimed-in-docs
- source: docs/channels/telegram/messaging.md:354-377; docs/channels/groups.md:113
- distinctive: per-group error suppression without touching the agent.

### openclaw-chat.chat-app-notifications — Get inbox alerts as DMs from the bot
- category: alerted
- user: owner
- surface: chat-app | web (settings)
- trigger: agent finished, question asked, approval requested, mention, owner alert
- steps: 1. Start the bot (or send it a message). 2. Link account via pairing approval, `link ABCD-EFGH` code in a bot DM, or admin link of numeric ID. 3. Turn the account on under Settings → Notifications → Chat apps.
- result: alert delivered as a DM with title linking back to Control UI; never to groups or topics.
- failure cases: a linked account stays off until switched on; refused notifications are not retried; Discord refuses with no shared server or DMs off; "Not delivered" reason is shown in settings.
- evidence: claimed-in-docs
- source: docs/channels/telegram/messaging.md:381-397; docs/channels/discord/sessions-and-events.md:327-345
- distinctive: a bot DM is the only notification surface, and the link proves the person started the bot.

### openclaw-chat.reaction-notifications — Tell the agent about emoji reactions
- category: alerted
- user: owner or group member reacting to bot messages
- surface: chat-app
- trigger: reaction on a message
- steps: 1. `reactionNotifications` `off`, `own` (default, bot's own messages), `all`. 2. Agent receives a system event line.
- result: agent sees "Telegram reaction added: 👍 by ..."
- failure cases: paid reactions ignored; forum reactions it cannot place are skipped.
- evidence: claimed-in-docs
- source: docs/channels/telegram/messaging.md:319-333
- distinctive: reactions are fed to the agent as system events, not as chat text.

### openclaw-chat.bot-loop-protection — Stop two bots from ping-ponging
- category: recover
- user: owner with multiple bots in one room
- surface: chat-app (config)
- trigger: a bot pair exchanges more than 20 messages in 60 s
- steps: 1. Pair is ignored for 60 s cooldown. 2. Override per room, account, or channel.
- result: rapid bot-to-bot replies suppressed; human messages unaffected.
- failure cases: `allowBots: false` disables bot messages entirely; Telegram drops are logged; bots posting only as a channel are not counted.
- evidence: claimed-in-docs
- source: docs/channels/bot-loop-protection.md:14-25, :109-123
- distinctive: budget counts both directions of a pair, not one bot's rate.

### openclaw-chat.agent-group-threads — Several agents answer one message in a thread
- category: other
- user: owner with multiple agents in a room
- surface: chat-app (config)
- trigger: inbound message routed to several agents
- steps: 1. Configure broadcast/agent group threads. 2. Agents take turns up to limits.
- result: bounded multi-agent exchange.
- failure cases: 4 rounds and 32 participant turns hard limits; does not replace bot loop protection.
- evidence: claimed-in-docs (limits only; page not read)
- source: docs/channels/bot-loop-protection.md:125-130; docs/channels/broadcast-groups.md (not read in full)
- distinctive: bounded round counter per inbound message.

### openclaw-chat.inbound-text-batching — Merge rapid messages into one turn
- category: start
- user: person sending several short messages or a long paste
- surface: chat-app
- trigger: rapid messages from same sender
- steps: 1. Ordinary text waits 300 ms after the last message. 2. Paste of 4,000+ chars waits up to 1.5 s. 3. Forwards 1 s, photo albums up to 20 s.
- result: one agent turn for the burst.
- failure cases: batch cap 12 messages and 50,000 chars; forwarded slash commands do not run; stop commands cancel waiting text.
- evidence: claimed-in-docs
- source: docs/channels/telegram/messaging.md:26-43
- distinctive: long pastes are detected by size to keep split parts together.

### openclaw-chat.telegram-join-intro — Introduce the bot when it joins a group
- category: setup
- user: group admin
- surface: chat-app
- trigger: bot added to an allowed group
- steps: 1. Bot posts one introduction. 2. Disable via `joinIntro: false`.
- result: one greeting per join.
- failure cases: none documented.
- evidence: claimed-in-docs
- source: docs/channels/telegram/messaging.md:20
- distinctive: none.

### openclaw-chat.telegram-config-by-chat — Config writes from chat events
- category: setup
- user: owner in Telegram
- surface: chat-app
- trigger: group gets a new chat ID or `/config set|unset`
- steps: 1. OpenClaw writes `channels.telegram.groups`. 2. `/config` edits when enabled.
- result: config updated from chat.
- failure cases: disable with `configWrites: false`.
- evidence: claimed-in-docs
- source: docs/channels/telegram/messaging.md:336-349
- distinctive: a chat message can change persistent config.

## Inventory coverage
- DM pairing (approve, dismiss, CLI, Control UI) -> openclaw-chat.dm-pairing-approve
- DM policy values -> openclaw-chat.dm-policy-modes
- Access groups (static and Discord audience) -> openclaw-chat.access-group-shared-senders, openclaw-chat.discord-channel-audience-group
- Owner setup wizard and command owner -> openclaw-chat.owner-setup-wizard
- Telegram /pair and setup codes -> openclaw-chat.telegram-node-pair
- Node device approval (CLI, Control UI, CIDR auto-approve) -> openclaw-chat.node-device-approve-cli
- Group policy, allowlists -> openclaw-chat.group-policy-and-allowlist
- Mention gating, implicit mentions, mentionPatterns -> openclaw-chat.group-mention-gating
- Bot-created thread override -> openclaw-chat.bot-thread-mention-override
- visibleReplies, NO_REPLY -> openclaw-chat.visible-replies-mode
- Ambient room events -> openclaw-chat.ambient-room-events
- contextVisibility -> openclaw-chat.context-visibility-filter
- Per-group and per-sender tool limits -> openclaw-chat.group-per-sender-tool-limits
- /activation -> openclaw-chat.activation-command
- Queue mode steer (default) -> openclaw-chat.queue-steer-default
- Queue modes followup, collect, interrupt, /queue -> openclaw-chat.queue-followup-collect-interrupt
- /followup -> openclaw-chat.followup-command
- /steer and /tell -> openclaw-chat.steer-command-and-tell-alias
- cap and drop policies -> openclaw-chat.queue-cap-and-drop
- Collaborative steering and fallback -> openclaw-chat.collaborative-steering
- Answering a pending question -> openclaw-chat.pending-question-answer
- /stop and cancel of queued work -> openclaw-chat.stop-and-cancel-queued
- Restart resume and durability -> openclaw-chat.restart-resume
- Stalled turn recovery -> openclaw-chat.stalled-turn-continuation
- Native approval buttons (Discord, Slack, Telegram) -> openclaw-chat.exec-approval-buttons
- /approve text command -> openclaw-chat.approve-command-text
- Owner-only private approvals -> openclaw-chat.owner-command-private-approval
- Progress drafts and Stop button -> openclaw-chat.progress-draft
- /verbose -> openclaw-chat.verbose-tool-summaries
- Typing indicator -> openclaw-chat.typing-indicator
- Ack reactions -> openclaw-chat.ack-reaction
- errorPolicy -> openclaw-chat.error-policy
- Chat-app inbox notifications (Telegram, Discord) -> openclaw-chat.chat-app-notifications
- Reaction notifications -> openclaw-chat.reaction-notifications
- Bot loop protection -> openclaw-chat.bot-loop-protection
- Agent group threads and limits -> openclaw-chat.agent-group-threads
- Inbound text batching -> openclaw-chat.inbound-text-batching
- Telegram join intro -> openclaw-chat.telegram-join-intro
- Telegram config writes from chat -> openclaw-chat.telegram-config-by-chat
- Presence -> not explored (see below)
- Slack linked requester identity -> not explored (see below)

## Not explored
- docs/concepts/presence.md and docs/channels/slack/access-control.md "Linked requester identity": only headings or unread.
- docs/concepts/typing-indicators.md: headings only; mode table not read.
- docs/concepts/progress-drafts.md beyond the first 30 lines; src/channels/progress-draft-*.ts not read.
- docs/channels/broadcast-groups.md (agent group threads) not read in full; the limits come from bot-loop-protection.md only.
- docs/channels/discord/access-control.md, docs/channels/telegram/access-control.md, WhatsApp, Signal, iMessage, Matrix, Teams, Google Chat channel pages not read.
- docs/channels/channel-routing.md, docs/channels/group-messages.md, docs/channels/troubleshooting.md: not read.
- Slack DM followup default: claimed in docs, not found in extensions/slack source.
- Default queue mode `steer` is confirmed by schema help text, not traced to a runtime default.
- Code paths not read: /pair and device-pair plugin, /stop and chat.abort handlers, the notification delivery code, the exec-approval gateway handler, and the group-join-intro code.
- Docs pages outside this area (gateway/restart-recovery, tools/exec-approvals, tools/steer, web/notifications) were referenced but not opened.
