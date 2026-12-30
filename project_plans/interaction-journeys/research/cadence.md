# cadence — whole product

Source: https://github.com/hacKarim/cadence @ c206c91a365c5f2d7af6f3d41bc561365e0dbab0 · Licence: MIT · Surfaces: cli, tui, desktop (macOS menu bar), chat-app (Slack/Discord webhooks)

Paths are relative to the source root `a checkout of https://github.com/hacKarim/cadence at commit c206c91`. `read-in-code` means I opened the cited code; `claimed-in-docs` means the claim comes from `README.md` or `docs/reference.md` and I did not verify the code path. No product code was run.

## Journeys

### cadence.run-now — Run a workflow now
- category: start
- user: workflow author who wants a result without waiting for the schedule
- surface: cli
- trigger: `cadence run <workflow.yaml>`
- steps: 1. load and validate the YAML 2. take the file-hash run identity 3. execute steps in dependency order 4. print `run N <state>` 5. send webhook if configured
- result: a run record under `~/.cadence` (or `$CADENCE_DATA`); exit status 3 when blocked on approval (claimed-in-docs)
- failure cases: parse or validate error prints the file and every problem; interrupt (SIGINT/SIGTERM) cancels the run
- evidence: read-in-code
- source: cmd/cadence/main.go:99-116 (`loadWorkflow`); cmd/cadence/cmd_run.go:48-53, 110, 132
- distinctive: nothing

### cadence.run-flags — Resume, force, parallelism flags
- category: start
- user: author rerunning after a failure or wanting fresh results
- surface: cli
- trigger: `cadence run <wf> --resume <id>`, `--force`, `--max-parallel N`
- steps: 1. `--resume` reuses succeeded steps from the earlier run and records the new one 2. `--force` ignores cached results 3. `--max-parallel` caps concurrent step items (default 4)
- result: new run row; the failed run stays on record
- failure cases: resume refuses when the workflow file changed (claimed-in-docs); resume is step-granular, so a fan-out re-runs unless `cache: always`
- evidence: read-in-code (flags); claimed-in-docs (semantics)
- source: cmd/cadence/cmd_run.go:51-53; docs/reference.md:266-292
- distinctive: nothing

### cadence.validate — Check a workflow without running it
- category: setup
- user: author before saving a workflow
- surface: cli
- trigger: `cadence validate <workflow.yaml>`
- steps: 1. parse 2. check references, enum values and approval/timeout combinations 3. report
- result: prints OK or the error list; runs nothing
- failure cases: unknown enum values, an approval timeout without `approval`, a negative timeout (all in validate code)
- evidence: read-in-code
- source: cmd/cadence/cmd_validate.go:8; internal/spec/validate.go:118-121, 186-189; internal/spec/spec.go:20-80
- distinctive: template references are bounded by `needs`; a result used in `run:` without `{{ sh … }}` draws a warning (claimed-in-docs, docs/reference.md:70-79)

### cadence.shell-step — Shell step
- category: start
- user: author who wants a deterministic command in the pipeline
- surface: cli (workflow YAML)
- trigger: a step with `run:`
- steps: 1. write `run:` (multi-line allowed) 2. optional `outputs:` lift stdout or a file 3. engine runs it in the step folder
- result: step state, stdout and stderr in the run's `meta/` directory
- failure cases: nonzero exit fails the item; timeout (per item)
- evidence: read-in-code (Step.Run in spec); claimed-in-docs (behaviour)
- source: internal/spec/spec.go (Step struct); docs/reference.md:43-47
- distinctive: nothing

### cadence.agent-step-claude — Agent step on the Claude CLI
- category: start
- user: author delegating a prompt to Claude Code
- surface: cli (workflow YAML) + tui for watching
- trigger: a step with `agent:` and no backend (default `claude`)
- steps: 1. write `agent: {prompt, model, tools, extract, elevated_permissions}` 2. engine runs `claude --print --output-format stream-json --verbose` (plus `--resume`, `--model`, `--allowed-tools`, and `--dangerously-skip-permissions` only for elevated steps, per docs) 3. result text becomes the step's `result`
- result: step result, token/cost counts, tool calls shown in the TUI
- failure cases: usage limit (see cadence.usage-limit-park); missing CLI reported by `cadence doctor`
- evidence: read-in-code (argv); claimed-in-docs (elevated-flag gating)
- source: internal/runner/agent.go:144-160; docs/reference.md:64-65, 181-183
- distinctive: agent steps run without blanket permissions unless the author opts in

### cadence.agent-step-opencode — Agent step on opencode, mixed backends
- category: start
- user: author who wants a second model to check the first
- surface: cli (workflow YAML)
- trigger: `agent: {backend: opencode, model: …}` on one step
- steps: 1. step on Claude reports 2. step on opencode reads it as a staged input 3. both run in the same sandbox
- result: both steps appear in the same run with their own tokens and cost
- failure cases: `tools:` refused at validation on opencode; rate/quota refusal recognised from text, retried every 30 minutes (claimed-in-docs)
- evidence: read-in-code (opencode argv: `run --standalone --format json`, `--auto` on elevated); claimed-in-docs (validation and retry)
- source: internal/runner/opencode.go:50-61; docs/reference.md:112-142
- distinctive: one workflow mixes two agent CLIs, and `defaults.model` is not applied across backends

### cadence.fan-out — Fan out over a list
- category: start
- user: author processing many items with one prompt
- surface: cli (workflow YAML)
- trigger: `for_each:` on a step, with `when_item:` filter and `max_parallel:`
- steps: 1. step iterates over a list from a prior output 2. each item gets its own sandbox folder 3. `when_item` filters items 4. `on_item_failure` chooses continue or fail_fast
- result: step `items` with per-item state; downstream steps read `.item.result`
- failure cases: one item failing continues by default; `fail_fast` stops the step
- evidence: claimed-in-docs (fanout.go exists, not read)
- source: docs/reference.md:81-107; examples/research-funnel.yaml; internal/engine/fanout.go (not read)
- distinctive: each item is a separate sandboxed folder, so items cannot read each other's files

