# Hermes Agent — desktop, web dashboard/Webapp and mobile

Source: https://github.com/NousResearch/hermes-agent @ abbce79b · Licence: MIT (`LICENSE:1`) · Surfaces: desktop, web, mobile

Path notes: `apps/…`, `web/…`, `plugin-catalog/…` are relative to the source root. Doc paths are under `apps/docs/content/en/user-guide/`, shortened to `user-guide/…`. `claimed-in-docs` means I read the doc and did not open the implementing code. `read-in-code` means I opened the cited code.

## Journeys

### hermes-ui.start-new-chat — Start a new chat in the desktop app
- category: start
- user: someone who wants to begin a conversation with an agent
- surface: desktop
- trigger: app launch (reopens last chat by default) or Cmd/Ctrl+N
- steps: 1. Open app; last chat reopens from a local copy 2. Cmd/Ctrl+N or the `new` route 3. Type in composer and send 4. Reply streams with live tool activity
- result: streamed reply in a session that the CLI/TUI can also resume
- failure cases: sending waits until the backend is up on cold start (user-guide/desktop.md:535); unsent text is restored in a new chat if the session vanished (desktop.md:287)
- evidence: read-in-code (route table) + claimed-in-docs (streaming)
- source: apps/desktop/src/app/routes.ts:21-34, :82-96; user-guide/desktop.md:275-287
- distinctive: "Reopen last chat on launch" plus a deep link `hermes://launch` that only opens the window and ignores everything after `launch` (desktop.md:536)

### hermes-ui.command-palette-jump — Jump anywhere from the command palette
- category: start
- user: keyboard-first user
- surface: desktop
- trigger: Cmd/Ctrl+K or Cmd/Ctrl+P
- steps: 1. Open palette 2. Type a page, session title or id, model, theme, or action (spawn terminal, restart gateway, update Hermes) 3. Enter
- result: navigates or runs the action
- failure cases: not found (no failure path documented)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:647-649; apps/desktop/src/app/command-palette/ (16 files)
- distinctive: palette also runs machine-level actions like restart gateway and update

### hermes-ui.quick-entry-global-hotkey — Send a prompt from anywhere with a global hotkey
- category: start
- user: someone who does not want to open the main window
- surface: desktop
- trigger: global shortcut Ctrl/Cmd+Shift+Space (enable in Settings → Advanced → Quick Entry)
- steps: 1. Enable Quick Entry 2. Press hotkey from any app 3. Type prompt 4. Send to the chat in front
- result: prompt sent without opening the main window
- failure cases: the settings row reports when another app owns the chord; chord needs at least one modifier (desktop.md:456)
- evidence: read-in-code (default accelerator)
- source: apps/desktop/electron/quick-entry.ts:19; user-guide/desktop.md:454-456
- distinctive: a global text box that also works as a launcher for other flows (see next)

### hermes-ui.quick-entry-attach-window — Attach another app's window to a prompt
- category: start
- user: someone asking about what is on another window
- surface: desktop
- trigger: Quick Entry "Window…" control
- steps: 1. Type part of a window title or app name 2. Pick it; preview chip appears by "Send to" 3. Remove with × if wrong 4. Send
- result: only that one window's capture goes with that prompt
- failure cases: if the window closes before pick, capture fails and nothing is attached (no substitute screenshot); Linux needs X11/XWayland with `xprop`/`xwininfo`; bspwm cannot distinguish windows; macOS needs Screen Recording permission (desktop.md:458-460)
- evidence: claimed-in-docs (Quick Entry window picker files exist: apps/desktop/electron/quick-entry-window-picker.ts)
- source: user-guide/desktop.md:458-460
- distinctive: explicit refusal to substitute a screenshot of the display or another window on capture failure

### hermes-ui.hud-floating-bar — Detach the chat into an always-on-top HUD bar
- category: watch
- user: someone who wants the conversation over whatever app they are using
- surface: desktop
- trigger: Cmd/Ctrl+Shift+H or titlebar button
- steps: 1. Press shortcut 2. Park bar with press-and-hold drag (macOS/Windows) or Ctrl+drag (X11) 3. Resize from any edge 4. Reset layout via the discard control if it becomes unusable
- result: chrome-free bar keeps live conversation and composer; its position is passed as context ("this", "here")
- failure cases: Wayland cannot place its own window (compositor drag handle); COSMIC ignores always-on-top unless run under XWayland (desktop.md:484-491)
- evidence: read-in-code (`apps/desktop/src/app/hud/` 10 files) + claimed-in-docs for behaviour
- source: user-guide/desktop.md:466-471, 478-492; apps/desktop/src/app/hud/
- distinctive: the window's screen position is treated as a signal for what the user is looking at

### hermes-ui.hud-tap-to-summon — Summon the HUD by tapping a modifier chord
- category: start
- user: someone in another app who wants the HUD without reaching for the app
- surface: desktop
- trigger: tap and release Cmd+Option (macOS) or Ctrl+Alt (Windows/Linux X11) within half a second, with the setting on
- steps: 1. Enable "Tap to summon HUD" in Settings → Keyboard Shortcuts 2. Grant Input Monitoring on macOS 3. Tap the chord
- result: opens or focuses the HUD; does not toggle it closed, record, or send
- failure cases: macOS permission missing shows recovery controls; Wayland does not expose the gesture; right Alt reserved on Windows (desktop.md:473)
- evidence: read-in-code (`apps/desktop/electron/hud-modifier.ts:12` `installHudModifierTap`)
- source: apps/desktop/electron/hud-modifier.ts:12; user-guide/desktop.md:473
- distinctive: a modifier-only gesture that is off by default

### hermes-ui.hud-tab-switch-without-model — Switch browser tabs by voice or text from the HUD
- category: steer
- user: someone browsing with computer use who says "next tab"
- surface: desktop
- trigger: plain request in HUD or chained voice mode after computer use has looked at the browser (Linux only)
- steps: 1. Agent has used computer use on Chrome/Chromium in this chat 2. Say or type "go to the budget tab" 3. Approval prompt 4. Approve
- result: tab switched directly, no model request
- failure cases: ambiguous/multi-part requests, tab groups, or a changed target go to the agent; nothing is clicked if the tab moved (desktop.md:474)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:474
- distinctive: a deterministic shortcut path around the model for a narrow command set, still gated by approval

### hermes-ui.quick-entry-hud-snap — Snap the HUD to the pointer
- category: watch
- user: multi-monitor user
- surface: desktop
- trigger: Cmd/Ctrl+Shift+G (global)
- steps: 1. Press shortcut 2. HUD jumps to pointer
- result: HUD repositioned under cursor
- failure cases: no-op on native Wayland (desktop.md:475)
- evidence: claimed-in-docs (`apps/desktop/electron/hud-snap-shortcut.ts` exists)
- source: user-guide/desktop.md:475; apps/desktop/electron/hud-snap-shortcut.ts
- distinctive: nothing

### hermes-ui.voice-dictation-and-voice-chat — Dictate or hold a voice conversation
- category: steer
- user: someone who would rather speak
- surface: desktop
- trigger: microphone button (dictation) or primary voice button (full voice conversation)
- steps: 1. Hover mic to reveal "Read replies aloud" and "wake word" toggles 2. Click mic to dictate 3. Use the primary button to start a voice conversation
- result: transcribed text goes to composer, or a live voice session
- failure cases: STT timeout is `stt.openai.timeout` default 60 s, then "Transcription timed out" (desktop.md:353); mic permission prompt on macOS (desktop.md:464)
- evidence: claimed-in-docs; voice-engine references in apps/desktop/src/api/system.ts and src/hermes.ts (read-in-code presence only)
- source: user-guide/desktop.md:353, 462-464; user-guide/features/voice-mode.md:268-330
- distinctive: client-direct voice: desktop talks to the STT/TTS provider without a gateway hop (voice-mode.md:268)

### hermes-ui.wake-word-listen — Wake the agent with a spoken phrase
- category: start
- user: hands-free user
- surface: desktop
- trigger: "ear" toggle beside the mic; phrase "Hey Hermes" or a custom phrase
- steps: 1. Enable wake word 2. Speak the phrase 3. Agent wakes (can target a named agent profile on desktop)
- result: voice session starts
- failure cases: "listening but never wakes" on macOS, silence on Windows (wake-word.md:361-374)
- evidence: read-in-code (apps/desktop/src/lib/wake-client-capture.ts) + claimed-in-docs
- source: user-guide/features/wake-word.md:40-75, 256-298, 361-374; apps/desktop/src/lib/wake-client-capture.ts
- distinctive: wake routing to a specific agent profile

