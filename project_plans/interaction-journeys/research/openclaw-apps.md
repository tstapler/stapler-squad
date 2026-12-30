# OpenClaw — apps and control surfaces
Source: https://github.com/openclaw/openclaw @ d881966a38787cd6afa4064c81b8c82c00aaeb14 · Licence: MIT (LICENSE) · Surfaces: web, desktop, mobile, cli, chat-app, voice, api

Evidence key: `read-in-code` = I opened the source file cited. `claimed-in-docs` = I read the doc page only; behaviour not verified in code.

## Journeys

### openclaw-app.onboard-cli-quickstart — CLI onboarding (Quick start)
- category: setup
- user: new user on a server, laptop or WSL2 host
- surface: cli
- trigger: `openclaw onboard` (or `openclaw setup`)
- steps: 1. Accept security guide link. 2. Choose Quick start. 3. Wizard detects configured models, API-key env vars, local AI CLIs, and Ollama/LM Studio models on the Gateway host (never downloads). 4. Model verified with a real completion. 5. Workspace, Gateway service, channels, agents, plugins configured.
- result: working local Gateway with a model connected
- failure cases: Gemini CLI and Antigravity not auto-detected; Quick start skips memory import and app recommendations
- evidence: claimed-in-docs
- source: docs/start/onboarding.md (Which path should I use?, Guided default); docs/cli/index.md:15-18
- distinctive: onboarding verifies the model before configuring anything else

### openclaw-app.onboard-custom-setup — Custom onboarding
- category: setup
- user: user who wants to choose telemetry and access level
- surface: cli
- trigger: Custom setup in the guided wizard
- steps: 1. Confirm security notice. 2. Choose telemetry and access settings. 3. Optionally pick locale, memory embeddings, one agent or a team.
- result: configured install with chosen policy
- failure cases: not found
- evidence: claimed-in-docs
- source: docs/start/onboarding.md (Guided default, Memory embeddings, Locale, Choose one agent or a team)
- distinctive: "Choose one agent or a team" at setup time

### openclaw-app.setup-baseline — Config and workspace only
- category: setup
- user: scripter or admin who wants no interactive steps
- surface: cli
- trigger: `openclaw setup --baseline`
- steps: 1. Run command. 2. Config and workspace created. 3. Use `openclaw configure` later for parts.
- result: empty baseline install
- failure cases: not found
- evidence: claimed-in-docs
- source: docs/cli/index.md:15-18
- distinctive: nothing

### openclaw-app.onboard-non-interactive — Scripted onboarding
- category: setup
- user: CI or automation builder
- surface: cli
- trigger: `openclaw onboard --non-interactive`
- steps: 1. Provide values via flags/env. 2. Run. 3. Read JSON failure output.
- result: headless setup
- failure cases: JSON failure output on errors (docs/cli/index.md "JSON failures")
- evidence: claimed-in-docs
- source: docs/start/onboarding.md:18-28 (table row Automation); docs/cli/index.md:62-90 (Output modes)
- distinctive: nothing

### openclaw-app.connect-headless-node — Join a machine as a headless node
- category: setup
- user: owner adding a second machine
- surface: cli
- trigger: on the Gateway host, `openclaw devices join-code` (admin); then paste command on new machine
- steps: 1. Admin creates join code/URL. 2. Run pasted `openclaw connect` command on new machine. 3. Machine stays paired and runs as `openclaw node run`.
- result: new paired headless node
- failure cases: not found
- evidence: read-in-code (command registration: src/cli/connect-cli.ts:235) + claimed-in-docs for flow
- source: docs/cli/connect.md; src/cli/connect-cli.ts:235
- distinctive: one pasted command, no manual token copying (docs claim)

### openclaw-app.qr-mobile-pairing — Pair phone by QR
- category: setup
- user: owner with iOS or Android app
- surface: cli, mobile
- trigger: `openclaw qr` (flags `--setup-code-only`, `--remote`, `--limited`, `--voice-node`, `--url`)
- steps: 1. Run `openclaw qr`. 2. Scan QR or enter setup code in app. 3. App connects to Gateway.
- result: phone paired
- failure cases: not found
- evidence: read-in-code (src/cli/qr-cli.ts:188) + claimed-in-docs for flags
- source: docs/cli/qr.md; src/cli/qr-cli.ts:188
- distinctive: `--limited` and `--voice-node` pairing variants

### openclaw-app.pair-browser-code — Approve a browser by pairing code
- category: setup
- user: admin approving a new browser
- surface: cli
- trigger: `openclaw pair` while browser shows a pairing code
- steps: 1. Browser shows code. 2. Run `openclaw pair`, pass code. 3. Browser approved.
- result: browser device paired
- failure cases: not found
- evidence: read-in-code (src/cli/pair-cli.ts:111) + claimed-in-docs
- source: docs/cli/pair.md; src/cli/pair-cli.ts:111
- distinctive: nothing

### openclaw-app.control-ui-sign-in — Sign in to Control UI
- category: setup
- user: any operator
- surface: web
- trigger: open http://127.0.0.1:18789/ (or Tailscale/trusted-proxy URL)
- steps: 1. Paste Gateway secret (token or password). 2. Pair new browser on first connect. 3. Use Tailscale Serve identity or trusted proxy where configured.
- result: Control UI session
- failure cases: blank page (docs/web/control-ui/connect-and-pair); Windows firewall blocking LAN URL; new browser needs device pairing
- evidence: claimed-in-docs
- source: docs/web/control-ui.md ("Open it")
- distinctive: Tailscale Serve identity as a login option

### openclaw-app.control-ui-sidebar-sessions — Sessions and sidebar
- category: start
- user: operator switching between agent sessions
- surface: web
- trigger: open Control UI
- steps: 1. Pick agent in selector. 2. Choose session in sidebar, grouped by agent. 3. Drag to Pinned or custom groups. 4. Right-click for rename, fork, archive, delete.
- result: session selected or created
- failure cases: not found
- evidence: claimed-in-docs
- source: docs/web/control-ui/sessions-and-sidebar.md; docs/web/control-ui/chat.md:418
- distinctive: sidebar groups and pinning per session

