# Hermes Agent — CLI, TUI, slash commands, voice, cron, approvals, sessions, delegation, skills, memory, plugins, MCP, setup

Source: https://github.com/NousResearch/hermes-agent @ abbce79b180269ff5e683369772155d7f28d7a41 · Licence: MIT (`LICENSE`) · Surfaces: cli, tui, voice (CLI-side); chat-app and web only where a command is registered for them (noted, not explored)

Path convention: all `path:line` are relative to the source root. Evidence labels: `read-in-code` = the cited line was opened or matched in grep output; `claimed-in-docs` = only the user docs under `apps/docs/content/en/user-guide/` say it.

## Journeys

### hermes-core.new-session — Start a fresh session
- category: start
- user: a terminal user who wants a clean context
- surface: cli | tui
- trigger: `/new`, `/clear`
- steps: 1. type `/new` (fresh session ID and history) 2. or `/clear` (also clears screen) 3. `/redraw` repaints if the terminal drifts
- result: new session; prior one stays resumable
- failure cases: not found for a session-ID collision (not checked)
- evidence: read-in-code
- source: hermes_cli/commands.py:90, :95, :97
- distinctive: nothing

### hermes-core.resume-session — Browse and resume previous sessions
- category: recover
- user: someone returning to earlier work
- surface: cli | tui
- trigger: `/resume`, `hermes --continue`-style flags (flag names not verified), or `/sessions` CLI subcommands
- steps: 1. `/resume` opens the session list 2. pick by name or continue the last one 3. working directory is restored; a recap is shown on resume
- result: prior transcript and cwd reloaded
- failure cases: not found for a missing session (not checked)
- evidence: read-in-code (command registry); docs for the resume modes
- source: hermes_cli/commands.py:178; apps/docs/content/en/user-guide/sessions.mdx:143, :215, :236
- distinctive: resume restores the working directory, and filters by workspace (sessions.mdx:227)

### hermes-core.session-title-history-save — Name, review and export a session
- category: review
- user: someone organising or sharing a conversation
- surface: cli | tui
- trigger: `/title <name>`, `/history`, `/save`
- steps: 1. `/title` sets a title 2. `/history` shows transcript 3. `/save` exports (bare `/save` prints usage)
- result: titled session; exported file
- failure cases: bare `/save` prints usage, does not export
- evidence: read-in-code
- source: hermes_cli/commands.py:99, :101, :110
- distinctive: nothing

### hermes-core.rewind-fork — Rewind to an earlier prompt and edit or fork
- category: recover
- user: someone whose last prompt went the wrong way
- surface: cli
- trigger: `/rewind`, or Esc Esc
- steps: 1. `/rewind` lists earlier prompts 2. pick one to edit and resend 3. or `/rewind fork N` to branch from that point
- result: resent prompt on a rewound history, or a forked session
- failure cases: unknown N (not checked)
- evidence: read-in-code (command + mixin class); behaviour claimed-in-docs
- source: hermes_cli/commands.py:108; hermes_cli/cli_backtrack.py:27, :41
- distinctive: fork-from-prompt and Esc Esc chord are both first-class

### hermes-core.undo-turns — Back up N user turns and re-prompt
- category: recover
- user: someone who wants to undo the last exchange, including file changes
- surface: cli | tui
- trigger: `/undo [N]`
- steps: 1. `/undo` (default 1 turn) 2. the undone turns' changed files are listed 3. re-prompt
- result: history backed up; file changes reverted through checkpoints
- failure cases: not checked
- evidence: read-in-code (command); file listing claimed-in-docs
- source: hermes_cli/commands.py:106; apps/docs/content/en/user-guide/checkpoints-and-rollback.md:233
- distinctive: `/undo` reports the files each undone turn touched

### hermes-core.rollback-checkpoints — List, diff and restore filesystem checkpoints
- category: recover
- user: someone who wants the working tree back to an earlier point
- surface: cli | tui
- trigger: `/rollback`, `hermes checkpoints list|prune|status`
- steps: 1. checkpoints are taken on triggers (docs:27) 2. `/rollback` lists them 3. `/rollback diff` previews 4. restore keeps the user's hand-edits by default; `--all` overrides
- result: files restored from a checkpoint store
- failure cases: nested git repos have guards (docs:268); a commit-hash or file path is validated (manager.py:177, :193)
- evidence: read-in-code (manager + command); flags claimed-in-docs
- source: hermes_cli/commands.py:120; agent/checkpoints/manager.py:76, :177, :193; hermes_cli/subcommands/checkpoints.py; apps/docs/content/en/user-guide/checkpoints-and-rollback.md:208
- distinctive: restore preserves hand-edits by default, the store is git-backed and hash-validated

### hermes-core.retry-compress-context — Retry the last message or compress the context
- category: steer
- user: someone whose turn failed, or whose context is full
- surface: cli | tui
- trigger: `/retry`, `/compress [here [N]] [--preview]`
- steps: 1. `/retry` resends last message 2. `/compress --preview` shows the effect 3. `/compress here N` keeps the last N turns
- result: resent turn or compacted context
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:103, :118
- distinctive: `--preview` dry run before compaction

### hermes-core.context-status — Inspect status, tokens and the context window
- category: watch
- user: someone checking budget and model
- surface: cli | tui
- trigger: `/status`, `/context`, `/usage`, `/insights`
- steps: 1. `/status` shows session, model, tokens 2. `/context` shows gauge, category breakdown, compression stats, throughput 3. `/usage` shows token usage and rate limits 4. `/insights` shows analytics
- result: text panels
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:169, :171, :310, :316
- distinctive: `/usage reset` redeems a banked Codex limit reset (commands.py:310)

### hermes-core.prompt-in-editor — Compose the next prompt in $EDITOR
- category: start
- user: someone writing a long prompt
- surface: cli
- trigger: `/prompt`
- steps: 1. opens $EDITOR as markdown 2. save and quit sends the prompt
- result: prompt submitted
- failure cases: not checked
- evidence: read-in-code (description only)
- source: hermes_cli/commands.py:104
- distinctive: nothing

### hermes-core.queue-steer-stop — Queue, steer, stop, pause and discard while a turn runs
- category: steer
- user: someone who wants to change direction mid-turn
- surface: cli | tui
- trigger: `/queue`, `/steer`, `/stop`, `/pause`, `/discard`
- steps: 1. `/queue <prompt>` runs next (list/edit/rm/move/clear) 2. `/steer <msg>` injects after the next tool call 3. `/stop` interrupts the turn and stops its subagents and processes 4. `/pause` is a global emergency stop, `/pause off` resumes 5. `/discard` drops a turn lost on restart
- result: queued work, injected steer, or halted runs
- failure cases: `/discard` only for turns lost across restart
- evidence: read-in-code
- source: hermes_cli/commands.py:127, :130, :132, :147, :151
- distinctive: `/steer` injects mid-turn after a tool call, without interrupting

### hermes-core.side-question-background — Ask a side question or run a prompt in the background
- category: steer
- user: someone who wants parallel work without losing the main thread
- surface: cli | tui
- trigger: `/btw <q>`, `/bg <prompt>`, `/agents`
- steps: 1. `/btw` asks without interrupting 2. `/bg` runs in a separate background session 3. `/agents` lists active agents and tasks
- result: answer or background session
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:138, :140, :142
- distinctive: nothing

### hermes-core.branch-worktree — Branch a session or manage git worktrees
- category: start
- user: someone isolating work in a second thread or checkout
- surface: cli | tui
- trigger: `/branch [--here]`, `/worktree show|list|create|prune`
- steps: 1. `/branch` makes a new thread (`--here` stays) 2. `/worktree create` makes an isolated checkout 3. `/worktree prune` removes them
- result: forked session or worktree
- failure cases: not checked
- evidence: read-in-code; detail claimed-in-docs (git-worktrees.md)
- source: hermes_cli/commands.py:113, :115; apps/docs/content/en/user-guide/git-worktrees.md
- distinctive: `/branch` names thread platforms (Discord, Telegram, Slack, Matrix) as targets

