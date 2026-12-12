# Research: UX - moving a session between federated stapler-squad hosts

Scope: operator surfaces for (a) enrolling a new dev workspace as a trusted peer and (b) moving a session to or from a peer (UI, `ssq`, Settings). Builds on `requirements.md` and `research/current-state.md`; house style follows `project_plans/remote-command-transport/research/ux.md`.

Evidence labels: **VERIFIED** = file read this session (path:line). **RECALLED** = comparable-product behaviour from prior knowledge, not re-fetched; confirm before quoting externally. **INFERRED** = reasoning, not tested. **UNKNOWN** = not found. Placeholders only: `<workspace>`, `<peer>`, `example.com`. No effort estimates.

---

## 1. What exists today in the web app (VERIFIED)

| Fact | Evidence |
|---|---|
| A federated session is marked only by `host_id`, `host_display_name`, `host_stale` on the `Session` proto. Empty for local sessions. | `proto/session/v1/types.proto:406-412` |
| The only UI that reads those fields is one "Host:" row on `SessionCard`, shown when `session.hostId` is set; text is `hostDisplayName \|\| hostId` plus " (offline)" and a `title` tooltip "Host unreachable; showing last known state" when stale. It is plain text: no badge, no colour, no icon. | `web-app/src/components/sessions/SessionCard.tsx:1062-1070`; test `SessionCard.test.tsx:438-440` |
| `SessionRow` (list view) has no host handling at all. | grep of `hostId` over `components/sessions/*` returns only `SessionCard.tsx` |
| Remote-SSH sessions have a different marker, a `host-badge` test id (`remoteName`). Two host concepts already coexist on the card. | `SessionCard.test.tsx:84-99` |
| No UI disables actions for a federated session. The server is what refuses: `GetSession` of a non-local ID returns the mirrored proto or `NotFound`; mutating RPCs find no local instance and return `NotFound` (`session_service_crud.go:244,264,281`). So today a user can click Archive on a mirrored card and get a generic "session not found". | `server/services/session_service_crud.go:238-281`; no `hostId` gating in `SessionActionsOverflow.tsx` (grep) |
| There is **no peers page, no peer list, no approval UI** anywhere in `web-app/src` (`federat` matches only generated code, `SessionCard`, backlog claim components). Peers are visible only as a host string on cards. | grep over `web-app/src` |
| Backlog already has a cross-host "claimed elsewhere" pattern: `ClaimedElsewhereNotice` labels the other host from a deep-link authority else opaque host ID, with an explicit "Import anyway" override form. | `components/backlog/ClaimedElsewhereNotice.tsx:1-40` |
| Archive is soft: `archived_at` set, status Stopped; "Unarchive" in `SessionActionsOverflow`; both go through a `role="dialog"` `aria-modal` confirm dialog (`archiveDialogTitle`). | `types.proto:255-256`; `SessionActionsOverflow.tsx:64-66,446,524-526` |
| "Move to" **already means** "change board column" (`MoveToMenu`, `MoveRight` icon, `legalBoardTransitions`). Reusing "Move to" for hosts would collide in labels, menus and e2e locators. | `components/sessions/MoveToMenu.tsx:1-25` |
| Settings > Remotes: list with per-row Test/Delete, `role="status" aria-live="polite"` row status, `role="alert"` load error, `AddRemoteForm`, `HostKeyTrustDialog` (modal, focus on Cancel, Escape/backdrop = cancel, `useDialogFocusTrap`). | `app/settings/remotes/page.tsx:129,170-171`; `components/settings/HostKeyTrustDialog.tsx:1-30` |
| Announcer infrastructure exists: an always-mounted polite `role="status"` and assertive `role="alert"` pair, used via `useAnnounce()`. A move progress surface should call this, not invent a live region. | `components/ui/Announcer.tsx:1-30` |
| `ssq` builds commands from proto descriptors at runtime: a new `MoveSession` RPC appears as `ssq session move-session` with flags for scalar fields, `--json` for messages; streaming RPCs are **not exposed**; output is JSON; errors to stderr, exit 1. Aliases (`list`, `get`, `restart`, `delete`, `ack`, `diff`) are hand-added. | `docs/how-to/use-ssq-cli.md:1-30` |
| A separate server-side cobra group exists for host-local operator work that must not go through the API: `remote trust <name>` (interactive fingerprint confirm, `isTerminal` check). | `cmd/commands/remote_trust.go:20-45` |