### hermes-ui.pet-desktop-companion — Keep an animated pet on the desktop
- category: watch
- user: someone who wants a glanceable companion showing agent state
- surface: desktop
- trigger: `hermes pets` install/activate, `/pet`, or the desktop pet overlay
- steps: 1. Install and activate a pet 2. Pet roams, reacts to "vibe" 3. Alt+wheel to resize 4. Pop out the overlay window
- result: pet animates and reflects activity
- failure cases: setup check via `hermes pets` (pets.md:64)
- evidence: read-in-code (apps/desktop/src/app/pet-overlay/overlay-root.tsx; apps/desktop/src/app/pet-generate/ 11 files) + claimed-in-docs
- source: user-guide/features/pets.md:126-185; apps/desktop/src/app/pet-overlay/overlay-root.tsx
- distinctive: the agent can generate its own pet from a prompt (`/pet hatch`, pets.md:106) and it reacts to tool activity

### hermes-ui.keep-computer-awake — Stop the machine sleeping during long runs
- category: setup
- user: someone running overnight agent work
- surface: desktop
- trigger: Settings → Advanced → Keep computer awake
- steps: 1. Choose Off / While working / Always 2. Run a turn 3. Machine stays awake until finish
- result: no sleep during turn (or while app open for Always)
- failure cases: lid close and manual Sleep still sleep; battery Windows may time out; on wake after an interrupted turn, offers "Keep awake while working" once (desktop.md:540)
- evidence: read-in-code (`apps/desktop/src/main.tsx:18-20` imports `store/keep-awake`; `apps/desktop/src/store/keep-awake.ts`)
- source: user-guide/desktop.md:540; apps/desktop/src/main.tsx:18-20
- distinctive: a sleep-offer prompt on wake, tied to the interrupted turn

### hermes-ui.minimize-to-tray — Hide the window to the tray and keep sessions running
- category: alerted
- user: someone who wants the app out of the way
- surface: desktop
- trigger: Settings → Appearance → Minimize to tray, then X or Alt+F4
- steps: 1. Enable setting 2. Close main window 3. Restore via tray "Show Hermes"
- result: window hidden, sessions live; "Quit Hermes" or Cmd+Q still quits
- failure cases: on Linux needs a StatusNotifier host, otherwise normal minimize; restores hidden windows if host disappears (desktop.md:414-418)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:412-418
- distinctive: none beyond the Linux tray-host dependency

### hermes-ui.notifications-tray — Read notification and discovery cards in the tray
- category: alerted
- user: someone checking what needs attention
- surface: desktop
- trigger: tray / notifications overlay
- steps: 1. Open tray 2. Read cards (QR card, mobile announcement, others) 3. Dismiss with ×
- result: dismissed cards stay gone (ledger keyed to a token)
- failure cases: QR links must be https (apps/desktop/src/app/discovery/tray-qr.tsx `safeQrUrl`)
- evidence: read-in-code
- source: apps/desktop/src/app/discovery/tray-items.tsx, apps/desktop/src/app/discovery/tray-qr.tsx; apps/desktop/src/store/mobile-app-notice.ts:1-3
- distinctive: the mobile-app announcement can offer a transfer to Hermes Cloud only for a paid plan (mobile-app-notice.ts:1-3)

### hermes-ui.mobile-app-announcement — Learn about and download the mobile app
- category: alerted
- user: desktop user who has not heard of the phone app
- surface: desktop
- trigger: tray item "Hermes Mobile app is here!"
- steps: 1. See item 2. Scan QR (phone) or open link 3. Dismiss with × to clear it permanently
- result: download page opened or QR scanned
- failure cases: none documented
- evidence: read-in-code
- source: apps/desktop/src/app/discovery/tray-qr.tsx:4 (`MOBILE_APP_DOWNLOAD_URL`); apps/desktop/src/store/mobile-app-notice.ts:1-3
- distinctive: QR endpoint redirects to the store on phones and to a landing page on desktop browsers (tray-qr.tsx:3)

### hermes-ui.quick-setup-messaging-qr — Connect a Telegram bot via QR
- category: setup
- user: someone adding a chat channel without a terminal
- surface: desktop
- trigger: Messaging page → Telegram Quick setup → Create with QR
- steps: 1. Click Create with QR 2. Scan in Telegram 3. Hermes creates bot, detects user ID for allowlist, saves credentials, restarts the gateway
- result: bot live; "Restart now" banner stays until restart confirms
- failure cases: failed restart keeps the banner with retry (desktop.md:572)
- evidence: claimed-in-docs (the platform itself is covered by the messaging agent)
- source: user-guide/desktop.md:572
- distinctive: the app creates the bot and detects the allowlisted user ID itself

### hermes-ui.first-run-setup-guide — Get to the first message via onboarding
- category: setup
- user: first-time user
- surface: desktop
- trigger: first launch (Redesigned interface on by default); setup can be skipped and resumed
- steps: 1. Pick layout (Basic starts in Simple, Elite in Advanced) 2. Configure provider 3. Reach first message
- result: first chat; skipped setup leaves Advanced mode
- failure cases: classic conversational setup available when redesign is off (desktop.md:542)
- evidence: read-in-code (apps/desktop/src/components/onboarding/ present) + claimed-in-docs
- source: user-guide/desktop.md:38-50, 410, 524-542; apps/desktop/src/components/onboarding/surface.tsx
- distinctive: onboarding progress is stored in the root agent's config, not the UI prefs file (desktop.md:550)

### hermes-ui.provider-and-credentials-settings — Add a provider, sign in, or enter an API key
- category: setup
- user: someone connecting a model provider
- surface: desktop
- trigger: Settings → Providers
- steps: 1. Pick Accounts or API keys 2. Sign in via OAuth or paste a key 3. Test custom endpoint 4. Choose API mode (Auto-detect, Chat Completions, Responses, Anthropic Messages)
- result: credentials saved for the selected agent; custom endpoint pinned to a transport
- failure cases: Test fails naming the transport if the host does not serve it; unsaved drafts are dropped on Applies-to change (desktop.md:528-530)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:528-530
- distinctive: Test sends a one-token request to the transport actually used, not just `/v1/models`

### hermes-ui.pick-model-in-composer — Switch the model from the composer
- category: steer
- user: someone who wants a different model for this chat
- surface: desktop
- trigger: model picker left of mic; reasoning pill next to it
- steps: 1. Click model 2. Choose a row, or star a favorite 3. Adjust reasoning from the pill 4. If the gateway flags risk, confirm "Switch anyway"
- result: model applies to the current chat; default unchanged
- failure cases: mid-chat switch resets the prompt cache (desktop.md:359); risky-switch dialog
- evidence: claimed-in-docs
- source: user-guide/desktop.md:349-359
- distinctive: picker selection is sticky per device and never written to the agent default, except the first pick on a fresh agent (desktop.md:355)

### hermes-ui.set-default-model-and-aux-models — Set the default model and helper models
- category: setup
- user: someone tuning cost or quality
- surface: desktop
- trigger: Settings → Model → Main model / Auxiliary models / Subagents
- steps: 1. Choose provider and model 2. Apply 3. Set per-task reasoning for auxiliary tasks 4. Set subagent provider, turn limit, concurrency, timeout
- result: per-agent default; helpers run at their own effort
- failure cases: warning when main provider changes but auxiliary tasks stay pinned elsewhere (desktop.md:537); drafts discarded on cancel
- evidence: claimed-in-docs
- source: user-guide/desktop.md:356, 361-370, 537-538
- distinctive: per-task reasoning override for helpers such as compression and titling (desktop.md:538)

### hermes-ui.queue-steer-or-interrupt-turns — Queue, steer, or interrupt while the agent works
- category: steer
- user: someone who thinks of a follow-up mid-run
- surface: desktop
- trigger: send while a turn is running; Stop/Esc; "Next" on a queue entry
- steps: 1. Send (Interrupt, Queue, or Steer mode) 2. Expand queue above composer to edit or reorder 3. Resume or Next to run an entry first
- result: messages delivered in order at next turn, or immediately in Steer
- failure cases: gateway restart mid-turn shows "Turn lost during restart" with one Discard; Steer connection drop is reconciled with the gateway and reports outcome (desktop.md:300; i18n/en.ts:3830 `queueLostNote`)
- evidence: read-in-code (string `queueLostNote`) + claimed-in-docs for the rest
- source: user-guide/desktop.md:300; apps/desktop/src/i18n/en.ts:3830
- distinctive: queue lives on the gateway, so it survives app restart and every window sees the same list; the app asks the gateway what happened to an unacknowledged steer rather than resending

### hermes-ui.attach-files-and-images — Attach files and images to a message
- category: steer
- user: someone sharing screenshots or documents
- surface: desktop
- trigger: drag-and-drop anywhere in chat; paste; attach to a slash command
- steps: 1. Drop file 2. Send (in Interrupt mode, attachment runs alone) 3. If Desktop closed before ack, use Restore image draft
- result: file goes with the message
- failure cases: `/retry` with attachments re-sends as a new turn; `/refine` needs a media-capable review model (desktop.md:381-385)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:285, 299, 381-385
- distinctive: a `/goal` with a pasted screenshot is a supported command shape