### hermes-core.handoff — Hand the session to a messaging platform
- category: other
- user: someone moving the conversation to chat
- surface: cli (initiates); chat-app (receives; not explored)
- trigger: `/handoff`
- steps: 1. `/handoff` names target platform 2. session continues there
- result: session handed off
- failure cases: not checked
- evidence: read-in-code (description)
- source: hermes_cli/commands.py:111
- distinctive: nothing

### hermes-core.model-switch — Switch model for the session or persist it
- category: steer
- user: someone changing model mid-task
- surface: cli | tui
- trigger: `/model`, `/model --global`, `/fast`, `/reasoning`
- steps: 1. `/model` switches for this session 2. `--global` persists it 3. `/reasoning` sets effort and display 4. `/fast` toggles priority processing where supported
- result: model/effort changed
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:184, :216, :219
- distinctive: session-scoped by default, persistence is opt-in

### hermes-core.display-toggles — Personality, skin, status bar, timestamps, verbosity, footer, mute, busy mode
- category: setup
- user: someone tuning the look and chatter level
- surface: cli | tui
- trigger: `/personality`, `/skin`, `/statusbar`, `/timestamps`, `/verbose`, `/footer`, `/mute`, `/busy`, `/autoprune`
- steps: 1. toggle or cycle each setting (verbose cycles off→new→all→verbose) 2. `/skin list|use` changes theme
- result: display changed
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:188, :190, :194, :200, :205, :208, :223, :230, :234
- distinctive: `/mute` silences a gateway chat until `/mute` again (commands.py:208)

### hermes-core.help-palette-quit — Discover and leave
- category: other
- user: someone finding a command
- surface: cli | tui
- trigger: `/help`, `/palette` (Ctrl+P), `/quit [--delete]`, `/version`
- steps: 1. `/help skills` lists skill commands; `/help <text>` filters 2. `/palette` is a fuzzy command palette 3. `/quit --delete` also removes session history
- result: command list or exit
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:303, :306, :329, :336
- distinctive: `/quit --delete` also deletes history

### hermes-core.tui-navigation — Use the TUI: keys, live session switcher, auto-resume, status line
- category: start
- user: someone running the full-screen TUI
- surface: tui
- trigger: `hermes --tui` (flag not verified), keybindings
- steps: 1. launch the TUI 2. keybindings table (docs) 3. live session switcher 4. auto-resume and status line
- result: full-screen session UI
- failure cases: requires prebuilt bundle or build (docs tui.mdx:80-100)
- evidence: claimed-in-docs; TUI source only file-listed (ui-tui/, tui_gateway/)
- source: apps/docs/content/en/user-guide/tui.mdx:13, :102, :143, :201, :213; ui-tui/README.md
- distinctive: a TUI gateway (`tui_gateway/`) decouples the UI from the agent loop (file listing only)

### hermes-core.approval-mode — Set the persistent dangerous-command approval mode
- category: decide
- user: someone deciding how much the agent may do without asking
- surface: cli | tui
- trigger: `/approvals [manual|smart|off|preapproved]`
- steps: 1. `/approvals` shows the mode 2. set `manual` (ask every time), `smart` (LLM verdict), or `off` 3. `preapproved` is per-chat and never writes the profile
- result: mode stored (profile) or chat-scoped
- failure cases: `preapproved` refused while bypass (`--yolo`, `/yolo`, `approvals.mode: off`) is on (hermes_cli/approval_mode.py:56-57)
- evidence: read-in-code
- source: hermes_cli/commands.py:213; hermes_cli/approval_mode.py:8, :21, :22, :56
- distinctive: a per-chat "preapproved-only" mode separate from the profile setting (approval_mode.py:8)

### hermes-core.approval-prompt — Answer a pending dangerous-command prompt
- category: decide
- user: someone reviewing a tool call
- surface: cli | tui
- trigger: a dangerous command is requested
- steps: 1. prompt shows the command 2. choose once (`o`), session (`s`), always (`a`) or deny 3. `/approve` and `/deny [reason]` answer from the text box
- result: decision recorded in the matching allow-list key
- failure cases: not checked
- evidence: read-in-code
- source: approval/prompt.py:81-93; hermes_cli/commands.py:134, :136
- distinctive: "always" writes to a permanent allow-list key (prompt.py:92 `approval.allowed_always`)

### hermes-core.smart-approval — LLM judges routine commands
- category: decide
- user: someone who wants fewer prompts without going to yolo
- surface: cli | tui | chat-app
- trigger: approval mode `smart`
- steps: 1. a model reviews the command 2. returns a verdict word 3. routine approved, risky escalates to a human
- result: auto-allow or ask
- failure cases: verdict parse failure falls back (smart.py:192 `_verdict_word` returns None on no match, not verified further)
- evidence: read-in-code
- source: approval/smart.py:165, :192, :205, :283
- distinctive: an LLM approval verdict with its own policy read (smart.py:165), and a job-review path (smart.py:481)

### hermes-core.preapproved-only — Auto-skip prompts for the chat only
- category: decide
- user: someone running a batch chat that should not stop
- surface: cli | chat-app
- trigger: `/approvals preapproved`
- steps: 1. enable for this chat 2. only preapproved commands run 3. skipped count is reported
- result: chat-scoped gate
- failure cases: refused while bypass is on (approval_mode.py:56)
- evidence: read-in-code
- source: hermes_cli/approval_mode.py:8, :41-45, :48-59; approval/preapproved.py
- distinctive: skipped-count reporting in the status text (approval_mode.py:44)

### hermes-core.yolo — Skip all dangerous-command approvals
- category: decide
- user: a trusted operator
- surface: cli | tui | chat-app
- trigger: `/yolo`, `--yolo`, `approvals.mode: off`
- steps: 1. `/yolo` toggles for this session 2. launch flag or config sets it at boot
- result: approvals bypassed for the session
- failure cases: the launch value can be frozen (`_YOLO_MODE_FROZEN` in yolo.py:53, :66)
- evidence: read-in-code
- source: hermes_cli/commands.py:211; approval/yolo.py:32, :47, :60
- distinctive: yolo state carries across session-key transfers (yolo.py:94)

### hermes-core.denial-breaker — Stop asking after repeated denials
- category: recover
- user: someone who denied a loop of retries
- surface: cli | tui | chat-app
- trigger: repeated denials in one session
- steps: 1. denials are counted per session key 2. past a threshold an addendum tells the model to stop 3. counter resets on reset
- result: model stops retrying the denied action
- failure cases: threshold is configurable (`_get_denial_breaker_threshold`)
- evidence: read-in-code
- source: approval/gate.py:93, :101, :112, :118
- distinctive: the breaker writes guidance into the model prompt rather than silently blocking

### hermes-core.tool-policy-rules — Rule-based tool blocking and asking
- category: decide
- user: someone who wants a declarative allow/deny/ask per tool or argument
- surface: cli | tui | chat-app
- trigger: `approval/tool_policy.py` rules from config
- steps: 1. rules are parsed (`_parse_rule`) 2. a call is evaluated against rules (`evaluate_tool_policy`) 3. a matching ask routes to approval 4. `explain_tool_call` shows which rule fired
- result: block, ask or allow
- failure cases: policy unavailable raises (`ToolPolicyUnavailable`, tool_policy.py:63) and is reported
- evidence: read-in-code (function names); config keys not verified
- source: approval/tool_policy.py:63, :170, :206, :233, :309
- distinctive: text inside arguments is normalised (`_without_cfws`, `_string_texts`) before matching (apparent intent to evade matching; purpose not stated in code, INFERRED)

### hermes-core.gateway-approval-cards — Approve from a chat card or text (chat-app side)
- category: decide
- user: someone approving on a messaging platform
- surface: chat-app (not explored)
- trigger: a pending approval on a gateway session
- steps: 1. card or text shows the request 2. choose approve/deny 3. stale approvals are withdrawn with a cause
- result: resolved or withdrawn
- failure cases: withdrawn when cause changes (gate.py:299)
- evidence: read-in-code (function names only)
- source: approval/gate.py:168, :299, :316
- distinctive: approvals settle via a registered callback and can be restricted to deny-only (gate.py:236)

