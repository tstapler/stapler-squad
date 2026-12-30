# covo — whole product (desktop, Android, web PWA, Telegram)
Source: https://github.com/hmody1m/covo @ 082da7c76d5c2741ed262a63b9b44463b2f7a2f0 · Licence: MIT (LICENSE) · Surfaces: web, desktop, mobile, chat-app, cli, api

Path citations are relative to the source root. `evidence: claimed-in-docs` means the behaviour came only from README/docs/USER_FLOWS.md and was not confirmed in code.

## Journeys

### covo.first-run-setup — First-run onboarding
- category: setup
- user: new owner, first launch
- surface: web
- trigger: opening the server URL with no password set (`auth.json` absent)
- steps: 1. Pick language (English / Arabic, RTL) 2. Enter name and password (skipped on desktop and browser edition) 3. Choose brain: Claude, Local (OpenAI-compatible), or Demo 4. Pick a theme 5. Continue, which creates the account and a session cookie 6. "Open Covo"
- result: settings saved (`profile`, `appearance`), session cookie set, chat opens
- failure cases: `POST /api/auth/setup` returns 409 "Already set up" if re-run (server/routes.js:60)
- evidence: read-in-code (server/routes.js:59-71, server/index.js:88); onboarding screens claimed-in-docs (docs/USER_FLOWS.md:11-21)
- source: server/routes.js:59; docs/USER_FLOWS.md:9
- distinctive: the desktop app skips the password entirely by trusting a per-launch key (server/routes.js:45-47, 62)

### covo.sign-in-password — Sign in with password
- category: start
- user: owner returning to the app
- surface: web
- trigger: session cookie missing or expired
- steps: 1. Enter password 2. Sign in
- result: `covo_session` cookie (HttpOnly, SameSite=Lax, 30 days default), app loads
- failure cases: "Wrong password" (401); after 5 failures per IP a lock of 1 min rising to max 15 min returns 429 "Too many attempts"
- evidence: read-in-code
- source: server/routes.js:73-81; server/auth.js:37-47; server/config.js:76 (`sessionDays: 30`)
- distinctive: lockout is per client IP and escalates by one minute per failure after the fifth (server/auth.js:41-46)

### covo.demo-scripted-story — Built-in demo story (fictional company)
- category: start
- user: someone with no model key
- surface: web
- trigger: "Try the demo first" during onboarding, or provider = demo
- steps: 1. Chat opens with a Morning brief 2. Agent starts typing on its own after ~1.5s 3. Approve a $480 card, then follow scripted threads (seed round, meeting prep, email send, dashboard) 4. Later messages get a "you're in demo mode" explanation (claimed-in-docs, docs/USER_FLOWS.md:186)
- result: a scripted thread plays out; no model is called
- failure cases: creating a background task in demo returns 400 "Connect a model in Settings → Model to run real tasks." (server/routes.js:176); first switch to a real model wipes the demo data but keeps memory and push subscriptions (server/routes.js:236-243)
- evidence: read-in-code for triggers and gating; scripted content and timings claimed-in-docs (docs/USER_FLOWS.md:176-186)
- source: server/routes.js:94, 137, 176, 236-243; server/agent/demo-host.js; web/js/demo/engine.js
- distinctive: the demo is a separate engine that drives the real UI, not a mock response (web/js/demo/engine.js, server/agent/demo-host.js)

### covo.send-chat-message — Send a chat message
- category: start
- user: owner
- surface: web
- trigger: typing in Composer and pressing send (Enter on desktop, Shift+Enter for newline)
- steps: 1. Type text 2. Press send (black arrow button) 3. Agent replies as bubbles
- result: user item enters the feed, agent turn queued and streamed
- failure cases: none seen in the route (text and attachments accepted as-is)
- evidence: read-in-code (route); keyboard behaviour claimed-in-docs (docs/USER_FLOWS.md:95)
- source: server/routes.js:131-135; server/agent/core.js:66-73; web/js/components/Composer.js
- distinctive: the thread is one continuous conversation; replies split into one bubble per paragraph (server/agent/prompt.js:25-26 instructs this)

### covo.attach-files — Attach files and images to a message
- category: start
- user: owner
- surface: web
- trigger: "+" button, paste, or drag and drop
- steps: 1. Choose files (images, PDF, text, code up to 25 MB) 2. Chips appear above the box 3. Send
- result: upload stored in the data dir; images are seen by the model, PDFs read, text inlined
- failure cases: bodies over 25 MB rejected by `readBody` cap (server/routes.js:349)
- evidence: read-in-code (route); model handling claimed-in-docs (docs/USER_FLOWS.md:91)
- source: server/routes.js:346-358; server/http.js (readBody)
- distinctive: uploads are served with `Content-Security-Policy: sandbox` (server/routes.js:357)

### covo.dictate-text — Dictate into the composer
- category: start
- user: owner on a browser with Web Speech
- surface: web
- trigger: mic button in Composer
- steps: 1. Tap mic (turns red, pulses) 2. Speak 3. Tap again to stop
- result: transcript written into the input box, not auto-sent
- failure cases: unsupported browser shows a toast "Speech recognition is not supported…" (web/js/components/Composer.js:76)
- evidence: read-in-code
- source: web/js/components/Composer.js:75-95
- distinctive: uses the browser's own speech API, so there is no server speech service

### covo.voice-mode — Voice conversation mode
- category: start
- user: owner who wants hands-free talk
- surface: voice
- trigger: the black send button when the box is empty and the agent is idle (wave icon)
- steps: 1. Full-screen orb listens 2. Stops on silence and sends 3. Reads the reply aloud 4. Listens again
- result: spoken turn loop
- failure cases: no SpeechRecognition support means no listening (web/js/components/Panels.js:177, 207)
- evidence: read-in-code for listen and speak (Panels.js:177-221); auto-send on silence claimed-in-docs (docs/USER_FLOWS.md:94)
- source: web/js/components/Panels.js:177-221
- distinctive: voice is entirely client-side (Web Speech in the page)

### covo.stop-turn — Stop the agent's current turn
- category: steer
- user: owner
- surface: web, chat-app
- trigger: square button while agent is working, or `/stop` in Telegram
- steps: 1. Press stop 2. Queue is cleared and the abort controller fires
- result: state goes to idle; in-flight work aborts
- failure cases: none seen
- evidence: read-in-code
- source: server/routes.js:136; server/agent/core.js:151-156; server/integrations/telegram.js:100
- distinctive: stop is the same call from web and Telegram

### covo.topic-threads — Topics group messages in one thread
- category: watch
- user: owner scanning a busy thread
- surface: web
- trigger: agent calls `set_topic` when it switches subject
- steps: 1. Agent labels subject with a title and emoji 2. A topic chip appears on the message 3. Tap the chip to filter the thread to that topic 4. ✕ clears the filter
- result: thread filtered by topic, status icon shows in progress / needs you / done
- failure cases: none seen in route; topic rename/status/archive via PATCH
- evidence: read-in-code (tool and route); filter UI claimed-in-docs (docs/USER_FLOWS.md:58-59)
- source: server/agent/tools/index.js:29-40; server/routes.js:158-165
- distinctive: topic status is set by the agent, not the user

### covo.topic-edit — Rename, re-emoji, archive or change status of a topic
- category: other
- user: owner
- surface: web, api
- trigger: PATCH on topic (UI path not verified)
- steps: 1. Send PATCH with title, emoji, status or archived
- result: topic updated and broadcast
- failure cases: 404 "Not found"
- evidence: read-in-code (route only)
- source: server/routes.js:158-165
- distinctive: nothing