### hermes-ui.suggested-next-prompt — Accept a ghost-text guess at the next prompt
- category: steer
- user: someone who wants to continue quickly
- surface: desktop
- trigger: empty composer after a reply shows dim text with Tab badge
- steps: 1. Read guess 2. Tab, →, or click to fill an editable draft 3. Edit and send yourself
- result: draft only, never auto-sent
- failure cases: skipped on local-server models and providers without cache reads; backs off after 20 unused guesses; off via `display.prompt_suggestions: false`
- evidence: read-in-code (`hermes_cli/config_defaults.py:806`; `agent/prompt_suggestion.py:13`)
- source: user-guide/desktop.md:284; hermes_cli/config_defaults.py:806; agent/prompt_suggestion.py:13
- distinctive: costs one extra request per turn but reuses the turn's prompt cache

### hermes-ui.annotate-live-page — Comment on elements of a live preview page
- category: steer
- user: someone reviewing a web page the agent built
- surface: desktop
- trigger: Annotate in the preview browser bar, then click an element or drag a box
- steps: 1. Click Annotate 2. Click an element and type a note (numbered pin) 3. Add N comments to composer 4. Send yourself
- result: composer gets a cropped screenshot per pin plus CSS selector, markup and computed layout styles
- failure cases: password/hidden values and key-like attributes are redacted before leaving the page; saving a pin never sends a turn
- evidence: read-in-code (`apps/desktop/src/lib/preview-annotate/` present) + claimed-in-docs for behaviour
- source: user-guide/desktop.md:298; apps/desktop/src/lib/preview-annotate/handoff.ts
- distinctive: groups comments by DOM subtree so parallel workers touch separate files

### hermes-ui.interactive-html-preview — Run a self-contained HTML dashboard from the agent
- category: review
- user: someone who gets a generated report or dashboard
- surface: desktop
- trigger: agent opens an HTML file in Preview
- steps: 1. Open preview 2. Built-in JS runs in an isolated frame 3. Use filters and charts 4. Open an external link via a downloaded copy
- result: interactive page without leaving the app
- failure cases: external scripts, API requests, pop-ups and form submits are blocked; >16 MB needs "Preview anyway", >64 MB refused; local pages can only read their own folder (desktop.md:295-297)
- evidence: read-in-code (`apps/desktop/src/components/ui/sandboxed-frame.tsx:11`, `:35` sandbox flags `allow-scripts`)
- source: user-guide/desktop.md:295-297; apps/desktop/src/components/ui/sandboxed-frame.tsx:11
- distinctive: scripts run but are fenced off from network and navigation; local files are confined to their folder and credential files are refused

### hermes-ui.preview-rail-and-files — Preview files and tool outputs beside the chat
- category: review
- user: someone checking outputs while chatting
- surface: desktop
- trigger: file card, tool output, or link opens the right-hand preview rail
- steps: 1. Open item 2. Read it beside the chat 3. Use Show in Explorer/Finder or Download
- result: rendered preview; reveal in file manager only for files on this computer
- failure cases: remote-machine files show Download instead; Webapp never shows reveal (desktop.md:289)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:289-290
- distinctive: "Show in folder" is hidden entirely when the file lives on another machine

### hermes-ui.export-markdown-report — Export a report to Word or PDF
- category: review
- user: someone who needs a shareable document
- surface: desktop
- trigger: Export on a rendered `.md` preview
- steps: 1. Open menu 2. Pick formats (unavailable ones are disabled with reason) 3. Save `<name>-export`
- result: Markdown, Word and PDF copies with sources and tables carried over
- failure cases: Word needs the documents environment; PDF needs LibreOffice; failed checks stop publication; not for SSH workspaces (desktop.md:291)
- evidence: claimed-in-docs (code: `apps/desktop/src/i18n/zh_report_export.ts` exists; export logic not opened)
- source: user-guide/desktop.md:291
- distinctive: `[n]` citations link to a Sources entry in the exported file

### hermes-ui.browser-pane-background-tabs — Let the agent browse while you work in another chat
- category: watch
- user: someone with several chats each driving a browser
- surface: desktop
- trigger: agent uses the in-app Browser in a chat
- steps: 1. Start browser task in chat A 2. Switch to chat B 3. A keeps its own page; saved logins fill only in main chat or front tab
- result: parallel browser work without interference
- failure cases: notifications, location, camera, mic and clipboard-read requests are refused; site download still asks where to save (desktop.md:292-293)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:292-293
- distinctive: per-chat browser pages and explicit permission refusal for sites

### hermes-ui.hide-vs-close-stateful-pane — Hide a browser or terminal without losing state
- category: review
- user: someone who wants a pane gone but its state kept
- surface: desktop
- trigger: zone menu: Hide (vs Close)
- steps: 1. Hide Browser or Terminal 2. Restore later 3. Close only when done
- result: page form input, timers and shell scrollback survive Hide; Close releases them
- failure cases: hidden body does not take shortcuts or focus (desktop.md:294)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:294
- distinctive: the agent's browser automation target survives a Hide