### openclaw-app.command-palette — Command palette
- category: start
- user: keyboard user
- surface: web
- trigger: Cmd/Ctrl+K (sessions), Cmd/Ctrl+P, Cmd/Ctrl+Shift+P
- steps: 1. Open palette. 2. Search sessions, settings, plugins, commands. 3. Enter to run.
- result: jump to target
- failure cases: not found
- evidence: claimed-in-docs
- source: docs/web/control-ui/sessions-and-sidebar.md:318-326; docs/web/control-ui/chat.md:422
- distinctive: one palette spanning sessions, settings, plugins and commands

### openclaw-app.systems-workspace — Systems workspace
- category: watch
- user: operator checking system state
- surface: web
- trigger: `/systems` route or sidebar
- steps: 1. Open Systems. 2. View system state.
- result: system overview (detail not explored)
- failure cases: not found
- evidence: read-in-code (route exists: ui/src/app-route-paths.ts:90) + claimed-in-docs
- source: docs/web/control-ui/sessions-and-sidebar.md:142; ui/src/app-route-paths.ts:90
- distinctive: nothing

### openclaw-app.chat-rewind-fork — Rewind or fork from a message
- category: recover
- user: operator who wants to retry from an earlier point
- surface: web
- trigger: right-click one of your messages
- steps: 1. Choose Rewind to here or Fork from here. 2. Rewind returns session to before that message and restores text to composer. 3. Fork creates a separate session.
- result: rewound session or new fork
- failure cases: rewind restores chat context only; the doc says other side effects are not rewound (docs/web/control-ui/chat.md:429, text truncated in my read)
- evidence: claimed-in-docs
- source: docs/web/control-ui/chat.md:425-429; docs/web/control-ui/sessions-and-sidebar.md:258
- distinctive: rewind is chat-only, not a filesystem undo

### openclaw-app.side-chat — Side chat with current context
- category: steer
- user: operator who wants to ask about a running session without changing it
- surface: web
- trigger: side chat in Control UI or `/btw` in chat
- steps: 1. Ask question. 2. Model sees current chat context through last completed reply. 3. Answer not added to history.
- result: side answer
- failure cases: cannot see unsaved steps of a running task; usage reported to diagnostics not /usage cost
- evidence: claimed-in-docs
- source: docs/web/control-ui/chat.md:397; docs/tools/btw.md:1-32
- distinctive: side answers leave the session history clean

### openclaw-app.session-dashboard — Per-thread session dashboard
- category: watch
- user: operator tracking a long task
- surface: web, mobile
- trigger: Dashboard in side panel, or pin first widget
- steps: 1. Open board. 2. Pinned widgets (native reports or HTML widgets) show live data. 3. Board survives `/new` and `/reset`.
- result: live task board per thread
- failure cases: iOS shortcut needs Gateway capability `control-ui-dashboard-panels`
- evidence: claimed-in-docs (route exists: ui/src/pages/dashboards/)
- source: docs/web/dashboards.md:12-20; ui/src/pages/dashboards/dashboards-page.tsx
- distinctive: agent builds the dashboard on request; each thread owns its own board

### openclaw-app.dashboard-gallery — Browse dashboards
- category: watch
- user: operator finding boards across threads
- surface: web
- trigger: `/dashboards`
- steps: 1. Search by thread or author. 2. Filter and sort. 3. Select card to open thread.
- result: opened thread board
- failure cases: list refresh error, Retry button
- evidence: claimed-in-docs
- source: docs/web/dashboards.md:22-29
- distinctive: nothing

### openclaw-app.build-widget-by-asking — Ask agent for a widget
- category: watch
- user: operator wanting a custom chart or tool
- surface: web, chat-app
- trigger: chat prompt asking for a named widget
- steps: 1. Agent shows HTML widget in chat. 2. Pin to Dashboard (hover, Pin to dashboard). 3. Update later by name.
- result: pinned interactive widget
- failure cases: HTML changes need a new approval decision
- evidence: claimed-in-docs
- source: docs/web/dashboards.md:50-76; docs/tools/show-widget.md
- distinctive: widgets have stable names so the agent can update them by name

### openclaw-app.widget-permission-grants — Widget capability grants
- category: review
- user: operator deciding what a widget may reach
- surface: web
- trigger: widget declares net, data, actions or prompt capability
- steps: 1. Widget declares need. 2. Session permission mode decides: Full access (auto-grant), Auto-review (AI reviewer), Ask me (Allow/Reject card), Read only (reject). 3. Without a session mode, exec approval policy applies.
- result: granted or rejected capability
- failure cases: Read only rejects; Auto-review rejects anything it does not allow
- evidence: claimed-in-docs
- source: docs/web/dashboards.md:199-224
- distinctive: sandboxed widgets with declared, per-capability grants (net, data, actions, prompt) and no token exposure

### openclaw-app.portals — Portal (proxied dev server in browser)
- category: watch
- user: developer previewing an app the agent runs
- surface: web
- trigger: Control UI → Portals (`/portals`)
- steps: 1. Agent or user declares a dev server. 2. Portal proxies HTTP and WebSockets from Gateway host or cloud worker. 3. Expand, pin to rail, or make permanent. 4. Live reload works through proxy.
- result: app visible in browser tab
- failure cases: 502 waiting page; unreachable from browser; worker session has no portal tool; close a portal
- evidence: read-in-code (ui/src/pages/portals/portals-page.tsx, portal-directory.ts) + claimed-in-docs
- source: docs/gateway/portals.md:1-12, 77-146, 207-233; ui/src/pages/portals/portals-page.tsx
- distinctive: agent-declared dev servers with live reload proxied through Gateway; permanent portals survive restarts

### openclaw-app.meetings-library — Browse meeting notes
- category: review
- user: person reviewing a past meeting
- surface: web
- trigger: Pages → Meetings (`/meetings`)
- steps: 1. Search by title/ID or filter by provider, account, agent, UTC date. 2. Open Summary. 3. Switch to Transcript, search within. 4. Download Markdown or JSONL.
- result: read notes or export
- failure cases: browser export stops at 4 MiB (use CLI); access needs operator.read
- evidence: read-in-code (ui/src/pages/meetings/meetings-page.tsx, route.tsx exist) + claimed-in-docs
- source: docs/web/control-ui/settings.md:464-476; docs/cli/transcripts.md; ui/src/pages/meetings/route.tsx
- distinctive: live summary refreshed about every 5 minutes during capture

