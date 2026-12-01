# Triage: Keyboard paste with image does nothing

## Root cause

Two independent gaps, both in `TerminalOutput.tsx`:

1. **Mobile/composition path** (`composition.ts:215`): `insertFromPaste` with empty `data` (which is what browsers produce for image clipboard items) returns `[RESET]` and discards the event entirely.
2. **Desktop/xterm path**: The terminal's native keyboard paste handler calls `navigator.clipboard.readText()` (text-only), so images are silently dropped.

The `handlePaste` callback (line ~1611) already handles images correctly — it reads the clipboard via `navigator.clipboard.read()`, uploads via `/upload/file`, and injects the returned path. It is only wired to the toolbar "Paste" button, not to native keyboard paste events (`Cmd+V` / `Ctrl+V`).

## Fix

Add an `onPaste` handler on the terminal container div that reads `ClipboardEvent.clipboardData` synchronously (no permission prompt required for `paste` events), detects `image/*` items, uploads via the existing `/upload/file` endpoint, and injects the path — identical to `handlePaste` but triggered by the native paste event instead of the button.

## Acceptance criteria

See backlog item body.

## Tasks

- Add `onPaste` container handler in `TerminalOutput.tsx`
- Route mobile `insertFromPaste` with empty `data` through the same image-upload path (or suppress only after checking clipboardData in the event)
- Add Jest test in `TerminalOutput.upload.test.tsx` covering keyboard paste with an image item
- Add Jest test for keyboard paste with text (regression guard — text paste must still work)
