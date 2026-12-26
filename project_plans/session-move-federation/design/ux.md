# UX Design: moving a session between federated hosts

Date: 2026-12-10. Inputs: `requirements.md`, `research/ux.md` (E1-E18, s1-s10), `implementation/plan.md` Epic 10/12/14/15, `decisions/ADR-001` (trust, no UI approval), `decisions/ADR-003` (state machine, commit point). Placeholders only: `<peer>`, `<workspace>`, `host_01JEXAMPLETGT`.

Status: design hypotheses; no prototype or usability test has been run. Where this file and `research/ux.md` differ, this file wins (reasons under "Plan deltas").

## 0. Decisions that shape every surface

| Decision | Source | Consequence for copy and layout |
|---|---|---|
| The action is labelled **Move to another host...** (icon: host/arrow-out, never `MoveRight`). The board-column menu keeps "Move to". | research s3; plan 12.2 | Menu item, dialog title ("Move to another host"), button ("Start move"), e2e locators all use "host". |
| User copy never contains fence, lease, epoch, tombstone, ownership, CAS, attestation, grant, quiesce. | plan 12.6 | Banned-word test covers every string below. Say "archived here", "moved to `<peer>`", "switching over". |
| **Point of no return = the moment this computer records that the session now belongs to `<peer>`** (ADR-003 `FENCED`, one durable write on the source, made *before* `<peer>` is told to start and *before* `<peer>` confirms). Not "when `<peer>` confirms". | ADR-003 "Phases and commit point" | The UI step "Switching over" is the point of no return. Cancel is available up to the end of step 5 and disabled from step 6. "Safe to close this computer" is shown only after step 7 completes (target active). |
| The session is **stopped here during steps 2-5** (pane quiesced; record, branch, worktree, conversation kept). It is not "still running here". | ADR-003 "Source quiesce"; RA-3 | Never write "Still running here" for steps 2-5 or after. Write "Paused here. Nothing is lost." Cancel resumes it automatically. |
| Peer approval **cannot be done in the browser**. UI shows state, fingerprint and the exact command; revoke is allowed in the UI. | ADR-001 items 3, 7; plan 12.1, 10.3 | No Approve button, no Replace-identity button anywhere. |
| Progress is a phase list (7 steps), not one percentage. Bytes only in step 4. | research s6 | `<progress>` only inside step 4. |
| Move state is read from persisted state via polled unary `GetMoveStatus`; no per-browser state. | plan 10.1, E18 | Both hosts render the same phase. |

## 1. Surface inventory

| # | Surface | Kind | Entry point |
|---|---|---|---|
| S1 | Peers page (list, states, Add a workspace, revoke) | interactive | Settings > Peers (`/settings/peers`) |
| S2 | Peer review dialog (pending and identity-changed variants) | interactive | S1 row **Review** |
| S3 | Move dialog with preflight | interactive | Overflow menu / session header **Move to another host...** |
| S4 | Move progress panel and background-activity chip | interactive | After Start; chip while navigating away |
| S5 | Moved / mirrored treatment on `SessionCard`, `SessionRow`, detail | interactive | Session list and detail |
| S6 | Banners: summary-start note, unconfirmed move, move paused (flag off) | interactive | Session detail, card chip |
| S7 | Take-it-back confirmation dialog (forced takeover) | interactive | S6 unconfirmed banner |
| S8 | Move details (audit view) | interactive | Session detail, tombstone card |
| S9 | Stuck-move notification | non-interactive (notification list) | Notification center |
| S10 | CLI: `ssq sessions move-host`, `stapler-squad peer ...` | non-interactive | Terminal |
| S11 | Feature-flag-off state | non-interactive | Everywhere |

Total: 11 surfaces (8 full treatments, 3 condensed).

---

## S1. Peers page

```
Settings > Peers
-----------------------------------------------------------------------
Peers                                              [Add a workspace]
Pending peers can see session names and status, as before. They cannot
receive sessions until you approve them on this computer's command line.
-----------------------------------------------------------------------
| Name      Address            Status                     Actions     |
| ws-dev    192.0.2.10:8444    (check) Approved, reachable  [Test][Revoke]
| ws-old    192.0.2.11:8444    (clock) Approved, unreachable [Test][Revoke]
|                              Last seen 40 min ago
| ws-new    192.0.2.12:8444    (dot)   Pending              [Review][Remove]
| ws-x      192.0.2.13:8444    (warn)  Identity changed     [Review][Revoke]
| ws-gone   192.0.2.14:8444    (x)     Revoked              [Remove]
-----------------------------------------------------------------------
[Add a workspace] expands:
  0. Once, on this computer (moves are off by default):
        stapler-squad peer enable-moves      then restart stapler-squad   [Copy command]
  1. On the new workspace, run:   <bootstrap command>          [Copy command]
     (it also turns moves on in the workspace's config)
  2. It prints a fingerprint and a pairing code. On this computer, run the command below and enter the code at its prompt:
        stapler-squad peer pair <address>                      [Copy command]
  3. Compare the fingerprint. The peer then shows "Approved".
  This page cannot approve a peer or turn moves on. Both need your terminal.
```

