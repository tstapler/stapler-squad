# UX Research: Diagnose & Nudge — Apply Status Change

## 1. Existing ModalFrame confirm dialog patterns

**Sources:** `web-app/src/app/DeleteSessionConfirmModal.tsx`, `web-app/src/components/sessions/ConfirmKillDialog.tsx`, `web-app/src/components/ui/ModalFrame.tsx`

### Copy and button patterns

Both existing confirm dialogs use `role="alertdialog"` (the ARIA role for dialogs that require user response before they can dismiss the blocking action). Key patterns:

| Property | DeleteSessionConfirmModal | ConfirmKillDialog |
|---|---|---|
| role | `alertdialog` | `alertdialog` |
| initial focus | Cancel button (via `focus.initial` ref) | None specified — first tabbable element |
| focus restore | Caller's `returnFocusRef` | Caller's `triggerRef` |
| dismissible while loading | n/a (synchronous dismiss) | `false` while `busy` |
| error display | None | Inline `<div className={styles.errorState}>` above action area |
| button order | Cancel (left) · Danger action (right) | Cancel (left) · Confirm action (right) |
| loading state | None | Button label changes to "Killing…" / "Reverting…" |

**DeleteSessionConfirmModal copy:** `Delete "{title}"?` / `This action cannot be undone.` / Cancel · Delete

**ConfirmKillDialog copy:** Descriptive subtitle paragraph; two option cards with title + description; Cancel · Confirm Kill

### Confirmation copy pattern for status changes

For a status transition that is reversible (e.g., marking done then un-done is possible), the warning does not need to say "cannot be undone." The dialog should:

1. Lead with the agent's recommendation (1–3 sentences, verbatim from `w.recommendation`).
2. Follow with the specific status change: `Mark "{item.title}" as done?` or `Archive "{item.title}"?`.
3. Cancel (left) · Apply (right, primary style — not danger style unless archiving).