### covo.orb-status — Orb shows what the agent is doing
- category: watch
- user: owner
- surface: web, desktop
- trigger: any agent state change
- steps: 1. Watch the orb: idle, thinking, writing, working, waiting, listening 2. Tap the orb
- result: tap jumps to Tasks if something needs you, otherwise back to chat and clears the filter (desktop toggles the Overview panel)
- failure cases: none seen
- evidence: state set read-in-code (server/agent/core.js:26; server/index.js:71 sends state on connect); tap behaviour claimed-in-docs (docs/USER_FLOWS.md:51)
- source: server/agent/core.js:26-33; web/js/components/Orb.js
- distinctive: orb states mirror agent state over WebSocket (server/index.js:53-76)

### covo.live-updates-websocket — Live updates over WebSocket
- category: watch
- user: owner with two devices open
- surface: web, mobile
- trigger: app loads
- steps: 1. Client opens `/ws` with cookie or `?token=` 2. Server pushes `hello` then every bus event 3. Server pings every 30 s and drops dead sockets
- result: all open views update without refresh
- failure cases: unauthenticated upgrade gets 401 and socket is destroyed (server/index.js:57)
- evidence: read-in-code
- source: server/index.js:53-83; server/bus.js
- distinctive: a `?token=` API token can open the live socket (server/index.js:56)

### covo.approval-approve — Approve a sensitive action
- category: decide
- user: owner
- surface: web, chat-app
- trigger: approval card appears (agent asked, or a tool in an "ask" category)
- steps: 1. Read the card (title, amount, detail, expiry) 2. Tap Approve (or Telegram ✅ button) 3. Tool runs for real and result goes back to the agent
- result: card shows Paid/Approved; agent resumes and reports
- failure cases: an approval that is no longer pending is returned unchanged, so an expired card cannot be approved (server/agent/core.js:189-190); unknown id returns 404 (core.js:189)
- evidence: read-in-code (route, Telegram handler); card text claimed-in-docs (docs/USER_FLOWS.md:62-71)
- source: server/routes.js:139-143; server/agent/core.js:188-226; server/integrations/telegram.js:125-135, 149-156
- distinctive: for tool approvals (not agent-requested ones), Approve really executes the tool before the result is sent back (docs/USER_FLOWS.md:70)

### covo.approval-decline — Decline ("Not now")
- category: decide
- user: owner
- surface: web, chat-app
- trigger: "Not now" on approval card or Telegram button
- steps: 1. Tap Not now
- result: status declined; agent is told and re-plans without acting
- failure cases: none seen
- evidence: read-in-code
- source: server/routes.js:139-143; server/agent/core.js:188-226; server/integrations/telegram.js:130
- distinctive: nothing

### covo.approval-expiry — Approvals expire
- category: recover
- user: owner who ignored a card
- surface: server (scheduler), web
- trigger: approval unanswered past `approvalExpiryMin` (default 30)
- steps: 1. Scheduler checks every 15 s 2. Pending approvals past their expiry are marked expired and a note is pushed for the agent; a linked topic goes back to in progress
- result: card shows Expired
- failure cases: none seen
- evidence: read-in-code
- source: server/scheduler.js:28, 35; server/config.js:50; server/agent/core.js:227-236 (expireApprovals)
- distinctive: the expiry check runs on the same 15-second timer as routines

### covo.approval-policy — Approval policy per category
- category: setup
- user: owner tuning how much the agent may do alone
- surface: web
- trigger: Settings → Agent & autonomy
- steps: 1. Pick autonomy: Supervised / Balanced / Autonomous 2. Set each category (messages, payments, shell, files write, files read, network, device, MCP) to Ask / Auto / Block
- result: `decide()` returns auto, ask, or block for each tool call
- failure cases: Autonomous still asks for payments and messages (server/agent/policy.js:30); Supervised forces every non-read action to ask (policy.js:29)
- evidence: read-in-code
- source: server/agent/policy.js:1-32; web/js/components/settings/sections.js:173-195; server/config.js:44-48
- distinctive: autonomy level is a rewrite of the category table, not a separate mode (policy.js:7-10)

### covo.request-approval-tool — Agent asks for approval explicitly
- category: decide
- user: agent needing a payment, signature, booking or publish
- surface: web, chat-app
- trigger: agent calls `request_approval`
- steps: 1. Agent sends title, detail, amount, currency, button label, deadline and kind 2. Card appears 3. Owner decides
- result: returns pending_approval immediately; decision arrives as an event
- failure cases: none seen
- evidence: read-in-code
- source: server/agent/tools/index.js:41-57
- distinctive: the tool is marked category auto because the card itself is the gate

### covo.email-draft-send-smtp — Draft and send email over SMTP
- category: decide
- user: owner who wants the agent to write and send mail
- surface: web
- trigger: agent calls `draft_email`, then owner taps Send
- steps: 1. Email card appears with To / Subject / Body 2. Copy, Edit, Send or Not now 3. Server sends via SMTP and card shows Sent
- result: status sent, `sentVia: smtp`; agent is told
- failure cases: SMTP error marks the card failed and returns 502; SMTP not configured falls back to a mail-app link on web
- evidence: read-in-code (route, core, email.js); Edit and Copy claimed-in-docs (docs/USER_FLOWS.md:81-86)
- source: server/routes.js:145-149; server/agent/core.js:238-256; server/email.js:4-18; server/agent/tools/index.js:58-67
- distinctive: "Edit" is an `update` action that patches the draft in place (core.js:241)

### covo.email-send-from-telegram — Send an email from Telegram
- category: decide
- user: owner in Telegram
- surface: chat-app
- trigger: "✅ Send" button on the Telegram email draft
- steps: 1. Tap ✅ Send 2. Button label becomes "✅ Sent"
- result: email card status set to `sent` with `sentVia: mailto`; the agent is told it was sent "via their mail app"
- failure cases: the server does not send anything in this path; the `mailto` only opens in the web client (web/js/components/Cards.js:119-122). Whether the mail was actually sent is not verifiable from the server (see Not explored).
- evidence: read-in-code (INFERRED that no email goes out: telegram passes `via: 'mailto'`, core skips SMTP when `via === 'mailto'`)
- source: server/integrations/telegram.js:131; server/agent/core.js:244-256; web/js/components/Cards.js:119-122
- distinctive: a Telegram tap can mark mail as sent without any mail leaving the server

### covo.email-dismiss — Dismiss an email draft
- category: decide
- user: owner
- surface: web, chat-app
- trigger: Not now
- steps: 1. Tap Not now
- result: "✕ Dismissed"; agent informed
- failure cases: none
- evidence: read-in-code
- source: server/agent/core.js:242-248; server/integrations/telegram.js:131
- distinctive: nothing

### covo.open-artifact — Open an artifact (page, dashboard, deck, doc, checklist)
- category: review
- user: owner viewing agent output
- surface: web, desktop
- trigger: tap artifact card or Make tile
- steps: 1. Full-screen viewer with title and toolbar 2. Scroll or interact inside sandboxed frame 3. Close with ✕
- result: artifact shown in an iframe with scripts but no access to the API
- failure cases: missing artifact returns 404; desktop opens a second Covo window for "Open" (docs claim)
- evidence: read-in-code (routes, sandbox CSP); toolbar and window claimed-in-docs (docs/USER_FLOWS.md:72-77, 203)
- source: server/routes.js:194-197, 209-219; web/js/components/Make.js:80-81
- distinctive: artifacts run in `sandbox allow-scripts` with an opaque origin so their JS cannot call the API (server/routes.js:209)

### covo.artifact-versions — Browse artifact version history
- category: review
- user: owner comparing revisions
- surface: web
- trigger: version select in viewer when more than one version exists
- steps: 1. Pick version from the dropdown 2. Viewer loads that version
- result: old version rendered (`?v=` query)
- failure cases: unknown version falls back to the latest (routes.js:195 uses `undefined`)
- evidence: read-in-code
- source: server/routes.js:194-197, 211-212; web/js/components/Make.js:83
- distinctive: nothing