Flow:
1. Open page: list loads (`ListPeers`). Loading shows a skeleton with `role="status"`; empty list shows "No peers yet. Add a workspace to move sessions to it." and the Add panel expanded.
2. **Test** (RPC `CheckPeer`) runs a reachability check; result in the row's `role="status" aria-live="polite"` text ("Reachable, 12 ms" / "Did not respond").
3. **Revoke** opens a plain confirm dialog ("`<peer>` will no longer be able to send or receive sessions. Sessions already moved stay where they are."), focus on Cancel; confirm calls `RevokePeer`; row becomes Revoked and announces politely.
4. **Remove** (Pending or Revoked only; RPC `RemovePeer`) removes the row after a plain confirm.
5. **Add a workspace** shows the command and pairing steps; commands have **Copy command** with "Command copied" polite status; if clipboard is unavailable the text is pre-selected.

States use icon plus text. Whether read-only federation is also gated is Open Question 1; the intro sentence above states today's behaviour and must be edited if the owner widens the gate.

Errors and exits:

| Situation | User sees | Exit |
|---|---|---|
| List load fails | `role="alert"` "Could not load peers" + **Retry** | Retry; page remains navigable |
| **Test** fails | Row status "Did not respond. Last seen `<time>`" | Retry Test, Revoke, leave |
| **Revoke** call fails | Dialog stays open, `role="alert"` "Could not revoke `<peer>`. Nothing changed." | Retry or Cancel |
| Peers feature off (flag) | See S11 | n/a |

## S2. Peer review dialog

Pending variant:

```
+- Review ws-new ------------------------------------------[x]-+
| Address        192.0.2.12:8444      First seen  10:42         |
| Fingerprint    ab12 cd34 ef56 7890 ...  [Show full]  Compare with the other host's console. Do not paste it from here. |
| Approving lets this host receive your sessions, including     |
| conversation transcripts and uncommitted code.                |
| To approve, run this on this computer; it asks you to type the |
| fingerprint shown on ws-new's console:                        |
|   stapler-squad peer approve host_01JEXAMPLETGT      [Copy command]|
|                                         [Cancel]  (focus here) |
+---------------------------------------------------------------+
```

Identity-changed variant: header "The identity of ws-x changed since you approved it". Shows old and new fingerprints (grouped), "This is expected if the workspace was rebuilt. A rebuilt workspace needs to be paired again." Actions: **Revoke** and **Cancel** (focus Cancel); the re-approve command is shown as in the pending variant. Moves to this peer stay blocked until the command is run.

Flow: **Review** opens modal (`role="dialog"`, `aria-modal="true"`, `aria-labelledby`, `useDialogFocusTrap`); Escape, backdrop and Cancel all close it leaving the peer unchanged; focus returns to the **Review** button. After the operator runs the command, the page's next poll flips the row to Approved and announces "ws-new approved" politely.

Errors: fingerprint cannot be shown (peer record incomplete) shows `role="alert"` "No fingerprint is available for this peer. Remove it and pair again." with **Remove**, **Cancel**. Clipboard failure: text pre-selected, status "Press Ctrl+C to copy".

## S3. Move dialog with preflight

```
+- Move to another host: fix-login ---------------------------[x]-+
| Host     [ ws-dev (approved, reachable)        v ]               |
|          ws-new - Waiting for your approval. Approve it in        |
|                   Settings > Peers          (disabled, link)      |
|          ws-old - Not reachable, last seen 40 min ago (disabled)  |
|                                                                   |
| Checks on ws-dev                                         [Re-run] |
|  (check) ws-dev is reachable and approved                         |
|  (check) Branch fix-login can be pushed                           |
|  (x)     Claude is not signed in on ws-dev                        |
|          Fix: run `claude login` on ws-dev, then Re-run           |
|  (warn)  Session is working (waiting for your approval of "Bash") |
|          [Interrupt and move]  The running turn will be lost.     |
|                                                                   |
| Moves: conversation, branch, uncommitted changes.                 |
| Does not move: the running turn, terminal scrollback, API keys.   |
| This session runs on ws-dev's own stapler-squad afterwards and    |
| keeps going if this computer sleeps.                              |
| It stops here while it moves. You can cancel until step 6;        |
| cancelling resumes it here.                                       |
|                                  [Cancel] (focus)   [Start move]  |
+-------------------------------------------------------------------+
```