### hermes-core.background-subagent-approvals — Approvals from background children
- category: decide
- user: someone whose delegated child needs a command
- surface: cli | chat-app
- trigger: a background child requests approval
- steps: 1. the request surfaces to the parent 2. parent answers
- result: child proceeds or is denied
- failure cases: not checked
- evidence: claimed-in-docs
- source: apps/docs/content/en/user-guide/features/delegation.md:34
- distinctive: nothing

### hermes-core.memory-pending-review — Review pending memory writes
- category: review
- user: someone who wants to vet what the agent remembers
- surface: cli | tui
- trigger: `/memory pending`, `/memory approve <id>`, `/memory reject <id>`, `/memory approval on|off`
- steps: 1. list pending writes 2. approve or reject each 3. toggle the approval gate
- result: memory written or dropped
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:258; hermes_cli/subcommands/memory.py:25-26
- distinctive: an approval gate on memory writes, not only on shell commands

### hermes-core.memory-provider — Configure or disable an external memory provider
- category: setup
- user: someone choosing a memory backend
- surface: cli
- trigger: `hermes memory status`, `hermes memory off`
- steps: 1. `status` shows provider config 2. `off` falls back to built-in memory only
- result: provider config shown or disabled
- failure cases: not checked
- evidence: read-in-code (subcommands); providers claimed-in-docs
- source: hermes_cli/subcommands/memory.py:25-26; apps/docs/content/en/user-guide/features/memory-providers.md
- distinctive: nothing

### hermes-core.memory-agent-writes — Agent saves facts to memory and user profile
- category: steer
- user: someone telling the agent to remember something
- surface: cli | tui | chat-app
- trigger: the agent's `memory` tool, or the user asks it to remember
- steps: 1. actions add/replace/remove on the `memory` or `user` target 2. substring matching selects entries 3. capacity is managed
- result: note stored or changed
- failure cases: a session boundary can lose unsaved notes (memory.md:76, :84)
- evidence: claimed-in-docs
- source: apps/docs/content/en/user-guide/features/memory.md:76, :107, :150, :193
- distinctive: two targets, `memory` (agent notes) and `user` (profile)

### hermes-core.refine-lessons — Save lessons from this conversation to memory or skills
- category: review
- user: someone who wants the agent to learn from a session
- surface: cli | tui
- trigger: `/refine [focus]`
- steps: 1. reviews the conversation now 2. saves lessons to memory or skills
- result: memory or skill entries
- failure cases: not checked
- evidence: read-in-code (description)
- source: hermes_cli/commands.py:157
- distinctive: nothing

### hermes-core.journey-timeline — Open the learning journey timeline
- category: watch
- user: someone reviewing what the agent learned over time
- surface: cli (cli_only)
- trigger: `/journey [list|delete <id>|edit <id>]`, aliases `/learning`, `/memory-graph`
- steps: 1. `/journey` builds a payload and renders it 2. list, delete or edit entries
- result: timeline view and edits
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:144; hermes_cli/journey.py:16, :344
- distinctive: a graph-styled timeline with contrast-checked colours (journey.py:70)

### hermes-core.cron-create — Create a scheduled task
- category: schedule
- user: someone who wants recurring or one-off agent work
- surface: cli | tui | chat-app
- trigger: `hermes cron create|add`, `/cron`, or a natural-language request to the cronjob tool
- steps: 1. give schedule and prompt 2. optional skills, model, script, workdir, timezone, delivery 3. job saved and next run computed
- result: job in the store
- failure cases: unparseable schedule raises (cron/jobs.py:791 `parse_schedule`; create refused)
- evidence: read-in-code
- source: hermes_cli/subcommands/cron.py:49, :53; hermes_cli/commands.py:271; cron/jobs.py:791; cron/AGENTS.md
- distinctive: a per-job timezone pin owns the whole schedule path (cron/AGENTS.md)

### hermes-core.cron-schedule-formats — Schedule by duration, phrase, cron or one-shot time
- category: schedule
- user: someone writing a time
- surface: cli | tui | chat-app
- trigger: schedule string
- steps: 1. duration `30m` / `2h` / `1d` 2. `every 2h` or `every monday 9am` 3. 5-field cron 4. ISO one-shot timestamp
- result: a computed next-run instant
- failure cases: invalid strings refused at creation
- evidence: read-in-code (parser names); formats claimed-in-docs
- source: cron/jobs.py:681 `parse_duration`, :738 `_natural_every_to_cron`, :791 `parse_schedule`; cron/AGENTS.md
- distinctive: natural "every <weekday> <time>" phrases compile to cron (jobs.py:738)

### hermes-core.cron-tick-run — Run due jobs once or let the scheduler run them
- category: schedule
- user: an operator with a system crontab or the gateway running
- surface: cli
- trigger: gateway scheduler loop, `hermes cron tick`, `hermes cron run <id>`
- steps: 1. tick checks due jobs 2. `hermes cron tick` runs them once and exits 3. headless ticks refuse to start an agent without a running gateway
- result: jobs fired or skipped with a logged reason
- failure cases: headless tick without a gateway does not spawn one; `last_fire_error` is stamped (cron/AGENTS.md)
- evidence: read-in-code
- source: cron/scheduler_tick.py:33; cron/scheduler_gateway_gate.py; hermes_cli/subcommands/cron.py:261; cron/AGENTS.md
- distinctive: headless ticks refuse rather than spawning an unmanaged daemon (cron/AGENTS.md)

### hermes-core.cron-catch-up — Catch up missed runs safely
- category: recover
- user: someone whose machine was asleep
- surface: cli
- trigger: scheduler tick after a gap
- steps: 1. grace window = half the period, clamped 120s to 2h (or `grace_minutes`) 2. past grace, a recurring job runs one catch-up 3. one-shots skipped unless `catch_up`
- result: exactly one catch-up or a logged skip
- failure cases: `grace_minutes: 0` means never catch up (a real value, not unset)
- evidence: read-in-code (AGENTS invariants); knobs claimed-in-docs
- source: cron/AGENTS.md (grace window and at-most-once bullets); cron/missed_runs.py; apps/docs/content/en/user-guide/features/cron.md:303
- distinctive: at-most-once dispatch with a `pending_slot` stamp, so a crash never drops or doubles a slot (cron/AGENTS.md)

### hermes-core.cron-script-prerun — Inject a script's output into a job prompt
- category: schedule
- user: someone collecting data before the agent runs
- surface: cli | chat-app
- trigger: `script` field on a job
- steps: 1. script lives under `HERMES_HOME/scripts/` (command lines refused) 2. stdout is injected into the prompt 3. `no_agent=true` makes the script the whole job
- result: prompt with fresh data, or a pure script job
- failure cases: `script='echo hi'` refused at creation (cron/AGENTS.md)
- evidence: read-in-code (AGENTS); behaviour claimed-in-docs
- source: cron/AGENTS.md; cron/scheduler_script.py
- distinctive: scripts are files only, never shell strings

### hermes-core.cron-chain-skills — Chain jobs and attach skills
- category: schedule
- user: someone building a pipeline of scheduled steps
- surface: cli | chat-app
- trigger: `context_from`, `skills` on a job
- steps: 1. `context_from` feeds job A's last output into job B 2. `skills` attaches one or several skills
- result: a chained or skill-backed run
- failure cases: not checked
- evidence: read-in-code (AGENTS); examples claimed-in-docs
- source: cron/AGENTS.md; apps/docs/content/en/user-guide/features/cron.md:206-238
- distinctive: nothing

### hermes-core.cron-inspect-control — List, edit, pause, resume, run and diagnose jobs
- category: watch
- user: an operator checking scheduled work
- surface: cli | tui | chat-app
- trigger: `hermes cron list|status|edit|pause|resume|run|doctor|remove`, `/cron`
- steps: 1. `list` / `status` 2. `doctor` checks for common health issues 3. `pause` / `resume` / `run` / `edit` 4. `remove`
- result: job state changed or reported
- failure cases: `doctor` reports issues rather than fixing them (not verified)
- evidence: read-in-code
- source: hermes_cli/subcommands/cron.py:49, :259; hermes_cli/commands.py:271-274
- distinctive: a cron `doctor` health check (cron.py:259)