### covo.artifact-pin — Pin an artifact
- category: review
- user: owner
- surface: web
- trigger: pin button in viewer
- steps: 1. Tap pin 2. Item moves to the top of Make and the Pinned filter
- result: `pinned` flag updated
- failure cases: none seen
- evidence: read-in-code
- source: server/routes.js:199-206; web/js/components/Make.js:85
- distinctive: nothing

### covo.artifact-ask-for-changes — Ask the agent to change an artifact
- category: steer
- user: owner
- surface: web
- trigger: "Ask for changes…" field in viewer
- steps: 1. Type the change 2. Send 3. Viewer closes; chat gets "About <title> (artifact id): …" 4. Agent updates and a new version appears
- result: new version and an "Updated" card
- failure cases: none seen
- evidence: read-in-code (message text and `update_artifact` tool); card wording claimed-in-docs
- source: web/js/components/Make.js:74; server/agent/tools/index.js:96-107
- distinctive: revisions are made by re-running the agent with the artifact id in the message, not by in-place editing

### covo.artifact-download — Download an artifact
- category: review
- user: owner exporting output
- surface: web, mobile
- trigger: download in viewer toolbar
- steps: 1. Tap download 2. Browser saves .html or .md (Android: saved to Downloads)
- result: attachment with sanitized filename
- failure cases: 404 if artifact missing
- evidence: read-in-code; Android save path read-in-code (MainActivity saveFile); "Saved to Downloads" message claimed-in-docs
- source: server/routes.js:220-226; mobile/android/app/src/main/java/app/covo/mobile/MainActivity.java:86
- distinctive: nothing

### covo.make-from-template — Start a new artifact from a template
- category: start
- user: owner wanting a dashboard, deck, doc, checklist, landing page or research report
- surface: web
- trigger: "Make something" in Make
- steps: 1. Pick template 2. Chat opens with the prompt pre-filled in the composer 3. Owner completes and sends
- result: nothing created until the agent runs and calls `create_artifact`
- failure cases: none seen
- evidence: read-in-code
- source: web/js/components/Make.js:13-28; server/agent/tools/index.js:79-95
- distinctive: templates are prompt text, not document types (the kinds are chosen by the agent)

### covo.make-filter — Filter Make by type
- category: review
- user: owner
- surface: web
- trigger: filter chips (Everything, Pinned, Dashboards, Pages, Decks, Docs, Checklists)
- steps: 1. Tap a chip
- result: only matching artifacts shown
- failure cases: none
- evidence: read-in-code
- source: web/js/components/Make.js:13-14
- distinctive: nothing

### covo.artifact-delete — Delete an artifact
- category: other
- user: owner
- surface: web, api
- trigger: delete in viewer toolbar; DELETE /api/artifacts/:id
- steps: 1. Delete
- result: artifact removed
- failure cases: none seen
- evidence: read-in-code (route); UI confirmation not verified
- source: server/routes.js:207
- distinctive: nothing

### covo.background-task-create — Start a background task
- category: start
- user: owner with work that takes long
- surface: web
- trigger: Tasks → New task
- steps: 1. Enter title and goal (definition of done) 2. Get started 3. Task appears under Needs you / In progress
- result: task queued and run by agent in background, up to 3 at once
- failure cases: blocked in demo (server/routes.js:176); missing title or goal returns 400
- evidence: read-in-code; form fields claimed-in-docs (docs/USER_FLOWS.md:111)
- source: server/routes.js:173-178; server/agent/tasks.js:26-45; server/config.js:52 (maxConcurrentTasks: 3)
- distinctive: concurrency cap is a setting, and queued tasks are picked FIFO by `.reverse()` on the queue (server/agent/tasks.js:40)

### covo.task-steer — Steer a running task
- category: steer
- user: owner
- surface: web
- trigger: "Your answer / Steer" box in task detail
- steps: 1. Type message 2. Send 3. Task resumes with the message as an event
- result: message in task transcript; task requeued if not running
- failure cases: unknown task returns "No task with that id"
- evidence: read-in-code
- source: server/routes.js:179-190; server/agent/tasks.js:106-131
- distinctive: a steer message is delivered as an `<event>` block on the next task turn

### covo.task-pause-resume-cancel — Pause, resume or cancel a task
- category: steer
- user: owner
- surface: web
- trigger: Pause / Resume / Cancel in task detail
- steps: 1. Tap action 2. Running work aborts (pause, cancel) or is queued (resume)
- result: status paused / queued / cancelled; step appended to Activity
- failure cases: none seen
- evidence: read-in-code
- source: server/agent/tasks.js:106-131
- distinctive: cancelling a task also marks its topic done (server/agent/tasks.js:113-117)

### covo.task-retry — Retry a failed task
- category: recover
- user: owner
- surface: web
- trigger: Retry button on a failed task
- steps: 1. Tap Retry 2. Task requeued with note "Retrying…"
- result: task runs again from its transcript
- failure cases: retry is only offered for status failed (web/js/components/Tasks.js:107)
- evidence: read-in-code
- source: server/agent/tasks.js:121-122; web/js/components/Tasks.js:107
- distinctive: nothing

### covo.task-ask-user — Background task asks the owner a question
- category: alerted
- user: owner
- surface: web, chat-app
- trigger: task calls `ask_user`
- steps: 1. Question posted to main thread 2. Task shows "needs you" 3. Owner answers in task detail or chat 4. Task continues
- result: task resumes with the answer
- failure cases: task stays paused until answered
- evidence: read-in-code
- source: server/agent/tools/index.js:158-164; server/agent/tasks.js:158-169
- distinctive: the question lands in the main thread, not only in the task view

### covo.task-report-and-complete — Task reports progress and completes
- category: watch
- user: owner
- surface: web
- trigger: task calls `report_to_user` or `complete_task`
- steps: 1. Short update bubbles in main thread 2. On completion a one-sentence outcome is posted
- result: task marked done
- failure cases: none seen
- evidence: read-in-code
- source: server/agent/tools/index.js:151-175; server/agent/tasks.js:149-181
- distinctive: "not for routine progress" is written into the tool description (server/agent/tools/index.js:152)

### covo.task-delete — Delete a task
- category: other
- user: owner
- surface: web, api
- trigger: trash icon in task detail (with confirm) or DELETE
- steps: 1. Confirm 2. Task and its log deleted
- result: task removed; files it wrote remain
- failure cases: none seen
- evidence: read-in-code (route); "files stay" and confirm step claimed-in-docs (docs/USER_FLOWS.md:124)
- source: server/routes.js:191; server/agent/tasks.js:182
- distinctive: nothing

### covo.routine-scheduled-run — Scheduled routine fires
- category: schedule
- user: owner
- surface: server
- trigger: routine's HH:MM in user timezone on an enabled weekday
- steps: 1. Scheduler ticks every 15 s 2. Matching enabled routine runs once per minute 3. Runs as a chat event or a background task
- result: routine output appears in chat or as a task; a notification may fire
- failure cases: errors in the tick are caught and logged, not surfaced to the user (server/scheduler.js:29-31)
- evidence: read-in-code
- source: server/scheduler.js:6-37; server/agent/core.js:264-276
- distinctive: deduplication key is `date + HH:MM` stored on the routine (server/scheduler.js:22-24)

### covo.routine-create-edit — Create or edit a routine
- category: schedule
- user: owner
- surface: web, api
- trigger: Settings → Routines, "+" on desktop sidebar
- steps: 1. Title, prompt, time (HH:MM), days, in chat or background task 2. Save 3. Toggle enable
- result: routine saved and broadcast
- failure cases: missing title, prompt or invalid time returns 400
- evidence: read-in-code
- source: server/routes.js:289-305; web/js/components/settings/sections.js:293
- distinctive: mode is a plain choice between in chat and background task (sections.js:293)