### cadence.dependencies-and-conditions — needs, if, and template references
- category: start
- user: author building a pipeline
- surface: cli (workflow YAML)
- trigger: `needs:` and `if:` on steps
- steps: 1. declare `needs` 2. optional `if` condition 3. templates reference `.steps.<id>` only within `needs`
- result: steps run in order; unmet `if` skips the step
- failure cases: a reference outside the `needs` closure fails validation
- evidence: claimed-in-docs (code: internal/template/refs.go not read)
- source: docs/reference.md:48-50, 70-79; internal/spec/spec.go (Step.Needs, Step.If)
- distinctive: `needs` is the security boundary for what a template can read

### cadence.outputs — Lift values from a step
- category: start
- user: author passing results between steps
- surface: cli (workflow YAML)
- trigger: `outputs:` on a step
- steps: 1. choose `from: stdout | result | file` 2. choose `as: raw | json | lines` 3. optional `select:` (json only) and `regex:`
- result: named output available as `.steps.<id>.outputs.<name>`
- failure cases: `select` without `as: json` fails validation; `select` plus `regex` together refused
- evidence: read-in-code
- source: internal/spec/parse.go:150-165, 195-215; internal/spec/validate.go:186-189; internal/extract/extract.go:80-83
- distinctive: `lines` mode and `select` JSON path are not in the reference doc (undocumented in docs/reference.md)

### cadence.inputs — Stage files into the step folder
- category: start
- user: author feeding a step exactly the data it should see
- surface: cli (workflow YAML)
- trigger: `inputs:` on a step, as template `content` or a file `copy` path
- steps: 1. declare `inputs: {name: content | {copy: path-template}}` 2. engine writes/copies it into `work/` before start
- result: the only files the step sees
- failure cases: input name must be a plain relative path; `content` and `copy` together refused
- evidence: read-in-code
- source: internal/spec/parse.go:186-194; internal/jail/jail.go:75-110 (Stage, copy branch)
- distinctive: `copy` takes a template path, so the source file is chosen at runtime

### cadence.step-folder-workdir — Workdir and isolate (undocumented)
- category: steer
- user: author who wants a step to start from a template tree
- surface: cli (workflow YAML)
- trigger: `workdir:` on a step or in `defaults`; `isolate: true` to suppress it
- steps: 1. engine copies the workdir tree read-only into `work/` 2. inputs are then staged on top
- result: step sees the copied tree
- failure cases: copy error fails the item
- evidence: read-in-code
- source: internal/jail/jail.go:76-80; internal/spec/parse.go:283, 311-312; examples/code-review.yaml (`workdir: ./repo`)
- distinctive: a workdir copy is read-only, but the docs never mention the key

### cadence.sandbox-per-step — Every step in an OS sandbox
- category: setup
- user: author who wants an unattended agent contained
- surface: cli (workflow YAML) + tui header
- trigger: any step runs (default on)
- steps: 1. engine picks sandbox-exec (macOS), bubblewrap (Linux) or confined 2. fresh `<run>/<step>/<item>/` tree 3. jail limits reads to declared inputs
- result: step runs under kernel enforcement; network stays open (claimed-in-docs)
- failure cases: no enforcing backend → confined, and the TUI header shows "sandbox not enforced"
- evidence: read-in-code
- source: internal/sandbox/sandbox.go:70-84; internal/sandbox/confined.go:15-18; internal/tui/layout.go:358-372; docs/reference.md:144-166
- distinctive: a warning is never dropped from the header for room (layout.go:372 comment)

### cadence.sandbox-force-backend — Force the sandbox backend by env
- category: setup
- user: operator on macOS whose agent CLI cannot reach its keychain in the jail
- surface: cli (environment variable)
- trigger: `CADENCE_SANDBOX=confined`
- steps: 1. set the env var before launching 2. engine uses the forced backend 3. doctor and the TUI report it
- result: isolation is reduced to directory and environment only
- failure cases: none beyond reduced isolation
- evidence: read-in-code
- source: internal/sandbox/sandbox.go:58-71; cmd/cadence/cmd_doctor.go; SECURITY.md (names the variable)
- distinctive: an undocumented-in-reference escape hatch, explained only in code comments and SECURITY.md

### cadence.sandbox-opt-out — Run one step outside the sandbox
- category: steer
- user: author with a build step that needs the real project
- surface: cli (workflow YAML)
- trigger: `sandbox: false` (with optional `cwd:`)
- steps: 1. write `sandbox: false` 2. optional `cwd` 3. `validate` and `run` name the opt-out every time
- result: step can read and write anything the user can
- failure cases: `require_sandbox: true` refuses the workflow
- evidence: claimed-in-docs (NoSandbox field read in spec)
- source: docs/reference.md:168-179; internal/spec/spec.go (Step.NoSandbox, Step.Cwd)
- distinctive: per-step escape that the workflow file makes visible on every run

### cadence.allow-paths — Grant specific paths outside the sandbox
- category: steer
- user: author who needs one file across steps
- surface: cli (workflow YAML)
- trigger: `allow:` on a step
- steps: 1. list paths 2. engine permits read/write of exactly those
- result: a visible, reviewable channel instead of shared memory
- failure cases: not listed → denied
- evidence: claimed-in-docs (parse field exists in internal/spec/spec.go Step.Allow; enforcement not read)
- source: docs/reference.md:56; README.md "Memory"; internal/spec/spec.go (Step.Allow)
- distinctive: the only sanctioned cross-run carry-over, deliberately made explicit