### openclaw-app.meeting-capture — Opt-in meeting capture
- category: setup
- user: admin enabling recording
- surface: web, cli, voice
- trigger: Settings → Communications → Meeting capture
- steps: 1. Admin sets transcripts.enabled / autoStart. 2. Join voice (does not record by itself). 3. Enabled permits capture; Armed means subscribed. 4. Stop saves final summary.
- result: saved transcript and summary
- failure cases: STT may incur provider cost; sources limited to Discord voice and Meet, Teams, Zoom plugins
- evidence: claimed-in-docs
- source: docs/web/control-ui/settings.md:476-478; docs/cli/transcripts.md
- distinctive: explicit Enabled vs Armed split; joining voice never records

### openclaw-app.lobsterdex — Lobster collection and pet
- category: other
- user: any operator (novelty / engagement feature)
- surface: web
- trigger: Settings → Lobsterdex (`/settings/lobsterdex`)
- steps: 1. Each lobster look is generated deterministically from a seed (palette, scale, accessory, antennae, personality). 2. Each new look is recorded in the dex with first-seen time and name. 3. Shiny variant is rolled at 1/512 per look.
- result: browsable collection, persisted in browser localStorage
- failure cases: dex is browser-local, not synced
- evidence: read-in-code (ui/src/components/lobster-dex.ts:1-60, lobster-pet-identity.ts:128-148, route at ui/src/app-route-paths.ts:64)
- source: ui/src/components/lobster-dex.ts; ui/src/components/lobster-pet-identity.ts:148; ui/src/pages/lobsterdex/lobsterdex-page.tsx
- distinctive: collectible pet with shiny rarity (1/512), palettes and lore, stored per browser

### openclaw-app.custodian-agent — Custodian operator agent
- category: recover
- user: operator with a broken or unconfigured install
- surface: web, chat-app, cli
- trigger: Custodian page (`/custodian`) or a Custodian-agent chat
- steps: 1. Custodian agent (set via `agents.defaults.systemAgent.agentId`) runs operational skills. 2. Gather config (secrets removed) and live state. 3. Mutate via `config set/patch`. 4. Repair with `doctor --lint`, `doctor --fix` only after approval. 5. Prove one real outcome. 6. Report.
- result: documented fix or blocker report
- failure cases: skill that cannot prove outcome reports blocker; Custodian skills invisible to other agents
- evidence: read-in-code (ui/src/pages/custodian/, ui/src/app-route-paths.ts) + claimed-in-docs for skills
- source: docs/tools/custodian-skills.md:1-64; ui/src/pages/custodian/custodian-actions.ts
- distinctive: agent-only skills with a five-step gather/mutate/repair/prove/report contract, four shipped skills (configure-channel, add-model-provider, diagnose-gateway, cloud-image-bake)

### openclaw-app.notifications-browser — Browser and desktop notifications
- category: alerted
- user: operator away from the screen
- surface: web, desktop
- trigger: approval request or finished reply
- steps: 1. Settings → Notifications. 2. Enable browser push or macOS native. 3. Choose categories. 4. Get push when a request arrives; badge counts requests since last view across devices.
- result: OS notification
- failure cases: browser without push support gets status only; permission denied troubleshooting
- evidence: claimed-in-docs
- source: docs/web/notifications.md:1-30
- distinctive: unread-style badge synced across devices signed into the same profile

### openclaw-app.mention-alerts — Mention alerts
- category: alerted
- user: team member mentioned by another person
- surface: web, chat-app
- trigger: another person mentions you in a shared thread
- steps: 1. Enable browser alerts for mentions. 2. Receive alert.
- result: browser alert
- failure cases: not found
- evidence: claimed-in-docs
- source: docs/web/notifications.md (Enabling browser alerts when another person mentions you)
- distinctive: nothing

### openclaw-app.ask-user — Agent asks the human a question
- category: decide
- user: operator who must make a choice or do a manual step
- surface: web, chat-app, cli, mobile
- trigger: agent calls `ask_user`
- steps: 1. Agent asks 1–3 questions. 2. Question panel/card (Control UI, TUI, mobile) or native buttons (Discord, Slack, Telegram) or plain text (others). 3. Answer resumes run.
- result: answer returned to agent
- failure cases: default timeout 900 s (clamped 30–3600); timeout or run stop ends wait; never answer with password or API key; hidden subagents and ACP sessions lack the tool
- evidence: read-in-code (tool name registered: src/agents/core-tool-facts.ts:156) + claimed-in-docs for behaviour
- source: docs/tools/ask-user.md:1-102; src/agents/core-tool-facts.ts:156
- distinctive: credentials routed away from the question channel

### openclaw-app.goal-session — Session goal with auto-continue
- category: schedule
- user: operator wanting the agent to keep working toward an objective
- surface: web, cli (TUI), chat-app
- trigger: `/goal` command or Goal composer in Control UI
- steps: 1. Set one objective. 2. Agent starts another turn after each one finishes. 3. Stops on completion, blocker, or token budget (e.g. 12k/50k). 4. Resume starts fresh budget.
- result: goal completed, blocked, or budget_limited
- failure cases: budget_limited status; not a cron job; does not survive `/reset` (not verified)
- evidence: claimed-in-docs
- source: docs/tools/goal.md:1-103
- distinctive: auto-continuation loop with token budget, survives restarts

### openclaw-app.code-mode — Code Mode tool workspace
- category: other
- user: operator on a model that benefits from fewer tool schemas
- surface: api, chat-app
- trigger: agent run with `auto` (default), or Settings → Agents → Tools → Code Mode
- steps: 1. Model sees `exec` and `wait` only. 2. Writes a short JS program that calls other tools. 3. Permissions, approvals and hooks still apply per call.
- result: same tools, fewer prompt tokens (claimed)
- failure cases: auto mode only uses listed preferred models
- evidence: claimed-in-docs (also extensions/code-mode-quickjs/ exists, not read)
- source: docs/tools/code-mode.md:1-30
- distinctive: tool-calling compressed into a JS workspace

### openclaw-app.show-widget-chat — Inline HTML widget in chat
- category: watch
- user: operator who wants a visual or interactive answer
- surface: web, chat-app, mobile
- trigger: agent tool use `show_widget`-style (see docs)
- steps: 1. Agent renders HTML in chat. 2. Interacts within sandbox. 3. Pin to dashboard.
- result: visible interactive widget
- failure cases: unsupported chat surfaces
- evidence: claimed-in-docs
- source: docs/tools/show-widget.md:23-233
- distinctive: design system and fonts built into widget rules