### covo.routine-run-now — Run a routine now
- category: schedule
- user: owner
- surface: web
- trigger: ▶ on routine
- steps: 1. Tap ▶ 2. Routine runs immediately (same path as scheduled)
- result: `lastRun` updated
- failure cases: 404 if routine missing
- evidence: read-in-code
- source: server/routes.js:306-311
- distinctive: nothing

### covo.routine-delete — Delete a routine
- category: schedule
- user: owner
- surface: web, api
- trigger: delete in routines section
- steps: 1. Delete
- result: routine removed
- failure cases: none seen
- evidence: read-in-code
- source: server/routes.js:305
- distinctive: nothing

### covo.morning-brief — Morning brief routine
- category: alerted
- user: owner
- surface: web, mobile, desktop
- trigger: built-in "Morning brief" routine, 07:00, every day, seeded on first boot (and re-added if title missing)
- steps: 1. Routine runs 2. Agent sends brief 3. Notification "Morning, <name>. N things in progress and M that need you."
- result: brief in thread plus notification when `notifyBrief` is on
- failure cases: notification skipped if brief notifications are off
- evidence: read-in-code; "07:00" default in docs (docs/USER_FLOWS.md:169)
- source: server/routes.js:94-97; server/agent/core.js:137, 277-287 (afterRoutine); server/config.js (notifications)
- distinctive: the brief is just a routine titled "brief", detected by regex (server/agent/core.js afterRoutine, /brief/i)

### covo.agent-schedules-routine — Agent creates a routine for you
- category: schedule
- user: owner who asks "remind me each week"
- surface: web, chat-app
- trigger: agent calls `schedule_routine`
- steps: 1. Agent sets title, prompt, time, days 2. Routine created
- result: appears in Routines
- failure cases: delete via `delete_routine`
- evidence: read-in-code
- source: server/agent/tools/index.js:200-222
- distinctive: the agent can create its own recurring work

### covo.push-notification-lock-screen — Phone lock-screen notifications (PWA Web Push)
- category: alerted
- user: owner with installed PWA
- surface: web, mobile
- trigger: agent notifies (approval, task event, brief)
- steps: 1. Enable in Settings → Notifications (requires HTTPS) 2. Test button 3. Notification arrives; tap opens the relevant URL
- result: system notification
- failure cases: expired subscriptions (404/410) are removed; quiet hours hold non-urgent ones; Android doc says in-app only, use ntfy or Telegram instead
- evidence: read-in-code (notify.js, routes); HTTPS requirement and Android limit claimed-in-docs (docs/USER_FLOWS.md:160, 214)
- source: server/notify.js:20-62; server/routes.js:360-368; web/js/push.js:7-24; web/sw.js
- distinctive: VAPID keys are generated on first run and stored in the data dir (server/notify.js:10-15)

### covo.notify-test — Send a test notification
- category: setup
- user: owner
- surface: web
- trigger: Test in Notifications
- steps: 1. Tap Test 2. Notification says "This is how I'll reach you."
- result: push to all subscribers, returns count
- failure cases: none seen
- evidence: read-in-code
- source: server/routes.js:364-368
- distinctive: the test is sent urgent, so it bypasses quiet hours

### covo.ntfy-notification — ntfy push
- category: alerted
- user: owner using ntfy
- surface: server
- trigger: any `notify` call when ntfy URL is set
- steps: 1. Set ntfy URL 2. Notifications sent by POST with Title, Tags, Priority headers
- result: ntfy topic receives the message
- failure cases: errors only logged
- evidence: read-in-code
- source: server/notify.js:58-62; web/js/components/settings/sections.js:513
- distinctive: this is the non-browser path for Android

### covo.quiet-hours — Quiet hours
- category: setup
- user: owner
- surface: web
- trigger: Settings → Notifications → quiet hours
- steps: 1. Enable 2. Set from and to (wraps midnight)
- result: non-urgent pushes suppressed during the window
- failure cases: urgent notifications still sent
- evidence: read-in-code
- source: server/notify.js:31-46; web/js/components/settings/sections.js:510-511
- distinctive: wraps past midnight (server/notify.js:36)

### covo.in-app-toast — In-app toast
- category: alerted
- user: owner with app open
- surface: web, desktop
- trigger: every `notify` call
- steps: 1. Glass card at top of screen for about 4.5 s 2. Tap opens target
- result: toast
- failure cases: none
- evidence: read-in-code for broadcast; timing claimed-in-docs (docs/USER_FLOWS.md:172)
- source: server/notify.js:42
- distinctive: toast is sent even when every other channel is off

### covo.desktop-tray-background — Keep running from the tray
- category: alerted
- user: desktop user closing the window
- surface: desktop
- trigger: close window (X) with "Keep running when the window is closed" on (default on except macOS)
- steps: 1. Window hides 2. First time, "Covo is still running" notification 3. Tray click reopens
- result: agent keeps working in background
- failure cases: with the option off, closing quits the app
- evidence: read-in-code
- source: desktop/src/main.cjs:23, 78-82, 121-140, 181
- distinctive: the server runs inside the Electron process (docs/EDITIONS.md:8)

### covo.desktop-tray-menu — Tray and application menu
- category: setup
- user: desktop user
- surface: desktop
- trigger: tray icon, Ctrl+, / Ctrl+W / Ctrl+Q
- steps: 1. Open Covo 2. Settings 3. Allow phone access 4. Copy LAN URL 5. Start when I sign in 6. Keep running 7. Open work or data folder 8. Quit
- result: each item applies immediately
- failure cases: LAN item needs a password first (claimed-in-docs)
- evidence: read-in-code (menu items); password gating claimed-in-docs (docs/USER_FLOWS.md:197)
- source: desktop/src/main.cjs:121-163
- distinctive: the desktop app can expose itself to the LAN with one checkbox

### covo.desktop-phone-access — Expose the desktop server to phone on Wi-Fi
- category: setup
- user: desktop owner pairing a phone
- surface: desktop, mobile
- trigger: tray "Allow phone access (same Wi-Fi)"
- steps: 1. Confirm restart 2. Copy the LAN URL (port 8787) 3. Open on phone and sign in
- result: phone reaches the desktop server over LAN
- failure cases: none seen
- evidence: read-in-code (menu and prefs); LAN steps claimed-in-docs
- source: desktop/src/main.cjs:23, 132-133, 156; docs/USER_FLOWS.md:197
- distinctive: nothing

### covo.desktop-start-at-login — Start when I sign in
- category: setup
- user: desktop owner
- surface: desktop
- trigger: tray checkbox
- steps: 1. Toggle 2. App launches hidden at next sign-in
- result: login item set with `--hidden`
- failure cases: none seen
- evidence: read-in-code
- source: desktop/src/main.cjs:118, 134
- distinctive: nothing

### covo.telegram-pair — Link Telegram bot to Covo
- category: setup
- user: owner
- surface: chat-app, web
- trigger: Settings → Tools & connectors → Telegram (hidden in browser edition)
- steps: 1. Create bot token 2. Enable and save 3. Copy pairing code shown in Covo 4. Send it (or /start CODE) to bot
- result: chat linked; bot confirms
- failure cases: unpaired chats receive "This is a private assistant…" only; code rotates after pairing
- evidence: read-in-code (telegram.js); UI section claimed-in-docs (docs/USER_FLOWS.md:157, web sections.js:381)
- source: server/integrations/telegram.js:49, 80-99; web/js/components/settings/sections.js:381, 399-
- distinctive: long-poll, so no public URL needed (server/integrations/telegram.js:13)