Implications: (1) the UI has no vocabulary for "this session belongs to a peer", only a string; a move needs peers, ownership and tombstone states to become first-class. (2) A peer-approval surface is a net-new page. (3) Streaming progress cannot ride `ssq`; the CLI needs a poll-able status RPC.

---

## 2. Comparable patterns

| Product | Behaviour | Lesson |
|---|---|---|
| GitHub Codespaces / `gh codespace` (RECALLED) | Workspace is the unit; stop and resume are first-class; "stopped" is a normal state; you reattach rather than "move" | Treat target "not running" as a state with a next action, not an error |
| Coder (RECALLED) | Workspace status (started/stopped/connecting) shown inline; changes go through a build with visible log | A phase list plus an "open log" link beats a bare spinner |
| Tailscale device approval (RECALLED) | New device appears in an admin list as **pending**; owner approves explicitly; the device shows "waiting for approval" locally | The enrolling side must show a clear "waiting for approval on `<owner host>`" state; the approver sees who, from where, and when |
| Syncthing add device (RECALLED) | Both sides see the other's device ID; the owner compares it, then accepts; the new device is offline until accepted both ways | Fingerprint confirm is the trust step; show a short human-comparable form (grouped) and require a deliberate click. Two-sided acceptance maps to our mutual approval (A-2) |
| AirDrop-style transfer (RECALLED) | Sender sees "Waiting...", then progress ring, then "Sent"; receiver gets an accept prompt; cancel is available until complete | Distinct states for waiting-for-accept, transferring, done; cancel visible throughout. Bytes progress only for the long phase |
| `git worktree` handoff (RECALLED) | A branch can be checked out in only one worktree at a time; git refuses with a message naming the other worktree path | This is our "never two live copies" rule in a mental model the user already holds: **one owner at a time, and the tool tells you who** |
| tmux attach from another client (RECALLED) | Same session, two clients; no ownership transfer | Contrast, not a model: users may expect "attach elsewhere" (shared, live) rather than move (stop here, start there). Copy must say "stops here" |
| Tab handoff (Apple Handoff / Chrome "send to device") (RECALLED) | Origin keeps a hint "continued on `<device>`" | Leaves a trace at the origin, matching our tombstone |

Common thread: successful products make ownership **visible and singular** ("who has it now"), show waiting-for-the-other-side as a distinct state, keep Cancel available until the point of no return, and leave a trace at the origin.

---

## 3. Mental models and vocabulary

Three models users may bring:

| Model | Expectation | Fit |
|---|---|---|
| **Run elsewhere** | Same session, still homed here, executes on `<workspace>` | This is the existing SSH-remote feature (`RemoteTarget`, `host-badge`). Must stay distinct in copy, or users will conflate it |
| **Copy / fork** | Original stays running here; a duplicate starts there | Not offered. Creates the two-live-copies state requirement 2 forbids. The dialog must say "stops here" so nobody expects a copy |
| **Move** | Stops here, continues there, one owner at all times, reversible | The feature (A-1). Verb: **Move**; noun for the trace: **moved**; destination word: **host** or **workspace** (peer is a settings-level term) |

Recommended wording (INFERRED, owner may veto):
- Action label: **Move to another host...** (not "Move to", which is the board-column menu). Menu icon should not be `MoveRight`; pick a distinct one (host/arrow-out).
- Never "migrate", "transfer ownership", "fence", "lease", "epoch", "tombstone" in user copy. Those are design words.
- Disambiguate against SSH remotes in one line in the dialog: "This session will run on `<peer>`'s own stapler-squad. It keeps going if this computer sleeps."
- State what moves and what does not, once: "Moves: conversation, branch, uncommitted changes. Does not move: the running turn, terminal scrollback (unless included), API keys."

### Tombstone ("moved to host Y") in the session list

Requirement: the source session is archived with a tombstone, readable after the flag is turned off (requirements Risk Control). Design intent: a user glancing at the list can tell in one look that this is **not live here, and where it went**.