Flow:
1. Open from overflow menu or detail header. Focus lands on **Cancel** (Enter never starts a move).
2. Host picker lists approved peers only as selectable; pending, revoked, identity-changed and unreachable peers are listed disabled with the reason and a link (E3, E4, E2). If none are approved: "No approved hosts. Add a workspace in Settings > Peers." with link; **Start move** disabled.
3. Choosing a host runs `DryRunMove` (prepare only; no state change on either side). Checklist items each show icon plus text, `role="status"` updates politely when done.
4. **Start move** is enabled only when no item is a blocker. Warnings (E6-style summary-start, E15 large transcript, E13 program summary) are listed and do not block.
5. Start calls `StartMove`; the dialog hands over to the progress panel (S4) in place.

Preflight rows and their fixes:

| Row | Blocker? | Copy and exit |
|---|---|---|
| E1 Session is working (mid-turn, pending approval or question) | Blocker unless interrupt chosen | Names the pending approval/question so it can be answered first. **Interrupt and move** (explicit, warns the running turn is lost) or Cancel. The session must be idle or interrupted (ADR-003); there is no "wait until idle" in v1 |
| E2 Peer unreachable | Blocker | "ws-dev did not respond. Last seen `<time>`." Re-run / choose another host / open Peers |
| E3 Peer not approved | Not selectable | Link to Peers |
| E4 Identity changed | Not selectable | "ws-x changed identity. Review it in Settings > Peers." |
| E5 The temporary branch reference cannot be created | Blocker | "`<remote>` does not let this computer create the temporary reference for the move. Allow it to create references under refs/ssq/moves/, then Re-run." (pushing the session branch yourself does not satisfy this check) plus **Show details**; host-to-host bundle option only if plan Q2 enables it |
| E19 Secret in the files that would be committed | Blocker with explicit override | Names the file path only: "Starting would commit `<path>` and publish it to `<remote>`." Start stays disabled until the unchecked checkbox "Move anyway (I accept this file is published)" is checked; the choice is audited |
| E12 Same branch/session already on the peer | Blocker | "A session with this branch already exists on ws-dev." **Open it** / choose another host |
| E13 Program not Claude | Warning or blocker | "`<program>` conversations cannot be carried. A summary will be used instead." or "This program cannot be moved." |
| E14 Claude not signed in on peer | Blocker | Fix command to run on the peer; nothing copied |
| E15 Large transcript | Warning | Shows size and expected time, or "too large; a summary will be used" |
| Peer's stapler-squad too old / feature off on peer | Blocker | "ws-dev does not support moves. Update it." |

Dialog-level errors: preflight call fails -> `role="alert"` "Could not check ws-dev" + **Re-run**; **Start move** failure at call time (e.g. another move already in progress for this session) -> `role="alert"` with the server's plain reason, dialog stays open, Cancel closes.

## S4. Progress panel and chip

```
Moving fix-login to ws-dev                         (polls every 2 s)
 1 (check) Checked ws-dev                 Done
 2 (check) Saved work and paused here     Done
 3 (check) Pushed branch                  Done
 4 (spin)  Sending conversation           18 of 42 MB   [=====>    ]
 5 (-)     Preparing ws-dev               Waiting
 6 (-)     Switching over                 Waiting   <- point of no return
 7 (-)     Starting on ws-dev             Waiting
 [Cancel move]     [Show details]
```

Steps map to states: 1 Preparing, 2 Quiescing, 3-4 Transferring, 5 Import requested/Imported, 6 the commit point, 7 Activating through Finalized.

Copy by moment:
- Steps 1-5, header status: "Paused here. Nothing is lost. Cancel resumes it." Cancel enabled. Cancel -> "Cancelling..." -> "Resumed here" announced (polite).
- Step 6 active: Cancel disabled with text "Switching over. This can no longer be cancelled. The session is now archived here and starts on ws-dev."
- Step 7 active: "Starting on ws-dev. If it does not respond you can finish the move or take the session back here." Chip persists.
- Done (all 7 complete, target confirmed): "Running on ws-dev. Safe to close this computer." with **Open on ws-dev**. This sentence appears **only** after the target is active, never earlier. Source card now shows the moved badge (S5).

Accessibility: phase changes announced once each via `useAnnounce()` polite ("Step 4 of 7: sending conversation"); bytes announced at most per 10 percent; failure announced assertive. Navigating away leaves a chip in the background-activity area (`data-testid="move-chip"`) that links back; failures never auto-dismiss.