### cadence.step-env — Per-step environment and run identity
- category: steer
- user: author passing config or a secret to one step
- surface: cli (workflow YAML)
- trigger: `env:` on a step; engine sets run identity
- steps: 1. write `env: {KEY: value}`; `${VAR}` expands from the shell at load time 2. engine adds `CADENCE_RUN_ID` and `CADENCE_WORKFLOW`
- result: step environment is built, not inherited
- failure cases: credentials in the shell do not reach the step (claimed-in-docs)
- evidence: read-in-code (run identity); claimed-in-docs (expansion and inheritance)
- source: internal/engine/engine.go:697; docs/reference.md:55, 159-161
- distinctive: cache key includes item-derived env but excludes static env, so rotating a static secret invalidates nothing (internal/engine/engine.go:725-731, comment at 725-727; the reference says "Environment values are excluded", which is a simplification)

### cadence.cache — Cache step results
- category: recover
- user: author avoiding repeated paid agent calls
- surface: cli (workflow YAML + `cache prune`)
- trigger: `cache: never | daily | always` on a step
- steps: 1. key from resolved step, staged inputs, workflow hash 2. hit reuses the result 3. `cadence cache prune --older-than 168h` deletes old entries
- result: reused result, no re-run
- failure cases: `--force` bypasses; the key hashes the file, so editing the workflow misses
- evidence: read-in-code
- source: internal/spec/spec.go (CacheMode); internal/engine/engine.go:725-735; cmd/cadence/cmd_cache.go:10-17
- distinctive: daily mode folds the date into the key

### cadence.retries-timeouts — Retries, backoff, timeouts, item failure policy
- category: recover
- user: author handling flaky steps
- surface: cli (workflow YAML)
- trigger: `timeout`, `retries`, `backoff`, `on_item_failure` on a step or in `defaults`
- steps: 1. each item runs with its timeout 2. failed attempts retry with exponential backoff 3. `fail_fast` stops the step on an item failure
- result: item state recorded per attempt
- failure cases: usage-limit refusals do not spend a retry (docs/reference.md:196)
- evidence: read-in-code (fields and attempt loop); claimed-in-docs (usage-limit rule)
- source: internal/spec/spec.go (Step.Timeout/Retries/Backoff/OnItemFailure, Defaults); internal/engine/engine.go:823 (`attempt`)
- distinctive: retries are separated from usage-limit waits

### cadence.agent-extract — Extract a value from agent output
- category: start
- user: author pulling a field from a model reply
- surface: cli (workflow YAML)
- trigger: `agent: {extract: {after, regex}}`
- steps: 1. write `extract` 2. engine applies it to the result 3. value available to later steps
- result: extracted text
- failure cases: no match → empty
- evidence: read-in-code (type); claimed-in-docs (behaviour)
- source: internal/spec/spec.go (AgentSpec.Extract, Extract); internal/extract/extract.go
- distinctive: nothing

### cadence.resources — Named locks across workflows
- category: schedule
- user: author with a shared staging database
- surface: cli (workflow YAML)
- trigger: `resources: [name]` on a step
- steps: 1. step waits until the named resource is free 2. holds it while running 3. releases on exit
- result: one step at a time across every workflow on the machine
- failure cases: a dead holder's lock is taken over (claimed-in-docs)
- evidence: read-in-code (hold/release); claimed-in-docs (cross-workflow and dead-holder rules)
- source: internal/engine/resources.go:25, 81; docs/reference.md:29-40
- distinctive: resource locks cross workflow boundaries, not just steps

### cadence.schedule-cron — Schedule with six-field cron and a timezone
- category: schedule
- user: author who wants unattended runs
- surface: cli (daemon) + workflow YAML
- trigger: `schedule:` and `timezone:` keys in the workflow; `cadence daemon` running
- steps: 1. daemon watches the workflow folder every 10 s (default) 2. evaluates each schedule with its timezone 3. launches due runs
- result: runs appear in the TUI and `cadence runs`
- failure cases: invalid cron → error; a workflow with no schedule is listed as "manual only" by the daemon
- evidence: read-in-code
- source: internal/schedule/cron.go (Due, Next); cmd/cadence/cmd_daemon.go:73-75, 159-188 (`listWorkflowNames`); docs/reference.md:16-21
- distinctive: nothing

### cadence.daemon — Run the scheduler in a terminal
- category: schedule
- user: operator
- surface: cli
- trigger: `cadence daemon [--dir DIR] [--interval 10s]`
- steps: 1. print sandbox status and watched workflows 2. loop checking due workflows 3. on SIGINT/SIGTERM cancel runs and wait up to 20 s
- result: scheduler stays up; runs cancelled on stop are recorded as cancelled
- failure cases: missing dir errors; warning printed if isolation is not enforced
- evidence: read-in-code
- source: cmd/cadence/cmd_daemon.go:62-143 (incl. `stopGrace` at line 146)
- distinctive: nothing

### cadence.daemon-once — Evaluate once and exit
- category: schedule
- user: operator testing schedules, or a cron-style caller
- surface: cli
- trigger: `cadence daemon --once`
- steps: 1. one tick over all workflows 2. exit 0
- result: any due run is launched then the process exits
- failure cases: errors printed to stderr
- evidence: read-in-code
- source: cmd/cadence/cmd_daemon.go:75, 119
- distinctive: a cron-friendly one-shot mode that is not in the reference doc

### cadence.daemon-service — Install the scheduler as a login service
- category: setup
- user: operator who wants the scheduler to survive logout or reboot
- surface: cli
- trigger: `cadence daemon install [--dir] [--interval] [--dry-run]`
- steps: 1. dry-run prints the definition 2. install writes launchd plist (macOS) or systemd user unit (Linux) 3. loads and starts it
- result: service restarts on exit (KeepAlive / Restart=always, 5 s)
- failure cases: service install failures reported per command
- evidence: read-in-code
- source: cmd/cadence/cmd_service.go:85, 119, 128-130, 195-200
- distinctive: the service marks itself so the TUI can tell service-run from terminal-run schedulers (cmd/cadence/origin.go:39-47)

