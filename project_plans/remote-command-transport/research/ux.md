# Research: UX — command-transport and SSH-config-alias remotes

Scope: how the Settings → Remotes "Add remote" dialog should change for (stage 1) a
command-transport remote and (stage 2) an SSH-config alias remote. Builds on
`project_plans/ssh-remote-workspaces/research/ux.md` and `design/ux.md` (Surfaces 1-3, 7-9),
which still govern direct remotes.

Evidence labels: **VERIFIED** = file read this session (path cited). **RECALLED** = comparable-product
behavior from prior knowledge, not re-fetched this session; confirm before quoting externally.
**INFERRED** = reasoning, not tested. Placeholders only: `<workspace>`, `<wrapper>`, `example.com`.

---

## 1. What exists today (VERIFIED)

- `web-app/src/components/settings/AddRemoteForm.tsx` (340 lines): text fields Name, Host, User,
  Port, Base path (lines 202-288); no kind concept. Submit is "Test connection"
  (`handleTestConnection`, l.102): it generates a keychain identity first (l.110-113), calls
  `testRemoteConnectionDraft`, and on success **persists the remote as a side effect**
  (`persistRemote`, l.119). `host_key_unknown` opens `HostKeyTrustDialog`. After an identity
  exists, every field locks (`fieldsLocked`, l.82). Errors render in one `role="alert"` block at
  the top of the form (l.195-199). The authorized_keys block (l.297-315) and keypair hint
  (l.290-295) are direct-remote only.
- `HostKeyTrustDialog.tsx`: modal, `role="dialog"` + `aria-modal`, focus lands on Cancel, Escape and
  backdrop = cancel (l.37-52).
- `proto/session/v1/remote.proto`: `RemoteConfigProto{name,host,user,port,base_path,has_identity}`
  (l.77-88); `TestRemoteConnectionResponse{success, host_key_unknown, fingerprint, error_message}`
  (l.126-144). Test output today is one string; there is no per-step or stderr field.
- `web-app/src/app/settings/remotes/page.tsx` row status uses `role="status" aria-live="polite"`
  (~l.170).

Implications: the form's "test = save" coupling, the identity lock, and the keypair copy all assume
a direct remote. A command remote has no key, no fingerprint and nothing to lock, so those paths
must be gated by kind, not reused.

---

## 2. Comparable patterns

| Product | Model | Lesson for us |
|---|---|---|
| VS Code Remote-SSH (RECALLED) | Resolves hosts from `~/.ssh/config`; `remote.SSH.path` lets the user point at a different ssh binary/wrapper; failures show a toast with a "Show log" link to the full ssh output channel | Config-by-reference beats re-entering fields; always offer the raw tool output behind a "show details" |
| Coder (RECALLED) | `coder config-ssh` writes `Host` blocks whose `ProxyCommand` is the wrapper (`<wrapper> ssh --stdio <workspace>`); workspace status (started/stopped/connecting) is first-class | The wrapper-as-ProxyCommand shape is exactly why stage 2 alias support also unlocks wrapper users; "workspace stopped" is a normal state, not an error |
| Teleport (RECALLED) | `tsh config` emits ssh_config using `ProxyCommand`; auth is a short-lived cert, so "session expired, run login" is the common failure | Auth-expiry is the dominant steady-state failure for wrapper tools; the message must name the fix command the user already knows |
| `gh codespace ssh` (RECALLED) | `gh cs ssh --config` prints an ssh_config stanza; plain `gh cs ssh -- <cmd>` runs a command through the tunnel; a stopped codespace is started on connect | Same: stopped is expected; connecting may be slow, so show progress, not a frozen spinner |
| Emdash / cmux (from prior research doc, VERIFIED) | Saved connection profile referenced by name; cmux shows a **command preview** before connecting | Adopt the preview: for a feature whose whole point is "run this command", showing it is the trust affordance |

Common thread: all four hide the tunnel behind a command the user already types. None asks the user
to reason about host keys for that path, because the tool's own auth (OAuth, short-lived cert)
carries trust. Our UI should say that once, plainly, and not imitate a TOFU ceremony that does not
apply.

---

## 3. Mental model and jobs-to-be-done

Users do not think "transport kind". They think: **"how do I reach that machine today?"** Frame the
selector as that question, with the answer they already type:

