# UX Design: remote-command-transport

Inputs: `requirements.md`, `research/ux.md` (section refs "R§"), `implementation/plan.md` Phase 5 (Stories 5.1.1-5.1.4) and Phase 6 (Story 6.1.5), ADR-002 (trust and `acknowledge_trust`). Builds on `project_plans/ssh-remote-workspaces/design/ux.md`, which still governs direct remotes. Placeholders only: `<wrapper>`, `<workspace>`, `<user>`, `<jump-host>`, `example.com`.

Vocabulary reconciled with the plan: the user-facing kind **Command** maps to backend kind `stdio` (Path A, app pins the host key, fingerprint dialog) or `command` (Path B, no pinning, inline trust note), chosen by the Epic 0 spike gate, not by the user. The form is the same for both except three kind-aware details: the placeholder hint and argv example (Surface 2), the `--` validation rule (kind `command` requires a literal `--`; kind `stdio` has no such rule), and the trust surface (Surface 4). The placeholder set is `{name}` and `{target}`; the UI label for `target` is "Workspace". The ADR-002 `acknowledge_trust` field is sent by the primary save action itself, with the trust note adjacent (no checkbox gate; see Surface 4). It is a UX confirmation only and is never an authorization: the server fences command-bearing saves on an authenticated caller (ADR-002 item 6), and the form must handle that refusal (Surface 6). Command-bearing kinds (`stdio`, `command`, `sshconfig`) cannot be tested from a draft, so **Test and save** saves first and then tests the saved remote by name. A failed, cancelled or untrusted test therefore leaves the remote saved (user text: "Saved, not yet trusted" for kind `stdio` and aliases awaiting a host-key decision, "Saved, not yet verified" for kind `command`); nothing is rolled back.

Evidence labels: VERIFIED = file read (`web-app/src/components/settings/AddRemoteForm.tsx`, `HostKeyTrustDialog.tsx`, `proto/session/v1/remote.proto`, cited in R§1). INFERRED = design decision, not user-tested.

---

## 1. Surfaces

| # | Surface | Type | Stage | Treatment |
|---|---|---|---|---|
| 1 | Add remote dialog: kind selector | interactive | 1 | full |
| 2 | Command fields: argv editor, Workspace, Base path | interactive | 1 | full |
| 3 | Exact-command preview | interactive (read-only + Copy) | 1 | full |
| 4 | Trust surfaces: inline note, and fingerprint dialog for `stdio` | interactive | 1 | full |
| 5 | Test connection: progress and `ProbeReport` result | interactive | 1 | full |
| 6 | Save flow: Test and save / Save without testing | interactive | 1 | full |
| 7 | SSH config alias fields: combobox and Resolved summary | interactive | 2 | full |
| 8 | Final-hop host-key dialog (proxied alias) | interactive | 2 | full |
| 9 | Remotes list: kind badge, summary, Disabled state | interactive | 1-2 | full |
| 10 | Feature-flag-off behavior | state | 1-2 | condensed (inside 1, 9) |
| 11 | Structured log lines and metrics visible to the operator | non-interactive | 1 | condensed |
| 12 | How-to doc (`docs/how-to/add-a-command-remote.md`) | non-interactive | 1 | condensed |

---

## 2. Surface 1: Add remote dialog and kind selector

Name stays above the selector and is shared by all kinds. Default is Direct SSH, so the existing flow and `AddRemoteForm.test.tsx` are untouched (Story 5.1.1). The selector is a native `<fieldset>` + `<legend>` radio group (arrow keys, one tab stop; no custom `role="tab"`).

```
┌─ Add remote ───────────────────────────────────────────── [Close] ─┐
│  Name*   [ dev-workspace                                        ]  │
│                                                                    │
│  How does Stapler Squad reach this machine?                        │
│  (•) Direct SSH         Host, user and key managed here            │
│  ( ) Command            Your tool opens the connection             │
│                         (for example <wrapper> ssh <workspace>)    │
│  ( ) SSH config alias   Use a Host entry from ~/.ssh/config        │
│                                                                    │
│  ... fields for the selected kind (Surfaces 2, 7) ...              │
│                                                                    │
│  [ Cancel ]            [ Save without testing ]  [ Test and save ] │
└────────────────────────────────────────────────────────────────────┘
```

Interaction flow
1. Dialog opens with Direct SSH selected, focus on Name.
2. User selects Command: kind fields swap in; Name and Base path values are kept (WCAG 3.3.7).
3. Switching kind after editing kind-specific fields: inline confirm "Switching kind discards the fields you entered for <old kind>. Switch?" with **Switch** and **Keep editing**; Escape = Keep editing. Untouched fields switch with no prompt.
4. Close, Cancel and Escape dismiss the dialog. If any field is dirty, a confirm "Discard this remote?" with **Discard** / **Keep editing**. Dismissing before **Test and save** or **Save without testing** persists nothing (no identity is generated for non-direct kinds); once a save has happened the remote stays saved and Close does not delete it.

