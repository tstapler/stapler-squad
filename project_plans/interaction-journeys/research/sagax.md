# Sagax — whole product (chat, composer, approvals priority)
Source: https://github.com/pulsatrixtechnologies/sagax @ ebfe94d127296f4beb0fd015ce98e3a85c43af5e · Licence: Sagax Public License 1.0 (source available; Apache 2.0 for code that comes from upstream) — LICENSING.md · Surfaces: web, desktop, iOS/iPad (mobile), CLI, API, voice, chat-app (Reach me)

Sparse checkout used as given (apps/docs, server/routes, src/components, ios/Sources, docs/). Behaviour is described only; no code is copied. Evidence labels: `read-in-code` = source opened in the sparse checkout; `claimed-in-docs` = a doc in docs/ or README says it, not verified in code.

## Journeys

### sagax.send-into-running-turn — Send a message while the bot is working (queue, steer or send next)
- category: steer
- user: person typing to a bot that is mid-turn
- surface: web | desktop | mobile
- trigger: press send while a turn is running
- steps: 1. Composer label reads "Send into the running turn" when the engine can steer, otherwise "Queue message" (send-button label switches on busy + canSteer). 2. A queued chip appears above the field with its own Steer button. 3. A second Enter within a short window, with the field empty, steers the whole queue into the running turn. 4. Steer on a chip interrupts the running turn when needed ("Stop and send next", "Steer all").
- result: message is either steered into the live turn or sent as the next turn; queued chips can be edited back into the composer or deleted.
- failure cases: pictures cannot be steered ("will be sent as the next turn"); a room only steers its head and never interrupts; a room turn that ends first leaves the message queued with a reason line (capacity, restart, room turn, engine cannot steer).
- evidence: read-in-code
- source: src/components/Composer.tsx-parts/useComposerSend.ts:215-216; src/components/ComposerQueuedMessages.tsx:10, 33, 59; src/locales/en.json:3619-3648 (queued strings), 3653-3656 (send labels)
- distinctive: a second Enter within a timed window is a steer gesture, not a send; steering interrupts only when the user explicitly picks an interrupt-labelled action.

### sagax.stop-running-turn — Stop a running turn from the keyboard
- category: steer
- user: person who wants the bot to stop
- surface: web | desktop
- trigger: Escape in an empty composer while busy; or the activity line's Stop; or sending the word "stop"
- steps: 1. Press Escape with an empty composer while the bot works. 2. The turn is interrupted through the same path as Stop.
- result: running turn stops; "wait" in the composer stops it at once (features tour).
- failure cases: Escape with text in the box, or with recording on, does not stop the turn (it clears the reply target or stops dictation first).
- evidence: read-in-code
- source: src/components/Composer.tsx-parts/useComposerKeyDown.ts:155-175 (Escape order: reply target, suggestion, stop turn); docs/features.md ("wait" stops it right away)
- distinctive: Escape has a fixed priority chain (close picker, drop reply, hide suggestion, stop turn, stop dictation).

### sagax.composer-keyboard-map — Keyboard map of the composer
- category: steer
- user: keyboard-first person
- surface: web | desktop
- trigger: keys in the composer field
- steps: 1. Enter sends (the chosen send key; other Enter inserts a newline). 2. Enter in a numbered or bullet list continues the list. 3. ArrowUp in an empty composer edits the last message. 4. Tab in an empty composer sends the first follow-up choice shown under the latest reply. 5. Ctrl/Cmd+D starts or stops dictation. 6. Arrow keys and Enter/Tab pick slash commands and @mentions.
- result: as listed.
- failure cases: IME composition keys are ignored by the pickers; Tab with words in the box moves focus.
- evidence: read-in-code
- source: src/components/Composer.tsx-parts/useComposerKeyDown.ts:106, 118-151, 179, 188, 210-225
- distinctive: Tab accepts a bot-suggested follow-up reply when the box is empty.

### sagax.slash-commands — Built-in slash commands in the composer
- category: setup
- user: person who wants a special mode from the composer
- surface: web | desktop | mobile
- trigger: type "/" at the start of a message (built-ins only work at message start; skills work mid-message)
- steps: 1. Type "/" to open the command menu. 2. Pick /goal (solo or team subcommands), /learn, /setup, /swarm, /feedback or /loop (with stop/status subcommands). 3. Skills from the bot are listed too.
- result: each command routes into a server-side mode (goal run, learning, setup of a bot, one request shared among several bots, report to the team, recurring loop).
- failure cases: /setup and /swarm are hidden in rooms and for engines without agent tools; /goal status and /goal stop are sent as plain text in a 1:1; a goal subcommand can be greyed out with a reason.
- evidence: read-in-code
- source: src/components/Composer.tsx-parts/useComposerCommands.ts:186-250
- distinctive: /swarm shares one request among several bots; /feedback writes a team report from the chat itself (features.md says it drafts a GitHub issue and shows the text first).

### sagax.feedback-command — Send feedback from any chat with /feedback
- category: other
- user: person reporting a problem
- surface: web | desktop | mobile
- trigger: /feedback in any chat
- steps: 1. Server reads that chat (question, error, engine, model, version). 2. It writes a GitHub issue draft, redacting names, addresses, ticket numbers, paths and secrets. 3. The exact text, target repository and visibility are shown before send. 4. A similar open issue gets a comment instead.
- result: an issue or comment is filed after the user reads it.
- failure cases: redaction can miss items (docs say so); cancel publishes nothing.
- evidence: claimed-in-docs (code path: useComposerCommands.ts:228 opens the command)
- source: docs/features.md ("And more", Feedback with /feedback); src/components/Composer.tsx-parts/useComposerCommands.ts:228-233
- distinctive: the server reads the chat and drafts the report, with a preview step before anything is filed.

