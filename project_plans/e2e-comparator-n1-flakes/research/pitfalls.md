# Pitfalls

Static reading only; no tests, Playwright or servers were run. Line numbers are from the working tree on 2026-12-12, which already holds an uncommitted criterion-0 edit to the comparator and its test.

## 1. Criterion 0: single-run flaky failure becomes `warn`

Change: `scripts/e2e-baseline-compare.ts:360-362`. Baseline has 66 `flaky` (spec, project, title) entries (counted from `next-e2e-baseline.json`).

**Masked**
- A real, deterministic regression in any of the 66 never gates CI. CI passes one report (`.github/workflows/build.yml:759-762`), so `n` is always 1 there. The `fail` branch is reachable only with 2+ reports.
- It is never reconfirmed either: `selectCandidates` takes only `fail` findings with a `project` (`scripts/e2e-confirm.ts:65`), and even a rerun that failed again would merge into one report and still warn.
- Serial siblings vanish too. `countedRootGroups` still counts `flaky` roots (`e2e-baseline-compare.ts:302-307`), so a skipped `pass` sibling is classed `cascade` and dropped (`:176`, `:316`), although its root no longer gates. That breaks the stated rule that the root must be a gate finding (`:174-175`). The new FL1c test locks this in.

**Options** (criterion 0 as written needs the first)
- Accept it, and say so in the warn message or triage notes. Optionally report the cascaded siblings.
- Alternative that changes criterion 0: keep `fail`, add `project: b.project`, and let the confirm rerun clear load flakes. A real regression then stays red.
- Do not simply drop `flaky` from `countedRootGroups` at N=1: skipped siblings would then `fail`, and confirm cannot rerun them (`e2e-confirm.ts:74`), so the build is red again.

**Unaffected**
- Expected-diff shrink: `expectedDiffSeen` is set before the threshold (`:348-349`), and listed entries return `report` before the new branch (`:357`). The list is empty today (`bun-expected-diff.json`). Existing gap: a listed `flaky` entry that now passes is never flagged.
- `e2e-confirm.test.ts` builds only `pass` baselines. F2 passes 3 reports and still fails; Z3 (1/3) still warns. Only the `f2` and `z3` fixture baselines contain `flaky`. Old FL1 asserted exit 1 and is already rewritten.
- A `flaky` test with no results or only `skipped` was already silent (`:345`), unchanged.
- Stale comment: `:405-406` says flaky specs "already gate on the final status".

**Premise:** `5K lines/sec` is class `fail` for `chromium` and `chromium-dom`, so criterion 5's "retains class flaky" is false.

## 2. `hardFailBanner_...` Retry alert never appears

**Most likely cause (inferred from code): the test closes the socket before the terminal has connected.**
- The test waits only for `activeWs != null` (`terminal-resync-banner.spec.ts:233-241`), which is set when the route handler runs, before any server frame.
- The alert needs `showReconnectBanner && isHardFailed` (`TerminalOutput.tsx:2344`).
- `showReconnectBanner` is never set unless the pane had connected once (`TerminalOutput.tsx:1346-1360`).
- `isConnected` turns true only on the first stream message (`useTerminalStream.ts:486-501`).

So an early 4004 has two outcomes, and neither can show the alert:
- **Before the header frame:** the transport throws `Code.Unknown` with no `ws-close-code` metadata (`websocket-transport.ts:384-396`; `backoff.ts:59-60`, `112-119`). It counts as retriable: no hard fail, silent reconnect.
- **After the header, before the first message:** hard fail is set (`websocket-transport.ts:259-262`, `useTerminalStream.ts:664-667`), but the banner is suppressed. Only the toolbar shows "Terminal unavailable" (`TerminalOutput.tsx:2054`).

A retry passing fits a timing race. The second outcome is also a product gap: a hard fail on first connect offers no Retry in the pane.

**Consequence for criterion 2:** raising the alert timeout to 15s will not fix this; the alert never renders. Before `close()`, wait for the toolbar's exact text "Connected" (`TerminalOutput.tsx:2037-2040`), which implies `isConnected`.

**Stale or replaced socket: less likely (inferred).**
- `activeWs` is overwritten on each connection (`spec:220-222`) and read right before `close`.
- Shell panes mount only once activated (`SessionDetailView.tsx:619-628`), so test 1's leftover shell tabs should not open sockets on a fresh page, unless a shell tab is restored as active.

**Not verified:** no CI trace or log was inspected. To confirm, look in a failing trace for a `[stream-disconnect]` line (`useTerminalStream.ts:693-697`): `hardFailed=false` means the first outcome, `hardFailed=true` with no earlier "Connection established" means the second.

**Gate exposure:** this test is `flaky` for `chromium` but `pass` for `chromium-dom`, so criterion 0 does not cover the latter.