### cadence.daemon-uninstall — Remove the service
- category: setup
- user: operator
- surface: cli
- trigger: `cadence daemon uninstall`
- steps: 1. stop and disable the unit (`systemctl --user disable --now`) 2. remove the definition
- result: no scheduling until reinstalled
- failure cases: optional commands tolerated
- evidence: read-in-code
- source: cmd/cadence/cmd_service.go:174, 268
- distinctive: nothing

### cadence.concurrency-policy — What a trigger does while a run is still going
- category: schedule
- user: author with long workflows
- surface: cli (workflow YAML)
- trigger: `concurrency: skip | queue | allow`
- steps: 1. a trigger arrives while a run is active 2. `skip` records a skipped run 3. `queue` waits 4. `allow` runs alongside
- result: as configured
- failure cases: skipped run carries the reason "a previous run of this workflow was still going"
- evidence: read-in-code
- source: internal/schedule/daemon.go:43-90 (Launcher, line 87 skip message); internal/spec/spec.go (ConcurrencyMode)
- distinctive: a skipped trigger is recorded rather than silently dropped

### cadence.catchup — Missed schedule slots
- category: schedule
- user: author whose laptop was asleep
- surface: cli (workflow YAML)
- trigger: `catchup: true|false` on a workflow
- steps: 1. daemon detects several missed slots 2. default: drop them, move the baseline 3. `catchup: true`: fire once for the gap
- result: at most one catch-up run
- failure cases: none
- evidence: read-in-code
- source: internal/schedule/cron.go (Due, comment and branches)
- distinctive: explicitly never fires once per missed slot

### cadence.next — When each workflow fires next
- category: watch
- user: author checking the calendar
- surface: cli
- trigger: `cadence next [--dir DIR]`
- steps: 1. read workflows 2. compute next fire 3. print tab-separated
- result: list of workflow name, next time
- failure cases: unparseable workflows skipped
- evidence: read-in-code
- source: cmd/cadence/cmd_next.go:21-24; internal/schedule/cron.go (Next)
- distinctive: nothing

### cadence.approval-gate — Stop a run until a human says yes
- category: decide
- user: operator with a risky final step
- surface: cli, tui, desktop
- trigger: `approval: "question"` (+ optional `approval_timeout`) on a step
- steps: 1. everything independent of the step runs 2. the run is `blocked` 3. user answers from CLI, TUI or menu bar 4. run continues or ends
- result: decision recorded; continuation reuses finished steps
- failure cases: after timeout the run expires and frees the schedule; approval refused if workflow changed (claimed-in-docs)
- evidence: read-in-code (blocked state, timeout, `NeedsApproval`); claimed-in-docs (inheritance, refusal rules)
- source: internal/engine/engine.go:214-251, 409; internal/spec/parse.go:334-344; internal/spec/validate.go:118-121; docs/reference.md:215-242
- distinctive: one approval is inherited by every continuation, so an interrupted run does not ask twice

### cadence.approve-reject-cli — Approve or reject from the command line
- category: decide
- user: operator at a terminal
- surface: cli
- trigger: `cadence approve <run-id>` or `cadence reject <run-id>`
- steps: 1. check the run needs you 2. approve: start a continuation 3. reject: end the run
- result: run continues or ends
- failure cases: run not waiting → error; reject is irreversible
- evidence: read-in-code
- source: cmd/cadence/cmd_approve.go:35, 121
- distinctive: approving launches the continuation as its own process, so it outlives the UI (cmd/cadence/scheduler.go:132)

### cadence.approve-reject-tui — Approve or reject with a key and confirm
- category: decide
- user: operator browsing runs
- surface: tui
- trigger: `a` (approve) or `x` (reject) on a selected run
- steps: 1. press key 2. see the question prompt with blocked note 3. `y` confirms, any other key cancels
- result: as the CLI
- failure cases: "the selected run is not waiting for approval"
- evidence: read-in-code
- source: internal/tui/app.go:367-370, 759-790, 806 (`answer`), 280-282 (confirm)
- distinctive: confirmation is a single key, shown in the footer

### cadence.approve-menubar — Approve or reject from the menu bar
- category: alerted
- user: macOS user away from the terminal
- surface: desktop
- trigger: menu bar item shows waiting runs; click Approve/Reject
- steps: 1. desktop notification "waiting for you" 2. open menu 3. choose Approve or Reject 4. confirm in an alert (reject warns it cannot be undone)
- result: decision sent to the scheduler's run
- failure cases: cancel leaves the run waiting
- evidence: read-in-code
- source: contrib/menubar/CadenceBar.swift:251, 360-368, 449-464
- distinctive: the reject dialog states the run cannot be undone

### cadence.scheduler-toggle-tui — Start or stop scheduling from the TUI
- category: schedule
- user: operator who wants scheduling on without leaving the TUI
- surface: tui
- trigger: `s`
- steps: 1. press `s` 2. prompt "Start the scheduler? N workflows will run on schedule" (or stop prompt with count of runs to cancel) 3. confirm with `y`
- result: scheduler started (macOS: in a new Terminal window; else detached, logging to `daemon.log`) or stopped
- failure cases: no workflow directory → error; `CADENCE_SCHEDULER=background` forces detached start
- evidence: read-in-code
- source: internal/tui/app.go:365-366, 712-781; cmd/cadence/scheduler.go:23-52
- distinctive: on macOS the scheduler is visible as its own Terminal window the user can close

### cadence.usage-limit-park — Park on a usage limit, then resume
- category: recover
- user: operator with a long task at the five-hour cap
- surface: cli, tui
- trigger: agent CLI refuses with a usage limit
- steps: 1. engine records the limit and reset time from CLI output 2. item parked, shown with `~` 3. at reset the same session continues in the same folder 4. shell steps keep running
- result: work continues; no retry spent
- failure cases: no reset time → retry every 30 min (opencode, claimed-in-docs); parked more than 7 days → not resumed
- evidence: read-in-code
- source: internal/runner/limit.go:14-30, 146-210 (detectLimit, limitFromText, resetTime); internal/engine/engine.go:172 (`LimitWait` default); internal/schedule/daemon.go:286; docs/reference.md:185-213
- distinctive: the wait survives process death; a restarted scheduler continues it (scheduler.go:101-125)