### openclaw-app.computer-use — Agent controls a desktop
- category: steer
- user: operator delegating a GUI task
- surface: desktop, mobile
- trigger: agent uses `computer` tool with vision model
- steps: 1. Choose provider (macOS: Peekaboo default or CUA; Windows/Linux: experimental cua-computer plugin). 2. Agent sees and acts on Gateway or paired node desktop. 3. Take control in Desktop panel to pause agent input.
- result: task done on desktop
- failure cases: failed CUA action never retried through Peekaboo; cloud sessions use session's own desktop
- evidence: claimed-in-docs
- source: docs/nodes/computer-use.md (intro, Taking control)
- distinctive: human takeover pauses agent input but keeps screen view

### openclaw-app.desktop-view-on-phone — View and take control of desktop from phone
- category: steer
- user: operator away from desk
- surface: mobile
- trigger: ask agent to show desktop, or agent opens it for a manual step
- steps: 1. View-only desktop opens in conversation. 2. Tap Take control. 3. Ask agent to resume.
- result: remote desktop control handoff
- failure cases: needs Screen Sharing (macOS), TightVNC (Windows), or TigerVNC (Linux) on same desktop
- evidence: claimed-in-docs
- source: docs/nodes/computer-use.md ("Show the desktop on a phone")
- distinctive: agent-initiated screen share with explicit handoff

### openclaw-app.node-device-commands — Phone and device data commands
- category: steer
- user: operator asking agent for device data
- surface: mobile, api
- trigger: `openclaw nodes invoke --command device.status` or agent `nodes` tool
- steps: 1. Pick command family (device status/apps/permissions, notifications, photos, contacts, calendar, reminders, call log, motion). 2. Read-only default. 3. Dangerous writes (contacts.add, calendar.add, reminders.add) need `gateway.nodes.commands.allow`.
- result: device data or created entry
- failure cases: device.apps off by default; capability-gated sensors; reminders need current listId
- evidence: claimed-in-docs
- source: docs/nodes/device-commands.md:98-140
- distinctive: writes to personal data gated behind explicit allowlist; Android SMS and call log search

### openclaw-app.node-camera-and-ptz — Camera capture and macOS PTZ
- category: steer
- user: operator using a paired camera
- surface: mobile, desktop, api
- trigger: `camera` node command or agent tool
- steps: 1. Capture photo or video on paired node. 2. On macOS with supported camera, control pan-tilt-zoom.
- result: image or PTZ move
- failure cases: not found beyond doc
- evidence: claimed-in-docs (native source dir apps/macos/Sources/OpenClawCameraPTZNative/ exists)
- source: docs/nodes/camera.md; apps/macos/Sources/
- distinctive: physical PTZ control of a camera from an agent

### openclaw-app.active-computer-presence — Presence-based alert routing
- category: alerted
- user: Mac user with several nodes
- surface: desktop
- trigger: most recently used Mac
- steps: 1. OpenClaw app activity marks Mac active. 2. Optional system-wide detection counts mouse/keyboard. 3. Node connection alerts route to that Mac.
- result: alert delivered to the active computer
- failure cases: hint, not proof of sender
- evidence: claimed-in-docs
- source: docs/nodes/presence.md:1-20
- distinctive: alert routing by which computer you last used

### openclaw-app.talk-mode — Continuous voice conversation (Talk)
- category: steer
- user: person talking to the agent hands-free
- surface: voice, mobile, desktop, web
- trigger: Talk on iOS/Android/macOS/Watch; Talk in Control UI chat
- steps: 1. Client listens (native STT or realtime WebRTC/relay). 2. Sends to agent. 3. Speaks reply via `talk.speak`. 4. Stop Talk to cancel.
- result: spoken reply
- failure cases: Gateway starting → Thinking… and retries; code-heavy replies spoken as short pointer message
- evidence: claimed-in-docs
- source: docs/nodes/talk.md:10-32 (per-client table)
- distinctive: transport differs per client (WebRTC to OpenAI on iOS, Opus over UDP on Watch, Gateway relay elsewhere); Watch has separate Talk to Claw

### openclaw-app.control-ui-dictation — Dictate into composer
- category: steer
- user: operator typing by voice in browser
- surface: web, voice
- trigger: dictation control in Control UI
- steps: 1. Start recording. 2. Stop. 3. Text inserted after final transcript.
- result: text in draft
- failure cases: if final transcript fails, keeps partial text; cancel or switch draft discards it
- evidence: claimed-in-docs
- source: docs/nodes/talk.md:30-32
- distinctive: nothing

### openclaw-app.voice-wake-global — Global wake words
- category: setup
- user: owner setting wake words for all nodes
- surface: voice, mobile, desktop
- trigger: Settings → Talk wake-word editor (Control UI); toggle in macOS/iOS/Android
- steps: 1. Edit one Gateway-owned word list. 2. Every connected client gets change. 3. Local toggle enables listening per device.
- result: wake word active on device
- failure cases: Android needs on-device speech recognition; macOS needs 26+
- evidence: claimed-in-docs
- source: docs/nodes/voicewake.md:1-30
- distinctive: one wake-word list owned by Gateway, not per node

### openclaw-app.swabble-wake-daemon — Local wake-word hook daemon (macOS)
- category: alerted
- user: macOS power user
- surface: voice, desktop, api
- trigger: swabble CLI daemon on macOS 26
- steps: 1. Speech.framework listens on-device. 2. Wake word "clawd" (alias "claude"). 3. Run configured command hook with prefix, cooldown, min_chars, timeout. 4. Optional file transcription to TXT/SRT.
- result: command hook fired
- failure cases: requires macOS 26
- evidence: read-in-code (apps/swabble/README.md:1-12)
- source: apps/swabble/README.md
- distinctive: local-only wake word that runs arbitrary shell hooks

### openclaw-app.voice-call-telephony — Phone calls (outbound and inbound)
- category: other
- user: owner or agent calling/answering phone
- surface: voice, api, cli
- trigger: voice-call plugin: agent tool, `openclaw voicecall`, Gateway RPC, or inbound phone webhook
- steps: 1. Pick provider Twilio, Telnyx, or Plivo (mock for test). 2. Place or accept call with optional realtime voice and streaming transcription. 3. Inbound policy and per-number routing decide handling. 4. Webhook security checks signatures.
- result: call completed with transcript
- failure cases: webhook signature failures, silent calls, Meet dial-in (troubleshooting page)
- evidence: read-in-code (providers dir: extensions/voice-call/src/providers/{twilio,telnyx,plivo,mock}; webhook-security.ts) + claimed-in-docs
- source: docs/plugins/voice-call.md; extensions/voice-call/src/providers/; extensions/voice-call/src/webhook-security.ts
- distinctive: telephony via three carriers with realtime model voice and per-number routing