### hermes-ui.terminal-per-machine — Open a shell on this device or a registered remote machine
- category: steer
- user: developer who needs a shell next to the agent
- surface: desktop
- trigger: Ctrl+` (show), Ctrl+Shift+` (new), chevron under + (pick machine)
- steps: 1. Ctrl+` 2. Pick machine (This device or SSH) 3. Work in the shell 4. Add selected output to chat
- result: tab runs on the chosen machine and keeps running when hidden
- failure cases: editing an SSH machine disconnects its tabs (press Enter to reconnect); removed machine tabs say so and do not fall back (desktop.md:428-437)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:420-437
- distinctive: a terminal tab is bound to its machine across relaunch, not to the active machine

### hermes-ui.browse-files — Browse and preview the working directory
- category: review
- user: someone following what the agent reads and edits
- surface: desktop
- trigger: File browser in right sidebar; `hermes desktop --cwd <path>`
- steps: 1. Open file browser 2. Expand folders 3. Preview a file
- result: read-only tree and preview
- failure cases: none documented
- evidence: claimed-in-docs
- source: user-guide/desktop.md:371-373
- distinctive: none

### hermes-ui.artifacts-gallery — Browse images, files and links the sessions produced
- category: review
- user: someone looking for something an agent made
- surface: desktop
- trigger: Artifacts in sidebar or command palette
- steps: 1. Open Artifacts 2. Search or browse 3. Open preview; jump to source session 4. Download, open in browser or copy
- result: one gallery across sessions
- failure cases: remote file artifacts download through the originating agent; missing session gives error rather than a local file (desktop.md:379)
- evidence: read-in-code (`apps/desktop/src/app/artifacts/` 3 files, route `/artifacts`) + claimed-in-docs
- source: user-guide/desktop.md:375-387, 379; apps/desktop/src/app/routes.ts:90
- distinctive: suggestion chips above composer can be dismissed without deleting the file

### hermes-ui.review-git-changes-and-commit — Review, stage, commit and open a PR from the app
- category: review
- user: developer finishing agent work
- surface: desktop
- trigger: Cmd/Ctrl+G review pane
- steps: 1. Open review pane 2. Pick scope (Uncommitted / Branch / Last turn) 3. Stage or revert files 4. Generate commit message 5. Commit or Commit & Push 6. Create PR via `gh`, or Ask Hermes to open PR
- result: commit and PR created
- failure cases: Branch and Last turn scopes are read-only; falls back to an edit recorded in chat if Git shows nothing (desktop.md:447)
- evidence: claimed-in-docs (`apps/desktop/src/app/right-sidebar/review/index.tsx` exists)
- source: user-guide/desktop.md:443-447
- distinctive: "Last turn" scope shows exactly what the agent changed in its most recent turn

### hermes-ui.create-worktree-lane — Create a worktree lane for a parallel agent task
- category: start
- user: someone who wants the agent to work on a copy of the repo
- surface: desktop
- trigger: Cmd/Ctrl+Shift+B or New worktree on a project
- steps: 1. Create worktree on new branch 2. Chat follows the agent into the lane at end of turn 3. Remove: delete directory (branch stays), hide lane, or force
- result: separate lane under the project
- failure cases: force needed when uncommitted changes exist (desktop.md:448)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:448; user-guide/git-worktrees.md
- distinctive: the chat re-scopes itself to the worktree the agent made

### hermes-ui.repo-discovery-projects — Find repositories automatically for the sidebar
- category: setup
- user: user with many checkouts
- surface: desktop
- trigger: automatic home scan on first run
- steps: 1. Open Settings → Workspace 2. Set roots, excludes, or disable scan 3. Group by Projects 4. Drag to reorder
- result: projects list scoped to chosen roots
- failure cases: disabling scan clears disk-discovery cache; Hide from sidebar is separate (desktop.md:328-347)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:328-347
- distinctive: a bounded-depth home scan with per-agent include and exclude lists

### hermes-ui.sessions-list-unread-archive — Manage the session list
- category: review
- user: someone with many sessions
- surface: desktop
- trigger: sidebar, right-click, Cmd/Ctrl+Shift+F
- steps: 1. Right-click → Mark as read/unread, Pin, Archive 2. Search by title or id 3. Group by Projects, show all
- result: list stays manageable
- failure cases: mark save failure reverts with an error (desktop.md:277)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:277, 344-346, 648-656
- distinctive: a timeline rail for long chats with per-prompt markers (desktop.md:302)

### hermes-ui.transcript-navigation — Move around a long conversation
- category: review
- user: someone with a long session
- surface: desktop
- trigger: timeline rail hover/click; Cmd/Ctrl+F find bar; scroll
- steps: 1. Hover rail to list prompts 2. Click one to jump 3. Show earlier to page back; Find in page for text
- result: jump to a prompt; reading position kept when new output arrives
- failure cases: saved position is per installation, not synced (desktop.md:303)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:302-304
- distinctive: reading position is pinned to a saved reply, not to pixel scroll

### hermes-ui.watch-work-log — Follow the agent's steps and fold them when done
- category: watch
- user: someone reading a long tool-heavy turn
- surface: desktop
- trigger: any running turn
- steps: 1. Watch one-line rows for thoughts and tool calls 2. Turn ends and rows fold into "Worked for 1m 3s" 3. Click to expand the steps and their output
- result: transcript stays readable
- failure cases: final message never folds; Collapse thinking setting controls thought display (desktop.md:305)
- evidence: read-in-code (`apps/desktop/src/styles.css:2593`, `apps/desktop/src/lib/render-weight.ts:299`) + claimed-in-docs
- source: user-guide/desktop.md:305; apps/desktop/src/styles.css:2593; apps/desktop/src/lib/render-weight.ts:299
- distinctive: fold keeps long answers and files outside the fold (desktop.md:305)

### hermes-ui.watch-task-progress — See the agent's task list above the composer
- category: watch
- user: someone tracking a multi-phase job
- surface: desktop
- trigger: Tasks header above composer
- steps: 1. Expand header 2. Scroll inside the list
- result: phases visible without moving the conversation
- failure cases: none documented
- evidence: claimed-in-docs
- source: user-guide/desktop.md:301
- distinctive: none

### hermes-ui.watch-status-bar — Read live session state and set quick controls
- category: watch
- user: power user tracking cost and context
- surface: desktop
- trigger: status bar along the bottom
- steps: 1. Read context % 2. Click for Context Usage breakdown and plan allowance 3. Right-click to show cache hit rate, tokens/sec, model, approvals, etc. 4. Drag to reorder; Cmd/Ctrl+Shift+S toggles
- result: per-session YOLO toggle and meters
- failure cases: stale allowance shown greyed for up to six hours after a rate-limited refresh (desktop.md:314)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:309-318
- distinctive: distinguishes chat context from a shared subscription allowance

### hermes-ui.watch-live-subagents — Watch and steer delegated workers
- category: watch
- user: someone who delegated work to subagents
- surface: desktop
- trigger: Subagents frame above composer while workers are live
- steps: 1. Read count and latest activity 2. Expand roster 3. Select a worker 4. Steer or Stop
- result: guidance queued for next checkpoint; stop ends the worker
- failure cases: "Subagent updates delayed" with retry backoff to once a minute (desktop.md:363)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:363, 439-441
- distinctive: Steer acknowledges queuing, not that the child has read it (desktop.md:441)

### hermes-ui.popout-session-window — Pop a chat into its own window
- category: watch
- user: someone with several monitors
- surface: desktop
- trigger: session context menu → New window, or Cmd/Ctrl+Shift+N
- steps: 1. Pop out 2. Window shows only the chat 3. Live output streams to every window showing the session
- result: parked long-running session
- failure cases: none documented
- evidence: claimed-in-docs
- source: user-guide/desktop.md:394
- distinctive: none

### hermes-ui.interface-mode-simple-advanced — Choose Simple or Advanced layout
- category: setup
- user: someone who finds the full app noisy
- surface: desktop
- trigger: layout editor (Cmd/Ctrl+Shift+\) or Settings → Appearance
- steps: 1. Choose Advanced or Simple 2. In Simple, pick sidebar left or right 3. Each mode remembers its own arrangement
- result: fewer panes; keybinds still work
- failure cases: Simple hides statusbar, terminal, file browser and review; Capabilities and Messaging stay (desktop.md:397-410)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:397-410
- distinctive: a layout says what is on screen, opening or closing panes to match

### hermes-ui.layout-presets — Pick a workspace layout preset
- category: setup
- user: someone who wants a known arrangement
- surface: desktop
- trigger: layout editor
- steps: 1. Choose Basic, Focus, Default, Terminal deck or Quad 2. Save a custom layout
- result: panes opened or left resting as the preset defines
- failure cases: none documented
- evidence: claimed-in-docs
- source: user-guide/desktop.md:404
- distinctive: resting rails keep keybinds in sync with what is visible

### hermes-ui.theme-and-appearance — Change theme, font, zoom and language
- category: setup
- user: anyone personalizing the UI
- surface: desktop
- trigger: Settings → Appearance; zoom shortcuts; language switcher
- steps: 1. Pick theme or import a VS Code Marketplace theme 2. Pick chat and terminal fonts 3. Zoom in half steps 4. Switch language (EN, zh-Hans, zh-Hant, JA, AR, RU)
- result: theme and fonts applied per agent
- failure cases: missing glyphs fall back to the theme stack (desktop.md:325)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:321-327, 539, 651-652
- distinctive: any VS Code theme can be imported and converted in-app

### hermes-ui.rebind-shortcuts — Remap keyboard shortcuts
- category: setup
- user: keyboard-heavy user
- surface: desktop
- trigger: Settings → Keyboard Shortcuts or Cmd/Ctrl+/
- steps: 1. Remap a binding 2. Duplicates flagged as conflicts
- result: custom bindings
- failure cases: duplicate assignment conflict
- evidence: claimed-in-docs
- source: user-guide/desktop.md:650
- distinctive: plugin-contributed shortcuts appear in the same panel

### hermes-ui.keep-agents-in-roster — Manage the agent roster and open each agent's Bot Chat
- category: setup
- user: someone running several named agents
- surface: desktop
- trigger: Agents view; agent row click
- steps: 1. Click an agent to open its Bot Chat 2. Hide or unhide agents 3. Create agent with + (pick a machine)
- result: one canonical chat per agent; hidden agents still resolve @mentions
- failure cases: classic mode hidden state stored in the agent's own config (desktop.md:636)
- evidence: read-in-code (`apps/desktop/src/plugins/hermes-bots/roster-pane.tsx`, `screen-*` files) + claimed-in-docs
- source: user-guide/desktop.md:575-641; apps/desktop/src/plugins/hermes-bots/
- distinctive: the Agents feature is a removable built-in plugin ("Hermes Market → Plugins → Agents")

### hermes-ui.at-mention-agent-handoff — Hand a message to another agent with @name
- category: steer
- user: someone delegating across agents
- surface: desktop
- trigger: @researcher in any chat
- steps: 1. Type @name and text 2. Active agent hands off and reports back
- result: teammate replies in its own Bot Chat
- failure cases: protocol taught to each Bot Chat by config `agent.bot_mode_protocol` (default on) (desktop.md:611-618)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:611-618
- distinctive: agents message each other through the same chat surface

### hermes-ui.group-chat-room — Start a group chat where several agents deliberate
- category: steer
- user: someone wanting multi-agent discussion
- surface: desktop
- trigger: New group chat in Group chats section
- steps: 1. Create room 2. Add members 3. Send; agents reply by turn rules
- result: shared transcript
- failure cases: none documented in the user guide; see user-guide/bot-mode.md (not read)
- evidence: read-in-code (`apps/desktop/src/plugins/hermes-bots/group-chat*.tsx`, `group-rounds.ts`) + claimed-in-docs
- source: user-guide/desktop.md:586-589; apps/desktop/src/plugins/hermes-bots/group-rounds.ts
- distinctive: round-based turn logic decides which members reply (group-rounds.ts)

### hermes-ui.export-import-agent — Export an agent as one archive and import it elsewhere
- category: setup
- user: someone moving a configured agent
- surface: desktop
- trigger: ⌘K → Export agent… / Import agent…; or rail right-click
- steps: 1. Export to .tar.gz (keys stripped) 2. Import on this device 3. Use `hermes profile import` on another machine
- result: skills, memory, persona, crons, plugins, settings and appearance travel together
- failure cases: API keys are stripped; import creates the agent only on this device (desktop.md:659)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:659
- distinctive: appearance (skin, rail color, layout) travels with the agent archive

### hermes-ui.agents-across-machines — Manage machines and agents from one roster
- category: setup
- user: someone with a laptop, a homelab and a cloud box
- surface: desktop
- trigger: Settings → Machines; plug button "Manage machines…"; ⌘K → Machines
- steps: 1. Add a connection with a unique name 2. Connect 3. Agents from all machines appear as @profile-device
- result: one union roster; updates can run fleet-wide
- failure cases: Hermes Cloud entries are skipped for fleet updates (desktop.md:664-668)
- evidence: claimed-in-docs
- source: user-guide/multi-connection-desktop.md:35-116; user-guide/desktop.md:739-790
- distinctive: fleet-wide update button updates backends first, then the app last

### hermes-ui.connect-remote-backend — Point the desktop app at a Hermes running elsewhere
- category: setup
- user: someone with a VPS or home server
- surface: desktop
- trigger: Settings → Machines → Connection mode → Remote machine
- steps: 1. Enter the Webapp URL 2. Sign in 3. Pick agents
- result: sessions run on the remote gateway
- failure cases: remote sign-in windows get no browser permissions; old `?tab=connections` links redirect (desktop.md:741)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:739-790
- distinctive: registry supports LAN, Tailscale, internet, Hermes Cloud and SSH together

### hermes-ui.hermes-cloud-sign-in — Connect to a hosted Hermes Cloud agent
- category: setup
- user: someone who does not want to self-host
- surface: desktop
- trigger: Machines → Hermes Cloud
- steps: 1. Sign in to Nous Portal in browser 2. Pick an agent 3. Connect
- result: session switches to the cloud agent
- failure cases: multi-org accounts re-sign-in to switch org (desktop.md:745)
- evidence: claimed-in-docs (guide `guides/desktop-native-signin.md` not read)
- source: user-guide/desktop.md:742-745
- distinctive: platform-managed machine that also gets the mobile app transfer offer

### hermes-ui.webapp-open-with-launch-link — Open the Webapp in a browser
- category: start
- user: someone who wants the workspace in a browser
- surface: web
- trigger: `hermes webapp` in a terminal
- steps: 1. Run command 2. Browser opens a 60-second, one-use link 3. Signed in tab survives reloads
- result: workspace in browser sharing one conversation with CLI and desktop
- failure cases: bare URL shows sign-in instructions; Linux checks the browser belongs to your OS user; headless prints the link (desktop.md:101-121)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:101-121
- distinctive: on Linux the gateway verifies the connecting OS user for the one-use link

### hermes-ui.webapp-remote-access-oauth — Open the Webapp from a phone or another computer
- category: setup
- user: someone accessing home Hermes remotely
- surface: web
- trigger: `webapp.public_url` set, or Tailscale Serve / Cloudflare Tunnel with Nous OAuth
- steps: 1. `hermes auth add nous` 2. `hermes webapp register --public-url …` 3. Restart gateway 4. Sign in with Nous
- result: remote access behind the sign-in gate
- failure cases: gateway refuses remote serving with no sign-in provider configured (desktop.md:124-126, webapp-auth.md:29)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:123-140; user-guide/features/webapp-auth.md:23-50
- distinctive: fail-closed gate: the Webapp will not serve beyond loopback until a provider is set

### hermes-ui.webapp-password-and-oidc — Sign in with a password or self-hosted OIDC
- category: setup
- user: operator with no Nous account
- surface: web
- trigger: `hermes webapp password`; or OIDC config (Keycloak, Authentik, Okta)
- steps: 1. Set password interactively or via env/secret 2. Or configure OIDC claims 3. Sign in
- result: gate opens for that identity
- failure cases: one owner per Hermes (webapp-auth.md:97); sign-out invalidates links and tokens
- evidence: claimed-in-docs
- source: user-guide/features/webapp-auth.md:51-77, 197-340
- distinctive: refused bearer use of browser cookies, so sign-out ends access completely (desktop.md:115-121)

### hermes-ui.webapp-sign-out — Sign out everywhere from the CLI
- category: recover
- user: operator who wants to kill access
- surface: web
- trigger: `hermes webapp --sign-out`
- steps: 1. Run command 2. Sockets close, links invalidate, browsers signed out
- result: all Webapp sessions end; native apps that signed in on their own stay signed in
- failure cases: none documented
- evidence: claimed-in-docs
- source: user-guide/desktop.md:115-121; user-guide/features/webapp-auth.md:525-530
- distinctive: native Hermes apps are deliberately exempt

### hermes-ui.webapp-status-page — See gateway health and resource pressure
- category: watch
- user: operator checking health
- surface: web
- trigger: `/` (mapped to `RootRedirect`; its target was not read); resource-pressure banner
- steps: 1. Open dashboard 2. Read status banner 3. Follow the banner
- result: health view
- failure cases: memory-pressure banner appears when the gateway is under pressure
- evidence: read-in-code (`web/src/App.tsx:156-176` `"/": RootRedirect`; `web/src/components/MemoryPressureBanner.tsx`) + claimed-in-docs
- source: web/src/App.tsx:156-176; user-guide/features/web-dashboard.md:135-165
- distinctive: the status page content is claimed in docs only; the root path is a redirect in code

### hermes-ui.webapp-chat-embedded-terminal — Chat with the agent in the Webapp
- category: steer
- user: browser user
- surface: web
- trigger: Chat nav item (`/chat`)
- steps: 1. Open Chat 2. Terminal stays mounted across navigation 3. Send and read output
- result: embedded terminal chat with xterm
- failure cases: none documented
- evidence: read-in-code (`web/src/pages/ChatPage.tsx:7-20` xterm/WebGL)
- source: web/src/App.tsx:138-145, 178-190; web/src/pages/ChatPage.tsx:7-20; user-guide/features/web-dashboard.md:166
- distinctive: the terminal keeps its PTY and WebSocket when you leave the Chat tab

### hermes-ui.webapp-sessions-browse — Browse, search and resume sessions in the Webapp
- category: review
- user: operator reviewing history
- surface: web
- trigger: Sessions nav item
- steps: 1. Open Sessions 2. Search 3. Open a session's messages
- result: history view
- failure cases: bulk maintenance while a gateway owns the store (web-dashboard.md:921)
- evidence: read-in-code (`web/src/App.tsx:156-176` route `/sessions`) + claimed-in-docs
- source: web/src/App.tsx:156-176; user-guide/features/web-dashboard.md:320-335, 895-921
- distinctive: none beyond profile-scoped views

### hermes-ui.webapp-logs-analytics — Read logs and usage analytics
- category: review
- user: operator debugging or budgeting
- surface: web
- trigger: Logs and Analytics nav items
- steps: 1. Open Logs 2. Filter 3. Open Analytics usage
- result: logs and usage charts
- failure cases: none documented
- evidence: read-in-code (routes `/logs`, `/analytics` in web/src/App.tsx:156-176) + claimed-in-docs
- source: web/src/App.tsx:156-176; user-guide/features/web-dashboard.md:336-355
- distinctive: none

### hermes-ui.webapp-models-page — Browse and change models in the Webapp
- category: decide
- user: operator choosing models
- surface: web
- trigger: Models nav item
- steps: 1. Open Models 2. Compare or change model
- result: model settings
- failure cases: none documented; the page's behaviour was not read
- evidence: read-in-code (route `/models`, web/src/App.tsx:156-176; `web/src/pages/ModelsPage.tsx` exists) only
- source: web/src/App.tsx:156-176; web/src/pages/ModelsPage.tsx
- distinctive: none verified

### hermes-ui.webapp-config-and-keys — Edit config and API keys
- category: setup
- user: operator editing YAML-backed settings
- surface: web
- trigger: Config and Keys nav items
- steps: 1. Open Config (schema-driven form) 2. Save 3. Open Keys to add or delete env values
- result: config and env updated
- failure cases: none documented
- evidence: claimed-in-docs
- source: user-guide/features/web-dashboard.md:273-318; web/src/App.tsx:156-176
- distinctive: keys are shown as an env list, separate from config

### hermes-ui.webapp-cron-jobs — Manage scheduled jobs in the Webapp
- category: schedule
- user: operator with recurring agent work
- surface: web
- trigger: Cron nav item
- steps: 1. Open Cron 2. Create, pause, edit or delete a job
- result: schedule changed
- failure cases: none documented
- evidence: read-in-code (`/cron` route) + claimed-in-docs
- source: web/src/App.tsx:156-176; user-guide/features/web-dashboard.md:356-366
- distinctive: none

### hermes-ui.webapp-skills-plugins-mcp — Manage skills, plugins and MCP servers
- category: setup
- user: operator extending the agent
- surface: web
- trigger: Skills, Plugins and MCP nav items
- steps: 1. Browse or toggle skills 2. Enable/disable plugins 3. Add or edit MCP servers
- result: capabilities changed
- failure cases: none documented
- evidence: read-in-code (routes in web/src/App.tsx) + claimed-in-docs
- source: web/src/App.tsx:156-176; user-guide/features/web-dashboard.md:378-402
- distinctive: none

### hermes-ui.webapp-webhooks-manage — Create, rotate and delete webhook endpoints
- category: schedule
- user: operator wiring external events
- surface: web
- trigger: Webhooks nav item
- steps: 1. Create (+) 2. Copy secret 3. Rotate or delete
- result: endpoint live; secret shown once
- failure cases: signature checks (WebhooksPage.signature.test in repo, not read)
- evidence: read-in-code (`web/src/pages/WebhooksPage.tsx` imports Copy, RotateCw, Trash2) + claimed-in-docs
- source: web/src/pages/WebhooksPage.tsx:1-15; user-guide/features/web-dashboard.md:403-415
- distinctive: rotate-secret control on the page

### hermes-ui.webapp-pairing-approve — Approve or revoke users who message the bot
- category: decide
- user: operator controlling who can use a bot
- surface: web
- trigger: Pairing nav item
- steps: 1. Review pending requests 2. Approve or deny 3. Revoke approved users
- result: user allowed or removed
- failure cases: none documented
- evidence: read-in-code (`web/src/lib/api.ts:1188` `approvePairing`; `web/src/pages/PairingPage.tsx:55` `handleApprove`)
- source: web/src/lib/api.ts:1188; web/src/pages/PairingPage.tsx:33-55; user-guide/features/web-dashboard.md:416-427
- distinctive: none

### hermes-ui.webapp-channels — Set up messaging channels in the Webapp
- category: setup
- user: operator connecting chat platforms
- surface: web
- trigger: Channels nav item
- steps: 1. Open a channel card 2. Enter credentials or scan 3. Enable
- result: platform connected
- failure cases: per-platform detail belongs to the messaging agent's area
- evidence: read-in-code (route `/channels`; `web/src/pages/ChannelsPage.tsx`) + claimed-in-docs
- source: web/src/App.tsx:156-176; user-guide/features/web-dashboard.md:428-442
- distinctive: none

### hermes-ui.webapp-system-restart — Restart services and read background services
- category: recover
- user: operator after a failure
- surface: web
- trigger: System nav item
- steps: 1. Open System 2. Review background services 3. Restart or reload
- result: services restarted
- failure cases: "/reload" slash command reloads config (web-dashboard.md:785)
- evidence: read-in-code (route `/system`) + claimed-in-docs
- source: web/src/App.tsx:156-176; user-guide/features/web-dashboard.md:443-486, 785-795
- distinctive: a backend-migration card shows the state of moving a dashboard backend to the gateway (web/src/components/BackendMigrationCard.tsx)

### hermes-ui.webapp-move-dashboard-to-gateway — Move the dashboard backend into the gateway
- category: recover
- user: operator consolidating processes
- surface: web
- trigger: Backend migration card (dry-run preview, then move)
- steps: 1. Preview the move 2. Move 3. Keep or restore the dashboard
- result: dashboard runs inside the gateway
- failure cases: clients see a reconnect after the move (web-dashboard.md:766)
- evidence: read-in-code (`web/src/components/BackendMigrationCard.tsx`, `DashboardMovingModal.tsx`) + claimed-in-docs
- source: user-guide/features/web-dashboard.md:487-606, 766; web/src/components/DashboardMovingModal.tsx
- distinctive: a dry-run preview of the migration before any change

### hermes-ui.webapp-profile-builder — Create a profile in the browser
- category: setup
- user: operator adding an agent
- surface: web
- trigger: Profiles → new (`/profiles/new`)
- steps: 1. Open builder 2. Fill fields 3. Create (receipt shown)
- result: profile created
- failure cases: none documented
- evidence: read-in-code (`web/src/App.tsx:156-176` `/profiles/new`; `web/src/pages/ProfileCreationReceipt.tsx`) + claimed-in-docs
- source: web/src/App.tsx:156-176; user-guide/features/web-dashboard.md:367-377
- distinctive: a creation receipt page

### hermes-ui.webapp-plugin-dashboard-theme — Add a dashboard theme or plugin
- category: setup
- user: developer customising the dashboard
- surface: web
- trigger: YAML files in `~/.hermes/dashboard-themes/`; plugin folders with a manifest
- steps: 1. Write theme YAML or plugin 2. Reload or rescan 3. Replace built-in pages or add slots
- result: custom look or tab
- failure cases: HMR re-registration rules; slot-only plugins
- evidence: claimed-in-docs (`web/src/plugins/registry.ts` exists)
- source: user-guide/features/extending-the-dashboard.md:67-900; web/src/plugins/registry.ts
- distinctive: plugin tabs can override a built-in page or only contribute to page-scoped slots

### hermes-ui.desktop-plugin-kanban — Use the Kanban board for multi-agent work
- category: decide
- user: person coordinating several agents
- surface: desktop
- trigger: Kanban plugin (off by default) in Capabilities → Plugins
- steps: 1. Enable plugin 2. Switch boards 3. Open card drawer 4. Set model override 5. Filter and see run clock
- result: tasks flow across lanes
- failure cases: plugin ships off by default
- evidence: read-in-code (`apps/desktop/src/plugins/kanban/plugin.tsx:87` `defaultEnabled: false`; board/drawer files)
- source: apps/desktop/src/plugins/kanban/plugin.tsx:8, 87; user-guide/features/kanban.md:807-840
- distinctive: auto vs manual orchestration toggle on the board (kanban.md:840)

### hermes-ui.desktop-plugin-radio — Play internet radio from the status bar
- category: watch
- user: someone who wants background music
- surface: desktop
- trigger: Radio plugin (off by default) → status-bar widget
- steps: 1. Enable Radio 2. Press Play 3. Pick station or search Radio Browser 4. Next to change station
- result: stream plays; closing window stops playback
- failure cases: live broadcasts cannot skip songs; no background audio (radio/README.md)
- evidence: read-in-code (`apps/desktop/src/plugins/radio/plugin.js:688` `defaultEnabled: false`)
- source: apps/desktop/src/plugins/radio/README.md; apps/desktop/src/plugins/radio/plugin.js:688
- distinctive: the only bundled plugin whose whole purpose is leisure

### hermes-ui.memory-graph-star-map — Explore what Hermes has learned as a graph
- category: review
- user: someone curious about memory and skills
- surface: desktop
- trigger: command palette "Memory Graph", status bar, or `/journey`
- steps: 1. Open map 2. Filter All/Used/Learned 3. Play timeline scrubber 4. Edit or delete a node 5. Share layout code
- result: zoomable map; layout-only share code
- failure cases: share code excludes memory and skill text (desktop.md:452)
- evidence: read-in-code (`apps/desktop/src/app/starmap/share-code.ts:181` `encodeShareCode`, `:186` `decodeShareCode`)
- source: user-guide/desktop.md:450-452, 569; apps/desktop/src/app/starmap/share-code.ts:181-186
- distinctive: share code is layout only, so a shared map carries no memory text

### hermes-ui.routines-recurring-tasks — Create and manage recurring agent tasks
- category: schedule
- user: someone who wants a recurring task per agent
- surface: desktop
- trigger: Routines view in left rail or per-chat Overview pane
- steps: 1. Open Routines 2. Create a routine 3. Pause, edit, run or delete
- result: scheduled cron job owned by the agent
- failure cases: run history and actions go to the owning agent even when another agent is active (desktop.md:570)
- evidence: read-in-code (`apps/desktop/src/app/routines/` 25 files, route `/cron`) + claimed-in-docs
- source: user-guide/desktop.md:570, 589-591; apps/desktop/src/app/routines/
- distinctive: a cron job's owner decides where its actions go, not the active agent

### hermes-ui.capabilities-page — Browse and toggle capabilities (skills, plugins, toolsets)
- category: setup
- user: someone configuring tools
- surface: desktop
- trigger: Capabilities route (kept visible even in Simple mode)
- steps: 1. Open Capabilities 2. Browse skills catalog 3. Install optional skill 4. Toggle plugins
- result: capabilities enabled
- failure cases: none documented
- evidence: read-in-code (`apps/desktop/src/app/routes.ts:87`; `apps/desktop/src/app/capabilities/` 172 files) + claimed-in-docs
- source: apps/desktop/src/app/routes.ts:87; user-guide/desktop.md:568, 404-410
- distinctive: skills catalog one-click install flips the row to installed when done (desktop.md:568)

### hermes-ui.command-center — Run multi-agent orchestration from one screen
- category: decide
- user: operator coordinating many agents
- surface: desktop
- trigger: Cmd/Ctrl+. or route `/command-center`
- steps: 1. Open Command Center 2. See agents and their work 3. Act on them
- result: orchestration view
- failure cases: not documented in detail
- evidence: read-in-code (route `/command-center`, apps/desktop/src/app/routes.ts:85; app/command-center/ 3 files) + claimed-in-docs (desktop.md:573)
- source: apps/desktop/src/app/routes.ts:85; user-guide/desktop.md:573, 648
- distinctive: none verified

### hermes-ui.inbox — Review items in the inbox
- category: alerted
- user: someone checking pending items
- surface: desktop
- trigger: `/inbox` route
- steps: 1. Open Inbox 2. Read items
- result: list of items needing attention
- failure cases: not explored in detail
- evidence: read-in-code (route `/inbox`, apps/desktop/src/app/routes.ts:92; app/inbox/ 2 files)
- source: apps/desktop/src/app/routes.ts:92
- distinctive: none verified

### hermes-ui.session-import — Import sessions from another source
- category: setup
- user: someone with prior chat history
- surface: desktop
- trigger: `/session-import` route
- steps: 1. Open import 2. Choose source 3. Import
- result: sessions imported
- failure cases: not explored in detail
- evidence: read-in-code (route, apps/desktop/src/app/routes.ts:82; app/session-import/ 3 files)
- source: apps/desktop/src/app/routes.ts:82
- distinctive: none verified

### hermes-ui.mobile-connect-phone — Connect the Hermes Mobile app to your server
- category: setup
- user: owner of a self-hosted Hermes wanting it on a phone
- surface: mobile
- trigger: install the Hermes Mobile app; Connect to a Self-Hosted Server
- steps: 1. Over Tailscale: connect Tailscale, enter `https://<machine>.<tailnet>.ts.net` 2. Or Cloudflare Tunnel hostname 3. Tap Connect 4. Sign in with Nous account 5. Pick agents
- result: phone sees chosen agents
- failure cases: no port number in address; sign-in auto-detected (mobile.md:126-136)
- evidence: claimed-in-docs (the mobile app source is not in this repo; `apps/desktop/src/app/discovery/tray-qr.tsx:4` only links to it)
- source: user-guide/mobile.md:58-137
- distinctive: a sign-in-based connection that needs no port forwarding