### cadence.usage-limit-config — Choose wait or fail and cap the wait
- category: setup
- user: author deciding whether to wait
- surface: cli (workflow YAML)
- trigger: `usage_limit: {action: wait|fail, max_wait: 6h}`
- steps: 1. set action 2. set max_wait (default 6 h) 3. wait stops at the cap
- result: run waits, or fails immediately
- failure cases: exceeding max_wait ends the wait
- evidence: read-in-code
- source: internal/spec/spec.go:74-89; internal/spec/parse.go:261; internal/tui/data.go:213, 263
- distinctive: default cap covers one five-hour window but not a weekly one

### cadence.resume-failed-run — Resume an interrupted or failed run
- category: recover
- user: operator after a crash or a failed step
- surface: cli, tui
- trigger: `cadence run <wf> --resume <id>` or continuation from scheduler
- steps: 1. new run reuses successful steps 2. failed run left on record 3. re-runs failed or unfinished steps
- result: new run record
- failure cases: refuses if the workflow file changed; a fan-out re-runs unless `cache: always`
- evidence: read-in-code (flag); claimed-in-docs (refusal, step granularity)
- source: cmd/cadence/cmd_run.go:51; cmd/cadence/scheduler.go:101-125; internal/engine/engine.go:319-380 (`inheritable`, `inheritStep`)
- distinctive: resume is deliberately step-granular, not item-granular

### cadence.dead-holder-recovery — Recover runs whose process died
- category: recover
- user: operator after a power cut
- surface: cli, tui
- trigger: daemon starts
- steps: 1. daemon sweeps interrupted runs 2. runs marked interrupted 3. TUI and `cadence runs` report them
- result: runs visible as interrupted, not stuck "running"
- failure cases: scheduler not running → resumes wait until `--resume`
- evidence: read-in-code (sweep); claimed-in-docs (lock takeover)
- source: internal/schedule/daemon.go:196; cmd/cadence/cmd_inspect.go:138 (`reportInterrupted`); internal/store/store.go:496 (`SweepInterrupted`); docs/reference.md:38-40
- distinctive: nothing

### cadence.menubar-crash-guard — Stop after three quick scheduler crashes
- category: recover
- user: macOS user with a broken scheduler
- surface: desktop
- trigger: scheduler exits within 60 s of start, three times in a row
- steps: 1. menu bar logs the exit to `daemon.log` 2. restarts after 5 s 3. after three quick exits turns scheduling off and shows an alert
- result: scheduling off; user told where the log is
- failure cases: none
- evidence: read-in-code
- source: contrib/menubar/CadenceBar.swift:109, 186-199
- distinctive: a supervisor-level circuit breaker in the UI layer, not in the scheduler

### cadence.menubar-duplicate-guard — Refuse a second scheduler
- category: recover
- user: macOS user with terminal and launchd schedulers both present
- surface: desktop
- trigger: menu bar starts scheduling while another daemon runs
- steps: 1. detect running daemon 2. alert "already running" 3. user stops the other
- result: prevents double firing
- failure cases: none
- evidence: read-in-code
- source: contrib/menubar/CadenceBar.swift:163
- distinctive: explicit guard against two schedulers firing the same workflow

### cadence.graceful-stop — Stop the scheduler without abandoning runs
- category: recover
- user: operator
- surface: cli, tui
- trigger: SIGINT/SIGTERM to daemon; TUI `s` then `y`
- steps: 1. daemon cancels in-flight runs 2. waits up to 20 s for steps to record cancellation 3. leaves stragglers with a message
- result: runs given time to record cancellation (the code comment says leaving at once would abandon them as "running" with locks held)
- failure cases: runs still stopping after 20 s are left (cmd_daemon.go prints a message)
- evidence: read-in-code
- source: cmd/cadence/cmd_daemon.go (`stopGrace`, wait block)
- distinctive: nothing

### cadence.notify-webhook — Post run outcome to Slack or Discord
- category: alerted
- user: author who wants to hear about failures
- surface: chat-app
- trigger: run ends in a state listed in `notify.on` (success or failure)
- steps: 1. workflow sets `notify: {on, slack|discord}` 2. engine posts a summary 3. summary lists failed step names only
- result: message in the channel
- failure cases: webhook error is printed and never changes the run result
- evidence: read-in-code
- source: internal/notify/notify.go (`Send`, `wants`, `summary`); cmd/cadence/cmd_daemon.go (`notifyRun`), cmd/cadence/cmd_run.go:132
- distinctive: the message deliberately carries no step environment, only states and step names; there is no webhook for "waiting for approval"

### cadence.menubar-status — Menu bar glyph shows scheduler state
- category: watch
- user: macOS user who glances at the menu bar
- surface: desktop
- trigger: any state change, refresh every 5 s
- steps: 1. glyph pulses while a run is active 2. orange count when runs wait for you 3. red "!" on failure 4. blue when parked on usage limit
- result: state visible without opening the app
- failure cases: none
- evidence: read-in-code
- source: contrib/menubar/CadenceBar.swift:137, 302-333 (tints), 321-322 (pulse), 629-630 (preview states)
- distinctive: the menu bar icon doubles as a metronome for active runs

### cadence.menubar-notifications — Desktop alerts on failure and approval
- category: alerted
- user: macOS user away from the terminal
- surface: desktop
- trigger: run fails, or a run waits for approval
- steps: 1. system notification fires with the run and its id
- result: user opens the menu to act
- failure cases: none
- evidence: read-in-code
- source: contrib/menubar/CadenceBar.swift:245-251
- distinctive: notifications for approval waits (which the webhook does not send)