### hermes-core.cron-watchdog — Stop a stalled cron agent without killing a busy one
- category: recover
- user: an operator with long jobs
- surface: cli
- trigger: idle time on a cron session
- steps: 1. idle default 600s 2. `HERMES_CRON_TIMEOUT` overrides, `0` unlimited 3. stalled session hard-interrupted, active one left alone
- result: stalled run ends
- failure cases: scripts bounded separately (3600s)
- evidence: read-in-code (AGENTS)
- source: cron/AGENTS.md (inactivity watchdog bullet)
- distinctive: idle-time watchdog rather than wall-clock timeout (cron/AGENTS.md)

### hermes-core.cron-blueprint — Set up an automation from a blueprint
- category: setup
- user: someone wanting a template automation
- surface: cli | tui
- trigger: `/blueprint [name] [slot=value ...]`, `/bp`
- steps: 1. pick a blueprint 2. fill slots 3. job created
- result: automation job
- failure cases: not checked
- evidence: read-in-code (command); catalog file listed
- source: hermes_cli/commands.py:278; cron/blueprint_catalog.py
- distinctive: slot-based templates

### hermes-core.cron-suggestions — Accept or dismiss suggested automations
- category: decide
- user: someone offered an automation
- surface: cli | tui
- trigger: `/suggestions [accept|dismiss N|catalog]`, `/suggest`
- steps: 1. see suggestions 2. accept or dismiss 3. browse the catalog
- result: automation created or dropped
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:275; cron/suggestions.py
- distinctive: the agent proposes automations and the user accepts (suggestions.py)

### hermes-core.loop-recurring — Re-run a prompt on an interval in this session
- category: schedule
- user: someone polling or repeating a check here
- surface: cli | tui
- trigger: `/loop [interval] <prompt> [--times N] [--forever] [--later] [--until <cond>]`
- steps: 1. set interval or let the model self-pace 2. stop by count, condition, or `/loop stop` 3. `status`, `pause`, `resume`
- result: repeated prompt runs in-session
- failure cases: not checked
- evidence: read-in-code (command); cadence and stop conditions claimed-in-docs
- source: hermes_cli/commands.py:161; apps/docs/content/en/user-guide/features/loops.md:50, :66
- distinctive: `--until <condition>` stop, and heartbeats are loops now (loops.md:120)

### hermes-core.goal-standing — Pursue a standing goal across turns until achieved
- category: steer
- user: someone who wants persistent multi-turn work
- surface: cli | tui | chat-app
- trigger: `/goal <text>` (or `draft`, `show`, `add`, `remove`, `subgoals`, `pause`, `resume`, `continue`, `clear`, `status`)
- steps: 1. set goal and optional completion contract 2. a judge checks after turns 3. the goal continues until the judge says done or turn budget ends 4. a user message always preempts
- result: achieved, paused or cleared goal
- failure cases: judge fails open (docs goals.md:213); turn budget (goals.md:217)
- evidence: read-in-code (command, gateway mixin, judge function); semantics claimed-in-docs
- source: hermes_cli/commands.py:153; gateway/run_goals.py:51, :363, :420; apps/docs/content/en/user-guide/features/goals.md:88, :194, :213, :227
- distinctive: a separate judge model and fail-open semantics; goal reminders are their own prompt class (hermes_cli/cli_loops_mixin.py:70)

### hermes-core.goal-quality-gate — Gate completion on a command
- category: decide
- user: someone who wants a goal to pass a test before it counts as done
- surface: cli | tui | chat-app
- trigger: `/goal gate add <cmd>`, `/goal wait <pid>`
- steps: 1. add a gate command 2. the goal is done only when it passes 3. `wait <pid>` blocks on a process
- result: goal closed on gate pass
- failure cases: gate freeze semantics (goals.md:163)
- evidence: read-in-code (args hint); semantics claimed-in-docs
- source: hermes_cli/commands.py:153; apps/docs/content/en/user-guide/features/goals.md:143-184
- distinctive: a shell command gate is the completion criterion

### hermes-core.review-subagent — Spawn an independent reviewer
- category: review
- user: someone wanting a second opinion on a PR, code or docs
- surface: cli | tui
- trigger: `/review [instructions]`
- steps: 1. a subagent is spawned with the discussion 2. it reviews independently 3. result returned
- result: review text
- failure cases: not checked
- evidence: read-in-code (description)
- source: hermes_cli/commands.py:159
- distinctive: independent subagent rather than same-context self-review

### hermes-core.plan-mode — Write an implementation plan without executing
- category: decide
- user: someone who wants a plan first
- surface: cli | tui
- trigger: `/plan [task]`
- steps: 1. writes markdown to `.hermes/plans/` 2. no execution
- result: plan file
- failure cases: not checked
- evidence: read-in-code (description)
- source: hermes_cli/commands.py:165
- distinctive: nothing

### hermes-core.moa — Run one prompt through a Mixture of Agents preset
- category: decide
- user: someone wanting several models to answer
- surface: cli | tui
- trigger: `/moa <prompt>`, `hermes moa configure|list|delete`
- steps: 1. configure a preset 2. run prompt through it 3. model restored afterwards
- result: aggregated answer
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:167; hermes_cli/subcommands/moa.py
- distinctive: model restored after the one run

### hermes-core.kanban-board — Multi-agent work board
- category: watch
- user: someone coordinating several agent profiles on tasks
- surface: cli | tui | web-dashboard (not explored)
- trigger: `/kanban <subcommand>`, `hermes kanban`, `kanban_*` agent tools
- steps: 1. `init` / `create` a board 2. create, assign, claim, comment, block, complete tasks 3. `dispatch` / gateway hosts the dispatcher 4. `tail`, `log`, `stats`, `notify-subscribe`
- result: tasks moved across profiles
- failure cases: completion checkpoints before iteration cap (kanban.md:13)
- evidence: read-in-code (command list); tool names read-in-code; behaviour claimed-in-docs
- source: hermes_cli/commands.py:284-292; acp_adapter/tools.py:49; apps/docs/content/en/user-guide/features/kanban.md:13, :131, :325
- distinctive: agents drive the board through `kanban_create`, `kanban_complete` tools, not only the human CLI (kanban.md:29)

### hermes-core.kanban-pr-contract — Enforce a PR completion contract
- category: review
- user: someone wanting tasks to close only with a PR
- surface: cli | chat-app
- trigger: kanban task completion
- steps: 1. task declares PR contract 2. completion checked against it
- result: task closes or stays open
- failure cases: not checked
- evidence: claimed-in-docs
- source: apps/docs/content/en/user-guide/features/kanban.md:48
- distinctive: completion is gated by a PR contract (kanban.md:48)

### hermes-core.kanban-boards-multi — Manage several boards
- category: setup
- user: someone running per-project boards
- surface: cli
- trigger: `hermes kanban boards`, `create`, archive
- steps: 1. create board 2. operate with a flag 3. archive (recoverable) or hard delete
- result: board dirs under `boards/`
- failure cases: hard delete is unrecoverable (kanban.md:195)
- evidence: claimed-in-docs
- source: apps/docs/content/en/user-guide/features/kanban.md:148-195
- distinctive: archive moves the dir to `boards/_archived/`

### hermes-core.delegate-task — Delegate a task to a subagent
- category: steer
- user: the agent (or user) splitting work
- surface: cli | tui | chat-app
- trigger: agent calls `delegate_task`
- steps: 1. goal and context passed 2. child runs 3. result returned, optionally structured with `output_schema` 4. checks receipts of what ran
- result: child result
- failure cases: child has no parent context unless passed (delegation.md:99)
- evidence: read-in-code (tool def); behaviour claimed-in-docs
- source: tools/delegate_task_tool.py:123, :239; apps/docs/content/en/user-guide/features/delegation.md:40, :61, :115
- distinctive: child receipts show what it actually ran (delegation.md:115)