Flag behavior
- The flags are set in the config file only; the UI never toggles them (ADR-002 item 7), so the "enable flag in settings" exits below mean "edit the config file". `ssh_command_remotes` off: the Command radio is not rendered. `ssh_config_remotes` off: the alias radio is not rendered. With both off the legend and selector are hidden and the dialog is today's dialog byte-for-byte in behavior.

Errors and edge cases

| State | User sees | Exit |
|---|---|---|
| Flag list fails to load | Selector falls back to Direct SSH only; no error toast (non-blocking) | Reopen dialog |
| Duplicate name | Field error on Name (`aria-invalid`): "A remote named dev-workspace already exists." | Edit name |
| Empty Name | "Enter a name." | Edit name |
| Server rejects kind (flag turned off while dialog open) | Top `role="alert"`: "Command remotes were turned off. Choose another kind or cancel." | Pick Direct SSH, or Cancel |

---

## 3. Surface 2: Command fields

Fields: **Command** (argv editor), **Workspace**, **Base path**. No Host, User, Port, key, keypair hint or authorized_keys block (those stay gated to Direct SSH).

```
  Command*  (one argument per row; no shell is involved)
   1  [ <wrapper>      ]   [Remove argument 1]
   2  [ ssh            ]   [Remove argument 2]
   3  [ {target}       ]   [Remove argument 3]
   4  [ --             ]   [Remove argument 4]        (kind command)
   [ + Add argument ]   [ Paste a command line... ]
   Use {target} where the workspace goes. {name} inserts the remote's name.
   <kind-aware hint, below>
   Authentication is handled by your tool. Stapler Squad stores no key for this remote.

  Workspace*  [ <workspace>                    ]   (prefilled from Name; editable)
   Letters, digits and . _ @ : / -  Must start with a letter or digit.

  Base path*  [ /home/<user>/code             ]
   Directory on the remote where worktrees are created.
```

Kind-aware hint and example (selected by the backend kind, not by the user):

| Backend kind | Example argv | Hint line |
|---|---|---|
| `command` (Path B) | `<wrapper> ssh {target} --` | "End with `--`. Everything after it is the remote command, not an option for `<wrapper>`." |
| `stdio` (Path A) | `<wrapper> ssh --stdio {target}` | "Your tool must speak SSH over its standard input and output (for example `--stdio`). No `--` is needed." |

Interaction flow
1. Add argument appends a row and moves focus to its input. Remove deletes the row, moves focus to the previous row's input (or to Add argument if none remain), and announces "Removed argument 3. 3 arguments remain." in a polite status region.
2. **Paste a command line...** opens an inline textarea with **Split** and **Cancel**. Split tokenizes on whitespace, quote-aware, into rows; a status line states what happened: "Split into 4 arguments." Cancel or Escape closes it with no change. A pasted string containing an unterminated quote is rejected with "Unmatched quote. Fix the quote or add arguments one at a time." and nothing is changed.
3. Validation runs on blur and on submit. Each message is tied to its field via `aria-describedby` + `aria-invalid="true"`.
4. On submit with errors, focus moves to the first invalid field and an error summary lists all.

Validation messages

| Condition | Message | Blocking |
|---|---|---|
| Argument 1 empty | "Enter the program to run." | yes |
| Argument contains a space | "That looks like a whole command line. Split it into one argument per row?" + **Split** button (suggestion, not auto-rewrite) | yes |
| Unknown placeholder | "Unknown placeholder {foo}. Available: {name}, {target}." | yes |
| Kind `command`: no literal `--` argument | "Add `--` as the last argument so the remote command is not read as options for `<wrapper>`." | yes |
| Kind `stdio`: a `--` argument | Accepted, no message (the `--` rule belongs to kind `command` only) | n/a |
| Shell metacharacters (`\| & ; $( ) > <`, backtick) | "No shell runs this, so `\|` is passed literally." | no (info) |
| Workspace empty | "Enter the workspace name." | yes |
| Workspace invalid | Names the rule: "Must not start with `-`." / "Contains a space." / "Contains a control character." | yes |
| Base path empty / not absolute | "Enter an absolute path, for example /home/<user>/code." | yes |
| Env or other fields | Not offered; the form has no environment editor (provenance: argv is operator-typed in this form only, ADR-002) | n/a |

The backend remains authoritative: a backend validation error returns to the same field via the field-error mapping; if unmapped it shows in the top alert.

Exit path: every error above is fixed in place; Cancel/Close always available; no state requires a server round trip to leave.

---

## 4. Surface 3: Exact-command preview

Read-only block under the fields; the main trust affordance.