### cadence.menubar-menu — Menu bar actions
- category: other
- user: macOS user
- surface: desktop
- trigger: click the menu bar item
- steps: 1. "Pause/Start scheduling" 2. approve/reject per waiting run 3. "Show details (TUI)" and "Show log" per run 4. "Open cadence TUI", "Open ready folder" (if configured), "Open workflows folder", "Open daemon log" 5. "Open at login" toggle 6. "Quit (stops scheduling)"
- result: as labelled
- failure cases: Quit stops scheduling (label text)
- evidence: read-in-code
- source: contrib/menubar/CadenceBar.swift:353-423
- distinctive: Quit is labelled as the action that stops scheduling

### cadence.menubar-ready-folder — Open the results folder
- category: review
- user: author whose workflows write results to a folder
- surface: desktop
- trigger: `CADENCEBAR_READY` env or `defaults write com.cadence.menubar ReadyFolder`
- steps: 1. configure folder 2. menu shows "Open ready folder"
- result: Finder opens the folder
- failure cases: Finder-launched app does not see shell env, so use defaults
- evidence: read-in-code (lookup); claimed-in-docs (README instructions)
- source: contrib/menubar/CadenceBar.swift:17-22, 413; contrib/menubar/README.md:31-32
- distinctive: nothing

### cadence.menubar-login-and-build — Install and open at login
- category: setup
- user: macOS user
- surface: desktop
- trigger: `contrib/menubar/build.sh`, then "Open at login" toggle
- steps: 1. build with swiftc and install to `~/Applications/CadenceBar.app` 2. launch 3. toggle login item
- result: app running from menu bar
- failure cases: needs Xcode command line tools
- evidence: read-in-code (menu item); claimed-in-docs (build script)
- source: contrib/menubar/CadenceBar.swift:417; README.md Quick start; contrib/menubar/build.sh (not read)
- distinctive: nothing

### cadence.tui-open — Open the interface
- category: watch
- user: operator
- surface: tui
- trigger: `cadence` with no args, or `cadence tui [run-id]`
- steps: 1. TUI refreshes every second 2. optionally opens on one run
- result: runs list and detail
- failure cases: none
- evidence: read-in-code (command); claimed-in-docs (refresh)
- source: cmd/cadence/main.go:40-44; cmd/cadence/cmd_tui.go:15; docs/reference.md:244-247
- distinctive: nothing

### cadence.tui-runs-list — Runs list with filter, group, search
- category: watch
- user: operator sorting many runs
- surface: tui
- trigger: default view; `f`, `o`, `/`
- steps: 1. `f` cycles all, failed, ok, active 2. `o` groups by day, workflow, harness, state, trigger, origin or none 3. `/` searches; Esc clears
- result: filtered, grouped list
- failure cases: none
- evidence: read-in-code
- source: internal/tui/data.go:14-27 (filters), 39-47 (groups); internal/tui/app.go:371-383, 381, 389 (search)
- distinctive: "active" includes runs waiting for approval

### cadence.tui-workflows-view — Workflows view
- category: watch
- user: author checking a workflow's history
- surface: tui
- trigger: `2` or `w`; `enter` opens a workflow's runs
- steps: 1. list workflows 2. see outcomes, next run, policy, success rate, average duration, total cost
- result: per-workflow summary
- failure cases: none
- evidence: read-in-code (view keys); claimed-in-docs (columns)
- source: internal/tui/app.go:319, 335-337; docs/reference.md:257-258
- distinctive: nothing

### cadence.tui-calendar — Week calendar of runs and plan
- category: schedule
- user: operator planning the week
- surface: tui
- trigger: `3` or `c`; `h`/`l`/arrows step weeks; `t` returns to this week
- steps: 1. view 7-column week (or stacked when narrow) 2. step weeks 3. Esc returns to runs
- result: what ran and what is scheduled (README.md claim; the future-run rendering was not read)
- failure cases: none
- evidence: read-in-code (keys and layout entry point); claimed-in-docs (planned runs)
- source: internal/tui/app.go:293-311, 321; internal/tui/calendar.go:187; internal/tui/calendar_test.go
- distinctive: a week view on the same surface as run history, per the README

### cadence.tui-run-panes — Six views of a run
- category: review
- user: operator inspecting one run
- surface: tui
- trigger: `v` / `V` cycles panes; `enter` moves focus into the detail
- steps: 1. output 2. activity (live tool calls, sub-agents indented) 3. agents 4. files 5. timeline 6. flow (graph)
- result: each view of the selected run
- failure cases: sub-agents only for Claude (claimed-in-docs)
- evidence: read-in-code (pane enum and keys); claimed-in-docs (content of each view)
- source: internal/tui/panes.go:18-24; internal/tui/app.go:335-364; internal/tui/panes.go:96-100 (auto pane: activity for agent steps, output otherwise); docs/reference.md:252-256
- distinctive: the pane switcher picks the agent view automatically per step

### cadence.tui-steps-and-legend — Step rows and state glyphs
- category: watch
- user: operator reading progress
- surface: tui
- trigger: run selected
- steps: 1. one row per step 2. glyphs `+` succeeded, `=` cached, `>` running, `~` waiting on usage limit 3. waiting reason shown with time
- result: state at a glance
- failure cases: none
- evidence: read-in-code
- source: internal/tui/layout.go:440-445, 601
- distinctive: a parked item's `~` persists across restarts, with a note that the scheduler continues it

### cadence.tui-header — Global header
- category: watch
- user: operator
- surface: tui
- trigger: always visible
- steps: 1. counts succeeded, failed, running, waiting on limit, waiting for you 2. total cost and tokens 3. sandbox name and warning if not enforced 4. scheduler state
- result: summary
- failure cases: sandbox warning never truncated
- evidence: read-in-code (counts, sandbox, tokens); claimed-in-docs (scheduler state)
- source: internal/tui/layout.go:333, 358-372
- distinctive: a security warning outranks layout space