Failure states (each: what the user sees, what is true, exit):

| # | Where | User sees | What is true | Exit |
|---|---|---|---|---|
| E2 | Steps 1-5, link/peer lost | Failed step with icon+text "ws-dev stopped responding"; "Paused here. Nothing is lost." | Pre-commit; source holds everything | **Resume here** (automatic abort also happens at timeout), **Retry**, choose another host |
| E5 | Step 3 | "Could not publish the branch" + reason | Pre-commit | Fix and Retry (a new move on the same session), or Resume here |
| E7 | Step 5, import failed | "ws-dev could not prepare the session" | Pre-commit | Retry / Resume here / Details |
| E10 | Cancel clicked in 1-5 | "Cancelling" then "Resumed here" | Source pane restarted with the same conversation in the same worktree | none |
| E8 | After step 6, no confirmation from the peer | Panel turns into the **unconfirmed** banner (S6) | Neither host runs it; source archived and held | Check now / Finish move / Take it back here |
| E17 | Any step | Archive, Restart, Delete, Pause are disabled on the session with "Move in progress" | One move per session | After completion |
| Page reload / second browser (E18) | Any | Same phase from persisted state | n/a | n/a |

## S5. Moved and mirrored treatment

Three states must be visually distinct:

```
Local (movable)        Mirrored (peer owns)         Moved away (archived here)
[fix-login]            [fix-login]                   [fix-login]   (arrow) Moved to ws-dev
Host: -                Host: ws-dev                  Host: ws-dev (moved)
overflow: all +        overflow: "This session       [Open on ws-dev] [Move back here]
 Move to another host   runs on ws-dev."              [Show move details]
                        (no Archive/Restart/Delete/Pause)
```

Rules:
- Moved badge: icon plus text "Moved to ws-dev" on `SessionCard`, `SessionRow` and detail. If the peer is stale, "(offline)" suffix and tooltip as today; the badge still renders.
- Primary action **Open on ws-dev** is a link; disabled with reason ("ws-dev is not reachable") when stale.
- **Unarchive** and **Restart** are not offered on a moved session. **Move back here** starts a move with source and target swapped (E11). If a move-back is not possible (peer offline), it is disabled with the reason.
- Destination session shows "Moved from `<source name>`, `<time>`" in the Host row with a link to the source card.
- Mirrored sessions: mutating actions hidden, one line explains who owns it; no "Move" action (target-initiated pull is out of v1; add only if Open Question 3 changes).
- Source card while a move is in steps 2-5: badge "Paused for move"; steps 6-7: "Moving to ws-dev".
- Archived section placement depends on how archived sessions are listed today (UNKNOWN in research); a "Recently moved" group is optional and an owner decision.

Errors: peer lookup failure shows the opaque host id in place of the name; **Open on** never renders a dead link.

## S6. Banners

All banners: persistent, `role="region"` with an accessible name, icon plus text, announced once on arrival (polite; assertive only for the unconfirmed banner when it first appears), contrast >= 4.5:1.

**Summary-start note (E6)** on the target session:
> Note. This session's conversation was not carried over. ws-dev started from a summary of the previous conversation, so earlier details may be missing. Your branch and files are unchanged. Reason: `<one of: transcript too large | transcript missing | conversation not found on ws-dev | this program cannot resume | Claude on ws-dev is older>`.
Actions: **Show summary** (reuses `HandoffSummarySection`), **Move back**, **Dismiss** (per session). Card chip "Summary restart".

**Unconfirmed move (E8)**, shown on the session on both hosts:
```
(warn) Moving to ws-dev has not been confirmed. This session is not running
anywhere right now, and nothing is lost.
[Check now]  [Finish move]  [Take it back here]
```
- **Check now** re-asks `ws-dev`; result in the polite region.
- **Finish move** (`ResumeMove`, roll forward) re-sends the start request.
- **Take it back here** opens S7.
After a stuck timeout S9 also fires.

**Move paused: feature off (E16)**: "A move to ws-dev is paused because moves are turned off. The session is safe. Turn moves back on in the config file to continue." No actions that mutate; tombstones stay readable.

## S7. Take-it-back confirmation

Used only when `<peer>` cannot be reached after the point of no return and no proof that it never started exists. The server probes `<peer>` first: if it answers, the dialog says "ws-dev answered. Use Finish move instead." and takes no action.