### hermes-core.delegate-batch — Parallel subagent batch
- category: steer
- user: someone who wants parallel research or refactors
- surface: cli | tui
- trigger: batch mode of `delegate_task`
- steps: 1. several tasks 2. run in parallel 3. completions delivered (independent opt-in, durable background)
- result: batch results
- failure cases: background process lifetime rules (delegation.md:28)
- evidence: claimed-in-docs
- source: apps/docs/content/en/user-guide/features/delegation.md:49, :207-258
- distinctive: a frontier-planner plus cheap-worker cost strategy (delegation.md:303)

### hermes-core.mixture-cost-strategy — Set model overrides per subagent
- category: setup
- user: someone controlling spend
- surface: cli
- trigger: config `model override`
- steps: 1. configure a cheaper worker model 2. planner stays frontier
- result: cost split
- failure cases: not checked
- evidence: claimed-in-docs
- source: apps/docs/content/en/user-guide/features/delegation.md:288-308
- distinctive: nothing

### hermes-core.voice-push-to-talk — Speak to the agent in the CLI
- category: start
- user: a hands-free user
- surface: voice
- trigger: `/voice` toggle, then speak
- steps: 1. toggle voice mode 2. recording starts, silence detection ends it 3. transcript submitted 4. optional voice-ending phrase
- result: spoken prompt answered
- failure cases: mic/speaker choice needed (voice-mode.md:160); missing STT key fails for cloud providers
- evidence: read-in-code (recording start and silence callback); flow claimed-in-docs
- source: hermes_cli/commands.py:225; hermes_cli/cli_voice_mixin.py:61, :114; apps/docs/content/en/user-guide/features/voice-mode.md:121-227
- distinctive: local STT needs no key (voice-mode.md:96)

### hermes-core.voice-live-transcript — See live partial transcription
- category: watch
- user: a voice user wanting feedback while talking
- surface: voice
- trigger: streaming STT on
- steps: 1. partials stream to the input 2. final transcript replaces them
- result: live text
- failure cases: not checked
- evidence: read-in-code (partial handler); behaviour claimed-in-docs
- source: hermes_cli/cli_voice_mixin.py:190; apps/docs/content/en/user-guide/features/voice-mode.md:233
- distinctive: nothing

### hermes-core.voice-realtime — Realtime voice conversation in the CLI
- category: start
- user: someone wanting a live spoken exchange
- surface: voice
- trigger: realtime voice mode (Grok Voice documented)
- steps: 1. a turn runner submits tasks to the agent 2. interrupt and busy state handled 3. voice response
- result: spoken back-and-forth
- failure cases: runner refuses while busy (`is_busy`)
- evidence: read-in-code (runner class); provider claimed-in-docs
- source: hermes_cli/cli_voice_realtime_mixin.py:33, :55, :59; apps/docs/content/en/user-guide/features/voice-mode.md:172
- distinctive: a dedicated turn runner that serialises voice turns with the text loop

### hermes-core.voice-tts — Hear responses spoken
- category: other
- user: someone wanting audio output
- surface: voice | chat-app (delivery)
- trigger: TTS enabled
- steps: 1. pick provider (Edge, Gemini, xAI, ElevenLabs, Piper, custom command) 2. optional persona or audio tags 3. warm-up or unload for local engines
- result: audio response
- failure cases: input length limits (tts.md:180); Telegram needs ffmpeg for voice bubbles (tts.md:217)
- evidence: read-in-code (provider file listing); options claimed-in-docs
- source: apps/docs/content/en/user-guide/features/tts.md:46, :180, :321; speech/synthesis/, speech/command_provider.py
- distinctive: a custom shell-command TTS provider with placeholders (tts.md:321, :391)