### covo.telegram-chat-and-status — Talk to Covo in Telegram
- category: start
- user: owner in Telegram
- surface: chat-app
- trigger: any message from a linked chat
- steps: 1. Send text or photo or document 2. Reply comes back as HTML-formatted bubbles 3. `/status` for a summary
- result: same agent as web, input source marked telegram
- failure cases: messages without text or attachment are ignored; unlinked chats get a refusal
- evidence: read-in-code
- source: server/integrations/telegram.js:84-123, 100-106; server/agent/core.js:69
- distinctive: /status reports tasks running and "N need you" in one line (telegram.js:105)

### covo.telegram-mirror — Thread mirrored to Telegram
- category: watch
- user: owner away from the app
- surface: chat-app
- trigger: agent message, approval, email draft, artifact, error
- steps: 1. Message posted to every linked chat 2. Artifact shows title and summary only, "Open it in Covo → Make"
- result: Telegram copy of the thread
- failure cases: history is not re-sent after a restart (telegram.js:176-178)
- evidence: read-in-code
- source: server/integrations/telegram.js:137-174, 176-180
- distinctive: artifacts are announced but not delivered as files

### covo.telegram-approval-buttons — Approve from Telegram
- category: decide
- user: owner away from the app
- surface: chat-app
- trigger: approval mirrored to Telegram
- steps: 1. Tap ✅ Approve or Not now 2. Button text becomes the outcome
- result: same decision as in web
- failure cases: unlinked chat gets "Not linked"; error text shown as button label
- evidence: read-in-code
- source: server/integrations/telegram.js:125-135, 149-156
- distinctive: the decision goes through the same core path as the web card

### covo.telegram-upload — Send a photo or file from Telegram
- category: steer
- user: owner
- surface: chat-app
- trigger: photo or document in chat
- steps: 1. Send file 2. Attached to agent's next turn
- result: stored in the data dir and attached
- failure cases: download failure is logged and the message goes through without the file
- evidence: read-in-code
- source: server/integrations/telegram.js:107-120
- distinctive: nothing

### covo.memory-manage — Long-term memory
- category: setup
- user: owner
- surface: web, api
- trigger: Settings → Memory, or agent `remember` / `forget`
- steps: 1. Add fact 2. Edit or delete it 3. Toggle automatic saving
- result: facts injected into context
- failure cases: empty text returns 400
- evidence: read-in-code; "agent saves facts" is read-in-code via tool names
- source: server/routes.js:270-286; server/agent/tools/index.js:176-198; web/js/components/settings/sections.js:257-263; server/config.js:55
- distinctive: auto-memory is on by default (config.js:55)

### covo.system-prompt-edit — Edit the system prompt
- category: setup
- user: owner who wants to change the agent's behaviour
- surface: web, api
- trigger: Settings → System prompt
- steps: 1. Pick a preset (Covo default, Computer operator, Arabic first, Minimal) 2. Edit or add extra instructions 3. Preview rendered prompt 4. Save or reset
- result: prompt used for next turn
- failure cases: none seen
- evidence: read-in-code
- source: server/routes.js:262-268; server/agent/prompt.js:89-92; web/js/components/settings/sections.js:232
- distinctive: "Extra instructions" appends to any preset (claimed-in-docs, docs/USER_FLOWS.md:155)

### covo.model-claude — Connect Claude
- category: setup
- user: owner with an Anthropic API key
- surface: web
- trigger: Settings → Model & provider, or onboarding Claude
- steps: 1. Paste API key 2. Load models or choose one 3. Test connection 4. Tune effort, tokens, web search, fetch, caching
- result: green check or the error text
- failure cases: failed test returns `{ok:false, error}` (HTTP 200)
- evidence: read-in-code; list of models in UI is hard-coded (sections.js:94-97) and extended from the account via `/api/models`
- source: server/routes.js:252-261; server/config.js:26-42; web/js/components/settings/sections.js:94-153
- distinctive: effort is split between chat and background tasks (sections.js:143-144)

### covo.model-openai-compatible — Use a local or other OpenAI-compatible model
- category: setup
- user: owner running Ollama, LM Studio or OpenRouter
- surface: web
- trigger: Settings → Model & provider → OpenAI-compatible
- steps: 1. Pick preset or type base URL 2. Key optional for local servers 3. Model name 4. Test
- result: agent uses that endpoint
- failure cases: model must support tool calling (sections.js:160); test endpoint errors surfaced
- evidence: read-in-code
- source: server/config.js:41; server/routes.js:252-260; web/js/components/settings/sections.js:156-161
- distinctive: default base URL is Ollama's localhost:11434 (server/config.js:41)

### covo.theme-and-appearance — Themes, accent, type and motion
- category: setup
- user: owner
- surface: web, desktop, mobile
- trigger: Settings → Appearance
- steps: 1. Pick one of 11 themes 2. Optional accent colour 3. Density, text size, font, bubble roundness 4. Animated orb, reveal pacing, timestamps, reduce motion
- result: applied on every device immediately
- failure cases: none seen
- evidence: read-in-code
- source: web/js/components/settings/sections.js:40-88; web/css/tokens.css
- distinctive: the 11 themes include a high-contrast and OLED black one (sections.js:49-50)

### covo.language-and-rtl — Language and right-to-left layout
- category: setup
- user: Arabic-speaking owner
- surface: web, desktop, mobile
- trigger: Settings → Profile → Language, or onboarding
- steps: 1. Pick English or Arabic 2. Layout flips RTL
- result: UI translated (only the strings in web/js/lib/i18n.js) and direction changed
- failure cases: untranslated strings show English
- evidence: read-in-code for setting; RTL claimed-in-docs (docs/USER_FLOWS.md:13, 151)
- source: web/js/components/settings/sections.js:29; web/js/lib/i18n.js; server/agent/prompt.js (Arabic preset)
- distinctive: a separate "Arabic first" agent prompt preset exists (server/agent/prompt.js:91)

### covo.agent-rename — Rename the agent
- category: setup
- user: owner
- surface: web
- trigger: Settings → Profile → Agent name
- steps: 1. Type name 2. Save
- result: name used in header, notifications and prompt placeholders
- failure cases: none
- evidence: read-in-code
- source: web/js/components/settings/sections.js:33; server/routes.js:49; server/config.js:44 (agent.name default "Covo")
- distinctive: the agent name is a `{{agent_name}}` prompt variable

### covo.autonomy-and-steps — Autonomy level, step budget and context size
- category: setup
- user: owner tuning cost and independence
- surface: web
- trigger: Settings → Agent & autonomy
- steps: 1. Pick Supervised / Balanced / Autonomous 2. Max steps (default 40), parallel tasks (3), context messages (120), approval expiry (30 min)
- result: loop limits changed
- failure cases: none seen
- evidence: read-in-code
- source: server/config.js:46-52; web/js/components/settings/sections.js:173-196
- distinctive: nothing

### covo.progress-bubbles — Progress notes between tool calls
- category: watch
- user: owner
- surface: web
- trigger: agent emits short notes between steps (requires Claude progress updates on)
- steps: 1. Toggle Show progress as bubbles 2. Notes appear as bubbles
- result: progress visible in thread
- failure cases: off means silent between tool calls
- evidence: read-in-code
- source: server/agent/loop.js:98; server/config.js:54; web/js/components/settings/sections.js:198
- distinctive: nothing

### covo.mcp-connect — Connect MCP servers
- category: setup
- user: owner with a Model Context Protocol server
- surface: web, api
- trigger: Settings → Tools & connectors → MCP
- steps: 1. Add stdio (command, args, env) or HTTP (URL) 2. Mark trusted or not 3. Reload 4. See status and tool count
- result: tools exposed to the agent
- failure cases: failing server shows error; untrusted tools ask for approval
- evidence: read-in-code
- source: server/mcp.js:1-141 (mcpTools at :116-125; trusted at :125); server/routes.js:341-343, 246
- distinctive: trusted servers skip approval entirely (mcp.js:125)

