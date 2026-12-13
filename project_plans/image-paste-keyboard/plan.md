# Plan: Image Paste via Keyboard

**Project:** image-paste-keyboard  
**Date:** 2026-11-30  
**Approach:** Container-level `paste` DOM event handler in `TerminalOutput.tsx`

## Summary

A single `onPaste` handler on the terminal container catches paste events from
both the mobile input textarea and xterm's textarea. When the clipboard contains
an image, the handler uploads it via the existing `/upload/file` endpoint and
injects the returned path — the same behavior as the toolbar paste button.
No changes to the mobile input layer internals are required.

## Changes

### 1. `TerminalOutput.tsx` — extract `uploadBlob` helper and add keyboard paste handler

**Extract `uploadBlob`** from `handlePaste` (lines 1611–1663). Currently
`handlePaste` inlines the read-blob-then-upload logic. Extract it so both the
toolbar button and the keyboard handler share one implementation:

```typescript
const uploadBlob = useCallback(async (blob: Blob, mimeType: string): Promise<void> => {
  const base64 = await new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve((reader.result as string).split(',')[1]);
    reader.onerror = reject;
    reader.readAsDataURL(blob);
  });
  const resp = await fetch(`${baseUrl}/upload/file`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ data: base64, contentType: mimeType }),
  });
  if (resp.ok) {
    const { path } = await resp.json() as { path: string };
    handleTerminalData(path);
  } else {
    setPasteErrorState(/* same error state as handlePaste */);
  }
}, [baseUrl, handleTerminalData]);
```

**Add `handleKeyboardPaste`** using `ClipboardEvent.clipboardData`:

```typescript
const handleKeyboardPaste = useCallback((e: React.ClipboardEvent) => {
  if (!e.clipboardData) return;
  const items = Array.from(e.clipboardData.items);
  const imageItem = items.find(item => item.kind === 'file' && item.type.startsWith('image/'));
  if (!imageItem) return;         // text paste: let event propagate normally
  const blob = imageItem.getAsFile();
  if (!blob) return;
  e.preventDefault();             // stop xterm from seeing an empty paste
  void uploadBlob(blob, imageItem.type);
}, [uploadBlob]);
```

**Wire to container div:**

```tsx
<div
  className={styles.terminalContainer}
  onPaste={handleKeyboardPaste}
  ...
>
```

The container div must be an ancestor of both the mobile input textarea
(appended to `mount.container` inside the TerminalOutput tree) and the xterm
renderer element. Verify this in the DOM during implementation; if either
textarea is outside the container, attach the listener to a wider ancestor
instead.

### 2. Test: `TerminalOutput` keyboard paste with image clipboard

Add a Jest unit test (or extend existing `TerminalOutput` tests) covering:

1. `paste` event with an `image/png` item in `clipboardData` → `fetch` called
   with `POST /upload/file` → `handleTerminalData` called with returned path.
2. `paste` event with text only → `handleKeyboardPaste` returns without calling
   `uploadBlob`, event not cancelled (text paste proceeds normally).
3. `paste` event with both image and text → image takes priority (same as
   existing toolbar button behavior per AC2).
4. `fetch` failure → error state set, no path injected.
5. `ClipboardDataItem.getAsFile()` returns `null` → handler returns without
   calling `uploadBlob`.

### 3. Test: empty-data `insertFromPaste` scenario (documentation test)

Add one test in `composition.test.ts` or `attachMobileInput.test.ts` that
explicitly asserts the current mobile-path behavior when `data` is empty:
`[RESET]` only, no terminal bytes emitted. This documents the gap without
fixing it in the composition engine (the fix lives at the container level), and
it will catch any regression if someone later "fixes" the composition engine
incorrectly.

## Files Changed

| File | Change |
|---|---|
| `web-app/src/components/sessions/TerminalOutput.tsx` | Extract `uploadBlob`, add `handleKeyboardPaste`, wire to container `onPaste` |
| `web-app/src/components/sessions/TerminalOutput.test.tsx` (or existing test file) | New keyboard paste tests (5 cases above) |
| `web-app/src/lib/terminal/mobileInput/composition.test.ts` | 1 new test: empty-data `insertFromPaste` → `[RESET]` only |

No changes to: `composition.ts`, `inputSource.ts`, `attachMobileInput.ts`,
`useMobileInput.ts`, `useMobileInputChrome.tsx`, any Go server code.

## Adversarial Review

**Q: Does `ClipboardEvent.clipboardData` fire for mobile soft-keyboard paste?**  
A: Yes. iOS and Android fire the `paste` DOM event on the focused element (the
mobile input textarea) when the user taps paste in the soft keyboard. The
`ClipboardEvent.clipboardData` DataTransfer object is available on the event.
If a browser omits it (unusual), `handleKeyboardPaste` early-returns and the
user falls back to the existing behavior.

**Q: Can the mobile `beforeinput` and the container `onPaste` both fire for the
same user gesture?**  
A: Yes, both fire. `paste` fires first (before `beforeinput`). `onPaste`
captures the image and calls `e.preventDefault()`. The `beforeinput` event still
fires on the textarea with `insertFromPaste` and `data === ""`, which the
composition engine handles as `[RESET]` (harmless — no bytes emitted, textarea
reset). There is no double-emission.

**Q: Does `e.preventDefault()` on the `paste` event stop xterm from handling it?**  
A: Yes. xterm listens to the `paste` event on its own textarea element. When
`preventDefault()` is called on the bubbled event at the container level, the
default paste action is suppressed and xterm's own textarea `paste` listener
receives the event with `defaultPrevented === true`. xterm's internal paste
handler checks `e.defaultPrevented` and skips if set. Confirm this in xterm.js
source (`Terminal._handlePaste`) during implementation; if xterm does not check
`defaultPrevented`, use `stopImmediatePropagation()` instead, but add a comment
explaining why.

**Q: What if the user is in read-only mode?**  
A: Check `isReadOnly()` in `handleKeyboardPaste` before uploading, same as
`handlePaste` does. If read-only, early-return without `preventDefault()` so
xterm's native paste handler can display the read-only toast.

**Q: Race condition between `uploadBlob` and terminal reconnect?**  
A: `handleTerminalData` is a stable ref (`useCallback`). If the session
reconnects while the upload is in flight, the path injection may target a
different session. This is the same race that exists for the toolbar paste button
today; it is acceptable for the initial fix.

**Q: Does extracting `uploadBlob` break the toolbar paste button?**  
A: No — `handlePaste` calls `uploadBlob` internally. Its behavior is unchanged.
The extraction is a pure refactor of existing code with no behavioral delta.

## Open Questions for Implementation

1. **xterm `defaultPrevented` check**: Verify xterm.js (the version pinned in
   this repo) checks `e.defaultPrevented` before pasting. If it doesn't, use
   `e.stopImmediatePropagation()` and document why.
2. **Container ancestry**: Confirm the terminal container div is a DOM ancestor
   of the mobile input textarea mount point. If not, find the common ancestor.
3. **Error state shape**: Match the existing `setPasteErrorState` call signature
   in `handlePaste` exactly when wiring `uploadBlob`'s error path.