### hermes-core.wake-word — Hands-free "Hey Hermes"
- category: start
- user: someone who wants to start talking without a key
- surface: voice (CLI, TUI; desktop in other agent's area)
- trigger: `/wake` toggle, wake phrase
- steps: 1. toggle listener 2. engine detects phrase 3. session begins
- result: voice turn started
- failure cases: "listening but never wakes" on macOS, silence on Windows (wake-word.md:361, :374)
- evidence: read-in-code (three engine classes; command)
- source: hermes_cli/commands.py:228; speech/wake_word/engines.py:81 (OpenWakeWord), :206 (Sherpa KWS), :299 (Porcupine); apps/docs/content/en/user-guide/features/wake-word.md:75
- distinctive: three engines, one free-phrase via sherpa with no training (wake-word.md:241)

### hermes-core.computer-use — Drive the desktop or a logged-in browser
- category: decide
- user: someone asking the agent to operate an app
- surface: cli | tui | desktop (other agent)
- trigger: `hermes computer-use status|doctor`, the computer-use tool
- steps: 1. enable 2. pick permission mode 3. doctor triage 4. agent cursor shown per session
- result: screen actions
- failure cases: doctor is the first triage stop (computer-use.md:324)
- evidence: read-in-code (subcommands, plugin dir); behaviour claimed-in-docs
- source: hermes_cli/subcommands/computer_use.py; hermes_cli/subcommands/computer_use_screen.py; plugins/computer_use/; apps/docs/content/en/user-guide/features/computer-use.md:230, :259, :324
- distinctive: bounded permission modes and logged-in browser profiles (computer-use.md:230, :259)

### hermes-core.browser-connect — Attach to the user's own browser
- category: setup
- user: someone wanting the agent in their logged-in browser
- surface: cli | tui
- trigger: `/browser connect|disconnect|status`
- steps: 1. connect via CDP to a Chromium-family browser 2. browse as the user
- result: browser tools bound to the live browser
- failure cases: WSL2 prefers MCP (browser.md:565)
- evidence: read-in-code (command); behaviour claimed-in-docs
- source: hermes_cli/commands.py:295; apps/docs/content/en/user-guide/features/browser.md:502, :565
- distinctive: attaches to the live browser rather than a headless clone

### hermes-core.skills-search-install — Find, inspect and install skills
- category: setup
- user: someone adding capability
- surface: cli | tui
- trigger: `hermes skills search|install|inspect|audit`, `/skills`
- steps: 1. search Hermes index, well-known endpoints, GitHub, registries 2. inspect 3. install 4. audit
- result: skill installed
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/subcommands/skills.py:25; hermes_cli/commands.py:246
- distinctive: multi-source discovery including well-known agent skill endpoints (skills.py:25)

### hermes-core.skills-publish-tap — Publish skills or add a tap
- category: setup
- user: a skill author
- surface: cli
- trigger: `hermes skills publish|tap|export|reset|update|remove`
- steps: 1. publish 2. add a tap (source) 3. export
- result: skill published or sourced
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/subcommands/skills.py (subcommand names)
- distinctive: taps as skill sources (skills.py)

### hermes-core.skills-project-trust — Trust project-local skills
- category: decide
- user: someone opening a repo with its own skills
- surface: cli
- trigger: `hermes skills trust|untrust [path]`
- steps: 1. trust a repo root (default enclosing git checkout) 2. revoke later
- result: repo skills loaded or not
- failure cases: untrusted repo skills are not loaded (inferred from name, not verified)
- evidence: read-in-code (subcommand help)
- source: hermes_cli/subcommands/skills.py:30-36
- distinctive: project-level skills need explicit trust per repo

### hermes-core.skills-invoke — Invoke skills by slash command, stack them, use bundles
- category: start
- user: a skill user
- surface: cli | tui | chat-app
- trigger: `/<skill>`, multi-skill stacking, `/bundles`, `/<bundle-name>`
- steps: 1. `/skill-name` 2. stack several in one command 3. bundles alias several skills under one name
- result: skill content loaded into the turn
- failure cases: not checked
- evidence: read-in-code (bundles command); stacking claimed-in-docs
- source: hermes_cli/commands.py:262; apps/docs/content/en/user-guide/features/skills.md:79, :94
- distinctive: bundles as named skill groups

### hermes-core.skills-learn — Learn a skill from sources
- category: steer
- user: someone who wants a reusable skill from docs or notes
- surface: cli | tui
- trigger: `/learn <what>`
- steps: 1. point at dirs, URLs, the chat or notes 2. the skill is written
- result: new skill
- failure cases: large sources become knowledge-base skills (skills.md:150)
- evidence: read-in-code (description); behaviour claimed-in-docs
- source: hermes_cli/commands.py:267; apps/docs/content/en/user-guide/features/skills.md:123-150
- distinctive: knowledge-base skills from large sources

### hermes-core.skills-progressive — Load skill bodies progressively
- category: other
- user: nobody directly (context cost)
- surface: cli | tui | chat-app
- trigger: agent sees skill list, loads body on demand
- steps: 1. list only description 2. full body on use
- result: smaller context
- failure cases: skills added mid-chat are picked up (skills.md:190)
- evidence: claimed-in-docs
- source: apps/docs/content/en/user-guide/features/skills.md:178-190
- distinctive: nothing

### hermes-core.curator — Background skill maintenance
- category: recover
- user: someone whose skill library is growing
- surface: cli | tui
- trigger: background review, or `/curator status|run|pause|resume|pin|unpin|restore|list-archived`
- steps: 1. review runs in background (optionally on a cheaper aux model) 2. agent-created skills archived with an audit ledger 3. pin or lock skills 4. restore from archive 5. archive TTL purge
- result: library pruned and reportable
- failure cases: per-environment disable (curator.md:446)
- evidence: read-in-code (command, register_cli); behaviour claimed-in-docs
- source: hermes_cli/commands.py:280; hermes_cli/curator.py:762; apps/docs/content/en/user-guide/features/curator.md:17, :130, :159, :325, :349
- distinctive: audit ledger with single-edit rollback and backups (curator.md:130, :159)

### hermes-core.init-agents-md — Generate project instructions from a repo scan
- category: setup
- user: someone onboarding a repo
- surface: cli | tui
- trigger: `/init [notes]`
- steps: 1. scan repo 2. write or update AGENTS.md
- result: project instructions file
- failure cases: not checked
- evidence: read-in-code (description)
- source: hermes_cli/commands.py:269
- distinctive: nothing

### hermes-core.plugins-manage — List, update and auto-update plugins
- category: setup
- user: a plugin user
- surface: cli | tui
- trigger: `/plugins [update|auto-update on|off]`, `hermes plugins browse|enable`
- steps: 1. list installed plugins and status 2. update 3. toggle auto-update
- result: plugins current
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:298; hermes_cli/subcommands/plugins.py
- distinctive: nothing

### hermes-core.plugin-opt-in — Plugins are opt-in with an allow-list
- category: decide
- user: someone installing a third-party plugin
- surface: cli
- trigger: plugin discovery
- steps: 1. plugin found 2. allow-list checked before import 3. private repo install supported
- result: only allowed plugins import
- failure cases: exceptions listed in plugins.md:282
- evidence: read-in-code
- source: plugins/plugin_loader.py:174 (`allows_import`); apps/docs/content/en/user-guide/features/plugins.md:176, :257, :282
- distinctive: opt-in allow-list enforced before import

### hermes-core.gateway-hooks — Drop-in event hooks and BOOT.md
- category: setup
- user: an operator scripting reactions to events
- surface: chat-app (events from gateway)
- trigger: files under `~/.hermes/hooks/<name>/` with `HOOK.yaml` and `handler.py`
- steps: 1. create HOOK.yaml (events) and handler.py 2. placing the files opts in 3. BOOT.md runs at gateway boot
- result: handler runs on matching event
- failure cases: invalid HOOK.yaml skipped (gateway/hooks.py:49)
- evidence: read-in-code (loader); examples claimed-in-docs
- source: gateway/hooks.py:3, :44, :49; apps/docs/content/en/user-guide/features/hooks.md:24, :203
- distinctive: placing the files is the opt-in (hooks.md:24)

### hermes-core.mcp-add — Add an MCP server (stdio or HTTP)
- category: setup
- user: someone connecting external tools
- surface: cli | tui
- trigger: `hermes mcp add`, `/mcp`
- steps: 1. add stdio command or HTTP URL 2. `--auth oauth|header` 3. choose tools 4. `mcp test`
- result: server tools available
- failure cases: not checked
- evidence: read-in-code (subcommand args); flow claimed-in-docs
- source: hermes_cli/subcommands/mcp.py:28; hermes_cli/commands.py:242; apps/docs/content/en/user-guide/features/mcp.md:58, :113, :227-268
- distinctive: `${ENV_VAR}` substitution at runtime (mcp.md:144)

### hermes-core.mcp-oauth-login — Authenticate OAuth MCP servers
- category: setup
- user: someone connecting a SaaS MCP server
- surface: cli
- trigger: `hermes mcp login|reauth [name] [--all]`, `hermes mcp logout`
- steps: 1. login per server or all 2. re-auth on expiry 3. logout
- result: token stored
- failure cases: servers needing own OAuth app (mcp.md:188)
- evidence: read-in-code (subcommand args)
- source: hermes_cli/subcommands/mcp.py:49-51; apps/docs/content/en/user-guide/features/mcp.md:268
- distinctive: nothing

### hermes-core.mcp-enable-test — Enable, disable, configure and test MCP tools
- category: setup
- user: someone trimming tool exposure
- surface: cli
- trigger: `hermes mcp enable|disable|configure|test|list|get|remove`
- steps: 1. list 2. disable noisy tools 3. test a server
- result: tool set changed
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/subcommands/mcp.py (names)
- distinctive: nothing

### hermes-core.tool-search — Load tool schemas on demand
- category: other
- user: nobody directly (context cost)
- surface: cli | tui | chat-app
- trigger: many tools or connectors
- steps: 1. only a listing is sent 2. full schema fetched when needed
- result: smaller context
- failure cases: trade-offs listed (tool-search.md:271)
- evidence: claimed-in-docs
- source: apps/docs/content/en/user-guide/features/tool-search.md:32, :101, :271
- distinctive: deferred-schema loading (tool-search.md:32)

### hermes-core.tools-toolsets — Enable or disable tools and toolsets
- category: setup
- user: someone limiting what the agent may use
- surface: cli | tui | chat-app
- trigger: `/tools [list|disable|enable] [name...]`, `/toolsets`, `hermes tools enable|disable`
- steps: 1. list 2. disable/enable by name
- result: toolset changed
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:239, :244; hermes_cli/subcommands/tools.py
- distinctive: nothing

### hermes-core.reload — Reload .env, MCP servers or skills
- category: setup
- user: someone who edited config mid-session
- surface: cli | tui
- trigger: `/reload [mcp|skills]`
- steps: 1. `/reload` reloads .env 2. `mcp` reconnects servers 3. `skills` refreshes the list
- result: live config picked up
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:293
- distinctive: nothing

### hermes-core.pet — Adopt a mascot
- category: other
- user: someone wanting a visual companion
- surface: cli | tui | desktop (other agent)
- trigger: `/pet [toggle|list|scale|hatch|<slug>]`, `hermes pets`
- steps: 1. list or install 2. select 3. toggle or scale 4. optional generate
- result: pet shown
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:264; hermes_cli/pets.py:15, :55, :87
- distinctive: generated pets via `/pet hatch`

### hermes-core.clipboard-attach — Copy the reply or attach images
- category: other
- user: someone moving text or pictures
- surface: cli | tui
- trigger: `/copy`, `/paste`, `/image <path>`
- steps: 1. `/copy` last reply 2. `/paste` clipboard image 3. `/image` local file for next prompt
- result: clipboard or attached image
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:321, :323, :325
- distinctive: nothing

### hermes-core.deliverable-mode — Ship artifacts in completion notifications
- category: review
- user: someone wanting files, not chat text
- surface: chat-app | cli
- trigger: deliverable mode on
- steps: 1. agent writes supported file types 2. artifacts attached to completion notifications
- result: files delivered
- failure cases: supported extensions only (deliverable-mode.md:38)
- evidence: claimed-in-docs
- source: apps/docs/content/en/user-guide/features/deliverable-mode.md:20, :38, :78
- distinctive: artifacts ride completion notifications (deliverable-mode.md:78)

### hermes-core.debug-report — Produce a debug report
- category: recover
- user: someone filing a bug
- surface: cli | tui
- trigger: `/debug`, `/debug upload`
- steps: 1. view report (versions, config keys, error counts, no log text) 2. upload shares links
- result: report or shared links
- failure cases: privacy notice shown first
- evidence: read-in-code
- source: hermes_cli/commands.py:331; hermes_cli/debug.py
- distinctive: report deliberately excludes log text

### hermes-core.usage-rate-limits — See usage and redeem a Codex limit reset
- category: watch
- user: someone near a rate limit
- surface: cli | tui
- trigger: `/usage`, `/usage reset`
- steps: 1. view tokens and limits 2. `reset` redeems a banked Codex reset
- result: limit state shown or reset
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:310
- distinctive: banked limit reset redemption

### hermes-core.login-billing — Sign in to a Nous account and manage billing
- category: setup
- user: a Nous account holder
- surface: cli | tui
- trigger: `/login`, `/billing [topup|upgrade]`
- steps: 1. sign in (keeps connectors) 2. view balance and plan 3. top up or upgrade
- result: account state
- failure cases: not checked
- evidence: read-in-code
- source: hermes_cli/commands.py:312, :314
- distinctive: nothing

### hermes-core.provider-auth — Add provider credentials
- category: setup
- user: someone connecting a model provider
- surface: cli
- trigger: `hermes auth add|list|status`
- steps: 1. add credential 2. list 3. status
- result: credential stored
- failure cases: not checked
- evidence: read-in-code (subcommand names)
- source: hermes_cli/subcommands/auth.py
- distinctive: nothing

### hermes-core.setup-doctor — First-run setup and health checks
- category: setup
- user: a new user
- surface: cli
- trigger: `hermes setup`, `hermes doctor`
- steps: 1. setup wizard 2. doctor checks health
- result: configured install or report
- failure cases: not checked
- evidence: read-in-code (parser names); wizard body not read
- source: hermes_cli/subcommands/setup.py:8; hermes_cli/subcommands/doctor.py:8
- distinctive: nothing confirmed

### hermes-core.config-cli — Show, get, set, edit, check and migrate config
- category: setup
- user: an operator
- surface: cli
- trigger: `hermes config show|get|set|unset|edit|check|migrate|path|env-path`
- steps: 1. read or set keys 2. check validity 3. migrate
- result: config changed or reported
- failure cases: validity check
- evidence: read-in-code (subcommand names)
- source: hermes_cli/subcommands/config.py
- distinctive: nothing

### hermes-core.profiles — Separate profiles with their own home
- category: setup
- user: someone running several agent identities
- surface: cli
- trigger: `hermes profile create|use|list|show|export|import|alias|delete`
- steps: 1. create 2. use 3. export or import
- result: isolated profile home
- failure cases: not checked
- evidence: read-in-code (subcommand names); docs profiles.md
- source: hermes_cli/subcommands/profile.py; hermes_cli/commands.py:174, :176
- distinctive: profile distributions (apps/docs/content/en/user-guide/profile-distributions.md)

### hermes-core.backup-restore — Snapshot state and export or import profiles
- category: recover
- user: someone moving or protecting state
- surface: cli | tui
- trigger: `/backup`, `hermes backup`
- steps: 1. snapshot 2. export archive 3. import on another machine
- result: archive or restored state
- failure cases: not checked
- evidence: read-in-code (subcommand module); docs backup-and-transfer.md
- source: hermes_cli/commands.py:122; hermes_cli/subcommands/backup.py
- distinctive: shareable profile archives (commands.py:122)

### hermes-core.secrets-vault — Keep secrets in a vault
- category: setup
- user: someone avoiding plaintext keys
- surface: cli
- trigger: `hermes vault key|list|rm|sources`
- steps: 1. store key 2. list sources 3. remove
- result: secret stored outside config
- failure cases: not checked
- evidence: read-in-code (subcommand names)
- source: hermes_cli/vault.py (subcommand names); apps/docs/content/en/user-guide/features/credential-vault.md
- distinctive: nothing

### hermes-core.update-uninstall — Update or remove Hermes
- category: setup
- user: an operator
- surface: cli | tui
- trigger: `/update`, `hermes update`, `hermes uninstall`
- steps: 1. update to latest 2. uninstall
- result: upgraded or removed
- failure cases: not checked
- evidence: read-in-code (parser and command)
- source: hermes_cli/commands.py:327; hermes_cli/subcommands/update.py:8; hermes_cli/subcommands/uninstall.py:11
- distinctive: nothing

### hermes-core.quit-restart — Exit or restart the gateway
- category: recover
- user: an operator
- surface: cli | tui | chat-app
- trigger: `/quit`, `/restart`
- steps: 1. `/restart` drains active runs then restarts 2. `/quit` exits
- result: clean exit or restart
- failure cases: restart waits for drain
- evidence: read-in-code
- source: hermes_cli/commands.py:308, :336
- distinctive: restart drains active runs first (commands.py:308)

### hermes-core.tui-session-switch — Switch among live sessions
- category: watch
- user: someone running several sessions
- surface: tui
- trigger: live session switcher
- steps: 1. open switcher 2. pick a session
- result: focus moved
- failure cases: not checked
- evidence: claimed-in-docs
- source: apps/docs/content/en/user-guide/tui.mdx:143
- distinctive: nothing

### hermes-core.context-references — Reference files and URLs in a prompt
- category: steer
- user: someone pointing the agent at content
- surface: cli | tui
- trigger: `@`-style references (syntax not verified)
- steps: 1. reference a file or URL 2. content injected
- result: referenced content in context
- failure cases: not checked
- evidence: claimed-in-docs (file exists in docs tree)
- source: apps/docs/content/en/user-guide/features/context-references.md
- distinctive: nothing

## Inventory coverage

Slash commands (hermes_cli/commands.py CommandDef list, lines 88-336):
- /start -> hermes-core.new-session (ack ping; not separately journeyed, flagged in Not explored)
- /topic (Telegram DM topics) -> not explored (chat-app)
- /new, /clear, /redraw -> hermes-core.new-session
- /history, /save -> hermes-core.session-title-history-save
- /title -> hermes-core.session-title-history-save
- /retry -> hermes-core.retry-compress-context
- /prompt -> hermes-core.prompt-in-editor
- /undo -> hermes-core.undo-turns
- /rewind -> hermes-core.rewind-fork
- /branch, /worktree -> hermes-core.branch-worktree
- /compress -> hermes-core.retry-compress-context
- /rollback -> hermes-core.rollback-checkpoints
- /backup -> hermes-core.backup-restore
- /stop, /pause, /discard -> hermes-core.queue-steer-stop
- /approve, /deny -> hermes-core.approval-prompt
- /bg, /btw, /agents -> hermes-core.side-question-background
- /journey -> hermes-core.journey-timeline
- /queue, /steer -> hermes-core.queue-steer-stop
- /goal -> hermes-core.goal-standing, hermes-core.goal-quality-gate
- /refine -> hermes-core.refine-lessons
- /review -> hermes-core.review-subagent
- /loop -> hermes-core.loop-recurring
- /plan -> hermes-core.plan-mode
- /moa -> hermes-core.moa
- /status, /context -> hermes-core.context-status
- /whoami -> not explored (access control, chat-app)
- /profile, /sethome -> hermes-core.profiles (profile); /sethome -> not explored (chat-app)
- /resume -> hermes-core.resume-session
- /config -> hermes-core.config-cli
- /model -> hermes-core.model-switch
- /personality, /statusbar, /timestamps, /verbose, /footer, /mute, /busy, /autoprune, /skin -> hermes-core.display-toggles
- /diff -> not explored (read-only git diff display; source line 197)
- /yolo, /approvals -> hermes-core.yolo, hermes-core.approval-mode
- /reasoning, /fast -> hermes-core.model-switch
- /voice -> hermes-core.voice-push-to-talk
- /wake -> hermes-core.wake-word
- /tools, /toolsets -> hermes-core.tools-toolsets
- /mcp -> hermes-core.mcp-add
- /skills -> hermes-core.skills-search-install
- /memory -> hermes-core.memory-pending-review
- /bundles -> hermes-core.skills-invoke
- /pet -> hermes-core.pet
- /learn -> hermes-core.skills-learn
- /init -> hermes-core.init-agents-md
- /cron -> hermes-core.cron-create, hermes-core.cron-inspect-control
- /suggestions -> hermes-core.cron-suggestions
- /blueprint -> hermes-core.cron-blueprint
- /curator -> hermes-core.curator
- /kanban -> hermes-core.kanban-board, hermes-core.kanban-boards-multi
- /reload -> hermes-core.reload
- /browser -> hermes-core.browser-connect
- /plugins -> hermes-core.plugins-manage
- /help, /palette -> hermes-core.help-palette-quit
- /restart, /quit -> hermes-core.quit-restart
- /usage, /insights -> hermes-core.usage-rate-limits, hermes-core.context-status
- /login, /billing -> hermes-core.login-billing
- /platforms -> not explored (chat-app platform status)
- /copy, /paste, /image -> hermes-core.clipboard-attach
- /update -> hermes-core.update-uninstall
- /version -> hermes-core.help-palette-quit
- /debug -> hermes-core.debug-report
- /platforms, /endpoint-level registry items for gateway -> not explored

CLI subcommands (hermes_cli/subcommands/*.py, hermes_cli/*.py add_parser names):
- cron (list, create/add, edit, pause, resume, run, remove, status, doctor, tick) -> hermes-core.cron-create, cron-tick-run, cron-inspect-control
- curator -> hermes-core.curator
- kanban -> hermes-core.kanban-board
- checkpoints (list, prune, status) -> hermes-core.rollback-checkpoints
- sessions (list, delete, stats, pinned, clean-markers, optimize-storage) -> hermes-core.resume-session (partial; sessions subcommand bodies not read)
- skills (search, install, inspect, audit, publish, tap, trust, untrust, export, update, remove, reset, list, add) -> hermes-core.skills-search-install, skills-publish-tap, skills-project-trust
- bundles (list, show, delete, reload) -> hermes-core.skills-invoke
- mcp -> hermes-core.mcp-add, mcp-oauth-login, mcp-enable-test
- tools (enable, disable) -> hermes-core.tools-toolsets
- plugins (browse, enable) -> hermes-core.plugins-manage
- memory (status, off) -> hermes-core.memory-provider
- moa (configure, list, delete) -> hermes-core.moa
- auth (add, list, status) -> hermes-core.provider-auth
- config -> hermes-core.config-cli
- profile -> hermes-core.profiles
- backup -> hermes-core.backup-restore
- vault -> hermes-core.secrets-vault
- setup, doctor -> hermes-core.setup-doctor
- update, uninstall -> hermes-core.update-uninstall
- journey -> hermes-core.journey-timeline
- pets -> hermes-core.pet
- computer_use (status), computer_use_screen (install/start/status/stop) -> hermes-core.computer-use
- browser (export-signins) -> hermes-core.browser-connect (export-signins not journeyed separately)
- webhook (list, remove, test) -> not explored (chat-app/webhook triggers; subcommands/webhook.py)
- hooks -> hermes-core.gateway-hooks
- pairing, peer, machines, projects, secrets, login, logout, logs, status, verify, dump, egress, fallback (clear), prompt_size, insights, usage, model, completion, console, dashboard, gui, gateway, slack, whatsapp, acp, cloud, codex_runtime, debug, import_cmd, migrate, pause, webapp, worktree, skin (list, use), profile, sessions adopt -> not explored (listed only; most belong to other agents or infra)
- skin (list, use) -> hermes-core.display-toggles
- worktree -> hermes-core.branch-worktree
- login, logout -> hermes-core.login-billing (login is Nous account); logout -> not explored

Capabilities from docs without code read (claimed-in-docs, journeys written from docs only):
- sessions resume modes -> hermes-core.resume-session
- voice realtime, Grok -> hermes-core.voice-realtime
- kanban PR contracts and boards -> hermes-core.kanban-pr-contract, hermes-core.kanban-boards-multi
- delegation batch -> hermes-core.delegate-batch
- goals judge and gates -> hermes-core.goal-standing, hermes-core.goal-quality-gate
- loops cadence -> hermes-core.loop-recurring
- memory provider and targets -> hermes-core.memory-agent-writes
- tool search -> hermes-core.tool-search
- deliverable mode -> hermes-core.deliverable-mode
- skills progressive -> hermes-core.skills-progressive
- plugin opt-in -> hermes-core.plugin-opt-in
- TUI keybindings / switcher -> hermes-core.tui-navigation, hermes-core.tui-session-switch
- wake word engines -> hermes-core.wake-word
- TTS providers -> hermes-core.voice-tts
- hooks -> hermes-core.gateway-hooks
- computer use -> hermes-core.computer-use
- browser CDP -> hermes-core.browser-connect
- context references -> hermes-core.context-references
- MCP -> hermes-core.mcp-add
- profiles and backup -> hermes-core.profiles, hermes-core.backup-restore

## Not explored

- Desktop app and web dashboard (`apps/desktop`, `web/`, `apps/docs` pages beyond user-guide features): other agents' areas; the "desktop" and "web-dashboard" surface notes are inferred from docs only.
- Chat-platform gateways and their commands (`gateway/`, Telegram/Discord/Slack/Matrix/WhatsApp adapters, `/topic`, `/sethome`, `/platforms`, `/whoami`, `/footer` on gateway, gateway approval card UI): only the gateway goal and approval/hook code was looked at by name.
- Kanban internals: `hermes_cli/kanban_db.py`, `hermes_cli/kanban.py`, `plugins/kanban/dashboard/` and the dispatcher were not read; kanban journeys rely on the command list and docs.
- Cron internals beyond the AGENTS invariants: `cron/scheduler.py`, `cron/scheduler_*.py` bodies, `cron/jobs.py` beyond `parse_schedule`, `cron/blueprint_catalog.py`, `cron/suggestions.py` bodies; cron.md was read only by heading.
- Voice engine bodies: `speech/` (transcription, synthesis, voice modules), `cli_voice_realtime_mixin.py` beyond the runner class, provider behaviour; docs read by heading.
- Wake word engine logic (`speech/wake_word/listener.py`, `phrases.py`) and the Sherpa/OpenWakeWord/Porcupine implementation details beyond class names.
- Delegation implementation (`plugins/delegation/default/` provider body, `tools/delegate_task_tool.py` beyond schema lines).
- Smart approval verdict body (`approval/smart.py` only spot-read), `approval/preapproved.py` body, `approval/clarify_*`, `approval/human_wait.py`, `approval/write_approval.py`, `approval/threat_patterns.py`, `approval/detection/`.
- Goal judge body (`gateway/run_goals.py` beyond the judge entry point), CLI `/goal` handler (`hermes_cli/cli_commands_mixin.py`), turn budget and gate freezing.
- Checkpoint manager beyond helper validators (`agent/checkpoints/manager.py`), `/rollback` restore paths.
- Sessions storage and the `sessions` subcommands (`hermes_cli/subcommands/sessions.py`), session recovery docs (`session-storage-recovery.md`).
- Memory implementation: memory tool, providers (`plugins/memory/`, `memory-providers.md`), Honcho.
- Skills catalogue: `skills/` and `optional-skills/` contents were not enumerated.
- Curator, bundles, journey, pets, computer-use (`plugins/computer_use/cua`), browser plugins (`plugins/browser/`), TTS/STT provider code, image/video generation (`plugins/image_gen`, `plugins/video_gen`), web search, X search, Spotify, document extraction, vision, LSP, language packs, code execution, batch processing, bot mode, egress, managed scope, subscription proxy, provider routing, fallback providers, local models, remote config, secrets/credential-pools: docs headings only or not read.
- Setup wizard body (`hermes_cli/subcommands/setup.py` only the parser function), doctor checks, install scripts (`setup-hermes.sh`, `setup-hermes.ps1`), Docker, Nix, Windows native.
- MCP implementation (client transport, OAuth flow, tool filtering) beyond parser lines.
- Tool-search implementation and connector remote tools.
- ACP adapter (`acp_adapter/`), API server, sandbox/terminal backends (`terminal_backends/`).
- The main `cli.py` loop (1846 lines) was not read; only command registration and mixins were located by name.
- No runtime execution was performed (read-only brief); no feature was run, so all "steps" describe documented or code-declared behaviour, not observed behaviour.