### openclaw-app.talk-voice-select — Pick a Talk voice from chat
- category: setup
- user: user changing the voice
- surface: chat-app, voice
- trigger: `/voice` slash command
- steps: 1. List or set Talk voice. 2. Applies to next Talk reply.
- result: voice changed
- failure cases: not found
- evidence: claimed-in-docs
- source: docs/plugins/reference/talk-voice.md (Surface: `/voice`)
- distinctive: nothing

### openclaw-app.ios-talk-to-claw-watch — Apple Watch one-turn talk
- category: steer
- user: iPhone and Watch owner
- surface: mobile, voice
- trigger: Talk to Claw on Watch
- steps: 1. Dictate on Watch. 2. Relayed through paired iPhone. 3. Reply read aloud.
- result: one spoken turn
- failure cases: unsupported configurations fail with no relay fallback (standalone WebRTC mode)
- evidence: claimed-in-docs
- source: docs/nodes/talk.md:18,22-24; docs/platforms/ios.md:223-228
- distinctive: Watch works without the phone via WebRTC/Opus/UDP (standalone voice)

### openclaw-app.ios-healthkit-summary — Privacy-gated HealthKit summaries
- category: other
- user: iPhone owner
- surface: mobile
- trigger: agent invokes iOS HealthKit summary command
- steps: 1. Enable HealthKit feature. 2. Agent requests summary. 3. Node returns privacy-gated summary.
- result: health summary
- failure cases: not found
- evidence: claimed-in-docs (native source apps/ios/Sources/Health/ exists)
- source: docs/platforms/ios-healthkit.md; apps/ios/Sources/Health/
- distinctive: health data only as gated summaries

### openclaw-app.android-node-app — Android companion node
- category: setup
- user: Android owner
- surface: mobile
- trigger: install app, pair
- steps: 1. Pair via QR or code. 2. Chat and voice in app. 3. Connection recovery. 4. Device commands (SMS, call log, notifications list).
- result: phone as node
- failure cases: SMS and call-log commands need app permissions (not verified)
- evidence: claimed-in-docs (apps/android/app and wear modules present)
- source: docs/platforms/android.md; docs/nodes/device-commands.md:72-97; apps/android/
- distinctive: Android-only notifications.list and callLog.search commands; Wear OS module

### openclaw-app.macos-menu-bar — macOS menu bar app
- category: setup
- user: Mac owner
- surface: desktop
- trigger: install OpenClaw.app
- steps: 1. Guided onboarding on first run. 2. Local, direct remote, or SSH Gateway. 3. Menu bar status and controls. 4. Optional native notifications and computer-use provider.
- result: local or remote Gateway from menu bar
- failure cases: macOS 26 requirement for some features; code signing for TCC grants
- evidence: read-in-code (apps/macos/Sources/ directories: OpenClaw, OpenClawIPC, OpenClawDiscovery, OpenClawCameraPTZNative) + claimed-in-docs
- source: docs/platforms/macos.md; docs/install/... ; apps/macos/Sources/
- distinctive: mac app doubles as local node, TTS (macos-mlx-tts) and camera PTZ host

### openclaw-app.linux-tauri-desktop — Linux and Windows desktop (Tauri)
- category: setup
- user: Linux desktop user
- surface: desktop
- trigger: install Linux app
- steps: 1. Discover nearby Gateways over Bonjour. 2. Install CLI if local setup needs it. 3. Gateway service managed by `openclaw gateway`. 4. Open Control UI; browser tabs per conversation.
- result: desktop shell on Gateway
- failure cases: Windows stable download paused; source-build requirements
- evidence: read-in-code (apps/linux/README.md) + claimed-in-docs
- source: apps/linux/README.md; docs/platforms/linux.md
- distinctive: conversation-scoped browser tabs inside the desktop shell

### openclaw-app.windows-hub — Windows Hub (native desktop)
- category: setup
- user: Windows user
- surface: desktop
- trigger: install Windows Hub
- steps: 1. Install native PowerShell CLI or WSL2. 2. Use Windows Hub as recommended desktop app.
- result: desktop/terminal runtime
- failure cases: source for Windows Hub not found in repo apps/ (NOT VERIFIED in source)
- evidence: claimed-in-docs
- source: docs/platforms/windows.md; docs/platforms/index.md
- distinctive: recommended Windows desktop (Windows Hub) has no source directory under apps/; apps/linux/README.md and apps/macos/README.md mention it

### openclaw-app.omarchy-bar — Omarchy bar plugin
- category: setup
- user: Omarchy (Arch) desktop user
- surface: desktop
- trigger: install Omarchy bar integration
- steps: 1. Bar plugin shows status. 2. Hand off to desktop app.
- result: status bar presence
- failure cases: not found
- evidence: read-in-code (apps/linux/omarchy/ exists) + claimed-in-docs
- source: docs/platforms/omarchy.md; apps/linux/omarchy/
- distinctive: distro-specific bar plugin

### openclaw-app.chrome-extension — Chrome extension for signed-in tabs
- category: steer
- user: browser user who wants agent to act in signed-in tabs
- surface: desktop, web
- trigger: install extension
- steps: 1. Auto local pairing. 2. Agent automates signed-in tabs. 3. Browser control API (snapshots, refs, batch, waits).
- result: agent actions in real tabs
- failure cases: not found
- evidence: read-in-code (extensions/browser/chrome-extension/ present) + claimed-in-docs
- source: docs/tools/chrome-extension.md; docs/tools/browser-control.md; extensions/browser/
- distinctive: acts in the user's already-signed-in profile

### openclaw-app.tui — Terminal UI
- category: start
- user: terminal-first operator
- surface: tui, cli
- trigger: `openclaw tui` (aliases `chat`, `terminal`); `openclaw tui --local` for embedded; `openclaw resume` for recent session
- steps: 1. Connect to Gateway or run embedded. 2. Chat with agent. 3. Use /goal status etc.
- result: chat in terminal
- failure cases: not found
- evidence: read-in-code (src/cli/tui-cli.ts; command catalog src/cli/command-catalog.ts) + claimed-in-docs
- source: docs/cli/tui.md; docs/cli/resume.md; src/cli/tui-cli.ts
- distinctive: three names for one command

