# Requirements: Image Paste via Keyboard

**Project:** image-paste-keyboard  
**Item ID:** 9df2d9fe-5513-4955-b719-390470f9ec45  
**Date:** 2026-11-30

## Problem Statement

When a user has an image in their clipboard and presses the OS paste shortcut (Cmd+V on
desktop/tablet, or uses the keyboard's paste action on mobile), nothing happens. The
terminal does not receive any input. The user must manually press the separate "Paste"
toolbar button to trigger the image upload flow.

The paste button _does_ work because it explicitly calls `navigator.clipboard.read()`,
detects image MIME types, uploads the image to the server, and injects the resulting
file path into the terminal. The keyboard paste path goes through the mobile input
layer's composition engine (`beforeinput` → `insertFromPaste`), which only forwards
`e.data` as text — when the clipboard contains an image, `e.data` is `null`/`""` and
the engine silently resets without sending anything.

## Context

The paste button's image-upload flow lives in `TerminalOutput.tsx::handlePaste`:
1. Calls `navigator.clipboard.read()` to get `ClipboardItem[]`
2. Finds an `image/*` item, reads its `Blob`
3. POSTs base64 to `/upload/file` (the existing image upload endpoint)
4. Inserts the returned server-side file path into the terminal

The keyboard paste path:
- Mobile input layer: textarea `beforeinput` event → `inputType === "insertFromPaste"` →
  `composition.ts` returns `[RESET]` when `data` is falsy
- Desktop xterm path: xterm.js handles Cmd+V natively and fires `onData` with the
  clipboard text, but images are silently dropped there too
- Neither path knows to check for image clipboard items

## Acceptance Criteria

1. When the user presses the OS paste shortcut (Cmd+V, Ctrl+Shift+V, or any
   platform-native paste gesture) while the terminal is focused and the clipboard
   contains an image, the image is uploaded to the server and the resulting file path is
   inserted into the terminal — matching the behavior of the manual Paste toolbar button.

2. When the clipboard contains both an image and text (mixed clipboard), the image
   takes priority and is uploaded, consistent with the existing paste button behavior.

3. When the clipboard contains only text, keyboard paste continues to work exactly as
   before (no regression).

4. When the clipboard read fails (permission denied, secure-context missing, or API
   unavailable), the paste operation falls back gracefully: either silently drops
   (current behavior) or shows the existing paste-error UI used by the toolbar button.

5. The fix works in both the mobile input layer path (Android/iOS, `beforeinput`
   `insertFromPaste` event) and the desktop/xterm path (Cmd+V goes through xterm's own
   paste handler).

6. The image upload uses the same `/upload/file` endpoint as the toolbar paste button
   with the same `{ data, contentType }` body schema, so no new server-side endpoint is
   needed.

7. If `navigator.clipboard.read()` is unavailable (old browser, non-secure context), the
   behavior degrades gracefully to the current behavior (text-only paste works, image
   paste silently drops or shows an error).

## Out of Scope

- Changing the server-side upload endpoint or response format
- Adding image paste support to the backlog description input (separate UI context)
- Paste behavior when the terminal is in read-only mode (should remain a no-op)
- Support for pasting multiple images in one operation
