"use client";

import { useCallback, useEffect, useRef } from "react";
import type { RefObject } from "react";
import { useShortcut } from "@/lib/shortcuts/useShortcut";
import { registry, isInputElement } from "@/lib/shortcuts/shortcutRegistry";
import { commandBarController } from "@/lib/shortcuts/commandBarController";
import type { WindowSwitchTrigger } from "./useWindowFocusMemory";
import type { NamedWindow, WindowId } from "./windowTypes";

/**
 * useWindowShortcuts — tmux-style leader-key window switcher.
 *
 * Alt+W arms a leader mode for LEADER_TIMEOUT_MS, during which 1-9/n/p/,/o/Escape
 * are dynamically registered as follow-ups (Task 3.3.1a/b). Alt+W was chosen
 * over any Ctrl-based leader (Ctrl+B, tmux's actual default prefix, or Ctrl+A,
 * its common screen/remap alternative) specifically because this app displays
 * live tmux-backed terminal sessions in panes: a Ctrl-based leader risks arming
 * this app's outer leader mode whenever the user sends a real tmux prefix
 * keystroke into a pane, silently hijacking their very next keystroke before it
 * reaches the terminal (see pre-mortem.md P1 #1 / Failure Mode #1). Alt sidesteps
 * that whole collision class rather than trading one Ctrl+<letter> for another
 * that might also be someone's tmux remap.
 *
 * Task 3.3.2a — manually testing Alt+W across Chrome/Firefox/Edge/Safari x
 * Windows/macOS/Linux for Alt-as-menu-accelerator or other browser-chrome/OS
 * reservations — is a REQUIRED human follow-up step that could NOT be
 * performed here: this implementation ran in a sandboxed coding environment
 * with no real browser/OS matrix available. Alt+W is left registered as the
 * plan's chosen default below, NOT yet verified collision-free. If that manual
 * spike finds a collision on any target combination, the fallback is
 * Alt+Shift+W — the same escape-hatch pattern usePaneShortcuts.ts already uses
 * for Ctrl+- (documented fallback: Ctrl+Shift+H) — and the only change needed
 * is the `key`/`modifiers` passed to the `useShortcut("window.leader", ...)`
 * call below.
 */

const noop = () => {};

const LEADER_TIMEOUT_MS = 3000;

const DIGIT_KEYS = ["1", "2", "3", "4", "5", "6", "7", "8", "9"] as const;

/** Every key the leader recognizes as a follow-up once armed. */
const FOLLOWUP_KEYS = new Set<string>([...DIGIT_KEYS, "n", "p", ",", "o", "Escape"]);

/** Mutable state threaded through the module-level leader functions below. */
interface LeaderRefs {
  windows: RefObject<NamedWindow[]>;
  currentWindowId: RefObject<WindowId>;
  switchToWindow: RefObject<(id: WindowId, trigger?: WindowSwitchTrigger) => void>;
  onRenameRequest: RefObject<(id: WindowId) => void>;
  onOverviewRequest: RefObject<() => void>;
  followupCleanups: RefObject<Array<() => void>>;
  timeout: RefObject<ReturnType<typeof setTimeout> | null>;
  catchAllListener: RefObject<((e: KeyboardEvent) => void) | null>;
}

function disarmLeader(refs: LeaderRefs): void {
  for (const cleanup of refs.followupCleanups.current) cleanup();
  refs.followupCleanups.current = [];
  if (refs.timeout.current !== null) {
    clearTimeout(refs.timeout.current);
    refs.timeout.current = null;
  }
  if (refs.catchAllListener.current !== null) {
    document.removeEventListener("keydown", refs.catchAllListener.current, true);
    refs.catchAllListener.current = null;
  }
}

function switchToOneIndexed(refs: LeaderRefs, oneIndexedPosition: number): void {
  const target = refs.windows.current[oneIndexedPosition - 1];
  if (target) refs.switchToWindow.current(target.id, "leader");
}

function cycle(refs: LeaderRefs, delta: 1 | -1): void {
  const list = refs.windows.current;
  if (list.length === 0) return;
  const currentIndex = list.findIndex((w) => w.id === refs.currentWindowId.current);
  const base = currentIndex === -1 ? 0 : currentIndex;
  const nextIndex = (base + delta + list.length) % list.length;
  refs.switchToWindow.current(list[nextIndex].id, "leader");
}

function registerFollowup(refs: LeaderRefs, id: string, key: string, action: () => void): void {
  refs.followupCleanups.current.push(
    registry.register(id, {
      key,
      label: `Workspace leader: ${key}`,
      context: "global",
      hidden: true,
      action: () => {
        action();
        disarmLeader(refs);
      },
    })
  );
}

function registerDigitFollowups(refs: LeaderRefs): void {
  DIGIT_KEYS.forEach((key, index) => {
    const oneIndexedPosition = index + 1;
    registerFollowup(refs, `window.leader.${key}`, key, () => switchToOneIndexed(refs, oneIndexedPosition));
  });
}

function registerNavigationFollowups(refs: LeaderRefs): void {
  registerFollowup(refs, "window.leader.next", "n", () => cycle(refs, 1));
  registerFollowup(refs, "window.leader.prev", "p", () => cycle(refs, -1));
  registerFollowup(refs, "window.leader.rename", ",", () =>
    refs.onRenameRequest.current(refs.currentWindowId.current)
  );
  registerFollowup(refs, "window.leader.overview", "o", () => refs.onOverviewRequest.current());
  // Escape disarms with no other action.
  registerFollowup(refs, "window.leader.cancel", "Escape", () => {});
}