### hermes-ui.mobile-push-notifications — Get phone alerts for replies, approvals and automations
- category: alerted
- user: mobile user
- surface: mobile
- trigger: pair notifications in app Settings → Notifications → Set up notifications
- steps: 1. Allow notifications 2. Pick event types 3. Choose Desktop Messages policy (Always / Only when away / Never) 4. Toggle sub-agent completions 5. Send Test
- result: push alerts with encrypted previews
- failure cases: when encrypted preview unavailable, a content-free alert is sent, never plaintext; relay and OS push providers cannot read previews (mobile.md:138-152)
- evidence: claimed-in-docs + read-in-code (plugin description, plugin-catalog/hermes-mobile-app-connector.yaml)
- source: user-guide/mobile.md:138-152; plugin-catalog/hermes-mobile-app-connector.yaml
- distinctive: "Only when I'm away" suppresses routine alerts while the user is at the computer, but approvals still notify (mobile.md:149)

### hermes-ui.mobile-device-access — Let the agent use phone Calendar, Reminders, Health, Contacts, location and alarms
- category: steer
- user: mobile user who wants the agent to act on device data
- surface: mobile
- trigger: agent calls a mobile_* tool after the phone is paired
- steps: 1. Pair phone (dashboard connection) 2. Agent issues mobile_* request 3. Phone claims request and posts result 4. Result enters chat
- result: device data in the conversation
- failure cases: device results go to the model provider; pruned after 24 h; no access until an agent is granted (plugin-catalog yaml)
- evidence: read-in-code (plugin-catalog/hermes-mobile-app-connector.yaml, the plugin manifest description listing the tools); implementation not in this repo
- source: plugin-catalog/hermes-mobile-app-connector.yaml (description)
- distinctive: a device request can schedule one follow-up cron reply when its result arrives