```
+- Take fix-login back here? ---------------------------------+
| ws-dev has not answered. If it did start the session, it     |
| will be running there and here at the same time until the    |
| two hosts reconnect. When they reconnect, one copy stops     |
| automatically. Work done in the other copy could be lost.    |
| (If ws-dev proves it never started, this warning is not      |
| needed and the button reads "Take it back".)                 |
|                         [Cancel] (focus)  [Take it back here] |
+--------------------------------------------------------------+
```
Flow: confirm calls `RollbackMove` with force; session unarchives on this host (explicit user path) and the banner clears with "Running here again" (polite). Escape/Cancel leaves the unconfirmed banner. Failure: `role="alert"` "Could not take it back. Nothing changed." with Retry/Cancel. When the peer does later prove it never started, the dialog is skipped and the single click works.

## S8. Move details

Collapsible "Move details" section on the source tombstone and the target session, same fields on both hosts: peer, started, finished, outcome (Moved / Cancelled / Taken back / Needs attention, where "Needs attention" is the `needs_attention` sub-state of a fenced move: the session may still be running here and nothing was sent to the peer), conversation (carried / summary start + reason), size, and the step that was last reached. No design vocabulary; no transcript text, no tokens. On a finished move the tombstone also offers **Delete the copy on this computer** (removes the retained worktree, conversation copy and temporary files after a plain confirm; the "Moved to" record stays). Empty state: "No moves for this session." Load failure: `role="alert"` + Retry.

## S9. Stuck-move notification (condensed)

Sample: "Move of fix-login has not finished" with link "Open progress" (deep link to the panel/banner).
- One notification per stuck move; a second check does not duplicate it.
- Persistent: no auto-dismiss, stays in the list until the move is resolved.
- Link lands on the progress panel or S6 unconfirmed banner with focus on the heading.
- Text names the title, never the session uuid; no design vocabulary.

## S10. CLI (condensed)

```
$ ssq sessions move-host 7f3c... --to host_01JEXAMPLETGT --wait
[stderr]  1 Checked  2 Saved work  3 Pushed branch  4 Sending conversation 18/42 MB ...
[stdout]  {"move_id":"01JEXAMPLEMOVE","outcome":"finalized"}
$ ssq sessions move-host 7f3c... --to host_01JEXAMPLETGT --dry-run
$ stapler-squad peer approve host_01JEXAMPLETGT
approval requires an interactive terminal        (when stdin is not a TTY; exit non-zero)
```
- Progress phase list on stderr; JSON on stdout (it carries `sub_state` when set); exit `0` finalized, `1` failed with the source intact, `3` fenced but unconfirmed, which covers a `FENCED` move with or without the `needs_attention` sub-state (the banner wording differs, the operator actions are the same).
- `ssq sessions move-cleanup <id>` deletes the retained source copy of a `FINALIZED` move (the CLI twin of **Delete the copy on this computer**; exit `1` with `not_finalized` in any other phase).
- `stapler-squad peer enable-moves` (local, one time) turns on the two config-only flags in this host's config file and tells the owner to restart; `stapler-squad peer enable-moves --check` prints their state.
- `--dry-run` runs preflight only and prints each check with pass/fail and the fix.
- `peer approve` requires a TTY and the full fingerprint typed from the other host's console (no `--fingerprint` argument, no short code; the pending fingerprint is not printed before the comparison), prints the fingerprint it approved; `peer pair` reads the pairing code at a prompt, never argv; `peer list --json` prints state per peer.
- Fingerprint format identical to the UI (4-char groups).
- A move command never weakens the existing refusal of explicit tokens over plain http to a non-loopback host.

## S11. Feature flag off (condensed)

- No **Move to another host...** entry, no Peers nav entry (or the page shows "Moves are turned off in this host's config"), `/settings/peers` still renders a readable page rather than a blank one.
- Tombstones, "Moved to" badges, move details and the banners for any in-flight move remain visible and readable.
- Mirrored-card gating (hidden mutating actions) stays in force regardless of the flag.
- No in-UI control to turn the flag on; the page and the flag-off message say "run `stapler-squad peer enable-moves` and restart".

---

## 2. Error-state coverage (E1-E18 from research/ux.md, plus E19 added in the Phase 4 repair)

