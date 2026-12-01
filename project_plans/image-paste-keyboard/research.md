# Research: Image Paste via Keyboard

**Project:** image-paste-keyboard  
**Date:** 2026-11-30

## Root Cause Analysis

### Mobile input path (`beforeinput` → `insertFromPaste`)

`web-app/src/lib/terminal/mobileInput/composition.ts:215`:

```typescript
case "insertFromPaste":
  return result(next(), data ? [emit(data, policy, true), RESET] : [RESET]);
```

When a user keyboard-pastes with an image in the clipboard, the browser fires
`beforeinput` with `inputType === "insertFromPaste"` and `data === ""` (images
carry no text representation). The composition engine takes the falsy-`data`
branch and returns only `[RESET]` — the textarea resets and nothing reaches the
terminal. No code anywhere in the mobile input pipeline inspects the clipboard
for image items.

### Desktop/xterm path (Cmd+V)

`web-app/src/lib/terminal/terminalClipboard.ts`: `ClipboardActions.paste()` calls
`env.readText()` → `navigator.clipboard.readText()`, which is text-only. The
comment in the file is explicit: "Ctrl/Cmd+V never needs this: the browser hands
the renderer the text directly." xterm intercepts Cmd+V via its own textarea's
native paste handler; images are silently dropped there because xterm's `paste()`
method accepts only a `string`.

The existing `TerminalOutput.tsx::handlePaste` (the toolbar paste button, lines
1611–1663) uses `navigator.clipboard.read()` and correctly handles image items,
but it is not wired to any keyboard paste path.

### Why the paste button works but keyboard paste does not

| Path | Trigger | Clipboard API | Image handling |
|---|---|---|---|
| Toolbar paste button | `onClick` on button | `navigator.clipboard.read()` | ✅ uploads, injects path |
| Mobile keyboard paste | `beforeinput` → composition engine | none | ❌ `[RESET]` only |
| Desktop Cmd+V | xterm native textarea paste | `readText()` text-only | ❌ silently drops image |

## Existing Test Coverage

All `insertFromPaste` tests in the mobile input layer pass a non-empty `data`
string. Zero tests exercise the `data === ""` (image clipboard) case:

- `composition.test.ts:80` — `insertFromPaste` with `"XY"` data  
- `attachMobileInput.test.ts:301,545,552` — `insertFromPaste` with `"a\nb"` data  
- `keymap.test.ts:213,219,226,232,238` — `insertFromPaste` with various non-empty strings  

No existing test verifies that image clipboard items trigger an upload and path
injection. This is a test gap that any implementation must fill.

## Implementation Approaches

### Approach A: Container-level `paste` DOM event handler (recommended)

Add an `onPaste` callback to `TerminalOutput`'s terminal container div. The
`ClipboardEvent` fires on whatever element currently has focus (mobile textarea
or xterm's textarea) and bubbles to the container. Inside the handler:

1. Inspect `e.clipboardData.items` for `image/*` types synchronously.
2. If found: `e.preventDefault()` (stops xterm's native handler) → run the
   same image upload flow as `handlePaste` → inject path.
3. If not found: let event propagate (text paste continues normally).

**Pros:**
- Single handler covers both mobile and desktop paths.
- `ClipboardEvent.clipboardData` is a trusted synchronous event property —
  requires no permission prompt, unlike `navigator.clipboard.read()`.
- Zero changes to the mobile input layer internals (`composition.ts`,
  `TextareaSource`, `attachMobileInput`, `MobileInputHost`).
- Minimal blast radius: touches only `TerminalOutput.tsx`.

**Cons:**
- For mobile, `beforeinput` with empty `data` still fires `[RESET]` after the
  paste event handler runs. This is harmless (textarea resets, no double-emit),
  but it looks slightly odd in traces.
- Requires the container div to be a DOM ancestor of both textareas (true today:
  the mobile input textarea is appended inside `mount.container` which is inside
  the `TerminalOutput` DOM tree).

### Approach B: `paste` listener in `TextareaSource` with new callback

Add a `paste` DOM event listener in `TextareaSource.start()`. When
`e.clipboardData.items` contains an image, fire a new `onImagePaste(blob,
mimeType)` callback instead of letting the event proceed to `beforeinput`. Thread
the callback through `AttachOptions` → `MobileInputHost` → `useMobileInputChrome`
→ `TerminalOutput`.

**Pros:** Clean separation of concerns — image detection lives at the input source
where the event originates.

**Cons:**
- Requires touching five files: `inputSource.ts`, `attachMobileInput.ts`,
  `useMobileInput.ts`, `useMobileInputChrome.tsx`, `TerminalOutput.tsx`.
- Only covers the mobile path; the desktop/xterm path requires a separate fix.
- Adds surface area to the already-large `MobileInputHost` interface.

### Approach C: Async `navigator.clipboard.read()` from `insertFromPaste` empty branch

When `idleBeforeinput` sees `insertFromPaste` with empty `data`, fire an async
`onPasteImage()` callback. The host calls `navigator.clipboard.read()` and
handles the result.

**Pros:** Minimal change to `composition.ts`; no new DOM event listener.

**Cons:**
- Requires permission prompt on some browsers (`navigator.clipboard.read()`
  needs explicit user permission, unlike `ClipboardEvent.clipboardData`).
- Only covers the mobile path.
- Async from inside a synchronous reducer is an anti-pattern for this codebase.

## Recommended Approach

**Approach A.** A single `onPaste` handler on `TerminalOutput`'s container
handles both paths in one place, requires no changes to the deeply-layered mobile
input stack, and uses the more reliable `ClipboardEvent.clipboardData` API (no
permission prompts, works in older browsers).

Concretely:

```typescript
// In TerminalOutput.tsx — added to the terminal container div
const handleKeyboardPaste = useCallback((e: React.ClipboardEvent) => {
  if (!e.clipboardData) return;
  const imageItem = Array.from(e.clipboardData.items).find(item =>
    item.kind === 'file' && item.type.startsWith('image/')
  );
  if (!imageItem) return; // let event propagate for text paste
  e.preventDefault();
  const blob = imageItem.getAsFile();
  if (!blob) return;
  void uploadBlob(blob, imageItem.type);  // shared with handlePaste
}, [uploadBlob]);
```

The `uploadBlob` logic can be extracted from `handlePaste`'s inner body and
shared by both the toolbar button and the new keyboard handler, eliminating the
existing code duplication.

## Security Considerations

- **User gesture requirement**: `ClipboardEvent.clipboardData` is only available
  inside a trusted paste event handler (the browser enforces this). No permission
  prompt is needed. `navigator.clipboard.read()` requires explicit permission on
  Chrome/Edge; `ClipboardEvent.clipboardData` does not.
- **Secure context**: Both `ClipboardEvent.clipboardData` and
  `navigator.clipboard.read()` require HTTPS or localhost. The existing
  `handlePaste` already operates in this context, so no new constraint is added.
- **Image content**: Images are uploaded to the existing `/upload/file` endpoint,
  which already handles arbitrary image blobs from the toolbar paste button and
  drag-and-drop. No new server attack surface.
- **Path injection**: The terminal receives the server-returned file path, not the
  raw image data, so no terminal escape injection risk from clipboard content.