### covo.mcp-reload — Reload MCP
- category: recover
- user: owner after changing a server
- surface: web, api
- trigger: Reload, or saving a changed MCP list
- steps: 1. Tap Reload 2. Status refreshes
- result: servers restarted
- failure cases: error recorded per server
- evidence: read-in-code
- source: server/routes.js:246, 342-343; server/mcp.js:100-107
- distinctive: nothing

### covo.builtin-tools-toggle — Turn built-in tools on or off
- category: setup
- user: owner
- surface: web
- trigger: Settings → Tools & connectors
- steps: 1. Toggle shell, files, device, http, artifacts, tasks, memory, routines, notify, email
- result: tool hidden from the agent (shell, files, device, http, email are conditionally pushed)
- failure cases: when no device is online, device tools still exposed with an error that says how to pair (server/agent/tools/index.js:244-248)
- evidence: read-in-code
- source: server/agent/tools/index.js:234-296; server/config.js:60 (builtins)
- distinctive: a disabled tool is removed from the tool list rather than refused at run time

### covo.device-pair — Pair a computer to the server
- category: setup
- user: owner who wants the agent to use a PC or VPS-hosted machine
- surface: web, cli
- trigger: Settings → Devices → Pair a device
- steps: 1. Name the device 2. Copy token and install command (Windows, macOS or Linux) 3. Run device runner 4. Device shows online
- result: device connects via `/device` WebSocket
- failure cases: bad token closes socket with 4401; revoking disconnects
- evidence: read-in-code (routes, server/index.js:59-64, device runner ALLOW list); commands claimed-in-docs
- source: server/routes.js:315-325; server/index.js:59-64; device/covo-device.js:33; docs/DEVICES.md
- distinctive: the device runner connects out, so the computer needs no open port

### covo.device-allowlist — Limit which tools a paired device exposes
- category: setup
- user: owner
- surface: cli
- trigger: device runner start with `--allow` / `COVO_ALLOW` / config
- steps: 1. Set allow list (default: run_command, read_file, write_file, list_dir, system_info, open, screenshot, desktop_notify)
- result: only listed tools execute on that device
- failure cases: unlisted tool refused by the runner with "Tool ... is disabled on this device" (device/covo-device.js:61)
- evidence: read-in-code
- source: device/covo-device.js:33; device/tools.js:148-152
- distinctive: the allow list is enforced on the device, not only on the server

### covo.device-rename-and-revoke — Rename or revoke a device
- category: recover
- user: owner
- surface: web, api
- trigger: rename or ✕ in device list
- steps: 1. Rename, or revoke 2. Device disconnected and token invalid
- result: list refreshed
- failure cases: none
- evidence: read-in-code
- source: server/routes.js:324-325; server/auth.js:96-110
- distinctive: nothing

### covo.run-command-on-device — Run a shell command on a device
- category: decide
- user: agent needing to run a command
- surface: web, cli
- trigger: agent calls `run_command`
- steps: 1. Approval card shows command (default "ask") 2. Approve 3. Command runs on device (PowerShell on Windows, bash elsewhere) 4. Exit code, stdout, stderr returned
- result: output to agent
- failure cases: command timeout default 120 s; "blocked" category refuses; no device → error text
- evidence: read-in-code
- source: server/agent/tools/index.js:250-257; server/agent/policy.js:14, 29-31; server/config.js:37 (approvals)
- distinctive: the device tool itself is the one that runs; the server only decides and forwards

### covo.file-read-write-on-device — Read, list and write files on a device
- category: decide
- user: agent working with files
- surface: web
- trigger: agent calls `read_file`, `list_dir`, `write_file`
- steps: 1. Reads run automatically 2. Writes ask (default) 3. Result returned
- result: content or listing
- failure cases: none seen beyond the approval gate
- evidence: read-in-code
- source: server/agent/tools/index.js:258-272; server/config.js:37
- distinctive: relative paths resolve from the device work folder (tools/index.js:259)

### covo.device-screen-and-open — Screenshot, open an app and notify on a device
- category: other
- user: agent controlling the desktop
- surface: desktop
- trigger: agent calls `screenshot`, `open`, `desktop_notify`
- steps: 1. Screenshot returns the image 2. Open asks (device category) 3. Desktop notification auto
- result: image, opened thing, or notification on the device
- failure cases: no display or screenshot tool returns "Screenshot not available on this machine" (device/tools.js:120)
- evidence: read-in-code
- source: server/agent/tools/index.js:276-279; device/tools.js:120
- distinctive: screenshots are returned into the conversation as images

### covo.http-request — Make an HTTP request from the server
- category: decide
- user: agent calling an API or webhook
- surface: web, api
- trigger: agent calls `http_request`
- steps: 1. GET runs as network (auto) 2. Other methods are treated as messages (ask) 3. Response body truncated to 40 KB and HTML stripped
- result: status and body
- failure cases: 30 s timeout
- evidence: read-in-code
- source: server/agent/tools/index.js:282-296; server/agent/policy.js:22
- distinctive: any non-GET request is classed with messages, so it always asks under the default table

### covo.session-password-change — Change password
- category: setup
- user: owner
- surface: web, desktop
- trigger: Settings → Security & access → Change password
- steps: 1. Enter current and new password 2. Save 3. Other sessions are signed out
- result: password updated; this session stays signed in
- failure cases: wrong current password → 401 (not on desktop)
- evidence: read-in-code; "others signed out" read-in-code via `setPassword` → revoke; desktop bypass read-in-code
- source: server/routes.js:372-379; server/auth.js:20-27
- distinctive: on desktop, "Set password" needs no current password (server/routes.js:374-375)

### covo.session-list-and-revoke — Manage signed-in sessions and sign out others
- category: recover
- user: owner who lost a device
- surface: web
- trigger: Security list, Sign out per session or "Sign out others"
- steps: 1. View sessions 2. Revoke one or all others
- result: those cookies are invalid
- failure cases: none
- evidence: read-in-code
- source: server/routes.js:371, 380-381; server/auth.js:50-76
- distinctive: nothing

### covo.api-token — Create and use an API token
- category: setup
- user: developer scripting against Covo
- surface: api
- trigger: Settings → Security & access → API tokens
- steps: 1. Name token 2. Copy (shown once) 3. Send `Authorization: Bearer …`
- result: API calls authorised without cookie
- failure cases: invalid token → 401 "Not signed in"
- evidence: read-in-code; curl example claimed-in-docs (docs/USER_FLOWS.md:161)
- source: server/routes.js:28-33, 382-383; server/index.js:33
- distinctive: a Bearer token is accepted on every non-public route (server/index.js:33)

### covo.export-backup — Export full backup (JSON)
- category: other
- user: owner moving data
- surface: web, mobile
- trigger: Settings → Data → Export
- steps: 1. Tap Export 2. JSON saved
- result: file with settings and full DB, including secrets
- failure cases: none seen
- evidence: read-in-code
- source: server/routes.js:386-390
- distinctive: the route uses raw `getSettings()` (server/routes.js:388), not the masked `publicSettings()`, so provider keys are written into the file; the secret path list is at server/config.js:80 and is not applied here

### covo.export-thread-markdown — Export thread as Markdown
- category: other
- user: owner
- surface: web, mobile
- trigger: Settings → Data → Export thread
- steps: 1. Tap Export 2. Markdown file with topics, approvals, artifacts and emails
- result: readable document
- failure cases: none
- evidence: read-in-code
- source: server/routes.js:391-409
- distinctive: wiki links are flattened for export (routes.js:402)

### covo.import-backup — Import a backup
- category: recover
- user: owner restoring
- surface: web, mobile
- trigger: Settings → Data → Import
- steps: 1. Choose JSON backup 2. Confirm 3. Current conversation replaced
- result: DB and settings replaced; reload
- failure cases: file without `db` and `settings` returns 400 "Not a Covo backup file"
- evidence: read-in-code; confirm claimed-in-docs
- source: server/routes.js:411-420
- distinctive: replaces everything including settings, then reloads MCP

