# OpenMausBot — whole product (source here is a roster/policy CLI plus README and screenshots)

Source: https://github.com/Open-Maus-Bot/OpenMausBot @ 25dd16e4987436892005bb853fa6f98f1d224ff8 (short 25dd16e) · Licence: MIT (LICENSE; copyright 2026 ArcticX1911) · Surfaces: cli, desktop (screenshots only; app code not in this repo)

Scope note: the checked-out tree has 11 tracked files: 4 `.mjs` modules (27 lines total), `package.json`, `README.md`, `LICENSE`, 4 PNG screenshots. It is one commit. The Electron + React 19 desktop app that the README describes (upstream `milind-soni/OpenMausBot` v0.1.212) is **not** in this source root. Desktop journeys below are therefore `claimed-in-docs` (screenshots and README), and the code-backed journeys are only the CLI.

Base URL used for links: https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/

## Journeys

### openmaus.roster-cli — Print the bot roster and model catalog
- category: setup
- user: developer inspecting the default agent roster
- surface: cli
- trigger: `node src/cli.mjs` or `npm run roster` (package.json script)
- steps: 1. Run `node src/cli.mjs roster`, or any argument other than `check` (the default). 2. Process prints JSON with `release`, `bots`, `models`.
- result: JSON on stdout. Nothing is read from disk or network.
- failure cases: none coded. Any unknown subcommand silently prints the roster. The README path `node files/src/cli.mjs roster` (README.md:21) does not exist in this tree; the real path is `src/cli.mjs`.
- evidence: read-in-code
- source: [src/cli.mjs:5,10](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/src/cli.mjs#L5-L10); [package.json:6](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/package.json#L6)
- distinctive: the release string `v0.1.212` is hard-coded in the CLI, and the roster and models are compile-time constants, not app state.

### openmaus.approval-check — Ask whether an action needs approval
- category: review
- user: developer or operator checking the gate policy
- surface: cli
- trigger: `node src/cli.mjs check [action]`
- steps: 1. Run `check` with an action name, or omit it (default `web-search`). 2. CLI prints `{ "action", "requiresApproval" }` JSON.
- result: boolean. True only for `send-email`, `shell-write`, `git-push`, `web-search`.
- failure cases: unknown or misspelled action returns `requiresApproval: false` with no error.
- evidence: read-in-code
- source: [src/cli.mjs:6-8](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/src/cli.mjs#L6-L8); [src/approvals.mjs:1-5](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/src/approvals.mjs#L1-L5)
- distinctive: this is a pure predicate. Nothing in this repo calls `requiresApproval` except the CLI, so enforcement lives outside the tree or does not exist yet.

### openmaus.gated-action-approval — Gated action waits for a human approval
- category: decide
- user: person whose bot is about to send mail, write to shell, push git, or search the web
- surface: desktop
- trigger: bot invokes one of the four gated actions
- steps: 1. Policy marks the action as gated (code). 2. App is supposed to show an interactive approval card (README). 3. User approves or denies on the next turn (screenshot text).
- result: README says the action waits for approval. No approval card appears in any of the four screenshots.
- failure cases: not found in code. Denial path and timeout are not shown anywhere.
- evidence: read-in-code for the gated list; claimed-in-docs for card behaviour
- source: [src/approvals.mjs:1](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/src/approvals.mjs#L1); [README.md:13](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/README.md#L13); [Screenshots/images1.png](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/Screenshots/images1.png) (Brody text: "If you can approve web search on the next turn")
- distinctive: the gate is one global set of four action names, not per bot (bots.mjs has no approval field). README line 13 says file writes and connected-app mutations are gated, but no such action names exist in the list.

### openmaus.sidebar-roster — Pick a bot from the sidebar
- category: start
- user: person choosing which agent to talk to
- surface: desktop
- trigger: app open
- steps: 1. Sidebar lists bot rows with avatar, name, last-message preview and time. 2. Search box at top filters the list (behaviour not observed). 3. Click a row to open its chat.
- result: chat opens with that bot's name in the header.
- failure cases: not found.
- evidence: claimed-in-docs (screenshots); read-in-code for the three hard-coded defaults
- source: [src/bots.mjs:2-4](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/src/bots.mjs#L2-L4); [README.md:12](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/README.md#L12); [Screenshots/images1.png](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/Screenshots/images1.png)
- distinctive: each contact is an independent agent with its own model. The screenshot roster (Atlas, Scout, Pixel, Milind; Screenshots/images3.png) does not match bots.mjs, and README lists "Omiii", which bots.mjs does not define.

### openmaus.bot-chat — Chat with a bot
- category: steer
- user: person giving a bot a task or a follow-up
- surface: desktop
- trigger: open a bot and type in the composer ("Message <bot>")
- steps: 1. Type in composer. 2. Send. 3. Bot replies with markdown (bold, code spans, bullets) and tool-call chips (check mark plus tool name, e.g. `ToolSearch`, `mcp__ogb__ask_user`).
- result: reply appears in the thread.
- failure cases: not found. Composer in images3.png has a `+` (attach) and a mic (voice) button; their behaviour is not shown.
- evidence: claimed-in-docs
- source: [Screenshots/images1.png](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/Screenshots/images1.png); [Screenshots/images3.png](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/Screenshots/images3.png)
- distinctive: tool calls are shown inline as named chips in the chat, not hidden. In images3.png the bot replies "I don't have a weather API tool available right now" after the user answered the question.

### openmaus.switch-model — Change a bot's model from the chat header
- category: setup
- user: person choosing which backend answers
- surface: desktop
- trigger: click the model chip in the chat header
- steps: 1. Click chip (e.g. "Gemini 3.1 Pro (High)"). 2. Picker opens with a provider rail on the left and a list grouped under the runtime name and version ("Antigravity 1.1.13"). 3. Select a model.
- result: header shows the new model.
- failure cases: not found.
- evidence: read-in-code for default assignments; claimed-in-docs for picker
- source: [src/bots.mjs:2-4](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/src/bots.mjs#L2-L4); [src/models.mjs:1-6](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/src/models.mjs#L1-L6); [Screenshots/images2.png](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/Screenshots/images2.png)
- distinctive: the picker lists three Gemini 3.6 Flash tiers and GPT-OSS 120B; MODEL_CATALOG has only `gemini-3.6-flash-high` and no GPT-OSS (models.mjs:1-6). Screenshot model for Brody (Gemini 3.1 Pro) differs from bots.mjs:2 (Opus 4.6), and Emaily shows "Claude Sonnet 5" where bots.mjs:4 says 4.6. Those screenshots are from a different build than this tree.

### openmaus.ask-user-card — Answer a bot's multiple-choice question
- category: decide
- user: person a bot needs input from
- surface: desktop
- trigger: bot calls the ask_user tool (`mcp__ogb__ask_user` in images3.png)
- steps: 1. Card titled "Your bot has a question" with a subtitle and lettered options A-C (keyboard badges). 2. Click an option. 3. Bot continues from the choice.
- result: bot posts a follow-up ("You chose Lisbon…").
- failure cases: close (X) is shown; what happens to the bot's pending question is not shown. Free-text answer exists (see next journey) but its path is not shown for this card.
- evidence: claimed-in-docs
- source: [Screenshots/images3.png](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/Screenshots/images3.png)
- distinctive: this is the only approval-style card in the screenshots. It asks a question; it does not gate an action (contrast openmaus.gated-action-approval). Options use letter badges A-D or A-C.

### openmaus.bot-onboarding — New bot greets and runs an intake question
- category: setup
- user: person who just created a bot
- surface: desktop
- trigger: "+" at top of sidebar (Screenshots/images1.png); trigger code not in repo
- steps: 1. Bot posts "Hey — I'm your new bot. Nice to meet you." 2. Ask-user card "What do you mostly want help with?" with options Work & projects, Writing & research, Life admin, A bit of everything. 3. Free-text box "Type your own answer".
- result: conversation starts with a stated focus (behaviour after choice not shown).
- failure cases: not found; dismiss (X) shown.
- evidence: claimed-in-docs
- source: [Screenshots/images4.png](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/Screenshots/images4.png)
- distinctive: onboarding reuses the same question card as tool questions, so there is no separate wizard.

### openmaus.computer-panel — View and place a bot's computer
- category: watch
- user: person who wants to see what the bot's machine shows
- surface: desktop
- trigger: monitor icon at top right of chat header (Screenshots/images3.png)
- steps: 1. Click monitor icon. 2. Panel "Computer" shows the bot's screen frame (live image in screenshot). 3. "Open desktop" and "Sleep" buttons. 4. "Runs on" segmented control: Cloud box | This Mac | Off.
- result: panel shows live frame and placement.
- failure cases: not found. Sidebar subtitle "Screen frame" (images3.png) suggests a watch state; not explored.
- evidence: read-in-code for a boolean flag; claimed-in-docs for the panel
- source: [src/bots.mjs:2](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/src/bots.mjs#L2) (only Brody has `cloudComputer: true`); [README.md:3](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/README.md#L3) ("cloud computer panel"); [Screenshots/images3.png](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/Screenshots/images3.png)
- distinctive: "Runs on" is three-way (Cloud box / This Mac / Off), but the code model is a single boolean (`cloudComputer`), which cannot express "This Mac" or "Off".

### openmaus.routines — Schedule recurring tasks for a bot
- category: schedule
- user: person who wants a bot to repeat a task
- surface: desktop
- trigger: Routines section in the Computer panel
- steps: 1. Open Computer panel. 2. See "Routines: recurring tasks this agent runs on a schedule." 3. Click "Create Routine".
- result: not shown. In images3.png the "Create Routine" button is greyed out.
- failure cases: button disabled in the screenshot; reason not shown.
- evidence: claimed-in-docs
- source: [Screenshots/images3.png](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/Screenshots/images3.png)
- distinctive: scheduling sits inside the per-bot computer panel, not in a global calendar. Sidebar "Automations" (images1.png, images2.png, images4.png) may be the same feature; UNVERIFIED.

### openmaus.plugins-entry — Open Plugins
- category: other
- user: person looking for extensions
- surface: desktop
- trigger: "Plugins" in sidebar footer
- steps: not explored (label only).
- result: not explored.
- failure cases: not found.
- evidence: claimed-in-docs
- source: [Screenshots/images1.png](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/Screenshots/images1.png)
- distinctive: nothing, beyond the label.

### openmaus.task-button — "+ Task" in chat header
- category: other
- user: person starting a discrete task
- surface: desktop
- trigger: "+ Task" button in chat header (images1.png, images4.png)
- steps: not explored.
- result: not explored.
- failure cases: not found.
- evidence: claimed-in-docs
- source: [Screenshots/images1.png](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/Screenshots/images1.png)
- distinctive: nothing observed.

### openmaus.voice — Voice input and calls
- category: other
- user: person speaking instead of typing
- surface: voice
- trigger: mic button in composer (images3.png); phone icon in chat header (images1.png)
- steps: not explored.
- result: not explored.
- failure cases: not found.
- evidence: claimed-in-docs (icons only)
- source: [Screenshots/images3.png](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/Screenshots/images3.png)
- distinctive: a phone-call affordance sits in the header next to the model picker. Behaviour unknown.

### openmaus.settings — Open settings
- category: setup
- user: person configuring the app
- surface: desktop
- trigger: gear icon next to user name, bottom left (images1.png)
- steps: not explored.
- result: not explored.
- failure cases: not found.
- evidence: claimed-in-docs
- source: [Screenshots/images1.png](https://github.com/Open-Maus-Bot/OpenMausBot/blob/25dd16e4987436892005bb853fa6f98f1d224ff8/Screenshots/images1.png)
- distinctive: nothing observed.

## Inventory coverage
- `src/cli.mjs` roster command -> openmaus.roster-cli
- `src/cli.mjs` check command -> openmaus.approval-check
- `src/approvals.mjs` gated list -> openmaus.gated-action-approval, openmaus.approval-check
- `src/bots.mjs` default roster -> openmaus.sidebar-roster, openmaus.roster-cli
- `src/models.mjs` catalog -> openmaus.switch-model, openmaus.roster-cli
- `package.json` roster script -> openmaus.roster-cli
- README "explicit human approval cards" -> openmaus.gated-action-approval (card not seen)
- README "connected apps" -> none (no code, no screenshot showing them)
- README "persona" -> none (bots.mjs has no persona field beyond `role`)
- README "workspace scopes" (README.md:12) -> none (not in bots.mjs)
- Sidebar roster, search box -> openmaus.sidebar-roster
- Chat composer, attach `+`, mic -> openmaus.bot-chat, openmaus.voice
- Model picker -> openmaus.switch-model
- Ask-user card (images3, images4) -> openmaus.ask-user-card, openmaus.bot-onboarding
- Onboarding greeting -> openmaus.bot-onboarding
- Computer panel, screen frame, Open desktop, Sleep, Runs on -> openmaus.computer-panel
- Routines, Create Routine -> openmaus.routines
- Sidebar Automations -> openmaus.routines (UNVERIFIED match)
- Sidebar Plugins -> openmaus.plugins-entry
- "+ Task" button -> openmaus.task-button
- Phone icon, mic icon -> openmaus.voice
- Gear / settings -> openmaus.settings
- Notifications -> none (no code, no screenshot)
- Background / scheduled execution in code -> none in this tree (only the UI Routines entry)
- Tool-call chips -> openmaus.bot-chat

## Not explored
- Upstream app source: `milind-soni/OpenMausBot` v0.1.212 Electron/React code is not in this checkout. Nothing about the app's real state, IPC, approval flow or tool bridging was read. No upstream fetch was made.
- Runtime behaviour: nothing was executed (brief forbids it). CLI output and exit paths are read-from-code only.
- Approval card runtime: whether approval is enforced, what Deny does, timeouts, and whether the `mcp__ogb__ask_user` tool is the same mechanism as the approval gate.
- Ask-user card dismiss (X) outcome; free-text answer path.
- Automations, Plugins, "+ Task", phone call, settings, sidebar search: labels only.
- Routines: why "Create Routine" is greyed out; whether Automations and Routines are the same feature.
- Connected apps, persona, workspace scopes, notifications, Windows and Linux differences.
- Model catalog discrepancies (only the high Gemini 3.6 tier, and no GPT-OSS, in models.mjs; Gemini/Claude version drift vs screenshots).
- Four screenshots only, all at 1440x900 with the same app state family; no mobile or dark-theme-other variants.