### cadence.tui-help — Keyboard help
- category: other
- user: any TUI user
- surface: tui
- trigger: `?`
- steps: 1. overlay of all keys 2. any key dismisses
- result: help shown
- failure cases: none
- evidence: read-in-code
- source: internal/tui/app.go:287-300, 315
- distinctive: nothing

### cadence.runs-cli — List recent runs from the shell
- category: review
- user: operator without the TUI
- surface: cli
- trigger: `cadence runs [workflow]`
- steps: 1. report interrupted runs 2. list 30 most recent
- result: rows with state and duration
- failure cases: "no runs yet"
- evidence: read-in-code
- source: cmd/cadence/cmd_inspect.go:16-48
- distinctive: nothing

### cadence.logs-cli — Show what a run produced
- category: review
- user: operator debugging a run
- surface: cli
- trigger: `cadence logs <run-id> [step]`
- steps: 1. print step outputs and errors 2. optionally one step
- result: text
- failure cases: none
- evidence: read-in-code
- source: cmd/cadence/cmd_inspect.go:49-154; internal/tui/logs.go (`ReadItemLog`)
- distinctive: full stdout is kept per item in the engine's meta folder

### cadence.doctor — Sandbox and agent CLI status
- category: setup
- user: new operator
- surface: cli
- trigger: `cadence doctor`
- steps: 1. report active sandbox 2. report enforced or not 3. report which agent CLIs are found
- result: status text
- failure cases: missing CLIs listed
- evidence: read-in-code (command); claimed-in-docs (contents)
- source: cmd/cadence/cmd_doctor.go:13
- distinctive: nothing

### cadence.require-sandbox — Refuse to run unenforced
- category: setup
- user: security-minded author
- surface: cli (workflow YAML)
- trigger: `require_sandbox: true`
- steps: 1. check active backend 2. refuse with install hint if not enforcing 3. refuse `sandbox: false` steps
- result: refusal with message
- failure cases: message names bubblewrap or sandbox-exec
- evidence: read-in-code
- source: internal/sandbox/sandbox.go:48-56
- distinctive: nothing

### cadence.examples — Starter workflows
- category: setup
- user: new author
- surface: cli
- trigger: copy from `examples/`
- steps: 1. pick `code-review`, `release-notes` or `research-funnel` 2. edit schedule and prompts 3. `validate`
- result: working workflow
- failure cases: tests parse and validate them
- evidence: read-in-code (code-review head); claimed-in-docs (test coverage)
- source: examples/code-review.yaml; examples/release-notes.yaml; examples/research-funnel.yaml; internal/spec/examples_test.go
- distinctive: code-review shows per-file reviewers kept independent on purpose (comment at top of file)

### cadence.env-vars — Environment variables
- category: setup
- user: operator
- surface: cli
- trigger: set in shell or launch environment
- steps: 1. `CADENCE_DATA` moves the data folder 2. `CADENCE_SANDBOX` forces backend 3. `CADENCE_SCHEDULER=background` 4. `CADENCEBAR_READY` results folder
- result: changed behaviour
- failure cases: none
- evidence: read-in-code
- source: cmd/cadence/main.go:78-88; internal/sandbox/sandbox.go:63; cmd/cadence/scheduler.go:31; contrib/menubar/CadenceBar.swift:17-22
- distinctive: `CADENCE_SCHEDULER` and `CADENCE_SANDBOX` are not in docs/reference.md

### cadence.version — Print version
- category: other
- user: anyone
- surface: cli
- trigger: `cadence version`
- steps: 1. print version
- result: version string
- failure cases: none
- evidence: read-in-code
- source: cmd/cadence/cmd_doctor.go:60; internal/version/version.go
- distinctive: nothing

### cadence.help — Usage text
- category: other
- user: anyone
- surface: cli
- trigger: `cadence help`, `-h`, `--help`, or unknown command
- steps: 1. print usage 2. unknown command exits 2
- result: usage text
- failure cases: unknown command exit 2
- evidence: read-in-code
- source: cmd/cadence/main.go:18-37, 68
- distinctive: nothing

## Inventory coverage

Inventory comes from `cmd/cadence/main.go` usage and switch, subcommand files, the TUI key switch and enums, the spec structs and YAML parsing, the menu bar menu builder, env vars, and `docs/reference.md`. Each item maps to one journey.