| E | Surface | Where designed | Exit path |
|---|---|---|---|
| E1 busy session | S3 | Preflight row, Interrupt and move | Interrupt / answer approval / Cancel |
| E2 target unreachable | S3, S4 | Preflight row; failed step with Resume here | Retry / other host / Peers |
| E3 peer not approved | S3, S1 | Disabled picker entry + link | Peers page, run command |
| E4 identity changed | S1, S2, S3 | Row state, review variant, picker disabled | Revoke or re-approve by command |
| E5 branch reference cannot be created | S3, S4 | Blocker; step 3 failure | Fix, Re-run / Retry / Resume here |
| E19 secret in commit set | S3 | Blocker with explicit confirm | Remove the file, or confirm, or Cancel |
| E6 summary start | S6 | Note banner | Show summary / Move back / Dismiss |
| E7 import/start failed | S4, S6 | Step 5 failure pre-commit; step 7 -> unconfirmed | Retry / Resume here / Finish / Take back |
| E8 unconfirmed | S6, S7 | Banner and confirm dialog | Check now / Finish / Take back |
| E9 stuck | S9, S6 | Notification | Link to resolve |
| E10 cancel | S4 | Cancel until step 6; disabled with reason after | n/a |
| E11 move back | S5, S3 | Moved card action, dialog swapped | Cancel or start |
| E12 duplicate on target | S3 | Blocker row | Open it / other host |
| E13 unsupported program | S3 | Warning or blocker | Cancel / proceed with summary |
| E14 target not signed in | S3 | Blocker with fix command | Fix, Re-run |
| E15 large transcript | S3 | Warning | Proceed / Cancel |
| E16 flag off | S11, S6 | Read-only state | none needed |
| E17 concurrent action | S4, S5 | Disabled actions with reason | After completion |
| E18 both ends viewing | S4, S6 | Persisted-state render | none needed |

## 3. UX acceptance criteria

Test-id convention: `data-testid` as listed; otherwise ARIA role plus accessible name. No CSS class selectors, no `waitForTimeout` (use `expect(...).toBeVisible()` / `toHaveText()` / role waits), per `e2e-test-conventions`. Page helpers: `tests/e2e/pages/PeersPage.ts`, `MoveDialogPage.ts`. Spec header `// @feature session:move`.

Entry and wording
- UX-1. The overflow menu on a local session contains `getByRole('menuitem', {name: 'Move to another host...'})`; the board-column item still reads "Move to". Reaching the dialog takes <= 2 clicks from the session list (overflow, menu item).
- UX-2. On a mirrored session (non-empty `hostId`) the overflow menu has no Archive, Restart, Delete, Pause items and shows `data-testid="mirrored-owner-note"` with "This session runs on <peer>". The Move item is absent.
- UX-3. Banned-word test: rendered strings of all move/peer components contain none of `fence`, `lease`, `epoch`, `tombstone`, `ownership`, `CAS`, `grant`, `attestation`, `quiesce`.

Move dialog (S3)
- UX-4. `getByRole('dialog', {name: /Move to another host/})` has `aria-modal="true"`; initial focus is the Cancel button; Escape closes it and focus returns to the overflow trigger.
- UX-5. Host picker (`data-testid="move-host-picker"`) offers approved reachable peers as enabled options; a pending peer option is disabled with text "Waiting for your approval. Approve it in Settings > Peers" and a link to `/settings/peers`.
- UX-6. With a failing blocker (`data-testid="preflight-item-claude_authenticated"` state fail) `getByRole('button', {name: 'Start move'})` is disabled and the item shows its fix text; after the item passes and **Re-run** is pressed, the button is enabled.
- UX-7. A busy session shows `data-testid="preflight-item-busy"` naming the pending approval, with **Interrupt and move**; without choosing it Start is disabled.
- UX-8. The dialog text contains "Moves: conversation, branch, uncommitted changes" and "Does not move: the running turn, terminal scrollback, API keys", and does **not** contain "Nothing changes here"; it contains "It stops here while it moves. You can cancel until step 6".
- UX-9. If no peer is approved the dialog shows "No approved hosts" with a link to Settings > Peers and Start is disabled.
- UX-10. A failed preflight call shows `role="alert"` with a **Re-run** button; the dialog stays closable.

Progress (S4)
- UX-11. The panel (`data-testid="move-progress"`) lists exactly 7 steps (`move-step-1` .. `move-step-7`), each with an icon and a text state (Done, In progress, Waiting, Failed); step 4 contains `role="progressbar"` with `aria-valuenow` and the text "18 of 42 MB" while sending.
- UX-12. The polite live region receives one announcement per phase change ("Step 4 of 7: ...") and no announcement per progress tick; a failure is announced through the assertive region.
- UX-13. Through step 5, **Cancel move** is enabled; clicking it ends with "Resumed here" visible and the session card active again (no tombstone).
- UX-14. At step 6 **Cancel move** is disabled (`aria-disabled`) with the exact text "Switching over. This can no longer be cancelled."; the page contains no "Safe to close this computer" text until step 7 is Done and the target is confirmed active.
- UX-15. Navigating to the session list during a move shows `data-testid="move-chip"`, which links back to the panel; the chip is not auto-dismissed on failure.
- UX-16. While a move is active, Archive, Restart, Delete and Pause on that session are disabled with the text "Move in progress".
- UX-17. Reloading the page, or opening the same session on the other host, shows the same current step.