### sagax.approval-take-over-composer — Approval takes over the composer, one at a time
- category: decide
- user: person whose bot asks permission
- surface: web | desktop | mobile
- trigger: bot needs approval for a command, file change or tool call
- steps: 1. The prompt is disabled and a strip above it says what is asked. 2. The raw detail is printed in a monospace block that scrolls and is never truncated. 3. Buttons are ordered least-destructive last, so the primary action sits under the thumb. 4. With several waiting, an "n of N" counter steps through them.
- result: the decision is sent and the card folds into one line in the conversation.
- failure cases: card can be answered only from an allowed client; "Deny" can be "Not now" or "Cancel" for proposals and routine or profile requests.
- evidence: read-in-code
- source: src/components/PendingApproval.tsx:1-10 (header comment), 683-684 (allow/deny labels); docs/features.md ("The chat and its cards")
- distinctive: an approval replaces the send row; it is not a transcript item waiting to be noticed (the file's own header says so).

### sagax.approval-answer-choices — Allow once, Always allow, Deny, and Allow all read-only
- category: decide
- user: person answering a card
- surface: web | desktop | mobile
- trigger: a card is shown
- steps: 1. Allow once. 2. Always allow, which saves a rule before the answer is sent. 3. Deny. 4. "Allow all read-only (N)" on a dock when several waiting asks only read data.
- result: allow once answers one request; always allow saves a bot rule; the read-only batch answers only the requests that read data.
- failure cases: "Always allow" on a card that has an owner rule keeps that rule; a card whose target is a credential file keeps its card even on the person's own computer.
- evidence: read-in-code
- source: src/components/PendingApproval.tsx:435, 683, 788, 804; src/locales/en.json:422-440 (labels incl. "Always allow this command" for exact command in cwd, "Always allow this session" until the session ends); ios/Sources/CompanionCore/CardActions.swift:98, 281-316, 371; docs/approval-levels.md (credential file rule)
- distinctive: "Always allow" offers three scopes: this bot's exact command in one folder, this session, or the whole bot rule.

### sagax.approval-levels — Choose the approval level for the bot (Ask, Auto-accept edits, Approve for me, Full access, Custom)
- category: setup
- user: bot owner choosing how much the bot may do without asking
- surface: web | desktop | mobile
- trigger: composer approval icon (left of the field) or bot settings
- steps: 1. Pick Ask for approval, Auto-accept edits, Approve for me, Full access, or Custom (desktop app only). 2. Each option is shown only where the engine supports it (e.g. Auto-accept on Claude/Grok/Antigravity; Approve for me on Codex, Claude, Cursor, Grok). 3. Simple mode shows two choices: "Ask me first" and "Decide for me".
- result: the level belongs to the bot and applies to its next turn on every thread; a conversation never keeps its own level.
- failure cases: Full access applies at once with no confirmation dialog; an engine that cannot run Full access cannot be set to it; a level cannot change while the bot works; Custom is hidden outside the packaged desktop app.
- evidence: read-in-code (mode list) + claimed-in-docs (policy text)
- source: src/components/ApprovalModeSelector.tsx:27-32 (five modes), 55-75 (per-engine filtering); docs/approval-levels.md (full policy, org defaults)
- distinctive: the level is per bot, not per conversation, and Full access is one click with no second step (per docs).

### sagax.approval-auto-verdict — Auto-approval decides before a card is shown
- category: decide
- user: person who does not see every card (background of approval modes)
- surface: web | desktop | mobile | api
- trigger: a tool request reaches the server
- steps: 1. The server evaluates a set of named sources (the type lists about 30: custom-rule deny/ask/allow, allow-rule, command-allowlist, tool-allowlist, connector-read, full-access, outbound-guard, native-approval, and others). 2. The first match returns approve, deny or ask with its source name. The exact evaluation order was not traced end to end (INFERRED from line order only). 3. If none match, the card is shown.
- result: a verdict and a recorded source that the journal shows.
- failure cases: explicit approval blocks and outbound-guard holds still require a person; "no-grant" falls through to a card.
- evidence: read-in-code
- source: server/approvals/auto-approve.ts:188-262 (source type), 270 (autoVerdict), 459-481 (custom-rule branches), 550-581 (full-access, outbound-guard, native-approval)
- distinctive: every decision names the source that decided it, and that name is shown in the journal.

### sagax.approval-rules — Standing rules: allow, ask, or refuse
- category: decide
- user: person writing a rule for their bot
- surface: web | desktop | mobile
- trigger: "Always allow" on a card, or the rule editor
- steps: 1. Create a rule with Allow automatically, Ask every time or Deny. 2. Rules are listed and can be previewed or replayed on the last 7 days ("Test" in the journal). 3. An organization can require an approval each time, which pauses "Allow automatically" rules.
- result: matching requests follow the rule without a card; the test shows which past actions it would have changed.
- failure cases: a rule from an organization that requires approval each time is paused; rule test covers only the last 7 days.
- evidence: read-in-code
- source: server/routes/approvals-inbox.ts:23 (journal/test), 248-257 (rule test); ios/Sources/CompanionCore/CustomRuleEditor.swift:13, 212; server/approvals/auto-approve.ts:459-460
- distinctive: rules can be tested against recent history before they are saved.

### sagax.approvals-inbox — Approvals inbox across all bots, with keyboard triage
- category: review
- user: person with several bots
- surface: web | desktop | mobile
- trigger: open Approvals / Inbox tray
- steps: 1. Pending items across bots are listed (waiting on you, per bot with ?botId). 2. Y allows, N denies, S skips, J/K or arrows move, Enter opens. 3. Bulk allow or deny is posted with a list of request IDs. 4. History and the Journal (last 7 or 30 days) show every action with the decider.
- result: decisions applied per item; journal records what decided each action.
- failure cases: keys do not answer while typing; a held key does not answer the request that moved up.
- evidence: read-in-code
- source: server/routes/approvals-inbox.ts:1-23 (endpoints), 206-260; src/components/approvals/inbox-keys.ts:9-12, 33-40; src/components/approvals/ApprovalsJournal.tsx; src/components/approvals/InboxTray.tsx
- distinctive: single-letter answer keys (Y/N/S) in the tray, with a press-once rule for answers.

### sagax.action-journal — Journal of automatic and manual decisions
- category: review
- user: person auditing what the bots did
- surface: web | desktop | mobile
- trigger: Approvals > Journal
- steps: 1. Open the Journal. 2. Choose 7 or 30 days. 3. Each row names the decider (a rule, the default, full access, a person).
- result: per-action audit list.
- failure cases: covers only the person's own bots.
- evidence: read-in-code
- source: server/routes/approvals-inbox.ts:9-11; ios/Sources/CompanionCore/ActionJournal.swift:530-536 (decider labels: "Always allow: …", "Allowed by default")
- distinctive: the decider label names the exact rule that approved the action.

### sagax.approval-held-signals — Signals held for you until you read them
- category: alerted
- user: person who is not in the app
- surface: web | mobile
- trigger: the signal gate holds something for a person
- steps: 1. Held items appear in a "held" group. 2. Marking read (POST held/read) clears them so Today and the brief do not repeat them.
- result: held items are read once.
- failure cases: none listed in code header.
- evidence: read-in-code (endpoint) + claimed-in-docs (gate policy)
- source: server/routes/approvals-inbox.ts:19-21; src/components/approvals/HeldSignalsGroup.tsx
- distinctive: a read receipt that also suppresses the next brief.

### sagax.reach-me-answer-by-text — Answer approvals outside the app (Reach me)
- category: alerted
- user: person away from the app
- surface: chat-app
- trigger: a card that can be answered outside the app
- steps: 1. The bot sends the card to a channel: phone notification, text (SMS line), Microsoft Teams chat, Teams channel (one way), Telegram or WhatsApp (own bot or number). 2. The card carries a short code, e.g. "KM3X". 3. Reply "KM3X yes" to allow, "KM3X no" to deny, or "KM3X <answer>" for a question. 4. A reply without the code, from another number or chat, answers nothing.
- result: the card is settled from that channel.
- failure cases: a card that needs the security key can only be denied from outside; a confidential thread never shows content outside the app; Teams replies must come within 40 minutes.
- evidence: claimed-in-docs
- source: docs/reach-me.md (Channels table, code rule)
- distinctive: the approval reply is a typed short code plus a yes/no word, not a link.

### sagax.decision-model-who-answers — Decision model picks which bot answers in a room
- category: decide
- user: person in a group room
- surface: web | desktop
- trigger: a room whose responder is set to Auto (Jev) and a message with no @mention
- steps: 1. A small fast model is asked who should answer, given the bots and recent lines. 2. A single bot at 60% or more answers alone; "several members" at 60% or more lets all answer. 3. Less sure goes to the room's fallback lead. 4. The reply shows "Picked by Jev · 94%".
- result: one or several bots answer; the choice is labelled.
- failure cases: @mentions, @everyone and team goals never ask the model; the answer is waited for only up to 1.5 s; the job for ordinary bot requests is off by default.
- evidence: claimed-in-docs
- source: docs/decision-model.md ("Who answers in rooms", "What kind of request a bot on Auto received")
- distinctive: a fixed-cost classifier chooses the speaker and the reply shows its confidence.

### sagax.voice-call — Call a bot and talk
- category: start
- user: person who wants to talk
- surface: voice | mobile | desktop
- trigger: call button in a chat, or a phone call to the bot's line
- steps: 1. Start a call; the bot keeps its tools, memory and approvals. 2. Each sentence is written into the thread as a normal message. 3. Choose who speaks and who listens in Settings > Bot > Voice. 4. Live calls use a key set on the Live calls page.
- result: a conversation in the thread and a call record.
- failure cases: approvals still appear as cards during a call; a text to the phone line becomes a turn.
- evidence: claimed-in-docs (voice component files exist: src/components/CallView.tsx, CallConversationCopy.tsx)
- source: docs/features.md ("Voice and phone calls"); docs/voice-mode-xai.md (call is a realtime session); src/components/CallView.tsx
- distinctive: the call transcript lands in the same thread and the bot keeps its approvals.

### sagax.chat-single-running-conversation — One running conversation per bot, New topic to reset
- category: start
- user: person chatting with a bot
- surface: web | desktop | mobile
- trigger: open a bot's chat
- steps: 1. The bot has a single conversation. 2. "New topic" starts fresh context and keeps earlier topics one scroll up. 3. Drag a bot, group or thread onto the conversation to open it beside the main chat.
- result: side-by-side conversations; earlier topics are kept.
- failure cases: none in docs.
- evidence: claimed-in-docs (side-chat logic exists: src/components/ChatView.tsx-parts/sideChat.ts)
- source: docs/features.md ("The chat and its cards"); src/components/ChatView.tsx-parts/sideChat.ts
- distinctive: a second conversation is opened by dragging it onto the chat.

### sagax.working-line-and-activity — Working line and turn presence while the bot works
- category: watch
- user: person waiting for an answer
- surface: web | desktop | mobile
- trigger: bot starts a turn
- steps: 1. A working line shows what the bot is doing. 2. Activity rows show tool use and timing; a presence dock shows the turn's state. 3. The reply streams in.
- result: live progress.
- failure cases: none listed.
- evidence: read-in-code (components exist) + claimed-in-docs (working line)
- source: src/components/WorkingIndicator.tsx, TurnPresence.tsx, ToolActivity.tsx, TurnTimingLine.tsx; docs/features.md
- distinctive: the mascot animates through working, waiting and sleeping states.

### sagax.message-find — Find in conversation (⌘F)
- category: watch
- user: person searching a long chat
- surface: web | desktop
- trigger: ⌘F or the find button
- steps: 1. Type in the find bar. 2. Step through results with next and previous; position shown as "N of M".
- result: results highlighted.
- failure cases: "That message is unavailable" for a result that cannot be shown; "Search failed".
- evidence: read-in-code
- source: src/locales/en.json:2599-2609; src/components/ChatFindBar.tsx
- distinctive: none.

### sagax.message-edit-regenerate-retry — Edit, regenerate and retry a message
- category: steer
- user: person who wants a different answer
- surface: web | desktop | mobile
- trigger: message action menu, or ArrowUp in an empty composer
- steps: 1. Edit message rewrites the user's message (compact and edit routes). 2. Regenerate response asks for the reply again. 3. Retry reruns a failed turn. 4. History of bot versions can be rolled back (bots/:id/history/rollback).
- result: a new turn from the edited point.
- failure cases: a reply cut by the provider shows a reason (length or content filter).
- evidence: read-in-code
- source: src/locales/en.json:2551, 2729, 2737, 2567-2569; server/routes/bots-messages-edit.ts:121-125; docs/features.md
- distinctive: a reply cut by length or content filter explains why and offers a continuation request.

### sagax.message-reply-pin-react — Reply, pin, react and see who has read a message
- category: watch
- user: person in a group or solo chat
- surface: web | desktop | mobile
- trigger: message action menu
- steps: 1. Reply quotes a message; "Jump to original" scrolls back. 2. Pin message puts it at the top of the thread. 3. Reactions and "Seen by" appear under messages.
- result: pinned banner, reaction chips, seen list.
- failure cases: pins are per thread.
- evidence: read-in-code (labels) + claimed-in-docs (reactions doc)
- source: src/locales/en.json:2717-2736, 2777-2779; docs/messages-reactions.md ("Seen by", "Reactions", "Bot reactions"); src/components/ChatView.tsx-parts/PinnedBanner.tsx
- distinctive: bots can react to messages as well as people.

### sagax.message-share-export — Share or export a conversation, reply or bot
- category: review
- user: person sharing a result
- surface: web | desktop
- trigger: Share and export menu
- steps: 1. Copy as Markdown. 2. Download as .md. 3. Download this reply. 4. Export the bot as a .zip.
- result: a file or clipboard copy.
- failure cases: copy failure falls back to download.
- evidence: read-in-code
- source: src/locales/en.json:2593-2598, 10141-10146
- distinctive: the export includes the whole bot as a zip, not only the chat.

### sagax.context-meter — Context and plan-limit meter in the composer
- category: watch
- user: person running a long conversation
- surface: web | desktop
- trigger: composer meter
- steps: 1. Meter shows context used and window size. 2. Details list the free space, MCP servers used by the last turn and when it was compacted. 3. Auto-compact threshold is shown. 4. Plan usage limits are read across accounts, with "N of M accounts available" and a 5-hour or weekly view.
- result: the person knows when a conversation is near full and can compact it.
- failure cases: "Context not measured" when the engine does not report size; plan limits "could not be read".
- evidence: read-in-code
- source: src/locales/en.json:10350-10382 (composer.meter.*); server/routes/bots-messages-edit.ts:121 (compact route, /api/bots/:id/compact)
- distinctive: plan limits are summed across the user's accounts, not just the current one.

### sagax.dictation-and-voice-note — Dictate a message or send a voice note
- category: start
- user: person who types slowly or is driving
- surface: web | desktop | mobile
- trigger: Ctrl/⌘D or the mic button
- steps: 1. Start dictation; Esc or the stop button ends it. 2. Dictated text goes into the field. 3. A voice note is sent as a message with a preview.
- result: text or voice message in the composer.
- failure cases: on macOS, Dictation must be on in System Settings; dictation is macOS-only for the Apple engine in the browser build.
- evidence: read-in-code
- source: src/locales/en.json:3560-3570; src/components/Composer.tsx-parts/useComposerVoice.tsx; src/components/Composer.tsx-parts/useComposerKeyDown.ts:106, 229
- distinctive: the same key that starts dictation stops it.

### sagax.composer-attachments-and-plus — Attach files and pictures, plus the + actions menu
- category: start
- user: person sending a file
- surface: web | desktop | mobile
- trigger: + button or drag and drop
- steps: 1. Attach a file (drop, paste or menu). 2. Attachments appear as chips above the field. 3. Plus menu groups composer actions.
- result: file in the message.
- failure cases: attachment limits enforced by the server (upload routes).
- evidence: read-in-code
- source: src/components/ComposerAttachments.tsx; src/components/Composer.tsx-parts/ComposerPlusCluster.tsx; src/locales/en.json:3529, 10350
- distinctive: none.

### sagax.group-mention-and-goal — Groups: @mention bots, /goal for a team
- category: steer
- user: person in a group with several bots
- surface: web | desktop | mobile
- trigger: @ in a group, or /goal
- steps: 1. @Bot brings a bot in; "stop @Bot" halts it. 2. A team goal runs the bots toward it in the group conversation. 3. Subcommands of /goal manage it in groups.
- result: bots reply in the room; goal runs are tracked.
- failure cases: a room only steers its head; a bot's room turn runs one at a time.
- evidence: read-in-code
- source: src/components/Composer.tsx-parts/useComposerCommands.ts:186-205, 294-303 (mention candidates); src/locales/en.json:3619-3623; docs/features.md ("Groups and team rooms")
- distinctive: a room's queue steers only its head and never interrupts.

### sagax.routine-create-and-schedule — Routines: run on a schedule, on a webhook, on an email, on a GitHub event, or on a file or command change
- category: schedule
- user: person automating a bot
- surface: web | desktop | mobile
- trigger: routine modal or propose_routine
- steps: 1. Pick a schedule (weekdays, every few minutes, cron, fixed time). 2. Pick a trigger (webhook with bearer token, email, GitHub issue or review, file or command watch). 3. Sort into folders. 4. A routine that fails several times pauses itself.
- result: runs land under Runs with their result in the chat.
- failure cases: a second failure fails the run; a webhook source that fails authentication 10 times a minute gets 429; a paused routine stays paused until enabled.
- evidence: claimed-in-docs (schedule and folder doc) + read-in-code for watch sources (routine-schedules.md cites server files; not opened)
- source: docs/features.md ("Routines and their runs"); docs/routine-schedules.md:92, 105, 171; docs/routine-folders.md
- distinctive: a fixed-time reminder runs with no model turn.

### sagax.routine-only-when-changed — Run a routine only when a watched file, command or tool changes
- category: schedule
- user: person who wants quiet automation
- surface: web | desktop
- trigger: a due time on a routine with a watch
- steps: 1. On each due time, Sagax reads the watch without a model turn. 2. If nothing changed the run is recorded as "nothing to report" with no message. 3. A changed watch starts the run. 4. Check now reads the watch once.
- result: no message on quiet runs.
- failure cases: a watched path cannot leave the bot's folder; a tool watch accepts only read tools.
- evidence: claimed-in-docs (watch mechanism)
- source: docs/routine-schedules.md:205-240
- distinctive: a routine can check a folder, a shell command or a read-only tool for changes before a model is run.

### sagax.order-follow-up — Shopping order follow-ups by routine
- category: schedule
- user: person who bought something
- surface: web | mobile
- trigger: a purchase recorded by a bot
- steps: 1. A routine checks the tracking page or shop email at its due time. 2. The bot updates the next due time. 3. Stops when delivered or 30 days after.
- result: the bot reports tracking in the purchase's conversation.
- failure cases: nothing is charged until the person allows a purchase.
- evidence: read-in-code (header comment)
- source: server/order-follow-ups.ts:1-10; docs/features.md ("Vault, shopping and cards")
- distinctive: a shopping follow-up is a routine that revisits the order automatically.

### sagax.proactive-watches — Proactive bots and Pulsatrix watches
- category: alerted
- user: person who wants a bot to notice things without being asked
- surface: web | mobile
- trigger: events addressed to a bot, or ambient checks on the person's behalf
- steps: 1. Addressed events (email, calendar, failed run, mention, webhook, text) reach one bot. 2. Ambient watches look for things on the person's behalf. 3. Escalation ladder and attention policy decide whether to interrupt. 4. The bot asks and proposes one domain at a time; "always" answers are remembered.
- result: a card or message to the person, or a silent note.
- failure cases: usefulness metrics are recorded; no outcome if the policy holds the signal.
- evidence: claimed-in-docs
- source: docs/proactive.md (two families, escalation ladder, always answers, metrics)
- distinctive: an attention ladder with per-person "always" answers.

### sagax.pages-publish-and-comment — Pages: a bot proposes a page; publish, share and comment
- category: review
- user: person reading a bot's page
- surface: web | desktop | mobile
- trigger: bot proposes a page in the conversation
- steps: 1. Publish or decline the proposed page. 2. Open it in the page reader; Options includes Share. 3. Public link optional (org may disallow). 4. Readers comment in the page; the bot reads and answers comments.
- result: published page with comments.
- failure cases: public links are disallowed when an organization says so.
- evidence: claimed-in-docs (features) + read-in-code (PageViewer.tsx, PageShare.tsx, PageOptions.tsx exist; comment flow not opened)
- source: docs/features.md ("Pages and the Library"); src/components/PageViewer.tsx; src/components/PageShare.tsx
- distinctive: the bot answers comments left on its own page.

### sagax.library-and-memory — Library files and memory recall
- category: review
- user: person looking for something a bot kept
- surface: web | desktop | mobile
- trigger: Library tab or Memory page
- steps: 1. Files, images, archives and pages per bot, sorted by date with earlier versions. 2. Memory page opens on known records with counts and sources. 3. Recall by meaning, not only words.
- result: found item or note.
- failure cases: none listed.
- evidence: claimed-in-docs (memory.md); read-in-code for Library (src/components/LibraryView.tsx)
- source: docs/features.md ("Pages and the Library", "Skills and memory"); docs/memory.md; src/components/LibraryView.tsx
- distinctive: recall by meaning over notes, with a quality view.

### sagax.skills-self-revise — Skills the bot loads and revises itself
- category: setup
- user: bot owner
- surface: web | desktop
- trigger: task calls for a skill, or the bot proposes a change
- steps: 1. Skills load when the task needs them. 2. Skill changes come as a proposal with one-click accept. 3. Skills appear in the slash menu.
- result: updated skill.
- failure cases: skill authoring is an approval-gated action unless Full access.
- evidence: claimed-in-docs + read-in-code (skill approval in server/approvals/approval-level-prompt.ts not opened)
- source: docs/features.md ("Skills and memory"); docs/approval-levels.md (enabled skill authoring)
- distinctive: skills revise themselves and propose the change.

### sagax.models-and-effort — Pick a model mode (Auto, Fast, Expert, Heavy, Custom) and effort
- category: setup
- user: person choosing the engine
- surface: web | desktop | mobile
- trigger: model menu in the chat bar
- steps: 1. Choose Auto, Fast, Expert or Heavy. 2. Custom: a bot's own model or a provider's model. 3. Effort sets how hard it thinks. 4. Manage models page sets the model of every bot in one table.
- result: next turn uses the chosen model.
- failure cases: team-wide "Set for all bots" skips bots that are busy or do not offer the level and reports why.
- evidence: claimed-in-docs (docs/model-modes.md); read-in-code for the team change (docs/approval-levels.md)
- source: docs/features.md ("Models, providers and Connections"); docs/approval-levels.md (team sidebar menu)
- distinctive: a team-wide change to model or approval level reports every bot it skipped and why.

### sagax.connections-mcp-and-engines — Connect providers, MCP servers, plugins and skills
- category: setup
- user: admin or person
- surface: web | desktop
- trigger: Settings > Account / Connections
- steps: 1. Sign in to an engine account from the app. 2. Add MCP servers, plugins or skills for everyone or one bot. 3. Sagax exposes its own MCP server so other clients can send work.
- result: tools available to bots.
- failure cases: a personal stdio server is reachable only inside a turn.
- evidence: claimed-in-docs
- source: docs/features.md ("Models, providers and Connections"); docs/mcp-server.md; docs/custom-mcp-servers.md
- distinctive: Sagax is itself an MCP server other clients can dispatch work to.

### sagax.local-models — Run models on your own computer
- category: setup
- user: privacy-minded person
- surface: desktop | web
- trigger: Settings > Models
- steps: 1. Start a local model server. 2. Choose it as a bot's engine.
- result: bots answer from the local model.
- failure cases: engines that cannot run a local model are not offered it; organization servers have their own rules.
- evidence: claimed-in-docs
- source: docs/local-models.md ("Which engines run a local model")
- distinctive: none.

### sagax.computer-and-browser — The bot's computer: isolated Linux desktop, your computer, or a server environment
- category: start
- user: person watching or taking over a bot's desktop
- surface: web | desktop
- trigger: bot uses computer or browser
- steps: 1. Local VM, computer use on your own machine, or a server environment. 2. Watch the screen live and take control at any time. 3. Settings > Bot > Bots' computer sets where, the disk saver and the built-in browser.
- result: bot acts on the screen; idle desktops stop.
- failure cases: Full access does not bypass OS privacy controls, MFA or CAPTCHA.
- evidence: claimed-in-docs
- source: docs/features.md ("The computer and unattended access"); docs/computer-use-integration.md; docs/approval-levels.md (Full access limits)
- distinctive: the person can take control of the bot's screen at any moment.

### sagax.remote-support-session — Remote support session on a Windows computer (Tailcat tunnel)
- category: recover
- user: technician supporting an end user
- surface: web | desktop
- trigger: a connected remote session appears in the bot panel or chat
- steps: 1. Session shows in Sessions à distance with the computer, user, support code and end time. 2. Open a shell, send or download a file (8 MB limit), or take control. 3. Taking control opens a control window; an always-on-top notice tells the end user control is in progress. 4. Each control action is audited; closing lifts every held key.
- result: technician can view, shell, transfer and control; the end user sees a notice.
- failure cases: Windows only for control; macOS and Linux stay view-only; "computer does not answer" retries every 30 s; a server with no desktop shows shell only.
- evidence: claimed-in-docs (detailed) + read-in-code (server/remote-support directory present, not opened)
- source: docs/remote-sessions.md; server/remote-support/ (directory)
- distinctive: a technician control window with an end-user notice and per-action audit log.

### sagax.remote-desktop-from-phone-and-desktop — Pair a phone or another computer, unattended remote access
- category: setup
- user: person with several devices
- surface: mobile | desktop | web
- trigger: pairing or device settings
- steps: 1. Pair a device over secure HTTPS or Tailscale. 2. Each device gets bot access set separately (My devices). 3. A VPS desktop can be controlled remotely.
- result: device paired; bots reach it per its settings.
- failure cases: secure credential entry is used for pairing.
- evidence: claimed-in-docs
- source: docs/desktop-companion.md ("Pair over secure HTTPS", "Pair over Tailscale"); docs/ios-companion.md; docs/features.md ("My devices")
- distinctive: bot access is set per device.

### sagax.ios-approvals-and-car — iPhone/iPad: answer approvals, Siri and CarPlay
- category: decide
- user: person on iPhone or iPad, or driving
- surface: mobile
- trigger: notification or the app
- steps: 1. Follow work, answer approvals and call bots from the phone. 2. Notifications carry the bot's mascot. 3. The car view offers a To answer tab; Siri and CallKit entry needs a build flag for CarPlay.
- result: approval answered from phone or car.
- failure cases: CarPlay needs an entitlement (build flag); some car items are not done.
- evidence: read-in-code (iOS) + claimed-in-docs (CarPlay status)
- source: ios/Sources/CompanionCore/CarScreen.swift, CarAssist.swift; docs/ios-carplay.md; docs/features.md ("iPhone and iPad")
- distinctive: the same approval cards and composer modes exist on the phone.

### sagax.ios-composer-modes — iPhone composer approval modes (Ask, Auto, Full, with rules)
- category: setup
- user: iPhone user
- surface: mobile
- trigger: composer approval control
- steps: 1. Choose Ask, Edits, Auto or Full. 2. Each mode description states how "Allow automatically", "Ask every time" and "Deny" rules still apply.
- result: level set for the bot.
- failure cases: Full "runs without asking" and still shows cards for "Ask every time" rules.
- evidence: read-in-code
- source: ios/Sources/CompanionCore/ComposerPlace.swift:28-31
- distinctive: rules are stated to take precedence over the chosen mode on every level.

### sagax.cli-and-self-host-setup — Install and set up Sagax from the terminal (omb CLI) or a coding agent
- category: setup
- user: developer or admin self-hosting
- surface: cli
- trigger: install.sh, or `pnpm omb` from a checkout
- steps: 1. `pnpm omb` sets up once, then starts. 2. `setup` revisits AI and phone setup without resetting. 3. `pair` makes another phone invitation. 4. `sessions` lists and revokes paired devices. 5. `serve` starts without prompts for services. 6. `login` signs in for tunnel use. 7. SETUP_PROMPT.md gives a prompt to paste into a coding agent that installs via Docker.
- result: running server with a sign-in link.
- failure cases: setup needs an interactive terminal; stop a running server before changing its access mode.
- evidence: claimed-in-docs (command table) + read-in-code for SETUP_PROMPT.md (text read)
- source: docs/cli-onboarding.md (Commands table); docs/install.md; SETUP_PROMPT.md
- distinctive: a copy-paste prompt installs the server through a coding agent, with a dry-run step first.

### sagax.headless-sagax-cli — Headless task from the command line (sagax)
- category: start
- user: developer scripting work
- surface: cli | api
- trigger: `sagax` command
- steps: 1. Give a task. 2. Wait for the answer. 3. Back up and restore.
- result: answer on stdout.
- failure cases: none listed.
- evidence: claimed-in-docs
- source: docs/features.md ("And more", Headless too); docs/cli-onboarding.md
- distinctive: the same bots run headless from a shell.

### sagax.api-and-agent-api — Developer API, tokens, webhooks and agent API
- category: other
- user: developer
- surface: api
- trigger: Settings > General > Advanced
- steps: 1. Create tokens and webhooks. 2. Call the REST API under /api. 3. Use the agent API to dispatch work to bots.
- result: API responses.
- failure cases: local API calls count as the person.
- evidence: read-in-code (route list in server/routes, e.g. /api/approvals, /api/bots/:id/messages) + claimed-in-docs
- source: server/routes/approvals-inbox.ts; server/routes/bots-messages.ts; docs/agent-api.md; docs/features.md
- distinctive: Full access can be turned on from any client that reaches the API, including a bot calling the local API.

### sagax.achievements-and-mascots — Achievements unlock characters for bots
- category: other
- user: any person
- surface: web | desktop | mobile
- trigger: using features
- steps: 1. Achievements are measured by the server (24 in the Mastery tier). 2. Unlocks add characters (owl, crab, shapes, unlocks) to bots. 3. Characters animate with bot state.
- result: new characters.
- failure cases: locked look shown until unlocked.
- evidence: claimed-in-docs
- source: docs/achievements.md; docs/mascots.md; src/components/ApprovalModeSelector.tsx:164-166 (full access achievements fire when mode changes)
- distinctive: a Full access approval change also grants an achievement.

### sagax.confidential-thread — Confidential thread only its owner can read
- category: other
- user: person with a sensitive conversation
- surface: web | desktop | mobile
- trigger: turn on confidential for a thread
- steps: 1. Turn on. 2. Server keeps it out of search and backups. 3. Deleting removes it. 4. Engine transcripts and honest limits are documented.
- result: private thread.
- failure cases: engine-side transcripts can keep it (documented limit).
- evidence: claimed-in-docs
- source: docs/confidential-threads.md; docs/reach-me.md (confidential card content never sent outside app)
- distinctive: the content of a confidential approval never leaves the app, even to Reach me channels.

### sagax.groups-and-team-sharing — Share a whole team or a bot
- category: setup
- user: admin or owner
- surface: web | desktop
- trigger: team sidebar menu or share action
- steps: 1. Set one approval level, model or effort on every bot in a team. 2. Share a team as a file (what goes in and what never goes in the file is listed). 3. Add a shared team by import.
- result: bots updated or team imported.
- failure cases: busy bots and bots without the level are skipped; a skipped bot must be run again.
- evidence: claimed-in-docs + read-in-code (team change behaviour in docs/approval-levels.md)
- source: docs/approval-levels.md (team menu); docs/team-sharing.md
- distinctive: team-wide approval changes reach every thread of every bot, including threads opened later.

### sagax.localization — Ten UI languages
- category: other
- user: non-English speaker
- surface: web | desktop | mobile
- trigger: language setting
- steps: 1. Choose a language. 2. Strings come from locale files.
- result: UI in that language.
- failure cases: some strings may still be English.
- evidence: read-in-code (locale files present: src/locales/en.json, fr.json, de.json, es.json)
- source: src/locales/ (en, fr, de, es present); docs/localization.md; docs/features.md
- distinctive: none.

## Inventory coverage
- Chat screen, one conversation per bot, New topic -> sagax.chat-single-running-conversation
- Side-by-side conversation by drag -> sagax.chat-single-running-conversation
- Working line, activity, streaming -> sagax.working-line-and-activity
- Cards pinned above composer (question, approval, sign-in, purchase, call) -> sagax.approval-take-over-composer, sagax.approval-answer-choices
- Composer send, queue, steer, wait -> sagax.send-into-running-turn, sagax.stop-running-turn
- Composer keyboard -> sagax.composer-keyboard-map
- Slash commands /goal /learn /setup /swarm /feedback /loop -> sagax.slash-commands, sagax.feedback-command
- Composer attachments and + menu -> sagax.composer-attachments-and-plus
- Dictation, voice note -> sagax.dictation-and-voice-note
- Context and plan-limit meter -> sagax.context-meter
- Model modes and effort -> sagax.models-and-effort
- Find in conversation -> sagax.message-find
- Edit, regenerate, retry -> sagax.message-edit-regenerate-retry
- Reply, pin, react, seen by -> sagax.message-reply-pin-react
- Share and export -> sagax.message-share-export
- Approval levels (5) -> sagax.approval-levels, sagax.ios-composer-modes
- Approval card choices (allow once, always allow, deny, read-only batch) -> sagax.approval-answer-choices
- Auto-approval verdict chain -> sagax.approval-auto-verdict
- Approval rules and rule test -> sagax.approval-rules
- Approvals inbox and keys -> sagax.approvals-inbox
- Journal -> sagax.action-journal
- Held signals -> sagax.approval-held-signals
- Reach me channels (phone, SMS, Teams, Telegram, WhatsApp) -> sagax.reach-me-answer-by-text
- Decision model (room responder) -> sagax.decision-model-who-answers
- Voice calls and live calls -> sagax.voice-call
- Group mentions, group goals, stop @Bot -> sagax.group-mention-and-goal
- Routines schedule, triggers, folders, auto-pause -> sagax.routine-create-and-schedule
- Routine change-only watch -> sagax.routine-only-when-changed
- Order follow-ups -> sagax.order-follow-up
- Proactive bots and watches -> sagax.proactive-watches
- Pages and publish/comment -> sagax.pages-publish-and-comment
- Library and memory -> sagax.library-and-memory
- Skills -> sagax.skills-self-revise
- Connections, MCP, engines -> sagax.connections-mcp-and-engines
- Local models -> sagax.local-models
- Bot computer and browser -> sagax.computer-and-browser
- Remote support sessions (Tailcat) -> sagax.remote-support-session
- My devices, pairing, unattended access -> sagax.remote-desktop-from-phone-and-desktop
- iPhone/iPad app, car, Siri -> sagax.ios-approvals-and-car
- CLI (omb) and install -> sagax.cli-and-self-host-setup
- Headless sagax CLI -> sagax.headless-sagax-cli
- API, tokens, agent API -> sagax.api-and-agent-api
- Achievements and mascots -> sagax.achievements-and-mascots
- Confidential threads -> sagax.confidential-thread
- Team sharing and team-wide settings -> sagax.groups-and-team-sharing
- Localization -> sagax.localization
- Vault and card purchases -> not given its own journey (only mentioned in order follow-up); see Not explored
- Bot creation wizard, bot presets, bot import from Grok/Claude Code/Hermes -> not explored as journeys
- Achievements unlock map and approvals on iOS per-screen -> partial

## Not explored
- Not opened: server/ implementation for most features (server/routes read by route headers and grep only; server/remote-support, server/voice, server/computer, server/sandbox, server/proactive, server/routines, server/reach-me, server/desktop, server/mcp were not read beyond file listings).
- ios/Sources: only grep of labels and ComposerPlace/CardActions/CustomRuleEditor/ActionJournal; no screen-by-screen walk.
- Desktop app shell and Electron code: not in the sparse checkout (not read).
- src/components: approval, composer, chat and group files read by name and by targeted grep, not end-to-end. ChatView, PendingApproval.tsx, and Composer.tsx were checked only at the entry points.
- Vault and sign-in cards, purchase cards, bot creation wizard, bot presets, bot import, and bot marketplace/catalog (server/routes/bot-catalog) were not explored.
- Voice call stack (server/voice) and xAI realtime specifics: docs only.
- apps/docs (a docs site) only listed by name.
- Locale strings other than English not checked.
- Claims marked claimed-in-docs were not run or tested.
- No runtime check: nothing was built, run or clicked, per the brief.