### hermes-ui.mobile-live-activity — See a live agent status on the phone
- category: watch
- user: mobile user
- surface: mobile
- trigger: Live Activity on the phone (plugin feature)
- steps: 1. Start a turn 2. Watch Live Activity snapshot
- result: counts and times, never names or text
- failure cases: none documented
- evidence: read-in-code (plugin-catalog yaml description) only
- source: plugin-catalog/hermes-mobile-app-connector.yaml
- distinctive: snapshots carry only HMAC-keyed ids and counts

### hermes-ui.mobile-subscription-and-shop — Buy or restore a mobile subscription
- category: setup
- user: mobile user
- surface: mobile
- trigger: mobile shop
- steps: 1. Open shop 2. Subscribe or restore
- result: plan active
- failure cases: missing credits or hidden shop (mobile.md:208)
- evidence: claimed-in-docs
- source: user-guide/mobile.md:186-220
- distinctive: none; billing terms are docs-only and were not checked against code

### hermes-ui.desktop-auto-update — Update the app and backend
- category: recover
- user: any desktop user
- surface: desktop
- trigger: background check; "Restart to update" action; About → Update now
- steps: 1. Wait for background prestage 2. Click Restart to update 3. For source builds, rely on GitHub token order if rate limited
- result: app and runtime replaced together; backend updates offered for all machines
- failure cases: GitHub anonymous rate limit (60/h per address) on source builds; a rejected token is logged once and the request retried anonymously (desktop.md:663-684)
- evidence: read-in-code (`apps/desktop/src/app/updates-overlay.tsx`) + claimed-in-docs
- source: user-guide/desktop.md:661-686; apps/desktop/src/app/updates-overlay.tsx
- distinctive: updating the app relaunches it last, after backends, so a stale GUI is warned about