1. "I `ssh` to a hostname with a key" -> Direct SSH (today's behavior, unchanged).
2. "I run a tool (`<wrapper> ssh <workspace> --`)" -> Command.
3. "I have a `Host` entry in `~/.ssh/config`" -> SSH config alias (stage 2).

Jobs:
- **Functional**: dispatch sessions onto a machine reachable only through a wrapper, without a
  hand-entered host, key or fingerprint (requirements.md success metric 1).
- **Functional**: reuse the connection I already have (ssh_config, wrapper) instead of re-declaring
  it in a second place that can drift.
- **Emotional**: confidence about *what will run on my behalf and where*. For command remotes the
  exact argv is the answer; hence the preview.
- **Recovery job**: when the workspace is stopped or login expired, know the one thing to do and
  be able to save the remote anyway (no dead end; consistent with design/ux.md "No dead ends").

---

## 4. Proposed changes to the dialog

### 4.1 Kind selector (new, top of form)

A native radio group in a `<fieldset><legend>How does Stapler Squad reach this machine?</legend>`.
Native radios give arrow-key navigation and one tab stop for free (WCAG 2.1.1, 4.1.2); do not build a
custom segmented control with `role="tab"`. Each radio has a one-line description linked with
`aria-describedby`. Default = Direct SSH, so the existing flow and tests are untouched. When the
`ssh_command_remotes` flag is off, the Command option is not rendered (and stage-2 alias is gated
by its own flag); an already-saved command remote shows as disabled in the list (see 4.8).

```
┌─ Add remote ──────────────────────────────────────────────────────┐
│  Name*   [ dev-workspace                                       ]  │
│                                                                    │
│  How does Stapler Squad reach this machine?                        │
│  (•) Direct SSH         Host, user and key managed here            │
│  ( ) Command            Your tool opens the connection             │
│                         (for example <wrapper> ssh <workspace> --) │
│  ( ) SSH config alias   Use a Host entry from ~/.ssh/config        │
│                                                                    │
│  ... fields for the selected kind ...                              │
```

Name stays above the selector (shared by all kinds); switching kind preserves Name and Base path
(WCAG 3.3.7 redundant entry) and discards kind-specific fields only after a confirm if they were
edited.

### 4.2 Command kind: fields

Fields: **Command**, **Workspace** (the placeholder value), **Base path***. No Host, User, Port,
key, authorized_keys block.

Command is an **argument-list editor, not a single text box**: the data model is argv, and a
free-text box invites shell-quoting mistakes and implies a shell exists. One row per argument, plus
"Paste a command line" which splits on whitespace (quote-aware) into rows and shows what it did.

```
  Command*  (one argument per row; no shell is involved)
   1  [ <wrapper>      ]   [Remove arg 1]
   2  [ ssh            ]   [Remove arg 2]
   3  [ {workspace}    ]   [Remove arg 3]
   4  [ --             ]   [Remove arg 4]
   [ + Add argument ]   [ Paste a command line... ]
   Use {workspace} where the workspace name goes.

  Workspace*  [ <workspace>                    ]
   Letters, digits, dot, underscore, hyphen. Must not start with "-".

  Base path*  [ /home/<user>/code             ]
   Directory on the remote where worktrees are created.
```

Placeholder help (INFERRED grammar, to reconcile with the design phase's final token set): only
`{workspace}` in stage 1; unknown `{tokens}` are rejected inline ("Unknown placeholder {foo}.
Available: {workspace}") rather than passed through. Validation messages, each tied to its field
with `aria-describedby` + `aria-invalid="true"` (WCAG 3.3.1, 3.3.3):
- argument 1 empty: "Enter the program to run."
- argument 1 contains a space: "That looks like a whole command line. Split it into one argument
  per row?" with an inline **Split** button (a suggestion, not an auto-rewrite).
- shell metacharacters (`| & ; $( ) > <` or backtick) in any argument: informational, not blocking:
  "No shell runs this, so `|` is passed literally." (prevents the common mistake of pasting a
  pipeline).
- workspace invalid: names the offending rule (leading `-`, whitespace, control character). This
  mirrors the backend placeholder-injection check; the backend remains authoritative.

Key-handling contrast to say once in the help text: "Authentication is handled by your tool.
Stapler Squad stores no key for this remote."

### 4.3 Exact-command preview (new)

A read-only block under the fields showing precisely what Stapler Squad will exec, rendered as
argv (each argument delimited), then an example of a real remote call. It is the main trust
affordance; keep it factual.

```
  What will run
  ┌────────────────────────────────────────────────────────────────┐
  │ <wrapper>  ssh  <workspace>  --  <remote command>              │
  │ Run on this computer as your user, with no shell. Arguments    │
  │ are passed exactly as shown.                                   │
  │ Example remote command:  git -C /home/<user>/code status -z    │
  └────────────────────────────────────────────────────────────────┘
```

Implementation notes (INFERRED): `<section aria-labelledby>` with `<code>` per argument separated
by visible thin boundaries (a 1px outline, not color alone) so an argument containing a space is
visibly one unit. Not an `aria-live` region (it changes on every keystroke; announcing would be
noise). Update on a 300 ms debounce. Text selectable and has a Copy button so the user can paste it
into a terminal and verify - the cheapest form of "Run it, don't read it". Preview shows the
placeholder already substituted using the Workspace field; if that field is empty it shows the
literal `{workspace}` in a muted style with the text "(enter a workspace)".

### 4.4 Trust-model messaging

Goal: say "no host-key pinning here; trust is your tool's" without alarm. Principles: state it as a
property of this kind, in the place the user is looking (next to the preview), in neutral info
styling (no warning triangle, no red, no modal, no checkbox gate - there is nothing for the user to
verify the way a fingerprint is verified), and name the consequence in one sentence.

Proposed copy (owner decides final wording; requirements.md lists this as a blocker):

> **How this connection is secured.** Your command (`<wrapper>`) opens and authenticates the
> connection. Stapler Squad does not check a host key for this remote; it relies on `<wrapper>`
> to reach the right machine. Only add commands you would run yourself in a terminal.

Alternative shorter variant for the form, with the long form in the docs page:

> Trust is handled by `<wrapper>`, not by a pinned host key.

Rules: never "insecure", "unverified" or "warning". Use the info icon + the word "Note" so it is
not color-only (WCAG 1.4.1). Put it in a `<p>` associated to the preview, not a tooltip (tooltips
fail keyboard/touch and WCAG 1.4.13 dismissibility concerns). Once saved, the Remotes list row
carries a small neutral text badge "command" (not an alarm badge) and its detail panel repeats the
one-sentence form so the trust model is discoverable later, not only at creation.

### 4.5 Test connection: result states

Test for command kind must not persist as a side effect on failure, and should show *which step*
failed, because "something went wrong" is what makes wrapper debugging miserable. Current response
has only `error_message` (VERIFIED, remote.proto l.143); this research recommends adding a
structured result (step enum + stderr tail + resolved executable path) - flagged for the
design/implementation phase, not assumed to exist.

Progress (a `role="status"` region, polite; one sentence per step, replaced not appended):

```
  Testing...
   ✓ Started <wrapper>            (/usr/local/bin/<wrapper>)
   ✓ Reached the remote shell
   … Checking base path, git and tmux
```

Each step has an icon **and** text label (✓ / ✗ / … with "Done", "Failed", "Running" in text or
`aria-label`). Bounded timeout (design/ux.md Surface 2 precedent); show elapsed seconds after 5 s so
a slow tunnel start reads as "working", not hung.

Failure and edge states. Every one is shown in the existing top `role="alert"` block (VERIFIED
pattern, AddRemoteForm l.195) plus a collapsible **Details** with the stderr tail (capped, e.g.
last 20 lines, in a `<pre tabindex="0">` with an accessible name so keyboard users can scroll it;
Copy button). **Never display stdout** (requirements: logs never include stdout; stdout may carry
data). Remote/stderr text is untrusted: render as text, never HTML.

| State | Detection (INFERRED unless noted) | Message and action |
|---|---|---|
| Wrapper not found | exec fails with not-found/permission before any remote output | "Couldn't start `<wrapper>`: not found. Stapler Squad runs as a background service and may not have your terminal's PATH. Use the full path (for example `/usr/local/bin/<wrapper>`)." Show the PATH the service sees in Details. Action: edit argument 1 (focus moved there). |
| Auth expired / not logged in | non-zero exit; stderr matches known wrapper phrases (heuristic, wrapper-specific, so best-effort) | "`<wrapper>` reports you are signed out. Sign in in a terminal, then test again." Never claim certainty: when stderr does not match, fall through to the generic row and just show the tail. Provide a **Test again** button (focus returns to it). |
| Workspace stopped / not ready | non-zero exit; stderr/exit code from the wrapper | "The workspace `<workspace>` isn't running. Start it, then test again." Offer **Save without testing** (see 4.6). Not styled as an error of the form. |
| Unknown workspace | wrapper exit + stderr | "`<wrapper>` doesn't know `<workspace>`. Check the name." focus -> Workspace field. |
| Slow / timeout | process outlives the bound | "No response after 30 s. The tunnel may still be starting." with **Test again** and **Save without testing**. |
| Polluted stdout (banner/MOTD) | a probe prints a sentinel; response differs | "`<wrapper>` printed extra text on standard output. Stapler Squad needs clean output for git. Details show the first lines." Blocks save unless the owner decides otherwise (this breaks `-z` parsing, requirements.md rabbit hole). |
| No tty / feature gap | PTY probe fails while exec probe works | Success with a caveat line: "Commands work, but an interactive terminal could not be opened. Sessions will start without a tty." Treat as a warning state with icon+text, not a failure, only if the design phase decides sessions can degrade. |
| Base path missing | probe result | "`<base path>` doesn't exist on the remote." focus -> Base path. |
| git/tmux missing | probe result | Name the missing binary. |
| Flag off at connect time | backend refuses | Row-level: "Command remotes are turned off (`ssh_command_remotes`)." (requirements.md Risk Control). |
| Success | all probes pass | Remote is saved, form closes, list shows Connected. Announce via the status region: "dev-workspace saved and connected." |

### 4.6 Save/test coupling (change for command kind)

Direct remotes keep today's "Test connection = test, then save on success" (VERIFIED). For
command kind there is no TOFU gate that makes "save only after success" a safety property, and
"workspace stopped" is a routine reason to save anyway. Recommend:

```
  [ Cancel ]     [ Save without testing ]     [ Test and save ]
```

- **Test and save** (primary, parity with today).
- **Save without testing** (secondary, always available once the form is valid, and the only way
  forward when the workspace is off). Saved remote starts in a "not yet verified" state; list status
  reflects reality from the first health probe.
- Fields stay editable after a failed test (no identity to protect, so no `fieldsLocked` beyond the
  in-flight test).

### 4.7 SSH config alias kind (stage 2)

Fields: **Alias**, **Base path**. User, port, identity and any proxy come from `~/.ssh/config`.
Alias is a combobox (`role="combobox"`, listbox of known `Host` entries, free typing allowed). A
suggestion list needs a backend list-hosts RPC (new; flagged). After the alias is chosen, show a
read-only **Resolved** summary so the user sees what the alias means, and flag directives the
resolver does not support rather than silently ignoring them.

```
  Alias*      [ dev-box                       v ]
  Base path*  [ /home/<user>/code             ]

  Resolved from ~/.ssh/config
   Host name     dev.example.com        Port  2222
   User          <user>                 Identity  ~/.ssh/id_ed25519
   Reached via   jump.example.com (ProxyJump)
   ⚠ Not supported, ignored: Match exec, CanonicalizeHostname
```

Behavior differences worth stating in the dialog:
- Host-key trust **still applies** (requirements.md success metric 3). `HostKeyTrustDialog` is reused
  but must show the **final hop** and, if a proxy is involved, one extra line: "Reached through
  jump.example.com. The fingerprint below is for dev.example.com, not the jump host." Today's dialog
  prints `host:port` only (VERIFIED, l.64); that line is the required addition.
- No keypair is generated and no authorized_keys block appears: the hint at l.290-295 is gated to
  Direct kind. Identity text reads "Uses the key your ssh config names; Stapler Squad stores none."
- A `ProxyCommand` alias that points at a wrapper is the stage-1 use case in another costume. When
  the resolved config contains `ProxyCommand`, show the exec'd argv with the same preview and the same
  trust note as 4.4, because trust there is again the command's, not a pinned key. This keeps one
  mental model: "if a command opens the connection, here is the command."
- Unsupported directive handling: warn visibly (icon + text + listed names), allow save only when
  the resolver can still produce a dialable target; otherwise a blocking error naming the directive.

### 4.8 Remotes list changes

Add kind to each row as plain text ("direct", "command", "ssh config") beside the existing status.
A row summary line shows the command for command remotes (`<wrapper> ssh <workspace> --`) so the
list answers "what runs" without opening the dialog. Existing row status already uses
`role="status" aria-live="polite"` (VERIFIED); keep. Command remotes with the flag off render as
"Disabled" (text) with the reason in the detail panel, not removed, so config is not silently lost.

---

## 5. Accessibility checklist (WCAG 2.2 AA)

- 1.3.1 / 3.3.2: fieldset+legend for the kind group; every input has a visible `<label for>`;
  required marked in text ("required"), not only `*` (the existing `*` is `aria-hidden`, so keep
  `aria-required` as today, VERIFIED l.213).
- 1.3.5: command/workspace/base path inputs `autocomplete="off"` (no meaningful autofill token);
  also `spellcheck="false"` and `autocapitalize="none"` for argv and paths.
- 1.4.1: status and trust note never rely on color; icon + text.
- 2.1.1 / 2.4.3: argument-list editor is fully operable by keyboard; Add argument moves focus to
  the new row's input; Remove moves focus to the previous row (or Add button when none) and
  announces "Removed argument 3. 3 arguments remain." via a polite status region. Remove buttons
  have names "Remove argument N" (never icon-only: 4.1.2). Consider Alt+Up/Down reorder as an
  enhancement; not required.
- 2.4.11 Focus Not Obscured: the dialog/panel must scroll the focused row clear of any sticky
  action bar; the action row should not be `position: sticky` over the argument list on mobile.
- 2.5.8 Target Size: remove/add/copy buttons at least 24x24 CSS px (prefer 44 px on the mobile
  full-screen panel per design/ux.md).
- 3.3.1 / 3.3.3: errors identify the field, state the cause, suggest the fix; on submit with errors
  move focus to an error summary (or the first invalid field) and set `aria-invalid`.
- 3.3.4 not triggered (saving a remote is reversible: delete).
- 4.1.3: progress and result in `role="status"`; blocking failures in `role="alert"` (the existing
  split, VERIFIED). One result announcement per test, not per step, to avoid chatter; per-step text
  is in the DOM for sighted users and reachable by reading, announced only on terminal state.
- Stderr details: `<details>`/`<summary>` is natively keyboard operable; the `<pre>` inside needs
  `tabindex="0"` and `aria-label="Output from <wrapper>"` so it can be scrolled by keyboard.
- Stage-2 combobox: follow the ARIA 1.2 combobox pattern (`aria-expanded`, `aria-controls`,
  `aria-activedescendant`), allow free text, announce result count politely.
- Reduced motion: the progress indicator is text-first; any spinner respects
  `prefers-reduced-motion`.
- Dialogs: reuse `useDialogFocusTrap` as `HostKeyTrustDialog` does (VERIFIED l.5, l.39); no new modal
  is introduced for the command kind (the trust note is inline), which keeps focus management
  simple.

---

## 6. Mobile

Consistent with design/ux.md Surface 2: full-screen panel, label above input, full-width primary.
The argument editor stacks each argument as a full-width row with the Remove button beneath or
trailing at 44 px; the preview wraps with `overflow-wrap: anywhere` and scrolls horizontally inside
its own bordered region rather than the page (reflow, WCAG 1.4.10). Paste-a-command-line is the
most valuable mobile affordance since typing many short rows is slow.

---

## 7. Open UX questions for the owner / design phase

1. Trust note wording: the long or short variant in 4.4 (blocker per requirements.md).
2. Should "Save without testing" exist, or must a command remote pass Test first? Recommendation:
   exist, because a stopped workspace is a normal state.
3. Is `{workspace}` the only placeholder in stage 1, and is Workspace a separate field or derived
   from Name? Recommendation: separate field, default prefilled from Name, so a remote's label and
   the workspace it targets can differ.
4. Does the response proto grow a structured test result (step, stderr tail, resolved path)? The UX
   in 4.5 needs it; today there is one `error_message` string (VERIFIED).
5. Stage 2 needs a way to list `Host` aliases (new RPC) and to return the resolved summary and the
   unsupported-directive list; the combobox and "Resolved" block depend on both.
6. Wrapper-specific auth-expired phrase matching is best-effort; decide whether to ship zero
   heuristics (always show stderr tail) or a small per-wrapper table. Recommendation: stderr tail
   first, heuristics later, and never present a guess as fact.