| Aspect | Proposal |
|---|---|
| Placement | Archived section only by default (it is archived). Optionally a "Recently moved" group so the owner can find it for the first hours after a move; INFERRED, owner decision |
| Card/row label | Badge text **"Moved to `<peer name>`"** with an arrow icon; not colour-only (icon + text). Replaces the generic archived treatment |
| Host row | Reuses the existing "Host:" row slot: "Host: `<peer name>` (moved)" |
| Primary action | **Open on `<peer name>`** (deep link, reusing `DeepLinkResolver`, `deep_link_resolver.go:1-40` per `current-state.md` s1) when the peer is reachable; disabled with reason when not |
| Secondary actions | **Move back here** (see s7), **Show move details** (audit record). Hide Unarchive/Restart on a tombstoned session: it would revive a fenced session. If an escape hatch is needed it is "Cancel move and take it back", not a plain Unarchive (the `noarchivedrevival` intent) |
| Destination view | The mirrored session on the peer shows "Moved from `<source name>`, `<time>`" in the Host row or a small origin line; a link back to the source's tombstone |
| Stale peer | Reuse the existing "(offline)" suffix and tooltip; the tombstone still renders |

Mirrored federated sessions today (VERIFIED, s1): a read-only, host-labelled card with no gating of actions. Before a move exists the UI should at least disable or hide mutating actions on `hostId` sessions and show why, because after this feature the difference between "mirrored, read-only" and "mine, movable" matters. Two states must look different:

| State | Where it lives | Offered actions |
|---|---|---|
| Local | this host | all, plus **Move to another host...** |
| Mirrored (peer-owned) | peer | open on peer, **Bring here** only if the owner decides target-initiated pull is in v1 (Open Question 3; A-7 says follow-up). Otherwise view-only |
| Tombstone (moved away) | this host, archived | see table above |

---

## 4. JTBD

| Layer | Job statement | Implication |
|---|---|---|
| Functional | When I start a fresh dev workspace, I want to continue my existing session there in the same conversation, so I lose no context. When I retire a workspace, I want to bring its session back. | One action, same conversation UUID, same branch with uncommitted work |
| Emotional | "I can close my laptop and it keeps going." "I will not lose my work or end up with two diverging copies." | The confirm moment must show a positive, checkable state: "Running on `<peer>`. Safe to close this computer." Only say it once the target has confirmed (requirement: no destructive step before confirm). Before that, say what is still pending |
| Emotional (anxiety) | "What if it fails halfway?" | Reassurance up front in the dialog: "Nothing changes here until `<peer>` confirms." Never imply the source is stopped before it is |
| Social | Agents and teammates watching the session (backlog item links, PR, notifications) should not be surprised | Backlog item keeps working via a deep link (Open Question 4); notification text names the new host; PR shows the same branch |
| Trust | "Only my own machines can receive my transcripts." | Peer approval with fingerprint compare, visible approved-peer list, ability to revoke |

---

## 5. Surfaces and where each goes

| # | Surface | Location | Basis |
|---|---|---|---|
| S1 | **Peers page**: list, status, approve/revoke, "Add a workspace" instructions | New `web-app/src/app/settings/peers/page.tsx`, linked from Settings. Needs a row in `app/route-meta.ts` and the `+feature:` marker (`.claude/rules/nav-facade.md`, CLAUDE.md "New page"). Alternative: a second tab on `settings/remotes` to keep "ways to reach machines" together; **recommend a separate page**, because SSH remotes (control-plane target, no own DB) and peers (independent instances) are different models (`current-state.md` s4 gap 9) and merging them would repeat the conflation s3 warns about | VERIFIED page structure (`app/settings/remotes/page.tsx`); decision INFERRED |
| S2 | **Pending-peer approval dialog** with fingerprint compare | New modal modelled on `HostKeyTrustDialog` (focus on Cancel, Escape and backdrop cancel, `useDialogFocusTrap`) | VERIFIED pattern |
| S3 | **Move dialog**: pick host, preflight result, what-moves summary, **Start move** | Opened from `SessionActionsOverflow` and the session detail header; also bulk is out of scope (one move at a time per session) | VERIFIED overflow structure |
| S4 | **Move progress panel**: phase list, aria-live status, Cancel | Inline in the session detail view and a toast/chip in the `BackgroundActivity` area for when the user navigates away | `components/ui/BackgroundActivity.tsx` exists (file list); not read in detail, INFERRED fit |
| S5 | **Tombstone treatment** | `SessionCard`, `SessionRow`, session detail | VERIFIED Host-row slot; `SessionRow` has no host support yet |
| S6 | **Banners** (fallback used, stuck, failed) | Top of session detail, plus a one-line chip on the card | pattern from `ClaimedElsewhereNotice` |
| S7 | **Move history / audit** | Collapsible "Move details" on the session (both hosts keep an audit record per requirements Observability) | requirements |
| S8 | **CLI** | `ssq session move-session`, `ssq session get-move-status` (auto from proto); server-side `stapler-squad peer ...` group for host-local enrolment, next to `remote trust` | VERIFIED `ssq` build model; `remote_trust.go` precedent |

