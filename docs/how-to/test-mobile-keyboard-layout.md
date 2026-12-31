# Test mobile soft-keyboard layout

How to check that a modal fills the area above the soft keyboard, what each tool can and cannot show, and the commands that were run to reproduce the 2026-12 dead band above Gboard. Findings marked VERIFIED were run on this repo on 2026-12-19; INFERRED ones are from documentation.

## How a keyboard reaches a page

| Model | Layout viewport (`innerHeight`) | Visual viewport | Where |
|---|---|---|---|
| `resizes-visual` | unchanged | shrinks | Chrome Android 108+ default, iOS Safari, desktop Chrome ([Chrome](https://developer.chrome.com/blog/viewport-resize-behavior)) |
| `resizes-content` | shrinks | shrinks | Chrome Android before 108, or `<meta name="viewport" content="..., interactive-widget=resizes-content">` (same source) |
| `overlays-content` | unchanged | unchanged | `navigator.virtualKeyboard.overlaysContent = true`; the page reads `env(keyboard-inset-height)` ([MDN](https://developer.mozilla.org/en-US/docs/Web/API/VirtualKeyboard_API)) |

The app targets `resizes-visual`: `ViewportProvider` publishes `--vv-top` / `--vv-height` / `--vv-bottom-extra` / `--keyboard-height` / `data-vkb` and `styles/viewportOverlay.ts` sizes overlays from them. Safe-area insets are separate: while the keyboard is open `--safe-area-bottom` is zeroed (the keyboard covers the home-indicator area).

## Options

| Option | Real keyboard | Real Chrome Android | Runs where | Cost | Verdict |
|---|---|---|---|---|---|
| Playwright Chromium with a mocked `visualViewport` (`tests/e2e/mobile-keyboard-layout.spec.ts`, `modal-mobile-viewport.spec.ts`) | no (a painted/mocked band) | no | CI, any OS | seconds | Default gate. Proves our CSS follows both resize models; cannot prove what Chrome reports |
| Same, with `page.setViewportSize` shrunk | no | no | CI | seconds | Emulates `resizes-content` honestly: Chromium really reports a smaller `innerHeight` |
| Chrome DevTools device mode | **no keyboard at all** | no | desktop | none | Layout only |
| Android Emulator AVD + Chrome + Gboard, driven by Playwright `_android` ([docs](https://playwright.dev/docs/api/class-android), experimental) | yes (Gboard) | yes (version of the image) | Linux with KVM, macOS, Windows | ~6 GB disk per AVD, ~3 GB RAM, 1 min boot | Best local fidelity for the viewport numbers. Opt-in |
| Real Android phone over `adb` (same script) | yes | current Chrome | any | a phone | Best; needed for edge-to-edge safe-area behaviour |
| Appium / UiAutomator (INFERRED) | yes | yes | with a device or AVD | more setup | Only if you need native-level taps; Playwright `_android` is enough for page metrics |
| redroid / Waydroid (INFERRED) | yes, but no Play Store, so no Chrome without sideloading | no | Linux with binder | medium | Not worth it over the AVD |
| Cloud farms: BrowserStack, Sauce, LambdaTest, Firebase Test Lab (INFERRED) | yes | yes, current | remote | paid, tunnel for localhost | When you need a device model you do not own |
| WebKit in Playwright | no keyboard | no (WebKit, not Mobile Safari) | CI | seconds | Catches WebKit CSS differences only |
| iOS Simulator (macOS only) or a device farm | yes | n/a (Safari) | macOS/Xcode | a Mac | The only honest iOS keyboard; none exists on Linux |

## What the mocked spec cannot see

It models visual-viewport shrink and a layout shrink, plus an injected bottom safe-area (`Emulation.setSafeAreaInsetsOverride`). It cannot show what a real Chrome build reports for `env(safe-area-inset-bottom)` under Gboard, how the IME animates, or the suggestion strip. Those need the emulator or the owner's phone.

## Android emulator recipe (VERIFIED on Linux, KVM, Android 14 image)

Disk: AVD data lives in `~/.android/avd` (about 6 GB each, on disk, not `/tmp`). Check `free -g` first; the AVD below is capped at 3 GB RAM.

1. Install a `google_apis` image (userdebug, so `adb root` works):
   `sdkmanager --install "system-images;android-34;google_apis;x86_64"` then
   `avdmanager create avd -n ssq-phone-dbg -k "system-images;android-34;google_apis;x86_64" -d pixel_6` and set `hw.ramSize=3072`, `disk.dataPartition.size=6G` in its `config.ini`. `hw.keyboard=no` (the default) makes Gboard appear.
2. Boot headless: `emulator -avd ssq-phone-dbg -no-window -no-audio -no-snapshot -gpu swiftshader_indirect -no-boot-anim -memory 3072` (about 35 s).
3. Chrome refuses to start on the `google_apis_playstore` image (old Google Play services: "Chrome won't run without Google Play services") and on a user build you cannot pass flags. On the `google_apis` image: `adb root`, then
   `adb shell 'echo "_ --disable-fre --no-first-run" > /data/local/tmp/chrome-command-line; chmod 644 /data/local/tmp/chrome-command-line'`.
   The image's Chrome is 113 and its Gboard is 12.4, both old; they are close enough for viewport numbers, not for edge-to-edge insets.
4. Manual instance on the reserved ports (never `:8543`): follow `CLAUDE.md` ("Manual/interactive testing"), then `adb reverse tcp:62871 tcp:62871`. Create one live session (`ssq session create-session --title kbd-probe --path <repo> --program bash --session-type directory`).
5. Probe: `node scripts/android-keyboard-probe.mjs --url http://localhost:62871 --session <id> [--safe-area-px 52]` prints `innerHeight`, `visualViewport.height/offsetTop`, `clientHeight`, the dialog's bottom and `deadBandCssPx`, and saves an `adb` screenshot. It mocks the queue and turns on `review_queue_dense_layout` and `review_queue_prefetch` in the page only (no server flag flip).
6. Clean up by pid: `kill <emulator pid>`, `kill <instance pid>`, `tmux -L ssq-manual-1 kill-server`, `adb reverse --remove-all`.

Observed on this image with a real Gboard: `innerHeight` 786, `visualViewport.height` 474, `clientHeight` 786 (so `resizes-visual`, as documented), dialog bottom equal to the visual viewport bottom, `deadBandCssPx` 0. With a 52 px `--safe-area-bottom` injected (Chrome 113 has no safe-area override, so a `:root` rule stands in for `env()`), the unfixed build left a 52 px dead band (dialog bottom 422 vs 474) that looked like the owner's screenshot; the fixed build, 0.

## The 2026-12 dead band

Evidence: the owner's phone screenshot shows the modal ending about 140 px (about 51 CSS px) above Gboard, with the gap painted by the modal overlay. The overlay is sized to the visual viewport, so the lost space is padding inside it: `--rq-modal-pad-bottom` was `var(--safe-area-bottom)` (`env(safe-area-inset-bottom)`), and `ModalFrame`'s sheet and `Modal` padded the same way. Chrome kept reporting a nonzero bottom inset under the keyboard. Emulator and unit evidence cover the mechanism; that the owner's Chrome reports exactly this inset is INFERRED (the emulator's Chrome 113 reports 0), so K1 on the owner checklist stays open.

Fix: `ViewportProvider` zeroes `--safe-area-bottom` while `data-vkb` is set, and modal chrome reads the variable (`SAFE_BOTTOM` in `styles/viewportOverlay.ts`) instead of `env()`. Mutation check: removing the zeroing makes `mobile-keyboard-layout.spec.ts` fail with a 52 px band.

## Gates

- `cd tests/e2e && npx playwright test mobile-keyboard-layout.spec.ts modal-mobile-viewport.spec.ts` (CI path, no emulator).
- Owner device checklist: `project_plans/review-queue-revamp/design/device-checklist.md`, rows K1 and K2.

## On-device diagnostic: `?kbdebug=1`

When the layout is wrong on a real phone and the emulator disagrees, open any page with `?kbdebug=1` (for example `https://<host>/review-queue?kbdebug=1`), focus the terminal so the keyboard opens, and screenshot the phone. The page draws a red line at the visual viewport's bottom (what Chrome says is visible), a lime line at `innerHeight`, a cyan line where our overlay frame ends (`--vv-top + --vv-height`), and a panel with `innerHeight`, `outerHeight`, `screen`, `visualViewport.height/offsetTop/pageTop/scale`, `devicePixelRatio`, `--keyboard-height`, `--vv-*`, `--safe-area-bottom`, the dialog's top..bottom and `navigator.virtualKeyboard.boundingRect`. Each change also ships one `[kbdebug]` line to `~/.stapler-squad/**/logs/staplersquad.log` (at most 20 per page load). If the black band sits below the red line, Chrome's reported visual viewport is shorter than the real visible area and no CSS keyed to it can fill the band.

## On-device lab: `?kbdebug=lab`

Use it when `?kbdebug=1` shows the dead band sits below `visualViewport` (so CSS keyed to it cannot fill it) and you need to know which API reports the true keyboard top. Open `https://<host>/review-queue?kbdebug=lab` (any page works), tap a mode button, then tap the input to open Gboard, and screenshot. Tapping a button keeps the input focused, so you can also switch modes with the keyboard already open.

| Control | What it does |
|---|---|
| `meta resizes-visual` / `resizes-content` / `overlays-content` | Rewrites `interactive-widget` in the viewport meta live (Chrome re-evaluates it; VERIFIED on emulator Chrome 113) |
| `vk.overlaysContent=true` / `false` | Sets `navigator.virtualKeyboard.overlaysContent` |
| `log now` | Ships a reading immediately |

Lines: red = visual viewport bottom, lime = `innerHeight`, magenta = `virtualKeyboard.boundingRect.top`, orange = `innerHeight - boundingRect.height`, cyan = our overlay frame. The panel shows `inner`, `outer`, `screen`, `availH`, `clientH`, `docClientH`, `vv` height/top/pageTop/scale, `dpr`, `vkBox`, and `zoom` (`screen.width / innerWidth`; only meaningful for Android page zoom, desktop browser zoom moves both sides). Each mode change, `geometrychange`, resize and focus change also ships one `[kbdebug-lab] ...` line (at most 60 per load) to `~/.stapler-squad/**/logs/staplersquad.log`: `grep -F '[kbdebug-lab]'`.

Owner steps: (1) as is, one screenshot per mode with the keyboard open; (2) repeat once at Chrome page zoom 100% (Chrome menu, Settings, Accessibility, Default zoom), because the 2026-12-20 phone reading had `zoom=0.67` (`innerWidth` 662 vs `screen.width` 444, `dpr` 1.632); (3) say which line sits on Gboard's top edge.

### Emulator reproduction of page zoom (2026-12-20)

On Chrome 113 (the image's), `echo "_ --disable-fre --no-first-run --enable-features=AccessibilityPageZoom,AccessibilityPageZoomEnhancements" > /data/local/tmp/chrome-command-line` after one launch with `--force-device-scale-factor=1.632` (apparently it left a 0.67 zoom stored for `localhost`; mechanism not confirmed) gave `inner=663x1240 outer=444x830 screen=444x961 dpr=1.632`, the same ratios as the owner's phone. With `wm size 1080x2342` and `wm density 390`, the keyboard-open reading was `vvH=775.7`, so the visual viewport bottom (775.7 CSS px x 1.632 + toolbar) sat on Gboard's top edge: no dead band. The dead band therefore does not reproduce under page zoom on Chrome 113; the owner's Chrome 159 is the unmodelled variable. One emulator finding: under zoom, `virtualKeyboard.boundingRect` had the right height (464) but a wrong `top` (77 instead of about 776), which is why the lab also draws the orange `innerHeight - height` line.

## The 2026-12-24 dead band: real-device numbers

PR #2139 (zero `--safe-area-bottom` while the keyboard is open) did not remove the band on the owner's phone. The live service log holds the phone's own `[viewport]` lines (`grep -h '\[viewport\]' ~/.stapler-squad/workspaces/*/logs/staplersquad.log`) and the owner's screenshot; together they place the gap (VERIFIED from those two sources, arithmetic by hand):

| Quantity | Value |
|---|---|
| `screen` 444x961 CSS, screenshot 1080 px wide | native density 2.432 px per CSS px |
| `innerWidth` 662, `devicePixelRatio` 1.632 | Chrome page zoom about 67%, so one CSS px is 1.632 device px |
| `innerHeight` 1119, keyboard closed `vv` 1119 | 1826 device px of layout viewport |
| keyboard open: `kb=413`, `vv.height` 706 | `vv` bottom at 320 (toolbar) + 706 x 1.632 = 1472 device px |
| screenshot: modal bottom ~1470, Gboard top ~1608 | the modal ends on `vv`'s bottom, 136 device px (83 CSS px) above the keyboard |
| log excerpt (2026-12-24 05:58, `[viewport] keyboard=open`) | `kb=413 screen=444x961 inner=662x1119 vv=662x706@1 dpr=1.632 touch=5`; `[kbdebug]` lines add `outer=444x961 availH=863 clientH=1119 safeBottomVar=0px vkRect=0..0 overlays=false` |
| `--safe-area-bottom` | 0 while open (the #2139 change works), `virtualKeyboard.boundingRect` 0..0, `overlaysContent=false` |

So no layer of ours contributes: the detail modal is sized from `--viewport-height` (= `vv.height`), ModalFrame from `--vv-height`/`--keyboard-height`, and both end exactly on `vv`'s bottom. The 136 px is Chrome's visual viewport being shorter than the area the keyboard leaves free. `tests/e2e/mobile-keyboard-layout.spec.ts` ("owner phone numbers") pins this at the owner's viewport (662x1119, dpr 1.632, 413 px keyboard): the dialog and a ModalFrame sheet end on `vv`'s bottom.

### The cause, from the phone's own `lvh` readings (2026-12-24, later the same day)

The `[viewport]` lines with `lvh/svh/dvh` shipped from the phone (`grep -h -F '[viewport]' ~/.stapler-squad/workspaces/*/logs/staplersquad.log | grep lvh=`, 127 lines). VERIFIED from those lines, arithmetic by hand:

| State | `innerHeight` | `vv.height` | `lvh` | `svh` / `dvh` |
|---|---|---|---|---|
| keyboard closed | 1119 | 1119 | 1323 | 1119 / 1119 |
| keyboard open, settled (`kb=413`) | 1119 | 706 (= 1119 - 413) | **1203** | 1119 / 1119 |

With the keyboard open `lvh - innerHeight` = 84 CSS px = 137 device px at dpr 1.632, against the 136 device px (83 CSS px) the screenshot shows between the modal's bottom (`vv`'s bottom) and Gboard's top. `lvh - keyboardHeight` (1203 - 413 = 790) is therefore where the free area ends, and Chrome's visual viewport stops 84 px short of it. Also seen with `kb=537` (`vv` 582, `lvh` still 1203): the same 84 px, so the extra does not depend on the keyboard's own height. Not verified: no log line has a dialog open (`dlgBottom=na` in all 127 `lvh=` lines; each event is logged by two sinks), so the equality with the on-screen dialog bottom rests on the screenshot, not on a `gap` reading; why Chrome 159 gives back only part of the browser controls' height when the keyboard hides them is not known.

Fix (this change): while the keyboard is open (`kb > 100`), `ViewportProvider` measures a hidden `100lvh` probe and publishes `--vv-bottom-extra = clamp(lvh - innerHeight, 0, 25% of innerHeight)`; it adds that to `--vv-height` and `--viewport-height` and subtracts it from `--keyboard-height`, so every overlay, docked sheet and `--viewport-height` page ends on the free area's bottom (`lib/viewport/keyboardExtra.ts`). The extra is 0 when the keyboard is closed (there `lvh - innerHeight` is just the browser controls: 204 here), under pinch zoom, on iOS (UA or touch-capable `MacIntel`; there the gap is the toolbar), when `lvh <= innerHeight` (desktop, the emulator's Chrome 113), and when it is not smaller than the reported keyboard height (an inconsistent reading). It is re-measured on window resize and 800 ms after the keyboard opens as a safety net (INFERRED need: in the phone's lines `lvh` was already 1203 on the first open line). The guard that drops an extra above half the keyboard height comes from the phone's own transient `inner=1323 vv=1119 lvh=1527 kb=204` line (browser controls hiding, not a keyboard), where extra would equal kb.

Status: the cause is VERIFIED from the logs; that the fix closes the band on the phone is NOT yet verified. CI proves the CSS follows the published extra by overriding what the `100lvh` probe reads (Chromium reports `lvh == innerHeight`); it cannot show that Chrome 159 reports 1203.

Next reading to ask the owner for: open any modal, open Gboard, wait one second; the `[viewport] settled` line should show `extra=84`, `dlgBottom` 84 more than `vvBottom`, and `gap=0`. `gap` is now `vvBottom + extra - dlgBottom`. A screenshot with no band confirms it.

### Reading the next report

The `[viewport]` line (shipped once on each keyboard transition, plus `[viewport] settled` 800 ms after an open) now also carries `outer`, `zoom` (`screen.width / innerWidth`; only meaningful for Android page zoom, desktop browser zoom moves both sides), `vk=<top>/<height>` (`virtualKeyboard.boundingRect`, `+o` when `overlaysContent`), `lvh/svh/dvh` (heights of 100lvh/100svh/100dvh), `dlgBottom` (last labelled `[role=dialog][aria-label]` with a box, in DOM order), `vvBottom`, `extra` (`--vv-bottom-extra`) and `gap` (`vvBottom + extra - dlgBottom`):

```
grep -h '\[viewport\]' ~/.stapler-squad/workspaces/*/logs/staplersquad.log | grep -E 'keyboard=open|settled' | tail
```

- `gap` not 0: a layer of ours; look at the padding the dialog has.
- `gap=0` and a band in the screenshot: the free area ends lower than `vvBottom + extra`; compare `lvh`, `innerHeight` and the band (see the section above).
- `vk` height while `overlaysContent=false` is expected to be `0/0`; the `?kbdebug=lab` button `vk.overlaysContent=true` is the way to read the keyboard rectangle (its `top` is wrong under zoom on Chrome 113; the height was right).