### openclaw-app.cli-attach-claude-code — Launch Claude Code with a scoped Gateway grant
- category: start
- user: developer wanting Claude Code bound to the Gateway
- surface: cli
- trigger: `openclaw attach`
- steps: 1. Run attach. 2. Claude Code launched with scoped Gateway MCP grant.
- result: Claude Code session with Gateway tools
- failure cases: not found
- evidence: claimed-in-docs
- source: docs/cli/attach.md
- distinctive: Gateway tools granted to an external coding agent with a scoped token

### openclaw-app.cli-environment-isolation — Dev and profile isolation flags
- category: setup
- user: developer running multiple instances
- surface: cli
- trigger: global flags `--dev`, `--profile <name>`, `--container <name>`
- steps: 1. `--dev` isolates state under ~/.openclaw-dev, port 19001. 2. `--profile` isolates under ~/.openclaw-<name>. 3. `--container` runs CLI inside Docker/Podman.
- result: isolated instance
- failure cases: not found
- evidence: claimed-in-docs
- source: docs/cli/index.md:42-52
- distinctive: derived port shifting for dev instances

### openclaw-app.cli-doctor-triage — Doctor and triage
- category: recover
- user: operator diagnosing a fault
- surface: cli
- trigger: `openclaw doctor [--lint|--fix]`, `openclaw triage`
- steps: 1. Run doctor --lint (read-only check, exit 1 on findings). 2. Run doctor --fix after approval. 3. `triage` produces sanitized diagnostics for agent handoff.
- result: findings or fixes
- failure cases: plain doctor not read-only (can migrate config)
- evidence: claimed-in-docs
- source: docs/cli/index.md (command tree: doctor, triage); docs/tools/custodian-skills.md:33-38
- distinctive: lint mode for read-only checks with exit codes for CI

### openclaw-app.cli-docs-search — Search live docs from CLI
- category: start
- user: any user
- surface: cli
- trigger: `openclaw docs <query>`
- steps: 1. Search live docs index. 2. Read results.
- result: doc hits
- failure cases: not found
- evidence: claimed-in-docs
- source: docs/cli/docs.md
- distinctive: nothing

### openclaw-app.cli-database-migration — Database engine migration
- category: setup
- user: admin moving state storage
- surface: cli
- trigger: `openclaw database ...` (prepare-state, migration-capture, preflight, port, verify-preservation, ownership)
- steps: 1. Preflight. 2. Capture SQLite backup (outside state dir). 3. Move families with `--family`, `--dry-run`, `--resume`, `--rollback`. 4. Verify.
- result: state moved to new engine
- failure cases: rollback; restore only extracts into empty dir
- evidence: claimed-in-docs
- source: docs/cli/index.md:524-595
- distinctive: resumable, reversible SQLite→PostgreSQL style migration with preservation checks

### openclaw-app.install-script — One-line installer
- category: setup
- user: new user on Linux/macOS/Windows
- surface: cli
- trigger: run install.sh / install-cli.sh / install.ps1
- steps: 1. Script installs Node or Bun runtime if needed. 2. Installs CLI. 3. Run onboard.
- result: `openclaw` on PATH
- failure cases: nvm installations, unsupported Node troubleshooting, FreeBSD path
- evidence: claimed-in-docs
- source: docs/install/installer.md:74-299
- distinctive: Bun runtime path and FreeBSD installer variant

### openclaw-app.standalone-binary — Standalone executable build
- category: setup
- user: user wanting a single binary
- surface: cli
- trigger: build with Bun
- steps: 1. Build with Bun. 2. Companion runtime directory alongside.
- result: standalone executable
- failure cases: not found
- evidence: claimed-in-docs
- source: docs/install/standalone.md
- distinctive: nothing