### hermes-ui.desktop-recover-reconnect — Reconnect or recover a failed backend
- category: recover
- user: user whose backend stopped
- surface: desktop
- trigger: failed turn or stopped backend
- steps: 1. Read the failing layer named in the error 2. Reconnect without restart 3. Use the reconnect action
- result: session continues
- failure cases: app vanished after update (desktop.md:1002)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:990-1012
- distinctive: failed turns name the layer that failed

### hermes-ui.renderer-memory-ceiling — Cap the chat renderer's memory on huge sessions
- category: recover
- user: someone with a very long tool-heavy session
- surface: desktop
- trigger: freeze or heavy memory use
- steps: 1. Set `desktop.renderer_max_old_space_mb` 2. Renderer reloads at its limit (max three reloads per minute)
- result: machine stays responsive
- failure cases: wrong YAML indentation makes the app log and ignore the keys (desktop.md:513-522)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:499-522
- distinctive: a memory ceiling that reloads the renderer rather than freezing the machine

### hermes-ui.desktop-uninstall — Remove the app and its data
- category: recover
- user: user leaving
- surface: desktop
- trigger: Settings → About → Danger zone
- steps: 1. Pick how much to remove 2. Confirm
- result: app and selected data removed
- failure cases: not read in detail
- evidence: claimed-in-docs
- source: user-guide/desktop.md:688-708
- distinctive: none verified

### hermes-ui.desktop-deep-link-open — Open a chat or page from a link
- category: start
- user: someone with a `hermes://` link
- surface: desktop
- trigger: `hermes://launch` or a skill install link
- steps: 1. Click link 2. App opens 3. For skills, confirm install
- result: window front; for launch, nothing else happens
- failure cases: anything after `launch` ignored (desktop.md:536)
- evidence: claimed-in-docs
- source: user-guide/desktop.md:536, 568
- distinctive: the open-only link never pre-fills or navigates

### hermes-ui.desktop-window-invoke-hud-or-quick-entry — Invoke shortcuts from anywhere (summary)
- category: other
- user: keyboard user
- surface: desktop
- trigger: global hotkeys (Quick Entry, HUD, snap)
- steps: see the individual journeys above
- result: n/a
- failure cases: Wayland restrictions on several global shortcuts
- evidence: read-in-code (electron/quick-entry.ts, electron/hud-snap-shortcut.ts)
- source: apps/desktop/electron/quick-entry.ts:19; apps/desktop/electron/hud-snap-shortcut.ts
- distinctive: none