Peers (S1, S2)
- UX-18. The Peers page rows read exactly one of "Approved, reachable", "Approved, unreachable", "Pending", "Identity changed", "Revoked", each with an icon and the text; `Pending` rows have **Review** and no button named "Approve" exists anywhere on the page or dialogs.
- UX-19. **Review** opens a dialog with focus on Cancel, the grouped fingerprint (4-character groups) labelled "Compare with the other host's console. Do not paste it from this page." and **no** Copy button for it, the sentence "Approving lets this host receive your sessions, including conversation transcripts and uncommitted code", and the `peer approve <host_id>` command (no `--fingerprint`) with **Copy command**; Escape closes it and the peer stays Pending.
- UX-20. After **Copy command**, a polite status reads "Command copied"; with clipboard denied the command text is selected instead.
- UX-21. An Identity-changed peer shows both old and new fingerprints, is not selectable in the move picker, and offers **Revoke** and **Cancel** only.
- UX-22. **Revoke** requires a confirm dialog (focus Cancel); on confirm the row shows Revoked and the picker no longer offers it.
- UX-23. Add a workspace shows the two commands with Copy buttons and the sentence "This page cannot approve a peer".
- UX-24. A route-meta row exists for `/settings/peers` and its title equals the page title (`route-meta.test.ts`).

Moved treatment and banners (S5-S8)
- UX-25. A moved source shows `data-testid="moved-badge"` with an icon and text "Moved to ws-dev" on card, row and detail; **Open on ws-dev** is shown (disabled with reason when the peer is stale); Unarchive and Restart are absent; **Move back here** is present.
- UX-26. The summary-start banner (`getByRole('region', {name: 'Conversation note'})`) states the bounded reason, offers **Show summary**, **Move back**, **Dismiss**, persists across reload until dismissed and is announced once.
- UX-27. A move left unconfirmed shows `getByRole('region', {name: 'Move not confirmed'})` stating "not running anywhere right now, and nothing is lost" and the three buttons; **Take it back here** opens a dialog (focus Cancel) that states the risk of two copies running, and Cancel leaves the banner in place.
- UX-28. Move details lists peer, outcome, whether the conversation was carried (and reason) on both the source and target sessions.
- UX-29. With the flag off, no move menu item or move button renders anywhere, while moved badges, move details and any in-flight move banner still render.

Notification and CLI (S9, S10)
- UX-30. A move past its deadline creates exactly one persistent notification "Move of fix-login has not finished" with a working link; it persists after reload and is not duplicated on later checks.
- UX-31. `ssq sessions move-host ... --wait`: stdout is valid JSON only, the phase list is on stderr; exit codes 0, 1, 3 for finalized, failed-with-source-intact, unconfirmed.
- UX-32. `stapler-squad peer approve` with stdin not a TTY exits non-zero with "approval requires an interactive terminal" and the peer stays pending; with a TTY, a typed fingerprint that differs in any digit leaves the peer pending (`fingerprint_mismatch`).

Cross-cutting
- UX-33. Every error state in section 2 has a visible action (button or link) other than closing the window; no state ends on a spinner without a Cancel or Retry within the documented rules.
- UX-34. Every dialog and banner is operable by keyboard only (Tab order follows reading order; Escape closes dialogs; no pointer-only control); verified with Playwright keyboard steps and an axe scan with zero serious or critical violations on the Peers page, Move dialog and banners.
- UX-35. Text and icon contrast of badges, banners and the focus ring meet 4.5:1 and 3:1 respectively (axe color-contrast rule, existing tokens, no new palette); no state is conveyed by colour alone.
- UX-36. A `secret_in_commit_set` blocker (E19) shows the path only, never content; **Start move** stays disabled until the unchecked checkbox is checked; the confirmed choice is sent as `allow_secrets_in_commit`.
- UX-37. Peers page **Test** shows "Reachable, 12 ms" or "Did not respond. Last seen <time>" in a polite status; **Remove** appears only on Pending and Revoked rows and removes the row after a confirm.
- UX-38. **Retry** after a pre-commit failure starts a new move on the same session; **Check now** on the unconfirmed banner refreshes from the peer and reports in the polite region; the `needs_attention` variant adds "The session may still be running on this computer. Nothing was sent to <peer>."
- UX-39. The Add a workspace panel lists the one-time `stapler-squad peer enable-moves` step before the two commands, and the flag-off state tells the owner to run it; neither page offers a control that turns moves on.

Count: 39 UX acceptance criteria across 11 surfaces.