### openclaw-app.docker-and-hosts — Containers and VPS installs
- category: setup
- user: operator deploying to a host
- surface: cli, api
- trigger: follow host guide (Docker, Podman, Fly, Hetzner, Kubernetes, Railway, Render, Oracle, Cloudflare, etc.)
- steps: 1. Pick host page. 2. Deploy Gateway. 3. Open Control UI via remote access.
- result: hosted Gateway
- failure cases: per-host
- evidence: claimed-in-docs (docs/install/*.md list)
- source: docs/install/ (about 35 pages)
- distinctive: very wide hosting matrix (about 25 providers)

### openclaw-app.mcp-settings — Connect MCP servers
- category: setup
- user: operator adding tools
- surface: web, cli
- trigger: Settings → MCP, or `openclaw mcp`
- steps: 1. Add MCP server from UI, CLI or config. 2. Tools appear to agent.
- result: MCP tools available
- failure cases: not found
- evidence: claimed-in-docs
- source: docs/tools/mcp.md; docs/cli/mcp.md
- distinctive: nothing

### openclaw-app.plugins-and-skills-manage — Plugins and skills management
- category: setup
- user: admin extending the install
- surface: web, cli
- trigger: Control UI Plugins/Skills pages (`/plugins`, `/skills`), `openclaw plugins`, `openclaw skills`
- steps: 1. Browse plugin inventory. 2. Install or enable. 3. Approve permission requests. 4. Use skills (ClawHub).
- result: plugin or skill enabled
- failure cases: plugin permission requests require approval
- evidence: read-in-code (routes in ui/src/app-route-paths.ts:95-97; ui/src/pages/plugins/, ui/src/pages/skills/) + claimed-in-docs
- source: docs/plugins/manage-plugins.md; docs/plugins/plugin-permission-requests.md; docs/cli/plugins.md; ui/src/app-route-paths.ts:95-97
- distinctive: plugin permission-request flow in the UI

### openclaw-app.templates-clawhub — Templates and creator flow
- category: setup
- user: user creating or sharing a template
- surface: web
- trigger: Templates (`/templates`)
- steps: 1. Browse templates. 2. Creator flow: details, review, publish. 3. Install.
- result: template published or installed
- failure cases: not found
- evidence: read-in-code (ui/src/pages/templates/creator-flow.ts, creator-review.tsx exist; route ui/src/app-route-paths.ts:56) + claimed-in-docs
- source: ui/src/pages/templates/; ui/src/app-route-paths.ts:56
- distinctive: in-app template creator with review step (not fully explored)

### openclaw-app.skill-workshop — Skill workshop
- category: other
- user: user authoring or learning skills
- surface: web
- trigger: Skill workshop (`/skill-workshop`)
- steps: 1. Learning session drafts a skill. 2. Review diff and history. 3. Apply.
- result: skill draft applied
- failure cases: not found
- evidence: read-in-code (ui/src/pages/skill-workshop/ files: draft-detail.tsx, diff.tsx, learning-session.test.tsx exist) — behaviour only partly read
- source: ui/src/pages/skill-workshop/; ui/src/app-route-paths.ts
- distinctive: skill drafts are reviewed as diffs with history

### openclaw-app.usage-page — Usage and cost page
- category: review
- user: operator watching spend
- surface: web, cli
- trigger: Usage (`/usage`) or `/usage` chat command
- steps: 1. Read metrics. 2. Export. 3. Phone layout.
- result: usage view or exported file
- failure cases: not found
- evidence: read-in-code (ui/src/pages/usage/ metrics.ts, export.ts, phone-layout.ts exist) + claimed-in-docs (docs/concepts/usage-tracking)
- source: ui/src/pages/usage/; docs/cli/index.md:601
- distinctive: export and phone-specific layout

### openclaw-app.search-page — Search
- category: start
- user: operator searching history
- surface: web, cli
- trigger: Search (`/search`) or `openclaw` search CLI
- steps: 1. Set up search provider in search-setup. 2. Search results. 3. Open.
- result: matching items
- failure cases: setup needed first
- evidence: read-in-code (ui/src/pages/search/search-setup.tsx) + claimed-in-docs
- source: ui/src/pages/search/
- distinctive: nothing

### openclaw-app.agent-web-search-providers — Web search tool providers
- category: other
- user: agent operator choosing a search backend
- surface: api
- trigger: agent calls web search tool
- steps: 1. Choose provider (Brave, DuckDuckGo, Exa, Firecrawl, Gemini, Grok, Kimi, MiniMax, Ollama, Parallel, and others). 2. Configure key. 3. Agent searches.
- result: results with citations
- failure cases: provider-specific keys
- evidence: claimed-in-docs (per-provider pages in docs/tools/)
- source: docs/tools/index.md; docs/tools/*-search.md
- distinctive: many interchangeable search backends behind one tool (one docs page per provider; exact count not tallied)

### openclaw-app.deep-research — Multi-source research tool
- category: other
- user: user asking for a cited report
- surface: chat-app, api
- trigger: deep research tool
- steps: 1. Agent gathers sources. 2. Writes findings with citations and explicit evidence gaps. 3. Optional Google managed research.
- result: cited report
- failure cases: explicit gaps reported
- evidence: claimed-in-docs
- source: docs/tools/deep-research.md
- distinctive: explicit evidence-gap section

### openclaw-app.image-and-music-generation — Media generation tools
- category: other
- user: user asking for images or music
- surface: chat-app, api
- trigger: `image_generate` or music tool
- steps: 1. Pick provider from many. 2. Generate or edit.
- result: image or track
- failure cases: provider-specific
- evidence: claimed-in-docs
- source: docs/tools/image-generation.md; docs/tools/music-generation.md
- distinctive: about eleven image providers behind one tool

### openclaw-app.lobster-workflow — Typed workflow runtime with gates
- category: schedule
- user: builder defining repeatable multi-step workflows
- surface: api, chat-app
- trigger: lobster tool / plugin
- steps: 1. Define typed workflow. 2. Run; resumable approval and input gates pause. 3. Resume after approval.
- result: workflow completed
- failure cases: gate timeouts (not verified)
- evidence: read-in-code (extensions/lobster/ with SKILL.md) + claimed-in-docs
- source: docs/tools/lobster.md; extensions/lobster/SKILL.md
- distinctive: resumable approval gates inside a typed workflow

### openclaw-app.diffs-viewer — Read-only diff viewer tool
- category: review
- user: agent or user reviewing a change
- surface: web, chat-app
- trigger: diffs plugin tool
- steps: 1. Agent renders diff or file. 2. User reviews read-only.
- result: rendered diff
- failure cases: optional plugin
- evidence: read-in-code (extensions/diffs/ present) + claimed-in-docs
- source: docs/tools/diffs.md; extensions/diffs/
- distinctive: nothing

### openclaw-app.loop-guard — Tool repeat guard
- category: recover
- user: any operator hit by a looping agent
- surface: api
- trigger: identical tool calls repeat
- steps: 1. Guard detects repeats. 2. Stops the loop.
- result: run halted or redirected
- failure cases: not verified
- evidence: claimed-in-docs
- source: docs/tools/loop-detection.md
- distinctive: nothing

### openclaw-app.locale-setup — Language choice
- category: setup
- user: non-English user
- surface: web, mobile, cli
- trigger: onboarding Locale step; Control UI i18n
- steps: 1. Pick locale. 2. UI strings localised.
- result: localised UI
- failure cases: not verified per language
- evidence: read-in-code (ui/src/i18n/ locales; apps/ios/Sources/*.lproj has about 20 languages) + claimed-in-docs
- source: docs/start/onboarding.md (Locale); ui/src/i18n/; apps/ios/Sources/
- distinctive: iOS ships about 21 non-English .lproj bundles (count from apps/ios/Sources)

### openclaw-app.remote-access — Reach Control UI remotely
- category: setup
- user: owner away from home network
- surface: web
- trigger: Tailscale Serve, trusted proxy, or LAN bind
- steps: 1. Configure gateway auth. 2. Expose via Tailscale or reverse proxy. 3. Open URL and pair.
- result: remote Control UI
- failure cases: firewall; plain HTTP caveats
- evidence: claimed-in-docs
- source: docs/web/remote-access.md; docs/web/control-ui.md
- distinctive: Tailscale identity as sign-in

### openclaw-app.offline-reconnect — Offline and reconnect
- category: recover
- user: operator on flaky network
- surface: web
- trigger: connection drop or Gateway restart
- steps: 1. UI reconnects. 2. Some state survives (see doc).
- result: resumed view
- failure cases: as documented
- evidence: claimed-in-docs
- source: docs/web/control-ui/offline-and-reconnect.md
- distinctive: nothing

## Inventory coverage
- Setup: onboard CLI -> openclaw-app.onboard-cli-quickstart; custom -> openclaw-app.onboard-custom-setup; setup --baseline -> openclaw-app.setup-baseline; onboard non-interactive -> openclaw-app.onboard-non-interactive; locale -> openclaw-app.locale-setup
- connect/pair: connect -> openclaw-app.connect-headless-node; qr -> openclaw-app.qr-mobile-pairing; pair -> openclaw-app.pair-browser-code; Control UI sign-in -> openclaw-app.control-ui-sign-in; remote -> openclaw-app.remote-access
- CLI commands (src/cli/command-catalog): tui/chat/terminal/resume -> openclaw-app.tui; attach -> openclaw-app.cli-attach-claude-code; --dev/--profile/--container -> openclaw-app.cli-environment-isolation; doctor/triage -> openclaw-app.cli-doctor-triage; docs -> openclaw-app.cli-docs-search; database -> openclaw-app.cli-database-migration; mcp -> openclaw-app.mcp-settings; plugins/skills -> openclaw-app.plugins-and-skills-manage
- Install: install.sh/ps1 -> openclaw-app.install-script; standalone -> openclaw-app.standalone-binary; hosting -> openclaw-app.docker-and-hosts
- Control UI routes (ui/src/app-route-paths.ts): /sessions and sidebar -> openclaw-app.control-ui-sidebar-sessions; /new -> openclaw-app.control-ui-sidebar-sessions (not separately read); /chat -> openclaw-app.chat-rewind-fork, openclaw-app.side-chat; /dashboards and /dashboard -> openclaw-app.session-dashboard, openclaw-app.dashboard-gallery; /portals -> openclaw-app.portals; /meetings -> openclaw-app.meetings-library, openclaw-app.meeting-capture; /settings/lobsterdex -> openclaw-app.lobsterdex; /custodian -> openclaw-app.custodian-agent; /systems -> openclaw-app.systems-workspace; /usage -> openclaw-app.usage-page; /search -> openclaw-app.search-page; /templates -> openclaw-app.templates-clawhub; /skill-workshop -> openclaw-app.skill-workshop; /plugins and /skills -> openclaw-app.plugins-and-skills-manage; /settings/mcp -> openclaw-app.mcp-settings; /approvals, /activity, /access, /apps, /workboard, /worktrees, /projects, /logs, /debug, /cron, /secrets, /labs, /devices, /terminal, /memory-import, /roles, /cloud-workers, /channels, /profile, /appearance, /device -> NOT EXPLORED beyond route existence
- Notifications: browser/macOS -> openclaw-app.notifications-browser; mention -> openclaw-app.mention-alerts
- Agent tools: ask_user -> openclaw-app.ask-user; /btw -> openclaw-app.side-chat; /goal -> openclaw-app.goal-session; Code Mode -> openclaw-app.code-mode; show widget -> openclaw-app.show-widget-chat; computer -> openclaw-app.computer-use; screen desktop_show -> openclaw-app.desktop-view-on-phone; loop guard -> openclaw-app.loop-guard; diffs -> openclaw-app.diffs-viewer; lobster -> openclaw-app.lobster-workflow; deep research -> openclaw-app.deep-research; image/music -> openclaw-app.image-and-music-generation; web search -> openclaw-app.agent-web-search-providers; browser -> openclaw-app.chrome-extension
- Nodes: device commands -> openclaw-app.node-device-commands; camera/PTZ -> openclaw-app.node-camera-and-ptz; presence -> openclaw-app.active-computer-presence; HealthKit -> openclaw-app.ios-healthkit-summary
- Voice: Talk -> openclaw-app.talk-mode; dictation -> openclaw-app.control-ui-dictation; voice wake -> openclaw-app.voice-wake-global; swabble -> openclaw-app.swabble-wake-daemon; voice-call -> openclaw-app.voice-call-telephony; /voice -> openclaw-app.talk-voice-select; Watch Talk to Claw -> openclaw-app.ios-talk-to-claw-watch
- Platforms: Android -> openclaw-app.android-node-app; macOS -> openclaw-app.macos-menu-bar; Linux Tauri -> openclaw-app.linux-tauri-desktop; Windows Hub -> openclaw-app.windows-hub; Omarchy -> openclaw-app.omarchy-bar; Chrome extension -> openclaw-app.chrome-extension
- Custodian skills -> openclaw-app.custodian-agent; Portals -> openclaw-app.portals; Lobster -> openclaw-app.lobster-workflow; Offline -> openclaw-app.offline-reconnect
- Cloud workers (docs/gateway/cloud-workers.md, ui/src/pages/cloud-workers) -> NOT EXPLORED (only the summary line read)

## Not explored
- Most Control UI pages I only confirmed by route/file name (ui/src/pages/*): Workboard, Worktrees, Projects, Activity, Access, Apps, Secrets, Search internals, Usage internals, Labs, Roles, Devices, Memory import, Logs, Debug, Profile/Appearance, Channels, Cloud Workers, Terminal, New Session wizard, Skill Workshop internals, Templates creator internals, Custodian alert cards.
- Native apps: iOS (apps/ios/Sources, 40+ folders), Android (apps/android/app, wear), macOS (apps/macos/Sources), Linux Tauri source (apps/linux/src-tauri), macos-mlx-tts. Only READMEs and docs were read.
- Windows Hub: no source found in apps/ (claimed in docs only).
- Plugin catalog: 198 extension directories exist under extensions/; I opened only browser, voice-call, lobster, diffs, talk-voice names and voice-call providers.
- Docs for each search, image, and music provider were not opened individually.
- Behaviour claims marked claimed-in-docs were not verified by running anything; the brief forbids executing product code.
- Channel-app (Discord, Slack, Telegram) variants of ask_user and voice were out of area.
- Docs under docs/install/*.md (about 35 hosts) and docs/platforms/*.md were sampled by summary only.
- UI i18n and accessibility were not checked beyond file presence.

## Five most distinctive (one line each)
1. Lobsterdex: a browser-local collectible lobster pet with a 1/512 shiny roll (ui/src/components/lobster-pet-identity.ts:148).
2. Per-thread agent-built dashboards whose HTML widgets run sandboxed with per-capability grants (docs/web/dashboards.md:199-224).
3. Portals: agent-declared dev servers proxied through the Gateway with live reload and permanent pins (docs/gateway/portals.md).
4. Custodian: a dedicated operator agent that only it can use, with a gather/mutate/repair/prove/report contract (docs/tools/custodian-skills.md:20-44).
5. Talk transport varies by client (WebRTC to the provider on iOS, Opus over UDP on Apple Watch, Gateway relay elsewhere) with a Gateway-owned global wake-word list (docs/nodes/talk.md; docs/nodes/voicewake.md).