### covo.reset-scopes — Reset conversation, demo or everything
- category: recover
- user: owner
- surface: web
- trigger: Settings → Data → clear conversation / restart demo / erase everything (with confirm)
- steps: 1. Pick scope 2. Confirm
- result: conversation cleared, demo restarted, or settings and data reset
- failure cases: none
- evidence: read-in-code
- source: server/routes.js:421-429
- distinctive: "conversation" scope goes through `clearConversation`, which also drops approvals (see covo.clear-conversation-approvals)

### covo.clear-conversation-approvals — Clearing the conversation drops all approvals
- category: recover
- user: owner clearing the chat
- surface: web
- trigger: clear conversation
- steps: 1. Confirm clear 2. Feed, transcript, topics and approvals removed
- result: pending approvals gone too
- failure cases: the filter keeps approvals only when `status === 'pending' && false`, which is never true, so all approvals are removed (server/agent/core.js:295)
- evidence: read-in-code (a pending approval removed by code reading; not run)
- source: server/agent/core.js:290-296
- distinctive: a pending approval can disappear with the chat history, which is an apparent logic slip worth verifying

### covo.delete-feed-item — Delete one message from the feed
- category: other
- user: owner
- surface: web, api
- trigger: delete on a bubble (UI not verified)
- steps: 1. Delete 2. Item removed and broadcast
- result: message removed from view
- failure cases: unknown id still returns ok
- evidence: read-in-code (route)
- source: server/routes.js:151-155
- distinctive: nothing

### covo.logs-view — Server log view
- category: other
- user: developer or owner debugging
- surface: web, api
- trigger: Settings → Developer → log, or GET /api/logs
- steps: 1. Open log 2. Read lines
- result: recent server log
- failure cases: none
- evidence: read-in-code (route); UI claimed-in-docs (docs/USER_FLOWS.md:163)
- source: server/routes.js:432; web/js/components/settings/sections.js
- distinctive: nothing

### covo.developer-mode — Developer mode
- category: other
- user: developer
- surface: web
- trigger: Settings → Developer
- steps: 1. Turn on 2. Tool calls and token use shown in thread 3. Raw settings editor and request overrides JSON
- result: extra detail in thread
- failure cases: none
- evidence: claimed-in-docs (docs/USER_FLOWS.md:163); Developer section exists in SECTIONS (web/js/components/Settings.js:21)
- source: web/js/components/Settings.js:21; docs/USER_FLOWS.md:163
- distinctive: nothing

### covo.check-for-updates — Check for updates
- category: other
- user: owner
- surface: web, desktop
- trigger: About → Check for updates (only when tapped)
- steps: 1. Tap 2. Client requests GitHub latest release 3. Download link if newer
- result: version status
- failure cases: GitHub errors show as status
- evidence: read-in-code
- source: web/js/components/settings/sections.js:633-649; web/js/brand.js:7
- distinctive: the app never calls GitHub unless the user taps (claimed-in-docs, docs/USER_FLOWS.md:164)

### covo.about-and-legal — About, legal and licences
- category: other
- user: anyone
- surface: web, desktop
- trigger: About tab, or Terms / Privacy / Trademarks / Licences links
- steps: 1. Open About 2. Open legal text in-app
- result: plain-text documents
- failure cases: only whitelisted names served (404 otherwise)
- evidence: read-in-code
- source: server/routes.js:334-339; web/js/components/Legal.js
- distinctive: legal documents are plain text served from repo root files (routes.js:335)

### covo.feedback-and-bug-report — Send feedback or report a bug
- category: other
- user: user with a problem
- surface: web, desktop
- trigger: About → Send feedback / Report a bug, or desktop Help menu
- steps: 1. Tap 2. GitHub issue page opens in the browser
- result: new issue form
- failure cases: none
- evidence: read-in-code (desktop menu); web About links claimed-in-docs (docs/USER_FLOWS.md:164)
- source: desktop/src/main.cjs:146-147
- distinctive: security reports route through SECURITY.md (claimed-in-docs, docs/USER_FLOWS.md:164)

### covo.pwa-install — Install as an app (PWA)
- category: setup
- user: phone or desktop browser user
- surface: web, mobile
- trigger: Install app in account sheet (when available)
- steps: 1. Tap Install 2. Browser installs the PWA 3. Enable Web Push there
- result: standalone app with lock-screen notifications
- failure cases: install not offered on insecure origins or browsers that do not support it (not verified)
- evidence: read-in-code (service worker and manifest); install button claimed-in-docs (docs/USER_FLOWS.md:53)
- source: web/manifest.webmanifest; web/sw.js; web/js/push.js:7-24
- distinctive: nothing

### covo.android-connect-server — Android app connects to your own server
- category: setup
- user: Android user with a self-hosted server
- surface: mobile
- trigger: Settings → Devices → server address → Connect
- steps: 1. Enter server URL 2. Connect 3. Covo app runs against the remote server
- result: remembered server
- failure cases: "Use on this device instead" returns to the local edition
- evidence: read-in-code (capacitor config); UI claimed-in-docs (docs/USER_FLOWS.md:210-211)
- source: mobile/capacitor.config.json:7-11 (`cleartext: true`, `allowNavigation: ["*"]`); docs/USER_FLOWS.md:210
- distinctive: the Android WebView is allowed to navigate anywhere and to use cleartext HTTP (mobile/capacitor.config.json:7-11)

### covo.android-local-edition — Android and browser run the whole server in the page
- category: setup
- user: owner with no server
- surface: mobile, web
- trigger: opening the app or browser edition with no remote server
- steps: 1. Onboarding without password 2. Data stays on device (IndexedDB) 3. Shell, files and device tools are off on first run
- result: fully local agent with reduced tools
- failure cases: features needing a real server are hidden (security, commands, SMTP)
- evidence: read-in-code
- source: standalone/entry.js:5-15; docs/USER_FLOWS.md:209, 215; docs/EDITIONS.md:10
- distinctive: the browser edition boots the unmodified server core in the page, with first-run tools disabled (standalone/entry.js:10-15)

### covo.android-external-links-and-save — Android external links and file save
- category: other
- user: Android user
- surface: mobile
- trigger: external link tapped, or file export
- steps: 1. Link opens in browser or mail app 2. Export saves to Downloads
- result: native hand-off
- failure cases: none seen
- evidence: read-in-code (bridge methods openExternal, saveFile); behaviour claimed-in-docs
- source: mobile/android/app/src/main/java/app/covo/mobile/MainActivity.java:70-100
- distinctive: a JavaScript bridge (`CovoBridge`) carries file saves as base64 (MainActivity.java:86-87)

### covo.server-start-and-port — Start the server
- category: setup
- user: owner self-hosting
- surface: cli
- trigger: `start.sh` / `start.bat` / `npm start` / Docker / VPS / Windows service
- steps: 1. Run start script 2. Server listens on port 8787 by default, host 0.0.0.0 3. Open URL
- result: server running with scheduler, MCP and Telegram started
- failure cases: none seen
- evidence: read-in-code
- source: server/index.js:17-18, 85-95; start.sh; docker/docker-compose.yml:14; docker/Caddyfile:3
- distinctive: Caddy in front gives HTTPS for Web Push (docker/Caddyfile)

### covo.cli-reset-password — Reset password from the command line
- category: recover
- user: operator who lost the password
- surface: cli
- trigger: `npm run reset-password -- <new>`
- steps: 1. Run with new password 2. Confirm
- result: password changed; all sessions signed out
- failure cases: no argument prints usage and exits 1
- evidence: read-in-code
- source: server/cli.js:1-11; server/auth.js:20-27
- distinctive: recovery is local-only, no email reset path exists in code