For archiving/abandoning, use danger button style (matches Delete's red button) since that is the more final action.

### ModalFrame size for this dialog

`size="sm"` (max-width 420px) is appropriate — it matches the information density of DeleteSessionConfirmModal. `size="md"` (520px default) is fine too if the recommendation text can be long. Using `md` as default avoids wrapping.

---

## 2. WCAG / ARIA requirements for `role=alertdialog`

ARIA authoring practices (APG, Alertdialog Pattern) require:

- `aria-modal="true"` — already set by ModalFrame via Radix's `Dialog.Content`.
- `aria-labelledby` pointing at the dialog's visible heading — Radix wires this automatically when `ModalHeading` (`Dialog.Title`) is used.
- `aria-describedby` pointing at the dialog's description — set via `described` prop on ModalFrame, which lets Radix wire `Dialog.Description`. Use `ModalBlurb` for the recommendation text.
- **Initial focus must land on the first interactive element**, not the backdrop. ModalFrame already supports `focus.initial` ref. Spec says the Cancel button should receive initial focus for destructive confirmations (puts the least-harmful action on Enter). Match `DeleteSessionConfirmModal`'s pattern: `const cancelRef = useRef<HTMLButtonElement>(null)`.

**Keyboard navigation required:**
- Tab / Shift+Tab: cycle through Cancel and Apply buttons inside the focus trap (Radix handles this).
- Enter/Space: activate focused button.
- Escape: dismiss (calls `onClose` → cancels). Radix handles this. `dismissible` should stay `true` unless the request is in-flight (set to `false` during the async call, as ConfirmKillDialog does).

**Touch targets:** `minHeight: 44px; minWidth: 44px` — the existing `dismissButton` style in DiagnoseSessionPanel already sets this; apply the same to the Apply button in the modal footer.

---

## 3. Screen space in BacklogItemPanel (review queue sidebar)

**Source:** `web-app/src/components/backlog/BacklogItemPanel.css.ts`, `BacklogItemPanel.tsx`

BacklogItemPanel is a **collapsible right-side sidebar** with `borderLeft`. When collapsed it is a 32×32px toggle button. When expanded, the content area is `flex:1 / overflow-y:auto / padding: space.3` — meaning it fills the full height of SessionDetail's right column.

The panel currently shows: priority badge, status chip, connection indicator, title (linked), verdict badge, AC criteria list, and a "View full item →" link. This is already a dense column.

**Available space for a suggestion card:** The panel is scrollable, so vertical space is not strictly constrained. However, the `suggestionCard` in DiagnoseSessionPanel.css.ts is `flexWrap: wrap; minHeight: 44px`, which works at any width — the panel can be quite narrow (the `toggle` only reserves 32px when collapsed, so the expanded width is whatever the caller allocates to the right column, typically 220–320px at the dense review-queue layout breakpoint `WIDE_DETAIL_QUERY`).

**Recommendation:** Render the Apply button directly inside the existing `suggestionCard` in `WorkflowSuggestionsSection`, next to Dismiss. The card's `flexWrap: wrap` layout handles narrow widths gracefully. Place Apply before Dismiss (more prominent action first). Opening a full ModalFrame from the panel is fine — the modal portal renders over the entire viewport, not inside the sidebar, so width is not an issue.

**Inline confirm vs full ModalFrame:** Given that status transitions are consequential (moving to done/archived affects agent dispatch), use the same **full ModalFrame** pattern used by DeleteSessionConfirmModal. An inline confirm row (e.g., "Are you sure? Yes / No") is acceptable for low-stakes actions but not for irreversible ones. Archiving in particular warrants ModalFrame. For marking done, ModalFrame is still preferred for consistency; it also allows showing the agent's recommendation text without cramming it into the card row.

---

## 4. Job-to-be-done: low friction, no accidents

The operator's goal in the review queue is to process items quickly. The Apply button adds one modal-confirm step per suggestion. To minimize friction:

- **Initial focus on Cancel:** avoids accidental confirms from keyboard users pressing Enter too quickly.
- **Show the agent's recommendation in the modal body** (not just the action label) so the operator can make an informed decision without navigating away.
- **Auto-dismiss the suggestion card after confirm:** once the operator clicks Apply in the modal and the transition succeeds, remove the card from the list (match the existing `dismissedLocally` pattern).
- **Keep the modal small and fast:** `size="sm"` with no animation delay heavier than the existing 150ms pop-in.
- **Button label:** `Mark as Done` for `target_status=done`; `Archive` for `target_status=archived`/`abandoned`. Avoid generic "Apply" in the modal's primary button — be specific about what will happen.
- **No auto-advance on confirm:** the existing review queue has an auto-advance setting; status transitions should not trigger it. The operator is managing the item, not approving a session for execution.

---

## 5. CAS guard failure error message

When `TransitionBacklogItemStatus` returns a stale-status error (the item's current status no longer matches what the agent saw when it made the suggestion), the modal should stay open and show an inline error. Pattern is taken directly from ConfirmKillDialog:

```
The item's status has already changed — it may have been updated by another action.
Refresh the page to see the current state.
```

Render it in `role="alert"` above the button row (matches ConfirmKillDialog's `styles.errorState` placement). Set `dismissible={false}` during the in-flight request to prevent Escape-dismissal racing the response; restore to `true` after the error lands so the operator can close and investigate.

**What the user should do:** "Dismiss" the suggestion (the item has moved on) or navigate to the BacklogItemDetail page to see the current state. The dialog should not automatically dismiss or reload — the operator may want to read the error. Provide a "Dismiss suggestion" secondary button in the error state if the error persists.

---

## Summary

1. **ModalFrame confirm dialog** (`role="alertdialog"`, `size="md"`, `focus.initial` on Cancel ref): leads with agent recommendation (`ModalBlurb`), then `Mark "{title}" as done?` heading, Cancel · `Mark as Done` / `Archive` buttons. Archive uses danger button style; Mark as Done uses primary style. This matches the pattern of `DeleteSessionConfirmModal` exactly.

2. **Apply button placement:** add to the existing `suggestionCard` row in `WorkflowSuggestionsSection`, before Dismiss, label "Apply", `minHeight: 44px`. Both contexts (BacklogItemDetail and BacklogItemPanel) render the same component — no separate implementation needed.

3. **CAS failure copy:** `"The item's status has already changed — it may have been updated by another action. Refresh to see the current state."` in `role="alert"`, modal stays open, `dismissible` restored to `true` on error so the operator can close.