- CLI: `run` -> cadence.run-now, cadence.run-flags
- CLI: `validate` -> cadence.validate
- CLI: `next` -> cadence.next
- CLI: `runs` -> cadence.runs-cli
- CLI: `approve` / `reject` -> cadence.approve-reject-cli
- CLI: `logs` -> cadence.logs-cli
- CLI: no args / `tui [run-id]` -> cadence.tui-open
- CLI: `daemon` (watch dir, `--interval`, `--dir`) -> cadence.daemon, cadence.schedule-cron
- CLI: `daemon --once` -> cadence.daemon-once
- CLI: `daemon install [--dry-run]` -> cadence.daemon-service
- CLI: `daemon uninstall` -> cadence.daemon-uninstall
- CLI: `doctor` -> cadence.doctor
- CLI: `cache prune` -> cadence.cache
- CLI: `version` -> cadence.version
- CLI: `help` -> cadence.help
- TUI: keys `q`, `?`, `1`, `2`/`w`, `3`/`c`, `j`/`k`/arrows, PgUp/PgDn, `g`/`G`/Home/End, Enter, Esc/Backspace, Tab/Shift+Tab -> cadence.tui-open, cadence.tui-help, cadence.tui-workflows-view, cadence.tui-calendar, cadence.tui-run-panes
- TUI: `v`/`V` panes -> cadence.tui-run-panes
- TUI: `s` scheduler toggle -> cadence.scheduler-toggle-tui
- TUI: `a` / `x` -> cadence.approve-reject-tui
- TUI: `f` filter, `o` group, `/` search -> cadence.tui-runs-list
- TUI: `r` reload -> cadence.tui-open (no separate journey; a manual refresh, claimed by key switch at internal/tui/app.go:383)
- TUI: calendar `h`/`l`/`t` -> cadence.tui-calendar
- TUI: header -> cadence.tui-header
- TUI: step glyphs and waiting notes -> cadence.tui-steps-and-legend
- TUI: Workflows and Calendar views -> cadence.tui-workflows-view, cadence.tui-calendar
- Workflow key: `name`, `description` -> cadence.run-now (metadata, not separately journeyed)
- Workflow key: `schedule`, `timezone` -> cadence.schedule-cron
- Workflow key: `concurrency` -> cadence.concurrency-policy
- Workflow key: `catchup` -> cadence.catchup
- Workflow key: `require_sandbox` -> cadence.require-sandbox
- Workflow key: `defaults` (timeout, retries, backoff, model, backend, workdir) -> cadence.retries-timeouts, cadence.agent-step-opencode, cadence.step-folder-workdir
- Workflow key: `notify` -> cadence.notify-webhook
- Workflow key: `usage_limit` -> cadence.usage-limit-config
- Step key: `run` -> cadence.shell-step
- Step key: `agent` -> cadence.agent-step-claude, cadence.agent-step-opencode, cadence.agent-extract
- Step key: `needs`, `if` -> cadence.dependencies-and-conditions
- Step key: `for_each`, `when_item`, `max_parallel` -> cadence.fan-out
- Step key: `inputs` (content and copy) -> cadence.inputs
- Step key: `outputs` (from, as, select, regex) -> cadence.outputs
- Step key: `env` -> cadence.step-env
- Step key: `allow` -> cadence.allow-paths
- Step key: `timeout`, `retries`, `backoff`, `on_item_failure` -> cadence.retries-timeouts
- Step key: `cache` -> cadence.cache
- Step key: `approval`, `approval_timeout` -> cadence.approval-gate
- Step key: `resources` -> cadence.resources
- Step key: `sandbox`, `cwd` -> cadence.sandbox-opt-out
- Step key: `workdir`, `isolate` -> cadence.step-folder-workdir
- Agent key: `prompt`, `model`, `tools`, `elevated_permissions`, `backend` -> cadence.agent-step-claude, cadence.agent-step-opencode
- Agent key: `extract` -> cadence.agent-extract
- Integration: Claude CLI -> cadence.agent-step-claude
- Integration: opencode CLI -> cadence.agent-step-opencode
- Integration: sandbox-exec, bubblewrap, confined -> cadence.sandbox-per-step, cadence.sandbox-force-backend
- Integration: Slack / Discord webhooks -> cadence.notify-webhook
- Integration: launchd / systemd user service -> cadence.daemon-service
- Integration: macOS Terminal (osascript) -> cadence.scheduler-toggle-tui
- Menu bar: pause/start scheduling, quit -> cadence.menubar-menu
- Menu bar: approve/reject -> cadence.approve-menubar
- Menu bar: show details, show log, open TUI, open workflows folder, open daemon log -> cadence.menubar-menu
- Menu bar: open ready folder -> cadence.menubar-ready-folder
- Menu bar: open at login -> cadence.menubar-login-and-build
- Menu bar: glyph, notifications, duplicate guard, crash guard -> cadence.menubar-status, cadence.menubar-notifications, cadence.menubar-duplicate-guard, cadence.menubar-crash-guard
- Env: `CADENCE_DATA`, `CADENCE_SANDBOX`, `CADENCE_SCHEDULER`, `CADENCEBAR_READY` -> cadence.env-vars
- Env: `CADENCE_RUN_ID`, `CADENCE_WORKFLOW` (set for steps) -> cadence.step-env
- Background: usage-limit continuation after restart -> cadence.usage-limit-park, cadence.resume-failed-run
- Background: stale-run recovery -> cadence.dead-holder-recovery
- Background: graceful scheduler stop -> cadence.graceful-stop
- Background: notifications on run outcome -> cadence.notify-webhook
- Background: approval-blocked and usage-limit state in TUI -> cadence.approval-gate, cadence.tui-steps-and-legend
- Workflow files: examples -> cadence.examples
- Workflow files: validate -> cadence.validate
- Cache: `--force`, `cache` modes -> cadence.run-flags, cadence.cache
- Resource locks -> cadence.resources
- Sandbox warning in header -> cadence.tui-header

## Not explored

- Did not run the binary, the tests, or the menu bar app; all claims are from source or docs.
- Sandbox implementations (`internal/sandbox/seatbelt.go`, `bubblewrap.go`, `confined.go` beyond line 18, `integration_test.go`) — only the selection logic was read.
- Engine internals beyond the cited lines: `fanout.go`, `limit.go`, `resources.go` (only `holdResources`/`releaseResources` signatures), the full `Run` loop, and cache-hit path.
- `internal/template/` (helpers `json`, `trim`, `lines`, `indent`, `default`, `file`, `sh`; reference checks) and `internal/spec/warn.go`.
- `internal/extract/extract.go` beyond the `select` lines.
- `internal/tui/activity.go`, `files.go`, `calendar.go` rendering, `logs.go` beyond `ReadItemLog`; `internal/tui/layout.go` beyond the cited header and legend lines.
- `internal/store/` schema and cache internals.
- `contrib/menubar/CadenceBar.swift` beyond the cited ranges (login item, launch-agent logic, notification wiring in full); `contrib/menubar/build.sh` not read.
- `cmd/cadence/cmd_service.go` launchd plist details beyond the key lines; `cmd_approve.go` body; `cmd_daemon.go` `Launcher`/queue logic in `internal/schedule/daemon.go` (only the skip and sweep lines).
- Claims about competitors and Claude Duet in `README.md` were not checked; I did not treat them as product features.
- `SECURITY.md` only grepped for `CADENCE_SANDBOX`.
- `.github/` workflows and issue templates (not user-facing).
- Feature docs marked claimed-in-docs above were not verified in code (e.g., opencode 30-minute retry, `allow` enforcement, dead-holder lock takeover, mid-run approval inheritance).