```
  What will run
  ┌────────────────────────────────────────────────────────────────┐
  │ [<wrapper>] [ssh] [<workspace>] [--]  <remote command>         │
  │ Runs on this computer as your user, with no shell. Arguments   │
  │ are passed exactly as shown.                                   │
  │ Example remote command:  git -C /home/<user>/code status -z    │
  │                                              [ Copy command ]  │
  └────────────────────────────────────────────────────────────────┘
```
Kind `command` shows the block above (the `[--]` and the example remote command follow the wrapper's arguments). Kind `stdio` shows `[<wrapper>] [ssh] [--stdio] [<workspace>]` followed by "then speaks SSH over its input and output" and no example remote command, because stapler-squad sends commands over the SSH session, not on this argv.

- Each argument in its own `<code>` with a 1px outline so an argument containing a space reads as one unit (not color alone).
- `<section aria-labelledby>`; not an `aria-live` region (changes per keystroke); updates on a 300 ms debounce.
- Placeholders are substituted using the Workspace field; if empty the literal `{target}` shows muted with "(enter a workspace)".
- Copy command copies a shell-quoted rendering for pasting into a terminal; success is announced "Command copied" via a polite status; if the clipboard API is unavailable, the text is pre-selected and the status says "Select and copy the command."
- Empty state (no arguments yet): "Add arguments above to preview the command."
- Invalid state (validation errors present): preview still renders what exists and shows "Fix the highlighted fields to see the final command." No dead end; it never blocks interaction.

---

## 5. Surface 4: Trust surfaces

Two variants, selected by backend kind (not by the user).

**4a. Kind `command` (no pinned host key): inline note**, in neutral info styling, directly under the preview. Info icon plus the word "Note" (not color-only; no warning triangle, no red, no modal, no tooltip). Owner picks the wording (open item, blocks Story 5.1.2); both candidates:

- Long: "Note. Your command (`<wrapper>`) opens and authenticates the connection. Stapler Squad does not check a host key for this remote; it relies on `<wrapper>` to reach the right machine. Only add commands you would run yourself in a terminal."
- Short: "Note. Trust is handled by `<wrapper>`, not by a pinned host key."

Rules: never "insecure", "unverified" or "warning". Clicking **Test and save** or **Save without testing** sends `acknowledge_trust=true` (UX confirmation only, ADR-002 item 6); the note sits immediately above the actions so the click is informed. No checkbox gate (nothing for the user to verify the way a fingerprint is verified). After save, the list detail panel repeats one sentence so the model stays discoverable (Surface 9).

**4b. Kind `stdio` (app pins the host key): fingerprint dialog**, the existing `HostKeyTrustDialog` reused unchanged in behavior: `role="dialog"`, `aria-modal`, focus on **Cancel**, Escape and backdrop = cancel (VERIFIED, R§1). It shows the host identity `[stdio.<remote name>.invalid]:22` and the SHA256 fingerprint, with **Trust** and **Cancel**.

Flow (4b)
1. Test returns `host_key_unknown` with fingerprint -> dialog opens, focus on Cancel.
2. **Trust** -> pins the key, closes the dialog, re-runs the test automatically, focus returns to the Test button, result announced.
3. **Cancel / Escape / backdrop** -> dialog closes, status "Saved, not yet trusted. Trust it from the list row or run `stapler-squad remote trust <name>`." The remote is already saved (save-first, Surface 5); the dialog stays in edit-saved-remote mode and focus returns to **Test**.

Errors (4b)

| State | User sees | Exit |
|---|---|---|
| Key changed since pinned (rebuilt workspace) | Alert-styled dialog: "The host key for <name> changed since you last trusted it." Shows old and new fingerprints, and: "This is expected if the workspace was rebuilt. Only continue if you know it was." Buttons **Replace trusted key** / **Cancel** (focus on Cancel) | Cancel leaves the old key pinned and the saved remote unchanged |
| Fingerprint cannot be computed | "Couldn't read the host key from `<wrapper>`. Open Details for its output." | Edit command, Test again, Cancel |
| Trust succeeds but re-test fails | Normal failure state from Surface 5 | See Surface 5 |

Accessibility: dialog uses `useDialogFocusTrap` (as today). The 4a note is a `<p>` associated to the preview via `aria-describedby` on the preview section.

---

## 6. Surface 5: Test connection, progress and result

`TestRemoteConnection` is one unary RPC that returns a complete `ProbeReport`; there is no streaming or polling. While it runs the UI shows one `role="status"` (polite) line with a spinner (static icon under `prefers-reduced-motion`) and an elapsed counter after 5 s, then renders the whole report at once. Each step in the final report has icon and text label ("Done", "Failed", "Skipped", "Warning").

```
  Testing...  (12 s)                                      [ Cancel test ]

  after the RPC returns:
   ✓ Done     Started <wrapper>          (/usr/local/bin/<wrapper>)
   ✓ Done     Ran a command on the remote
   ✓ Done     Output is clean
   ⚠ Warning  Approvals unavailable: socat was not found on the remote
```

Steps come from `ProbeReport` in plan order: `wrapper_found`, `command_ran`, `stdout_clean`, `exit_roundtrip`, `shell_tools` (`sh`, `base64`, `mktemp`; Path B), `base_path`, `tmux_git`, `approvals`. Kind `stdio` reports its own leading steps (SSH banner, authentication, host key, exec round trip) before the shared `base_path`, `tmux_git` and `approvals` steps (Story 4.1.1). Hard timeout 30 s per step and about 90 s for the whole probe (INFERRED; owner may tune). One terminal announcement per test ("Test passed" / "Test failed: <first failure>").

Interaction flow
1. Click **Test and save** -> the form first **saves** the remote (status "Saved, not yet verified"), then tests the saved remote by name. Inputs lock for the duration of the test only; **Cancel test** (replaces Cancel while running) is the only enabled action besides Close.
2. **Cancel test** aborts the in-flight RPC from the client (request context cancelled); the server cancels the probe's context, which kills the wrapper process group. Status "Test cancelled. The remote is saved but not yet verified." The remote is **not** removed. Fields unlock and focus goes to **Test and save**, which now re-tests the saved remote (the dialog is in edit-saved-remote mode, kind read-only).
3. Success -> dialog closes, list row shows Connected; announced "dev-workspace saved and connected." Focus moves to the new row.
4. Failure -> the remote stays saved; top `role="alert"` block with the row message below, a **Details** disclosure, fields unlocked, focus on the control named in the row (or on the alert heading when none). **Edit** and **Delete** remain available from the list.

**Details** (`<details>`): stderr tail (last 20 lines, capped 8 KiB) in `<pre tabindex="0" aria-label="Output from <wrapper>">` plus **Copy output**; resolved executable path; the PATH the service sees. Stdout is never displayed or logged. All remote text is rendered as text, never HTML.

Failure and warning rows

| State | Message | Action / focus |
|---|---|---|
| Wrapper not found | "Couldn't start `<wrapper>`: not found. Stapler Squad runs as a background service and may not see your terminal's PATH. Use the full path." Details show the service PATH | Focus argument 1; **Test again** |
| Wrapper is a self-updating launcher that blocked (timeout during first step) | "`<wrapper>` didn't respond. If it downloads updates on first run, point at its cached binary instead." | Edit argument 1; **Test again**; **Save without testing** |
| Signed out / auth expired | "`<wrapper>` reports you are signed out. Sign in in a terminal, then test again." Shown only when stderr matches a known phrase; otherwise the generic failed-step row with the stderr tail | **Test again** (focus returns to it) |
| Workspace stopped / not ready | "The workspace `<workspace>` isn't running. Start it, then test again." Info-styled, not a form error | **Test again**; **Save without testing** |
| Unknown workspace | "`<wrapper>` doesn't know `<workspace>`. Check the name." | Focus Workspace |
| Timeout | "No response after 30 s. The tunnel may still be starting." | **Test again**; **Save without testing** |
| Polluted stdout | "`<wrapper>` printed extra text on standard output. Stapler Squad needs clean output for git. First bytes (hex) are in Details." The remote is already saved (save-first) and shows "Saved, not yet verified" with the failure; **Save without testing** is hidden for this state because a saved remote would corrupt git output (owner may override) | Edit command, **Test again**; Delete |
| `shell_tools`: `sh` missing (Path B and the approval bridge) | "`sh` was not found on the remote." Blocking | Fix the remote; **Test again**; Delete |
| `shell_tools`: `base64` or `mktemp` missing | Warning: "`base64` was not found on the remote. Commands will run one `<wrapper>` process each (slower)." Only meaningful when the persistent-shell pool exists (Story 4.2.2); otherwise the step is not run for these two tools | **Save** proceeds |
| Exit-code round trip fails | "Command failures can't be told apart from success on this transport." Warning only if the spike chose Path B and in-band codes failed; otherwise blocking | **Test again**; Cancel |
| No tty | Success with warning: "Commands work, but an interactive terminal could not be opened. Sessions will start without a terminal." | **Save** proceeds |
| Base path missing | "`<base path>` doesn't exist on the remote." | Focus Base path |
| git or tmux missing | Names the missing binary: "git is not installed on the remote." | Install, **Test again**; Cancel |
| `approvals` step warn | Success with warning: "Approvals unavailable: `socat` was not found on the remote. Sessions will run, but agent approvals won't reach this app." | **Save** proceeds |
| Flag off at connect | Row-level: "Command remotes are turned off (`ssh_command_remotes`)." | Cancel; enable the flag in the config file |
| Server error (RPC failure) | "Couldn't reach Stapler Squad. Your entries are kept." | **Test again** |

Command-bearing kinds cannot be tested from a draft (ADR-002 item 5), so **Test and save** persists the remote first (status "Saved, not yet verified") and then tests the saved remote by name; a failed or cancelled test leaves the remote saved with its failure shown and **Edit**/**Delete** offered. For kind `stdio` the fingerprint dialog (Surface 4b) appears after that save, and Trust commits against the saved remote; until then the row reads "Saved, not yet trusted" and the prober does not start the wrapper (Story 4.1.1). Each test spawns the stored command, so repeated clicks are rate limited per remote (ADR-002 item 8); a cooldown shows "Wait a few seconds before testing again."

Cause to implementation map (every Surface 5 row has a producing step; the plan task is where the cause is detected):

| UX row | `ProbeStep` | Detected in |
|---|---|---|
| Wrapper not found, launcher blocked, timeout | `wrapper_found` / `command_ran` | Task 4.2.4a (Path B), Task 4.1.1b (Path A) |
| Signed out, workspace stopped, unknown workspace | `command_ran` (stderr phrase match) | Task 4.2.4a, Task 4.1.1b |
| Polluted stdout | `stdout_clean` | Task 4.2.4a |
| Exit-code round trip | `exit_roundtrip` | Task 4.2.4a, Task 4.1.1b (real status) |
| No tty | `command_ran` warn | Task 4.2.4a |
| `sh`/`base64`/`mktemp` missing | `shell_tools` | Task 4.0.2a |
| Base path missing, git or tmux missing | `base_path`, `tmux_git` | Task 4.0.2a |
| Approvals warn | `approvals` | Task 4.0.2a, Task 4.2.5b |
| Flag off, server error, cooldown | not a probe step | Tasks 1.2.1a, 3.1.1c |
| Needs trust (list row) | not a probe step | Task 4.0.4a |

---

## 7. Surface 6: Save flow

```
  [ Cancel ]     [ Save without testing ]     [ Test and save ]
```

- **Test and save** is primary (parity with today). **Save without testing** is secondary, enabled once the form is valid (subject to Surface 5 exceptions). Both send `acknowledge_trust=true` for command-bearing kinds. Approval of this button is an open owner item (plan, "Save without testing"); if declined, the button is removed and failed tests offer only **Test again** and Cancel.
- Saved-without-testing remote appears with status "Not yet verified" until the first health probe.
- Fields stay editable after a failed test (no identity to protect).
- Server refusal modes: `acknowledge_trust` rejected -> alert "Couldn't save: confirmation missing. Try again." (programming error path; Retry resends). Unauthenticated-caller refusal (decided, ADR-002 item 6; applies regardless of `require_local_auth`): "Saving a command remote needs a signed-in session. Sign in, then save again." with link to the sign-in route and the form state preserved. When no authentication is configured on this install at all, the message instead reads "Command remotes can only be added by editing config.json on this machine, or after you turn on local sign-in (require_local_auth). For a Command remote that pins a host key, then run `stapler-squad remote trust <name>` in a terminal." and the Command radio is shown disabled with that reason. The form decides which message to show from the existing `GET /auth/status` response (`auth_enabled`, `authenticated`; VERIFIED in `docs/how-to/sign-in-through-a-trusted-proxy.md`, "`/auth/status` reference"), read when the dialog opens; no new proto field is needed for this. The server fence remains authoritative. Signed in with the local API token or a session is the whole requirement; a session that holds the token passes the check (accepted residual, ADR-002 item 6).

| State | User sees | Exit |
|---|---|---|
| Save succeeds | Dialog closes, row focused, "dev-workspace saved." | n/a |
| Save RPC fails | Alert "Couldn't save the remote. Your entries are kept." + **Retry** | Retry or Cancel |
| Double click on a save button | Buttons disable while in flight; one request | n/a |

---

## 8. Surface 7: SSH config alias fields (stage 2)

Fields: **Alias** (combobox) and **Base path**. User, port, identity and any proxy come from `~/.ssh/config`. Aliases are selected explicitly: a free-typed value never spawns `ssh -G`; only an alias chosen from the parsed list (click, or Enter on the highlighted list item) is resolved. Enter with no highlighted item does nothing (Story 6.1.4).

```
  Alias*      [ dev-box                       v ]   ARIA 1.2 combobox
              ┌ dev-box ┐  ci-box
  Base path*  [ /home/<user>/code             ]

  Resolved from ~/.ssh/config
   Host name     dev.example.com        Port      2222
   User          <user>                 Identity  ~/.ssh/id_ed25519 (not copied; Stapler Squad stores no key)
   Reached via   <jump-host> (ProxyJump)        or: "a ProxyCommand run by ssh"
   ⚠ Warning: Not supported, ignored: CertificateFile
   ⚠ Warning: StrictHostKeyChecking no is not honored. The host key is still checked.
```

Alias remotes never show the Surface 3 argv preview or the Surface 4a trust note, for `ProxyJump` and `ProxyCommand` alike. The final hop is always reached with `ssh -W` and its host key is pinned by stapler-squad, so the Surface 8 dialog applies in every case (ProxyCommand text is not displayed; "Reached via a ProxyCommand run by ssh" is the only mention).

Interaction flow
1. User types; the listbox filters; result count is announced politely ("2 aliases"). Arrow keys move `aria-activedescendant`; Enter selects only a highlighted list item (typed text that matches no item cannot be selected); Escape closes the list and keeps typed text.
2. On selection, Resolved shows a loading line "Resolving..." (`role="status"`), then the summary.
3. **Test and save** / **Save without testing** as in Surface 6; Surface 5 `ProbeReport` rows apply, with the additional warn step rows above.

Errors and edge states

| State | User sees | Exit |
|---|---|---|
| `~/.ssh/config` missing or has no `Host` entries | List empty: "No Host entries found in ~/.ssh/config. Add one, or use Direct SSH." | Switch kind; Cancel |
| Alias unknown to ssh | "ssh doesn't know the alias dev-box." | Edit alias |
| `ssh` not on the service PATH | "Couldn't run `ssh` (not found). Stapler Squad runs as a background service and may not see your terminal's PATH." | Switch kind; Cancel |
| `ssh -G` timed out (5 s) | "Reading ~/.ssh/config timed out. Try again." | **Resolve again**; Cancel |
| `Match exec` anywhere in the config (found by a pre-scan before any `ssh -G` spawn) | Blocking error naming the directive: "Can't use this alias: your ssh config uses `Match exec`, which Stapler Squad does not run." | Pick another kind; remove or narrow the `Match exec` |
| `CanonicalizeHostname` effective for the alias | Blocking error: "Can't use this alias: it uses `CanonicalizeHostname`, which Stapler Squad does not support." | Pick another alias; switch kind |
| Other unsupported directive (for example `CertificateFile`, `ForwardAgent`) | Warning (above); save allowed | Continue |
| `Include` file unreadable | "An Include in ~/.ssh/config couldn't be read: <path>. The alias may resolve differently." (warning) | Continue or fix file and **Resolve again** |
| Flag `ssh_config_remotes` off | Radio absent (Surface 1); saved alias remotes show Disabled (Surface 9) | n/a |

---

## 9. Surface 8: Final-hop host-key dialog (proxied alias, stage 2)

Same dialog and focus rules as 4b, with one added line when a proxy is involved (`ProxyJump` or `ProxyCommand`; the final hop is reached with `ssh -W`, ADR-005 item 4):

```
  Trust this host key?
  Host:         dev.example.com:2222
  Reached through <jump-host> (or "a ProxyCommand"). This fingerprint is for dev.example.com, not the proxy.
  SHA256:       <fingerprint>
  [ Cancel ]  [ Trust ]
```

- A jump-host key change never prompts (it is not pinned); only the final hop does (Story 6.1.3).
- Errors: key mismatch on the final hop uses the 4b "changed" variant; Cancel/Escape leaves the remote saved with "Saved, not yet trusted." (save-first, Surface 5).
- Exit: Cancel or Escape, always; form remains editable.

---

## 10. Surface 9: Remotes list

Each row shows kind as plain text next to status: "direct", "command", "ssh config". Command rows add a summary line showing what runs, e.g. `<wrapper> ssh <workspace> --`. Row status keeps `role="status" aria-live="polite"` (VERIFIED, R§1).

```
  dev-workspace   command   ● Connected          [Test] [Edit] [Delete]
    <wrapper> ssh <workspace> --          Base path /home/<user>/code
  box-2           ssh config  ○ Not yet verified  [Test] [Edit] [Delete]
  old-ws          command   ⊘ Disabled           [Edit] [Delete]
    Command remotes are turned off (ssh_command_remotes).
  dev-2           command   ◌ Needs trust         [Trust] [Edit] [Delete]
    <wrapper> ssh --stdio <workspace>     Not trusted yet. Run `stapler-squad remote trust dev-2`.
  box-3           command   ● Connected           [Test]
    Command hidden. Sign in to view it.   (with auth_enabled=false: "Command hidden. Turn on authentication (require_local_auth) or use the :8444 listener to view it.")
```

Detail panel (expand row) repeats one sentence: for `command`, the 4a short note; for `stdio`/`ssh config`, the pinned fingerprint and identity (final hop named). Statuses use icon plus text. Alias remotes show the final hop (`host:port`) and, when proxied, "Reached through <proxy>".

Flows and exits
- **Test** re-runs the probe with Surface 5 progress inline in the row; failures show the same messages; **Dismiss** clears.
- **Edit** opens the dialog prefilled; kind is read-only after creation (changing kind means delete and add, stated in help text: "To change how this remote connects, delete it and add it again."), which avoids swapping trust models silently.
- **Delete** asks "Delete dev-workspace? Running sessions on it will lose their remote." with **Delete** / **Cancel** (focus on Cancel).

Edge states

| State | User sees | Exit |
|---|---|---|
| Flag off, saved command remote | "Disabled" (text) + reason in the row; config retained, never removed | Edit, Delete, or enable the flag in the config file |
| Unauthenticated viewer of a command remote | Row shows kind and name; the command is replaced by "Command hidden. Sign in to view it." when `GET /auth/status` reports `auth_enabled=true`, or by "Command hidden. Turn on authentication (`require_local_auth`) or use the `:8444` listener to view it." when it is false (server redacts argv for unauthenticated callers, ADR-002 item 8) | Sign in, or turn on authentication |
| Needs trust (kind `stdio`, no known-hosts entry; the prober does not start the wrapper) | Status "Needs trust" (icon plus text) and "Saved, not yet trusted". **Trust** (authenticated callers; opens the Surface 4b dialog by saved name) or, without a signed-in session, the line "Run `stapler-squad remote trust <name>` in a terminal." | Trust, CLI, Edit, Delete |
| Redacted command (unauthenticated viewer) | Summary line replaced by "Command hidden. Sign in to view it." (text branches on `auth_enabled` as in the row above); **Edit** and **Test** are hidden (they need the fence), **Delete** stays | Sign in |
| Kind change attempted (UI or API) | Kind is read-only in Edit; the server also rejects an `UpdateRemote` that changes kind with `InvalidArgument` ("kind cannot be changed; delete the remote and add it again") | Delete and add |
| Probe failing | "Disconnected: <short cause>" + **Details** (stderr tail) | Test, Edit, Delete |
| Empty list | "No remotes yet." + **Add remote** | Add |
| List fetch fails | Alert "Couldn't load remotes." + **Retry** | Retry |
| Delete fails | Alert "Couldn't delete dev-workspace." + **Retry** | Retry, Cancel |

---

## 11. Non-interactive surfaces (condensed)

**Logs and metrics (operator-visible)**
```
level=INFO msg="remote connected" remote=dev-workspace kind=command
level=WARN msg="remote probe failed" remote=dev-workspace kind=command step=stdout_clean
level=WARN msg="command remote configured" remote=dev-workspace binary=/usr/local/bin/<wrapper>
```
- Lines carry remote name and kind; never stdout, argv values or environment.
- Probe failure logs the `ProbeStep` enum, matching the UI step name.
- Startup WARN lists command remotes (name plus resolved path) so the trust surface is auditable.
- Counters `cmdtransport.process_starts{kind,remote,result}` and limiter gauge exist; no new alerts.

**How-to doc** (`docs/how-to/add-a-command-remote.md`): steps use `<wrapper>` and `<workspace>` placeholders only; cover cached-binary path vs self-updating launcher, `--` placement (kind `command` only; a `stdio` argv has none), `-t` only for PTY, the UI prerequisite (`require_local_auth` on or the `:8444` listener, else edit `config.json` and run `stapler-squad remote trust <name>`), the trust model in the chosen wording, autostart guidance (default: put the wrapper's no-autostart flag in the command so a probe never wakes a stopped workspace; wake-on-connect is documented as an opt-in with a longer first-connect timeout), and what each Test step means. Every Surface 5 message appears in a "Troubleshooting" table with its fix. Acceptance: a new user following only the page adds a remote without hand-entering host, user, key or fingerprint.

---

## 12. UX acceptance criteria

Task completion
1. UX-01: With the flag on and an authenticated session, a user can add a Command remote (name, 4 arguments via Paste, workspace, base path, Test and save) in at most 9 interactions (select kind, paste open, paste, Split, workspace, base path, Test and save, plus Name) with no host, user, key or fingerprint entry.
2. UX-02: Adding a remote needs one field set and one "Test and save" click (the remote is saved first, then tested); a passing test closes the dialog with no further prompt for kind `command` (Path B) and exactly one Trust click for `stdio`; a failed, cancelled or untrusted test leaves the remote saved with "Saved, not yet verified" or "Saved, not yet trusted".
3. UX-03: Direct SSH is selected by default and its flow, fields and the existing `AddRemoteForm.test.tsx` pass with no edits.
4. UX-04: With `ssh_command_remotes` off, no Command radio renders; with both flags off the dialog shows no kind selector.

Argv editor and validation
5. UX-05: Pasting `<wrapper> ssh {target} --` (kind `command`) or `<wrapper> ssh --stdio {target}` (kind `stdio`) and clicking Split yields four rows and a preview showing four delimited arguments, with "Split into 4 arguments." announced.
6. UX-06: An argument containing a space shows the message "That looks like a whole command line. Split it into one argument per row?" and a **Split** button; the field has `aria-invalid="true"`.
7. UX-07: An unknown placeholder shows "Unknown placeholder {foo}. Available: {name}, {target}." and blocks save.
8. UX-08: A workspace beginning with `-` is rejected with a message naming the leading-dash rule before any request is sent.
9. UX-09: Shell metacharacters show the non-blocking note "No shell runs this, so `|` is passed literally."
10. UX-10: Add argument moves focus to the new row; Remove moves focus to the previous row (or Add) and announces the remaining count.

Preview and trust
11. UX-11: The preview shows each argument in its own outlined unit, states "no shell", and offers Copy command whose result is announced.
12. UX-12: For kind `command`, the trust note shows inline with an info icon and the word "Note", in neutral styling, with no modal, no checkbox and no tooltip; its wording matches the owner-chosen variant.
13. UX-13: For kind `stdio`, the fingerprint dialog appears on first connect with focus on Cancel; Escape and backdrop cancel; Trust re-runs the test.
14. UX-14: A changed host key shows both fingerprints and the sentence "This is expected if the workspace was rebuilt. Only continue if you know it was."; default focus is Cancel.
15. UX-15: Saved command remotes show a neutral text badge "command" in the list and a one-sentence trust note in the detail panel.

Test and save
16. UX-16: While a test runs the UI shows one spinner status line (static under `prefers-reduced-motion`) with an elapsed counter after 5 s; when the RPC returns it renders every `ProbeReport` step with icon plus text and announces one terminal result in `role="status"`. There is no per-step live progress.
17. UX-17: **Cancel test** aborts the RPC (the server kills the wrapper process group), unlocks the fields and leaves the already-saved remote in place as "Saved, not yet verified".
18. UX-18: Wrapper-not-found shows "Couldn't start `<wrapper>`: not found." and the PATH the service sees in Details, and moves focus to argument 1.
19. UX-19: Workspace-stopped shows "The workspace `<workspace>` isn't running. Start it, then test again." and offers both Test again and Save without testing.
20. UX-20: Polluted stdout names the problem, shows the first bytes as hex in Details, and does not display stdout content as text.
21. UX-21: Stdout is never rendered or logged in any state; stderr tail is capped at 20 lines and rendered as text.
22. UX-22: A failed or cancelled test for a command-bearing kind leaves the remote saved (save-first); nothing is deleted, and **Edit** and **Delete** are offered.
23. UX-23: Save without testing saves a remote as "Not yet verified"; the status updates after the first health probe (if the owner approves the button).
24. UX-24: Exit-code, tty and approvals findings render as warnings (icon plus text) that still permit saving, except where stated as blocking.

Stage 2
25. UX-25: Typing `de` with aliases `dev-box` and `ci-box` offers `dev-box`; the combobox follows ARIA 1.2 and announces the result count.
26. UX-26: Selecting an alias shows a Resolved block with host, port, user, identity, "Reached via" and unsupported-directive warnings; a free-typed unselected alias spawns no `ssh -G`.
27. UX-27: A proxied alias (`ProxyJump` or `ProxyCommand`) dialog names the final `host:port` and the line "Reached through <proxy>. This fingerprint is for ..., not the proxy."
28. UX-28: An alias never shows an argv preview or the "trust is the command's" note, for `ProxyCommand` and `ProxyJump` alike (the final hop is pinned); an alias that needs `Match exec` or `CanonicalizeHostname` shows a blocking error naming the directive.
29. UX-29: No keypair hint and no authorized_keys block appears for kinds `command`, `stdio` or `ssh config`.

List
30. UX-30: Each row shows its kind as text; command rows show the command summary; Disabled rows show the reason and keep their config.
31. UX-31: Kind is read-only in Edit with the stated delete-and-re-add guidance.

No dead ends
32. UX-32: Every error state in Surfaces 1-9 offers at least one named exit action (retry, edit, switch kind, cancel or dismiss); Escape and Cancel work in every state including during a running test.
33. UX-33: Closing a dirty dialog asks for confirmation and never persists partial state.

Accessibility
34. UX-34: The whole flow, including the argv editor, preview Copy, combobox and both dialogs, is operable with keyboard only, with a visible focus indicator that is not hidden under any sticky bar (WCAG 2.2 2.4.11).
35. UX-35: Every input has a visible label; required fields have `aria-required`; errors set `aria-invalid` and `aria-describedby`; Remove buttons are named "Remove argument N".
36. UX-36: Status is never conveyed by color alone (icon plus text for steps, trust note, warnings).
37. UX-37: Text contrast is at least 4.5:1 and interactive target size at least 24x24 CSS px (44 px in the mobile panel), verified by Axe with no AA violations in the e2e spec (Story 5.1.4).
38. UX-38: The stderr `<pre>` is keyboard scrollable (`tabindex="0"`, `aria-label="Output from <wrapper>"`); progress spinners honor `prefers-reduced-motion`.
39. UX-39: At 320 px width the dialog reflows without horizontal page scroll; the preview scrolls inside its own bordered region.

Privacy and wording
40. UX-40: No company hostname or workspace name appears in any UI string, example, test fixture or doc for this feature; examples use `<wrapper>`, `<workspace>`, `example.com`.

Remote list additions
41. UX-41: A `stdio` remote with no known-hosts entry shows "Needs trust" (icon plus text), the CLI line or a **Trust** button, and the prober starts no wrapper for it.
42. UX-42: An unauthenticated viewer sees "Command hidden. Sign in to view it." (or the turn-on-authentication text when `auth_enabled=false`) in place of the command, with **Edit** and **Test** hidden.

Total: 42 criteria.

---

## 13. Open items needing owner decision (carried from plan, each has a default)

1. Trust wording, long or short (blocks Story 5.1.2). Default: long in the form, short in the list.
2. "Save without testing" exists (blocks Task 5.1.3a). Default: yes.
3. RESOLVED (not an owner question any more): command-bearing and alias `CreateRemote`/`UpdateRemote`, Test and Trust on them, and `ListRemotes` argv are fenced on an authenticated caller regardless of `require_local_auth`; the flags are config-file only (ADR-002 items 6-8). The owner chose "token or session, state limits": both satisfy the check, a token-holding agent session is an accepted residual, and the UI path needs `require_local_auth` on or the `:8444` listener. A hand-edited `stdio` remote is trusted with `stapler-squad remote trust <name>` (Story 4.0.4); until then the list row shows "Needs trust" and the prober does not start the wrapper.
4. Whether Workspace is prefilled from Name. Default: yes, editable.
5. Per-step 30 s timeout and whether polluted-stdout may be saved anyway. Default: 30 s; not saveable.

## 14. Flows without an exit path

None. Every flow (kind switch, paste split, test, trust dialogs, alias resolve, save, list actions) has Cancel, Escape, Dismiss or a named recovery action; running tests are cancellable.