## 4. Plan deltas

Places where `implementation/plan.md` (or the ADRs) disagreed with this design, or left a UX gap. **Status (Phase 4 repair): items 1 to 13 are resolved in the plan** (1: Story 12.2; 2 and 3: 12.3; 4: 12.3; 5: 12.1; 6: 12.2; 7: 12.7; 8: 12.8; 9: 15.4; 10: 12.1-12.5; 11: Q1-Q4 and Q15; 12: 2.4, 12.1; 13: 8.11, 12.5c, 12.7). They are kept as the design rationale. Item 14 is new.

1. **Plan 12.2 and `research/ux.md` s4/s6: "Nothing changes here until `<peer>` confirms."** False per ADR-003: the source pane is quiesced (stopped) in step 2 and the source is archived at the commit point, before the target confirms. Replace with "It stops here while it moves. You can cancel until step 6; cancelling resumes it here." Plan 12.2's acceptance criterion needs the new sentence (UX-8).
2. **Plan 12.3 step count and order.** Plan shows 6 steps ("Step 4 of 6") with Confirming last and Cancel disabled at the commit point. This design uses 7 steps so the point of no return is its own named step 6 (Switching over) and Starting on `<peer>` is step 7 (UX-11, UX-14). Research's "phase 6 Confirming" put the point of no return at the target confirm, which contradicts ADR-003.
3. **Plan 12.3 point-of-no-return text** "...but you can move it back." is inaccurate at `FENCED`: the session has not started on `<peer>` yet, so there is nothing to move back; the available actions are Check now / Finish move / Take it back here (S6, S7). "Move back here" applies only after the session is active on the peer.
4. **"Still running here" wording** in research E2/E7/E10: wrong, the pane is stopped during steps 2-5. Use "Paused here. Nothing is lost." The plan's tasks (8.4) already say the pane is gone.
5. **Research s8 approval dialog with Approve/Reject buttons, and E4 "Replace" button**: contradict ADR-001 item 3 (no UI approval path). Plan 12.1 already matches the ADR; this design drops the buttons and shows commands only (UX-18, UX-21).
6. **E1 "Wait until idle"**: not supported by ADR-003 (move is refused unless idle or `--interrupt`). Not in this design; if wanted it needs a plan story.
7. **Missing story: Take-it-back confirmation (S7) with the dual-run warning and the proven-never-started shortcut.** Plan 12.5 mentions the deliberate confirm but has no dialog task; add under Story 12.5.
8. **Missing story: peers-feature/flag-off UI state (S11, E16) and a "Paused for move" / "Moving to `<peer>`" card state** (S5); plan 12.4 covers only the moved state.
9. **Plan 15.4 e2e** covers only the happy path; add specs for UX-13 (cancel), UX-14 (point of no return), UX-27 (unconfirmed banner via the failure-injection hook), UX-5/UX-18 (peers), and an axe scan (UX-34).
10. **Test ids** (`move-host-picker`, `preflight-item-<key>`, `move-progress`, `move-step-<n>`, `move-chip`, `moved-badge`, `mirrored-owner-note`) are new and must be added to Stories 12.1-12.5 file lists.
11. **Open decisions still affecting copy**: Q1 (gate read-only federation too; changes the S1 intro sentence), Q2 (host-to-host bundle option in E5 text), Q3 (target-initiated pull adds an action to mirrored cards), Q4 (backlog deep link on the destination), and where archived sessions are listed (tombstone placement, S5).
12. **(Repair 2026-12-10) Approval and pairing values.** The 6-digit short code is removed (it was derived from the key and grindable). `peer approve` takes the full fingerprint typed from the other console; the browser shows the fingerprint for comparison only, with no Copy button, and its copied command carries no fingerprint; the pairing code is read at a prompt. Applied to S1, S2, S10, UX-19 and UX-32; plan Stories 2.4, 12.1.
13. **(Repair 2026-12-10) Delete-the-copy and probe-first take-back** added to S8 and S7; plan Stories 8.11, 12.5c, 12.7.
14. **(Phase 4 repair) Onboarding enable step, secret blocker and missing RPCs.** S1 gains the one-time `peer enable-moves` step (plan Story 13.5; the flags are config-only and default off, so without it the first move returns `404`); E19 and UX-36 add the secret-in-commit-set blocker (Story 6.4, 12.2); **Test**, **Remove**, **Check now** and **Retry** now map to `CheckPeer`, `RemovePeer`, `GetMoveStatus{refresh_peer}` and `StartMove{retry_of}` (Stories 8.9, 10.3); E5 copy now names the real failure (the temporary reference), not "push the branch yourself".