Constraint from `ssq`: streaming RPCs are not exposed, so progress must be a unary `GetMoveStatus` (poll) in addition to any streaming used by the UI. `ssq` should print the phase list on a loop or `--wait` (INFERRED design, not implemented).

---

## 6. Move flow (happy path)

```
[Move to another host...]
  Dialog: choose host  -> preflight (read-only dry run: reachable, trusted, branch pushable,
                           target authenticated, transcript present)  -> summary -> [Start move]
Progress phases (each announced):
  1 Checking <peer>            2 Pausing and saving work      3 Pushing branch
  4 Sending conversation (bytes)   5 Starting on <peer>       6 Confirming
  -> "Running on <peer>. Safe to close this computer."  (only after confirm)
Source: archived, tombstone "Moved to <peer>".
```

Rules:
- **Preflight is the dry-run mode** from requirements (Risk Control): the dialog runs it on open or on host selection, shows a checklist with pass/fail per item, and disables **Start move** until blocking items pass. Each failed item has a one-line fix.
- **Phase list, not a percentage.** Only phase 4 has meaningful byte progress; show "x MB of y MB" there. A single percent bar across phases would lie (INFERRED).
- **Point of no return is named.** Cancel is enabled through phase 5; at phase 6 the copy changes to "Finishing. This can no longer be cancelled, but you can move it back." (INFERRED; depends on the protocol's actual commit point, owned by the architecture doc.)
- **Nothing destructive before confirm** (requirements Constraints): the dialog says so in a sentence under the primary button.
- **Destructive confirmation.** The move ends with the source archived. That is reversible (move back, s9), so a typed confirmation is **not** warranted; a single explicit **Start move** button with the consequence stated is. Reserve a typed-name confirm for "Delete the moved copy and discard" style actions, if any are added (INFERRED, consistent with how archive uses a plain confirm dialog today, `SessionActionsOverflow.tsx:524-526`).
- Default focus in the dialog: **Cancel** (as `HostKeyTrustDialog`), so Enter does not start a move.

### Accessibility (WCAG 2.1 AA targets; INFERRED requirements, none tested)

| Concern | Requirement |
|---|---|
| Dialog | `role="dialog"`, `aria-modal`, `aria-labelledby`, `useDialogFocusTrap`, Escape = cancel, focus returns to the trigger (4.1.2, 2.1.2) |
| Progress | Use `useAnnounce()` (`Announcer.tsx`): polite for phase changes ("Step 3 of 6: pushing branch"), assertive only for failure. Do **not** announce byte counts per tick; announce at most every 10 percent or phase change to avoid screen-reader flooding. Visible `<progress>` or `role="progressbar"` with `aria-valuenow` for the bytes phase, with a text equivalent |
| Not colour alone | Phase states use icon + text ("Done", "Failed", "Waiting"); the tombstone badge has an icon and text (1.4.1) |
| Contrast | Badges and banners meet 4.5:1; focus ring 3:1 (1.4.3, 1.4.11). Use existing vanilla-extract tokens; no new palette |
| Keyboard | Every action reachable by Tab; overflow menu already `role="menuitem"` with arrow handling (`SessionActionsOverflow.tsx:92,270`); the move dialog has no pointer-only controls; the host picker is a native `<select>` or a listbox with arrow keys |
| Fingerprint compare | Render the fingerprint in grouped monospace blocks (e.g. 4-char groups), selectable and copyable, with a **Copy** button; do not require reading a long hex string character by character. Provide the same value in the CLI output so the user can compare across two terminals. A screen reader reads groups, not one 64-char token (INFERRED) |
| Errors | Top `role="alert"` summary plus field-level `aria-describedby`, same as `AddRemoteForm` (research ux.md s1) |
| Motion | No auto-dismissing toasts for failures; success toast may auto-dismiss only if the result persists on the session (banner/tombstone) (2.2.1) |
| Timeouts | Stuck-move notification must be persistent in the notification list, not a transient toast |
| Copy command | "Command copied" via polite status; if clipboard unavailable, pre-select the text (pattern from remote-command-transport design ux.md s4) |

---

## 7. Error states and edge cases

Each needs: what the user sees, what is true about the data, and an exit. "Data" lines are the UX promise; whether the protocol can keep it is for the architecture and pre-mortem docs.

| # | Situation | User sees | Data promise | Exit |
|---|---|---|---|---|
| E1 | **Busy session** (agent mid-turn, pending approval or AskUserQuestion) | Preflight item "Session is working". Options: **Wait until idle** (move starts when idle), **Interrupt and move** (explicit; warns the running turn is lost), **Cancel** | Without explicit interrupt, nothing changes | Wait / Interrupt / Cancel. A pending approval is listed by name so it can be answered first (requirements Rabbit Holes) |
| E2 | **Target unreachable** | Preflight failure "`<peer>` did not respond" with last-seen time (the existing "(offline)" idea); at mid-move, phase marked failed with "Still running here" | Source unchanged | Retry, choose another host, open Peers page |
| E3 | **Peer not trusted / not approved** | Host picker lists only approved peers; an unapproved peer is shown disabled with "Waiting for your approval. Approve it in Settings > Peers" and a link | Nothing sent to a peer that is not approved (requirement 6) | Link to the approval dialog |
| E4 | **Fingerprint changed** since approval (rebuilt workspace) | Peer row alert: "The identity of `<peer>` changed since you approved it." Show old and new, "Expected if the workspace was rebuilt", **Replace** / **Cancel**, focus on Cancel; moves to that peer are blocked until resolved. Mirrors the remote-command-transport changed-key dialog | No move may target the changed identity | Replace after verifying out of band, or Revoke |
| E5 | **Branch push failed** (no credentials, protected branch, no origin write) | Preflight blocks with the git error summary and the fix: "Push the branch yourself, or ask for a host-to-host bundle" (only if Open Question 2 allows it) with **Show details** | Preflight-detected failures must occur before pause. Requirements Feasibility Risk 2 says fail early in prepare; the UX relies on that | Fix and re-run preflight |
| E6 | **Transcript fallback used** | See banner below | Conversation context was not carried; branch and files were | Continue, or **Move back** |
| E7 | **Partial failure** (target imported, start failed) | Progress panel: phase 5 failed; message "Not started on `<peer>`. Still running here." plus **Retry** and **Roll back** | Source intact (requirement 3) | Retry / Roll back / Details |
| E8 | **Source archived, target not confirmed** (the dangerous window) | Persistent banner on the session: "Move to `<peer>` is unconfirmed. We are checking." with **Check now**, **Finish move**, **Take it back here** | Neither lost nor doubled; the protocol must resolve to exactly one owner | Resolve action; notification after the stuck timeout |
| E9 | **Stuck move** (non-terminal beyond its timeout) | Notification (not a page, per Observability) "Move of `<title>` has not finished" with a deep link to the progress panel | Persisted state on both hosts | Retry, Cancel/rollback |
| E10 | **Cancel** during move | Cancel disabled with explanatory text after the point of no return; before it, Cancel returns to "Still running here" and announces so | Source restored; target import deleted | None needed |
| E11 | **Move back** | Tombstone action **Move back here**; the flow is the same dialog with source and target swapped, preselected | Source's tombstone is cleared by an explicit user-intent path | Works from either side if the peer is reachable |
| E12 | **Duplicate session at the target** (name or path collision) | Preflight: "A session with this branch already exists on `<peer>`", with **Open it** or choose another name | Nothing imported | Rename or cancel |
| E13 | **Unsupported program** (non-Claude) | Dialog says "`<program>` conversations cannot be carried. A summary will be used instead" or "This program cannot be moved" (A-4) | Behaviour must be known before Start | Cancel / proceed with summary |
| E14 | **Target Claude not signed in** (A-5) | Preflight item with the fix command to run on the target, not an in-app credential copy | No secret transfer | Fix on target, re-run |
| E15 | **Large transcript** (above the size cap) | Preflight shows size and either "will be sent" with expected time or "too large, a summary will be used" | Cap enforced before sending | Proceed or cancel |
| E16 | **Feature flag off** | No Move action; tombstones remain visible and readable (requirements Risk Control) | | |
| E17 | **Concurrent actions** during a move (user archives, restarts or deletes the session) | Those actions are disabled with "Move in progress" | One move per session | After completion |
| E18 | **Both ends open the UI** | Both hosts show the same phase from persisted state; no per-browser state | Persisted audit record per move on both hosts | |

### "Conversation context was summarised" banner (E6)

Spec (INFERRED; successful metric 4 requires it be visible, not silent):

- Placement: top of the session detail on the target, persistent until dismissed per session; chip on the card ("Summary restart") with a tooltip; a line in the move audit record.
- Copy: "This session's conversation was not carried over. `<peer>` started from a summary of the previous conversation, so earlier details may be missing. Your branch and files are unchanged." Actions: **Show summary** (reuses the existing `HandoffSummarySection`, `components/sessions/HandoffSummarySection.tsx` exists), **Move back**, **Dismiss**.
- Reason, in plain words, one of a bounded set mirroring the `session_move_fallback_total{reason}` label: transcript too large, transcript missing, resume did not find the conversation, program does not support resume.
- Tone: info, not error; icon plus the word "Note".
- Announce once on arrival via the polite region.

---

## 8. Onboarding a new workspace as a peer

Today (VERIFIED, `current-state.md` s1): any host that can reach the `--remote-port` can enrol; a new peer must be seeded with an address; how the seed list is configured is UNKNOWN. Success metric 5 targets "one command on the workspace plus one confirmation on the owner's instance".

### Flow

```
Owner's instance (UI)                         New workspace (terminal)
Settings > Peers > [Add a workspace]
  Shows: copyable command  ───────────────▶   run command
         + this host's name                    - installs/starts stapler-squad (if needed)
         + this host's fingerprint             - enables remote access, enrols against the owner
  Peer row appears: "Pending"                   - prints ITS fingerprint and a short code
  [Review...] opens approval dialog             - "Waiting for approval on <owner host>"
  Compare fingerprint + short code  ◀──────▶   compare
  [Approve]  -> "Approved, checking..."         - prints "Approved. This workspace can receive sessions."
  Row: "Approved, reachable"
```

Design points:
- **One copyable command.** The UI builds it and shows the exact text with a **Copy command** button (pattern: remote-command-transport s4). The command is parameterised with the owner's address and **owner fingerprint**, so the workspace verifies the owner before sending anything; the owner verifies the workspace in the approval dialog. That gives two-way confirmation (Syncthing model) from one command.
- **Do not embed a long-lived secret in the copyable command.** If a pairing token is used, it is single-use and short-lived, shown with its expiry, and never logged (requirements Open Question 1: shared secret vs fingerprint confirm; this doc recommends fingerprint confirm and treats any token as a convenience that still ends in the approval click).
- **Short code in addition to the fingerprint.** A 6-digit code shown on both screens gives a fast human comparison; the full fingerprint stays available behind **Show full fingerprint**. INFERRED usability aid; not a security substitute.
- **Approval dialog contents:** peer name and address, first-seen time, fingerprint (grouped, copyable), short code, "Approving lets this host receive your sessions, including conversation transcripts and uncommitted code." Buttons **Approve** / **Reject** (focus on Reject). Escape and backdrop reject-for-now (leave pending). Mirrors `HostKeyTrustDialog`.
- **Peer states** (each is text plus icon):

| State | Meaning | Row actions |
|---|---|---|
| Pending | Seen (enrolled) but not approved | Review, Remove |
| Approved, reachable | Trusted; last seen recently | Test, Revoke |
| Approved, unreachable | Trusted; not seen within the TTL (existing 3x advertise interval, `host_registry.go:45-48` per `current-state.md`) | Test, Revoke; "Last seen `<time>`" |
| Identity changed | Fingerprint differs from the approved one | Review change, Revoke |
| Revoked | Kept for audit, cannot receive or send moves | Remove |

- **Open enrolment note.** Today enrolment is open to anyone on the network. After this feature the Peers page shows unapproved peers in **Pending** and the copy says plainly: "Pending peers can see session names and status, as before. They cannot receive sessions until you approve them." Whether read-only federation also gets gated is Open Question 1 and must be stated on the page either way (INFERRED; the owner decides).
- **Reachability test** on the row mirrors the Remotes row (**Test**, `role="status" aria-live="polite"` text), reusing the established pattern (`app/settings/remotes/page.tsx:170-171`).
- **Reaching a workspace behind a `work ssh`-style tunnel** is an open design question (requirements Feasibility Risk 4, Open Question 6). UX consequence: if the peer channel can run through a remote-command-transport kind, the Add flow needs a second path "Reach this workspace through an existing remote" that selects from Settings > Remotes instead of typing an address. Treat as deferred until research answers it; surface only if it lands.
- **CLI parity.** Workspace-side command and owner-side `peer approve`/`peer list`/`peer revoke` should exist as a host-local group next to `remote trust` (VERIFIED precedent: interactive fingerprint prompt, `isTerminal` check, `cmd/commands/remote_trust.go:20-45`), so a headless owner can approve without the browser. `ssq` can wrap list/status (unary RPCs) but not interactive fingerprint compare.

---

## 9. CLI conventions (VERIFIED where cited)

- RPC-derived: `ssq session move-session --id <id> --target-host <peer>` plus `--wait`; add a hand alias `ssq sessions move <id> --to <peer>` consistent with existing aliases (`list`, `get`, `restart`, `delete`, `ack`, `diff`). **Avoid `move` as an unqualified alias** if the board-column move ever gets an RPC (`MoveToMenu` is UI-only today but shares the word); prefer `ssq sessions move-host`. INFERRED.
- Output is JSON; the human phase list belongs to `--wait` progress on stderr, keeping stdout machine readable. Exit codes: 0 moved and confirmed, 1 failed with source intact, and a distinct non-zero for "unconfirmed, needs attention" so scripts can tell E8 from E2 (INFERRED).
- `ssq` refuses an explicit token over plain http to a non-loopback host (`use-ssq-cli.md`); a move command must not weaken that.
- Dry run: `--dry-run` maps to the preflight (prepare only), matching the requirements dry-run mode.
- Docs: a how-to (`docs/how-to/move-a-session-to-another-host.md`) and a reference of states, per the Diataxis layout in `CLAUDE.md`; the peer-onboarding how-to separate from the move how-to.

---

## 10. Gaps and decisions for the owner or later phases

1. **Where the Peers page lives** (separate page recommended, s5 S1). INFERRED.
2. **Whether read-only federation is gated by approval too** (Open Question 1). Changes the Pending copy and whether mirrored sessions of unapproved peers show at all.
3. **Target-initiated "Bring here"** (Open Question 3, A-7): the mirrored-session card needs the action only if included.
4. **Backlog link UX** (Open Question 4): chosen option decides whether the destination session shows a "Backlog item on `<source>`" deep link, reusing the `ClaimedElsewhereNotice` shape.
5. **Point-of-no-return wording** depends on the protocol's commit point; UX copy in s6 and E10 is provisional until the architecture doc fixes it.
6. **Mirrored-card action gating** is a prerequisite fix: mutating actions on `hostId` sessions currently fail with a generic NotFound (s1). Not strictly part of this feature but the feature makes the difference user-visible.
7. UNKNOWN: how the existing `SessionCard`/`SessionRow` list renders archived sessions by default (hidden vs filtered section); not traced. The tombstone placement in s3 depends on it.
8. UNKNOWN: contents and capacity of `BackgroundActivity` for hosting move progress; file exists, not read.
9. No usability test or prototype was run; all UX claims are design hypotheses to validate with the owner on a real move.