## Inventory coverage
- Desktop routes: `session-import` -> hermes-ui.session-import; `new` -> hermes-ui.start-new-chat; `settings` -> hermes-ui.provider-and-credentials-settings, hermes-ui.set-default-model-and-aux-models, hermes-ui.theme-and-appearance, hermes-ui.rebind-shortcuts, hermes-ui.keep-computer-awake, hermes-ui.interface-mode-simple-advanced; `command-center` -> hermes-ui.command-center; `connections` -> hermes-ui.agents-across-machines, hermes-ui.connect-remote-backend; `capabilities` -> hermes-ui.capabilities-page; `messaging` -> hermes-ui.quick-setup-messaging-qr; `webhooks` -> hermes-ui.webapp-webhooks-manage (web) and desktop route only; `artifacts` -> hermes-ui.artifacts-gallery; `cron` -> hermes-ui.routines-recurring-tasks; `inbox` -> hermes-ui.inbox; `profiles` -> hermes-ui.export-import-agent; `agents` -> hermes-ui.keep-agents-in-roster; `starmap` -> hermes-ui.memory-graph-star-map; `design-system` -> not explored
- Desktop bundled plugins: hermes-bots (Agents) -> hermes-ui.keep-agents-in-roster, hermes-ui.at-mention-agent-handoff, hermes-ui.group-chat-room; kanban -> hermes-ui.desktop-plugin-kanban; radio -> hermes-ui.desktop-plugin-radio; hello-runtime -> not explored (sample plugin)
- Webapp nav: `/` -> hermes-ui.webapp-status-page; `/sessions` -> hermes-ui.webapp-sessions-browse; `/files` -> not explored; `/analytics` -> hermes-ui.webapp-logs-analytics; `/models` -> hermes-ui.webapp-models-page; `/logs` -> hermes-ui.webapp-logs-analytics; `/cron` -> hermes-ui.webapp-cron-jobs; `/skills`, `/plugins`, `/mcp` -> hermes-ui.webapp-skills-plugins-mcp; `/channels` -> hermes-ui.webapp-channels; `/webhooks` -> hermes-ui.webapp-webhooks-manage; `/pairing` -> hermes-ui.webapp-pairing-approve; `/profiles`, `/profiles/new` -> hermes-ui.webapp-profile-builder; `/config`, `/env` -> hermes-ui.webapp-config-and-keys; `/system` -> hermes-ui.webapp-system-restart, hermes-ui.webapp-move-dashboard-to-gateway; `/docs` -> not explored; `/chat` -> hermes-ui.webapp-chat-embedded-terminal
- Webapp access: hermes-ui.webapp-open-with-launch-link, hermes-ui.webapp-remote-access-oauth, hermes-ui.webapp-password-and-oidc, hermes-ui.webapp-sign-out; plugins/themes -> hermes-ui.webapp-plugin-dashboard-theme
- Docs features (desktop user guide): Quick Entry -> hermes-ui.quick-entry-global-hotkey, hermes-ui.quick-entry-attach-window; HUD -> hermes-ui.hud-floating-bar, hermes-ui.hud-tap-to-summon, hermes-ui.hud-tab-switch-without-model, hermes-ui.quick-entry-hud-snap; Voice -> hermes-ui.voice-dictation-and-voice-chat, hermes-ui.wake-word-listen; Pets -> hermes-ui.pet-desktop-companion; Browser pane -> hermes-ui.browser-pane-background-tabs, hermes-ui.hide-vs-close-stateful-pane; Agent Screen (bot-screen.md, browser.md:581) -> not explored; Chat features -> hermes-ui.start-new-chat, hermes-ui.queue-steer-or-interrupt-turns, hermes-ui.attach-files-and-images, hermes-ui.suggested-next-prompt, hermes-ui.annotate-live-page, hermes-ui.interactive-html-preview, hermes-ui.preview-rail-and-files, hermes-ui.export-markdown-report, hermes-ui.watch-work-log, hermes-ui.watch-task-progress, hermes-ui.watch-status-bar, hermes-ui.transcript-navigation, hermes-ui.watch-live-subagents, hermes-ui.popout-session-window, hermes-ui.pick-model-in-composer, hermes-ui.terminal-per-machine, hermes-ui.browse-files, hermes-ui.artifacts-gallery, hermes-ui.review-git-changes-and-commit, hermes-ui.create-worktree-lane, hermes-ui.repo-discovery-projects, hermes-ui.sessions-list-unread-archive; Tray/minimize -> hermes-ui.minimize-to-tray, hermes-ui.notifications-tray; Quick setup -> hermes-ui.quick-setup-messaging-qr; Keyboard/command palette -> hermes-ui.command-palette-jump, hermes-ui.rebind-shortcuts; Layouts -> hermes-ui.layout-presets, hermes-ui.interface-mode-simple-advanced; Themes/fonts/language -> hermes-ui.theme-and-appearance; Export/import agent -> hermes-ui.export-import-agent; Multi-machine -> hermes-ui.agents-across-machines, hermes-ui.connect-remote-backend, hermes-ui.hermes-cloud-sign-in; Update -> hermes-ui.desktop-auto-update; Renderer ceiling -> hermes-ui.renderer-memory-ceiling; Uninstall -> hermes-ui.desktop-uninstall; Deep links -> hermes-ui.desktop-deep-link-open; Keep awake -> hermes-ui.keep-computer-awake; Onboarding -> hermes-ui.first-run-setup-guide; Memory graph -> hermes-ui.memory-graph-star-map; Live subagents -> hermes-ui.watch-live-subagents
- Mobile (docs only): hermes-ui.mobile-connect-phone, hermes-ui.mobile-push-notifications, hermes-ui.mobile-device-access, hermes-ui.mobile-live-activity, hermes-ui.mobile-subscription-and-shop; mobile announcement -> hermes-ui.mobile-app-announcement
- Recovery/other: hermes-ui.desktop-recover-reconnect, hermes-ui.webapp-status-page, hermes-ui.desktop-window-invoke-hud-or-quick-entry
- Scheduling in UI: hermes-ui.routines-recurring-tasks, hermes-ui.webapp-cron-jobs, hermes-ui.webapp-webhooks-manage
- Provider/model/credential surfaces: hermes-ui.provider-and-credentials-settings, hermes-ui.set-default-model-and-aux-models, hermes-ui.pick-model-in-composer
- Not separately journeyed: Agents page as a standalone route beyond roster (see hermes-ui.keep-agents-in-roster); Hermes Market plugin toggle; desktop onboarding internals

## Not explored
- Full code for the desktop chat composer, queue, Steer protocol (`apps/desktop/src/app/chat/` 406 files): only the docs and one i18n string were read.
- Voice engines and wake-word internals (`apps/desktop/src/hermes.ts`, `api/system.ts`, `lib/wake-client-capture.ts`): docs read, code only grepped for presence.
- Quick Entry window picker internals (`apps/desktop/electron/quick-entry-window-picker*.ts`): docs only.
- Export report pipeline (`apps/desktop/src/i18n/zh_report_export.ts` present; no export logic opened).
- Settings pages internals (`apps/desktop/src/app/settings/`, 196 files) beyond the documented behaviour.
- Group chat, roster, and Bot Chat code (`apps/desktop/src/plugins/hermes-bots/`, ~250 files): read only file names and a few test names.
- Onboarding flow (`apps/desktop/src/components/onboarding/`), tips and tours (`apps/desktop/src/lib/tips`, `lib/tour`).
- Webapp auth implementation (`hermes_cli` / gateway code): docs only (`user-guide/features/webapp-auth.md`), not the code. This was in another agent's scope.
- Mobile app: source is not in this repo (only `plugin-catalog/hermes-mobile-app-connector.yaml`, its description, and `user-guide/mobile.md`). The plugin's Python implementation (in the `hermes-official-plugins` repo at sha 94a700a1) was not fetched.
- Webapp pages beyond routing: ChannelsPage, WebhooksPage, PairingPage (only handleApprove read), ModelsPage, ConfigPage, EnvPage, SkillsPage, McpPage, ProfilesPage, SystemPage, LogsPage, AnalyticsPage, CronPage, FilesPage, DocsPage and the `web/src/pages/*.test.tsx` suites (their behaviour is claimed-in-docs only).
- `apps/desktop/src/app/redesign/`, `design-system` route, `apps/desktop/src/app/command-center/`, `inbox/`, `session-import/`: route existence only.
- Desktop plugins `hello-runtime` (sample) and `hermes-bots` avatar/pet code.
- Documentation beyond what was needed: `apps/docs/content/en/user-guide/features/bot-screen.md` (Agent Screen), `features/browser.md` (browser pane, Agent Screen companion), `features/kanban*.md` details, `guides/desktop-native-signin.md`, `bot-mode.md`, `profiles.md`, `security.md`, and all `zh-Hans` pages. Messaging platforms (`user-guide/messaging/*`) and CLI/scheduling were owned by other agents.
- `apps/desktop/DESIGN.md`, `ENGINEERING.md` and `BUILDING.md` (design/process docs, not user features).
- Electron main process beyond the three files named above (`apps/desktop/electron/main.ts` and others): not read, so tray, update and window-management claims rest on the docs.
- Tests were treated as evidence of feature existence only; no test was run and nothing was executed from the product.