### covo.docker-deploy — Deploy with Docker and Caddy
- category: setup
- user: operator on a VPS
- surface: cli
- trigger: `docker compose up`
- steps: 1. Set env 2. Start 3. Caddy terminates HTTPS
- result: server reachable over HTTPS
- failure cases: not run
- evidence: read-in-code (files only; not run)
- source: docker/docker-compose.yml; docker/Caddyfile; docker/Dockerfile
- distinctive: nothing

### covo.proactive-setting — "Proactive" agent setting
- category: alerted
- user: owner
- surface: server
- trigger: setting `agent.proactive` (default true)
- steps: none found — the setting has no reader under server/ or web/js/
- result: none found
- failure cases: none found
- evidence: read-in-code (grep for `.proactive` returned no reader)
- source: server/config.js:56; server/agent/prompt.js:16 (the prompt tells the agent to be proactive regardless)
- distinctive: the proactive behaviour is entirely prompt text, with the setting unused

### covo.usage-and-cost — Usage and token tracking
- category: other
- user: owner watching spend
- surface: web
- trigger: bootstrap loads `usage`; Developer mode shows tokens
- steps: none verified in UI
- result: usage stored in DB
- failure cases: none
- evidence: read-in-code (bootstrap carries usage: server/routes.js:118); UI claimed-in-docs (docs/USER_FLOWS.md:163)
- source: server/routes.js:118
- distinctive: nothing

## Inventory coverage
- Auth: setup, password sign-in, lockout -> covo.first-run-setup, covo.sign-in-password, covo.cli-reset-password
- Desktop trusted launch key (`/api/auth/desktop`) -> covo.first-run-setup
- Chat send / stop / feed delete -> covo.send-chat-message, covo.stop-turn, covo.delete-feed-item
- Uploads (`/api/uploads`, `/uploads/:file`) -> covo.attach-files
- Dictation and voice mode (Web Speech) -> covo.dictate-text, covo.voice-mode
- Topics (`PATCH /api/topics/:id`, `set_topic`) -> covo.topic-threads, covo.topic-edit
- Orb states and tap -> covo.orb-status
- WebSocket `/ws` -> covo.live-updates-websocket
- Approvals (`/api/approvals/:id`, `request_approval`, policy table, expiry) -> covo.approval-approve, covo.approval-decline, covo.approval-expiry, covo.approval-policy, covo.request-approval-tool
- Email (`draft_email`, `send_email`, `/api/emails/:id`, SMTP, mailto) -> covo.email-draft-send-smtp, covo.email-send-from-telegram, covo.email-dismiss
- Artifacts (`/api/artifacts`, `/a/:id`, download, `create_artifact`, `update_artifact`, `read_artifact`) -> covo.open-artifact, covo.artifact-versions, covo.artifact-pin, covo.artifact-ask-for-changes, covo.artifact-download, covo.artifact-delete, covo.make-from-template, covo.make-filter
- Tasks (`/api/tasks*`, `create_task`, `message_task`, `update_task`, `report_to_user`, `ask_user`, `complete_task`) -> covo.background-task-create, covo.task-steer, covo.task-pause-resume-cancel, covo.task-retry, covo.task-ask-user, covo.task-report-and-complete, covo.task-delete
- Routines (`/api/routines*`, scheduler, `schedule_routine`, `delete_routine`, morning brief) -> covo.routine-scheduled-run, covo.routine-create-edit, covo.routine-run-now, covo.routine-delete, covo.morning-brief, covo.agent-schedules-routine
- Notifications (Web Push, `/api/push/*`, ntfy, quiet hours, toast, `notify` tool) -> covo.push-notification-lock-screen, covo.notify-test, covo.ntfy-notification, covo.quiet-hours, covo.in-app-toast
- Desktop tray, menu, login item, LAN access -> covo.desktop-tray-background, covo.desktop-tray-menu, covo.desktop-phone-access, covo.desktop-start-at-login
- Telegram (pairing, chat, mirror, approvals, uploads, /stop, /status) -> covo.telegram-pair, covo.telegram-chat-and-status, covo.telegram-mirror, covo.telegram-approval-buttons, covo.telegram-upload, covo.stop-turn
- Memory (`/api/memory*`, `remember`, `forget`) -> covo.memory-manage
- System prompt presets and editor -> covo.system-prompt-edit
- Model providers (Claude, OpenAI-compatible, test connection, `/api/models`) -> covo.model-claude, covo.model-openai-compatible
- Appearance, themes, language, agent name -> covo.theme-and-appearance, covo.language-and-rtl, covo.agent-rename
- Autonomy, step budget, concurrency, progress bubbles -> covo.autonomy-and-steps, covo.progress-bubbles
- MCP (`/api/mcp*`, `mcp.js`) -> covo.mcp-connect, covo.mcp-reload
- Built-in tool toggles -> covo.builtin-tools-toggle
- Device pairing, runner allow-list, revoke/rename (`/device`, `/api/devices*`) -> covo.device-pair, covo.device-allowlist, covo.device-rename-and-revoke
- Device tools: `run_command`, `read_file`/`list_dir`/`write_file`, `screenshot`/`open`/`desktop_notify`, `http_request` -> covo.run-command-on-device, covo.file-read-write-on-device, covo.device-screen-and-open, covo.http-request
- Security (password change, sessions, API tokens, Bearer) -> covo.session-password-change, covo.session-list-and-revoke, covo.api-token
- Data (export JSON, export Markdown, import, reset scopes, clear conversation) -> covo.export-backup, covo.export-thread-markdown, covo.import-backup, covo.reset-scopes, covo.clear-conversation-approvals
- Developer (logs, dev mode) and usage -> covo.logs-view, covo.developer-mode, covo.usage-and-cost
- About, updates, feedback, legal -> covo.check-for-updates, covo.feedback-and-bug-report, covo.about-and-legal
- PWA install -> covo.pwa-install
- Android shell, bridge, server connect, local edition -> covo.android-connect-server, covo.android-local-edition, covo.android-external-links-and-save
- Browser edition boot -> covo.android-local-edition
- Server start, port, Docker/Caddy -> covo.server-start-and-port, covo.docker-deploy
- Demo story -> covo.demo-scripted-story
- `agent.proactive` setting -> covo.proactive-setting (no reader found)

## Not explored
- Agent internals: loop, context building, prompt body text, the `progressBubbles`/`proactive` wiring beyond the grep, approval resume after restart (server/agent/*.js) — only the entry points were read
- Provider adapters: server/agent/providers/anthropic.js and openai.js (fallbacks, caching, server-side web tools, error mapping) — not opened
- Demo script content and timing (web/js/demo/content.js, engine.js, server/agent/demo-host.js) — not opened beyond the entry points
- Full web UI components (Feed, Cards, Tasks, Make viewer, Overview panel, Orb, Auth, Composer detail, i18n strings, Legal) — only the specific lines cited were read; no UI was run or rendered
- Service worker web/sw.js and web/js/push.js beyond registration
- Device runner internals (device/covo-device.js reconnect, device/tools.js file paths) and desktop/scripts, desktop/src/preload.cjs
- Telegram-side handling of `em:` send semantics beyond what is cited; no live bot test
- SMTP path (server/email.js) only read in part; no mail sent
- Android: MainActivity beyond the bridge, Capacitor build, Gradle files; mobile/ NOT built
- Packaging, CI and release (.github/workflows, scripts/*, docker build, Windows service and VPS install scripts, brand/)
- Tests (test/*.js) — not read
- Docs other than USER_FLOWS, EDITIONS, DEVICES and README feature list (ARCHITECTURE, API, SYSTEM_PROMPT, DESIGN_SYSTEM, DEPLOY_*)
- Runtime behaviour: nothing was run, installed or started; all evidence is static reading
- Claims marked claimed-in-docs were not checked against running code