function armCatchAllListener(refs: LeaderRefs): void {
  // Watches every keydown while armed, purely to catch an unrecognized
  // follow-up key and disarm before the registry's own bubble-phase dispatch
  // runs (capture phase always fires first). Deregistering the follow-ups
  // here means the registry's dispatch loop then finds nothing to match, so
  // it never calls preventDefault -- the keystroke is left unconsumed for
  // whatever else (e.g. a terminal pane) would normally receive it.
  const onAnyKeyWhileArmed = (e: KeyboardEvent) => {
    // A followup-shaped keystroke (e.g. "1" or "n") typed into a focused
    // input/textarea/contenteditable never reaches a followup action —
    // ShortcutRegistry.dispatch's own isInputElement guard no-ops it — but
    // without this check it also wouldn't disarm here, leaving the leader
    // (and its registry entries for every digit/n/p/,/Escape) armed for up
    // to LEADER_TIMEOUT_MS after the user has moved on to typing elsewhere.
    const hasModifier = e.metaKey || e.ctrlKey || e.altKey;
    const typedIntoInput = !hasModifier && isInputElement(e.target);
    if (typedIntoInput || !FOLLOWUP_KEYS.has(e.key)) {
      disarmLeader(refs);
    }
  };
  refs.catchAllListener.current = onAnyKeyWhileArmed;
  document.addEventListener("keydown", onAnyKeyWhileArmed, true);
}

function armLeader(refs: LeaderRefs): void {
  // A second Alt+W while already armed starts a fresh sequence rather than
  // stacking duplicate registrations.
  disarmLeader(refs);
  registerDigitFollowups(refs);
  registerNavigationFollowups(refs);
  armCatchAllListener(refs);
  refs.timeout.current = setTimeout(() => disarmLeader(refs), LEADER_TIMEOUT_MS);
}

/**
 * Builds the LeaderRefs bundle. Rebuilt each render, but every property
 * points at the same persistent ref object across renders, so closures
 * capturing the returned bundle never go stale.
 */
function useLeaderRefs(
  windows: NamedWindow[],
  currentWindowId: WindowId,
  switchToWindow: (id: WindowId, trigger?: WindowSwitchTrigger) => void,
  onRenameRequest: (id: WindowId) => void,
  onOverviewRequest: () => void
): LeaderRefs {
  const windowsRef = useRef(windows);
  windowsRef.current = windows;
  const currentWindowIdRef = useRef(currentWindowId);
  currentWindowIdRef.current = currentWindowId;
  const switchToWindowRef = useRef(switchToWindow);
  switchToWindowRef.current = switchToWindow;
  const onRenameRequestRef = useRef(onRenameRequest);
  onRenameRequestRef.current = onRenameRequest;
  const onOverviewRequestRef = useRef(onOverviewRequest);
  onOverviewRequestRef.current = onOverviewRequest;
  const followupCleanupsRef = useRef<Array<() => void>>([]);
  const timeoutRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const catchAllListenerRef = useRef<((e: KeyboardEvent) => void) | null>(null);

  return {
    windows: windowsRef,
    currentWindowId: currentWindowIdRef,
    switchToWindow: switchToWindowRef,
    onRenameRequest: onRenameRequestRef,
    onOverviewRequest: onOverviewRequestRef,
    followupCleanups: followupCleanupsRef,
    timeout: timeoutRef,
    catchAllListener: catchAllListenerRef,
  };
}

export function useWindowShortcuts(
  windows: NamedWindow[],
  currentWindowId: WindowId,
  switchToWindow: (id: WindowId, trigger?: WindowSwitchTrigger) => void,
  onRenameRequest: (id: WindowId) => void,
  onOverviewRequest: () => void = noop
): void {
  const refs = useLeaderRefs(windows, currentWindowId, switchToWindow, onRenameRequest, onOverviewRequest);

  // Alt+W is an alias for the command bar's `w` branch. The legacy leader
  // below only arms when no bar is mounted (or a modal is open), which keeps
  // this hook usable standalone (and its unit tests meaningful).
  const handleArmLeader = useCallback(() => {
    if (!commandBarController.open(["w"])) armLeader(refs);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    return () => disarmLeader(refs);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // The same actions as sequence bindings, so the command bar lists them under `w`.
  useEffect(() => {
    const defs: Array<[string, string, string[], () => void]> = [
      ...DIGIT_KEYS.map((key, i): [string, string, string[], () => void] => [
        `window.seq.${key}`,
        `Switch to workspace ${key}`,
        ["w", key],
        () => switchToOneIndexed(refs, i + 1),
      ]),
      ["window.seq.next", "Next workspace", ["w", "n"], () => cycle(refs, 1)],
      ["window.seq.prev", "Previous workspace", ["w", "p"], () => cycle(refs, -1)],
      ["window.seq.overview", "Workspace overview", ["w", "o"], () => refs.onOverviewRequest.current()],
      ["window.seq.rename", "Rename workspace", ["w", ","], () => refs.onRenameRequest.current(refs.currentWindowId.current)],
    ];
    const cleanups = defs.map(([id, label, sequence, action]) =>
      registry.register(id, { label, context: "global", sequence, group: "Workspaces", action })
    );
    return () => cleanups.forEach((c) => c());
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useShortcut("window.leader", {
    key: "w",
    code: "KeyW",
    modifiers: { alt: true },
    label: "Workspace leader key",
    context: "global",
    action: handleArmLeader,
  });
}
