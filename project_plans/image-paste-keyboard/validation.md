# Validation: Image Paste via Keyboard

**Project:** image-paste-keyboard  
**Date:** 2026-11-30

## Acceptance Criteria Checklist

| AC | Covered by | Status |
|---|---|---|
| AC1: Keyboard paste with image → uploads, injects path | `handleKeyboardPaste` test case 1 | ✅ plan covers it |
| AC2: Mixed clipboard prefers image | `handleKeyboardPaste` test case 3 | ✅ plan covers it |
| AC3: Text-only paste unchanged | `handleKeyboardPaste` test case 2 (handler returns, no cancel) | ✅ plan covers it |
| AC4: Graceful failure on API error | `handleKeyboardPaste` test case 4 | ✅ plan covers it |
| AC5: Works on mobile and desktop paths | container-level handler catches events from both textareas | ✅ plan covers it |
| AC6: Uses existing `/upload/file` endpoint | `uploadBlob` extracted from existing `handlePaste` | ✅ no new server endpoint |
| AC7: Degrades gracefully when API unavailable | `handleKeyboardPaste` early-returns if `clipboardData` absent | ✅ plan covers it |

## Risk Assessment

**Low risk.** The plan touches only `TerminalOutput.tsx` (no mobile input layer
internals) and adds a handler that early-returns for text-only pastes. The
unchanged code path for text paste means zero regression risk for the common
case.

**Medium risk items to verify during implementation:**

1. **xterm `defaultPrevented` behavior** (noted as open question in plan): If
   xterm.js does not respect `defaultPrevented`, images arriving via Cmd+V
   would trigger both the upload and an empty-string paste into the terminal.
   Must verify during implementation.

2. **Container ancestry assumption**: The plan assumes the terminal container
   div is a DOM ancestor of the mobile input textarea. If this is not true (e.g.
   the textarea is portaled elsewhere), the `paste` event from the mobile textarea
   will not bubble to the container and mobile image paste will silently not work.
   Verify in browser devtools during implementation.

3. **iOS `ClipboardEvent.clipboardData` support**: iOS Safari has historically
   had partial `clipboardData` support. If `item.getAsFile()` returns `null` for
   images on iOS, the handler early-returns (graceful degradation, AC7 satisfied).
   Users still have the toolbar paste button as a fallback.

## Scope Validation

**In scope and planned:**
- Keyboard image paste on mobile input path ✅
- Keyboard image paste on desktop/xterm path ✅
- Same upload endpoint (`/upload/file`) ✅
- No new server-side code ✅
- Graceful degradation when `clipboardData` unavailable ✅

**Out of scope (confirmed not addressed):**
- Backlog description image paste (separate UI)
- Read-only mode paste (plan explicitly guards against it)
- Pasting multiple images (not in AC)
- Server-side endpoint changes (none needed)

## Test Plan

Unit tests (Jest, `TerminalOutput.test.tsx`):

1. **Image-only clipboard** → `fetch('/upload/file')` called → `handleTerminalData` called with path
2. **Text-only clipboard** → `fetch` NOT called, event not cancelled
3. **Image + text clipboard** → image upload runs (image takes priority)
4. **Upload fails (non-2xx)** → error state set, no path injected
5. **`getAsFile()` returns null** → early return, no fetch call
6. **`clipboardData` is null** → early return (graceful degradation)

Composition layer test (regression guard):

7. **`insertFromPaste` with `data === ""`** → `[RESET]` only, zero terminal bytes emitted

Manual smoke test (pre-merge):

- Copy a screenshot to clipboard (Cmd+Shift+4 on macOS)
- Focus terminal, press Cmd+V
- Verify file path injected (matches the toolbar paste button behavior)
- Copy text to clipboard, press Cmd+V → text appears as before

## Estimate

| Task | Estimate |
|---|---|
| Extract `uploadBlob` helper, refactor `handlePaste` | 1h |
| Add `handleKeyboardPaste` + wire to container | 1h |
| Unit tests (7 cases) | 2h |
| Verify xterm `defaultPrevented` and container ancestry | 0.5h |
| Total | ~4.5h |
