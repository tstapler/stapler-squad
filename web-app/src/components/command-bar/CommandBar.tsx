// +feature: command-bar
"use client";

import { useCallback, useEffect, useId, useLayoutEffect, useMemo, useReducer, useRef, useState, useSyncExternalStore } from "react";
import { createPortal } from "react-dom";
import { registry } from "@/lib/shortcuts/shortcutRegistry";
import { chordMatches, formatLeader, getLeaderConfig, getLeaderIdleMs, LEADER_CONFIG_EVENT } from "@/lib/shortcuts/leaderConfig";
import { useFocusTrap } from "@/lib/hooks/useFocusTrap";
import { commandBarController } from "@/lib/shortcuts/commandBarController";
import {
  barReducer,
  childrenAt,
  CLOSED_STATE,
  filterRows,
  interpretKey,
  isFuzzy,
  paletteRows,
  pathLabel,
  ROW_HEIGHT_PX,
  LIST_MAX_HEIGHT_PX,
  virtualWindow,
  VIRTUALIZE_THRESHOLD,
  type PaletteRow,
  type Row,
} from "./commandBarState";
import * as styles from "./CommandBar.css";

/**
 * The notification tray is a permanent, non-modal role="dialog" (closed it stays
 * in the DOM with data-state="closed"; open it deliberately leaves the page
 * usable), so it never blocks the leader.
 */
const NON_BLOCKING_DIALOG = '[data-testid="notification-tray"]';

function isBlockingDialog(d: HTMLElement): boolean {
  if (d.hidden || d.matches(NON_BLOCKING_DIALOG)) return false;
  if (d.getAttribute("data-state") === "closed") return false;
  if (d.closest('[aria-hidden="true"], [inert]')) return false;
  return typeof d.checkVisibility === "function" ? d.checkVisibility() : true;
}

function hasOpenDialog(): boolean {
  const dialogs = document.querySelectorAll<HTMLElement>('[role="dialog"], [role="alertdialog"]');
  return Array.from(dialogs).some(isBlockingDialog);
}

/**
 * Leader-key command bar: which-key menu after the leader, switching to a fuzzy
 * palette when a non-bound character is typed. Both views are generated from the
 * shortcut registry. Mount once (CockpitShell).
 *
 * The leader listener runs in the capture phase and consumes the event, so a
 * focused terminal (xterm) never sees the chord or any key while the bar is open.
 */
export function CommandBar() {
  const [state, dispatch] = useReducer(barReducer, CLOSED_STATE);
  const [, rerenderForLeaderConfig] = useReducer((n: number) => n + 1, 0);
  const [mounted, setMounted] = useState(false);
  const [scrollTop, setScrollTop] = useState(0);
  const dialogRef = useRef<HTMLDivElement>(null);
  const listRef = useRef<HTMLUListElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const triggerRef = useRef<HTMLElement | null>(null);
  const stateRef = useRef(state);
  stateRef.current = state;
  const rowsRef = useRef<Row[]>([]);
  const listboxId = useId();

  useEffect(() => {
    setMounted(true);
    // Readiness marker: the capture listener below is attached by this point.
    document.body.dataset.commandBarReady = "true";
    return () => {
      delete document.body.dataset.commandBarReady;
    };
  }, []);

  const openBar = useCallback((path: string[]): boolean => {
    if (stateRef.current.open) return true;
    if (hasOpenDialog()) return false;
    const active = document.activeElement;
    triggerRef.current = active instanceof HTMLElement && active !== document.body ? active : null;
    if (path.length > 0) registry.resolveLazy(path);
    dispatch({ type: "open", path });
    return true;
  }, []);

  const closeBar = useCallback(() => dispatch({ type: "close" }), []);

  useEffect(() => commandBarController.attach(openBar), [openBar]);

  useEffect(() => {
    if (!state.open) registry.releaseLazy();
  }, [state.open]);

  const fuzzy = isFuzzy(state);
  const tree = useSyncExternalStore(registry.subscribe, registry.getTree, registry.getTree);
  const palette = useSyncExternalStore(registry.subscribe, registry.getPalette, registry.getPalette);

  const rows: Row[] = useMemo(() => {
    if (!state.open) return [];
    if (fuzzy) {
      return filterRows(paletteRows(palette), state.query).map((r: PaletteRow) => ({
        id: r.id, label: r.label, group: r.group, keys: r.keys, run: r.run,
      }));
    }
    return childrenAt(tree, state.path).map((n) => ({
      id: `${state.path.join(".")}.${n.key}`,
      label: n.label,
      group: "",
      keys: [n.key],
      branchKey: n.shortcut ? undefined : n.key,
      run: n.shortcut?.action,
    }));
  }, [state.open, state.path, state.query, fuzzy, tree, palette]);
  rowsRef.current = rows;

  // Rows change live, so the highlight stays on the same command, not the same position.
  const highlightRef = useRef<{ rows: Row[]; view: string; id?: string }>({ rows, view: "" });
  useLayoutEffect(() => {
    const prev = highlightRef.current;
    const view = `${state.path.join(" ")}\n${state.query}`;
    const moved = prev.rows !== rows && prev.view === view ? rows.findIndex((r) => r.id === prev.id) : -1;
    const index = Math.max(0, Math.min(moved >= 0 ? moved : state.activeIndex, rows.length - 1));
    highlightRef.current = { rows, view, id: rows[index]?.id };
    if (index !== state.activeIndex) dispatch({ type: "follow", index });
  }, [rows, state.path, state.query, state.activeIndex]);

  const execute = useCallback((row: Row) => {
    if (row.branchKey !== undefined) {
      registry.resolveLazy([...stateRef.current.path, row.branchKey]);
      dispatch({ type: "descend", key: row.branchKey });
      return;
    }
    dispatch({ type: "close" });
    // After close commits, so focus is restored before the action (which may open its own dialog).
    if (row.run) setTimeout(row.run, 0);
  }, []);

  // Capture-phase keyboard handling: one listener for arm + all in-bar keys.
  useEffect(() => {
    const consume = (e: KeyboardEvent) => {
      e.preventDefault();
      e.stopPropagation();
      e.stopImmediatePropagation();
    };

    const onKeyDown = (e: KeyboardEvent) => {
      const cfg = getLeaderConfig();
      const s = stateRef.current;

      // A held chord auto-repeats: swallow the repeats instead of toggling the bar open/closed.
      if (e.repeat && cfg.enabled && chordMatches(e, cfg.chord)) {
        consume(e);
        return;
      }

      if (!s.open) {
        if (!cfg.enabled || !chordMatches(e, cfg.chord)) return;
        // IME composition or an open modal: the leader is a no-op and the key passes through.
        if (e.isComposing || e.keyCode === 229 || hasOpenDialog()) return;
        consume(e);
        openBar([]);
        return;
      }

      if (e.isComposing || e.keyCode === 229) return; // let the IME reach the input
      // Tab stays native so useFocusTrap can cycle the bar's own controls; it can only move focus within the dialog.
      if (e.key === "Tab") return;

      // Enter/Space on the bar's own Back/Close buttons must activate them, not run the active row.
      // Stopping propagation (without preventDefault) keeps the key from the PTY and registry.
      const target = e.target as HTMLElement | null;
      if ((e.key === "Enter" || e.key === " ") && target?.closest?.("button")) {
        e.stopPropagation();
        e.stopImmediatePropagation();
        return;
      }

      if (e.repeat && e.key === "Escape") {
        consume(e);
        return;
      }
      if (cfg.enabled && chordMatches(e, cfg.chord)) {
        consume(e);
        dispatch({ type: "close" });
        return;
      }

      const outcome = interpretKey(e, s, rowsRef.current, registry.getTree());
      if (outcome.type === "none" && target === inputRef.current) {
        // Native editing keys in the query input (Ctrl+V/A, arrows, Delete, AltGr): keep the default
        // action but never let the key propagate to the PTY or registry.
        e.stopPropagation();
        e.stopImmediatePropagation();
        return;
      }
      consume(e);
      if (outcome.type === "action") dispatch(outcome.action);
      else if (outcome.type === "execute") execute(outcome.row);
      else if (outcome.type === "seedQuery") {
        registry.resolveLazy([]);
        dispatch({ type: "setQuery", query: s.query + outcome.char });
      }
    };

    const onLeaderConfigChange = () => rerenderForLeaderConfig();
    document.addEventListener("keydown", onKeyDown, true);
    window.addEventListener(LEADER_CONFIG_EVENT, onLeaderConfigChange);
    return () => {
      document.removeEventListener("keydown", onKeyDown, true);
      window.removeEventListener(LEADER_CONFIG_EVENT, onLeaderConfigChange);
    };
  }, [openBar, execute]);

  useFocusTrap(dialogRef, state.open && mounted, triggerRef);

  // Idle auto-close (no action), restarted by any interaction.
  useEffect(() => {
    if (!state.open) return;
    const t = setTimeout(closeBar, getLeaderIdleMs());
    return () => clearTimeout(t);
  }, [state.open, state.path, state.query, state.moves, state.helpOpen, closeBar]);

  // The combobox input owns focus (aria-activedescendant points from it); the
  // trap would otherwise land on the Back button when opened at a sub-level.
  useEffect(() => {
    if (state.open && mounted) inputRef.current?.focus();
  }, [state.open, mounted, state.path]);

  // Read on notify, before React re-renders: a shrinking list gets scrollTop capped, hiding where the highlight was.
  const highlightOnScreenRef = useRef(false);
  useEffect(
    () =>
      registry.subscribe(() => {
        const el = listRef.current;
        if (!el) return;
        const top = stateRef.current.activeIndex * ROW_HEIGHT_PX;
        highlightOnScreenRef.current = top >= el.scrollTop && top + ROW_HEIGHT_PX <= el.scrollTop + el.clientHeight;
      }),
    [],
  );

  // Keep the active row visible (also required once the list is virtualised).
  const scrollKeyRef = useRef("");
  useEffect(() => {
    const el = listRef.current;
    const scrollKey = `${state.moves}\n${state.path.join(" ")}\n${state.query}`;
    const liveUpdate = scrollKeyRef.current === scrollKey;
    scrollKeyRef.current = scrollKey;
    if (!el || !state.open) return;
    // A live list update only keeps an on-screen highlight on screen; it never undoes a wheel scroll.
    if (liveUpdate && !highlightOnScreenRef.current) return;
    const top = state.activeIndex * ROW_HEIGHT_PX;
    if (top < el.scrollTop) el.scrollTop = top;
    else if (top + ROW_HEIGHT_PX > el.scrollTop + el.clientHeight && el.clientHeight > 0) {
      el.scrollTop = top + ROW_HEIGHT_PX - el.clientHeight;
    }
  }, [state.activeIndex, state.moves, state.open, state.path, state.query]);

  if (!mounted || !state.open) return null;

  const total = rows.length;
  const virtual = total > VIRTUALIZE_THRESHOLD;
  const win = virtualWindow(total, scrollTop, LIST_MAX_HEIGHT_PX, ROW_HEIGHT_PX, state.activeIndex);
  const visible = rows.slice(win.start, win.end);
  const optionId = (i: number) => `${listboxId}-opt-${i}`;
  const breadcrumb = state.path.length > 0 ? `${pathLabel(tree, state.path)} › ${state.path.join(" ")}` : "";
  const leaderCfg = getLeaderConfig();

  return createPortal(
    <div
      className={styles.backdrop}
      data-testid="command-bar-backdrop"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) closeBar();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label="Command bar"
        className={styles.dialog}
        data-testid="command-bar"
        data-mode={fuzzy ? "fuzzy" : "whichkey"}
      >
        <div className={styles.header}>
          {state.path.length > 0 && !fuzzy && (
            <button type="button" className={styles.iconButton} aria-label="Back one level" onClick={() => dispatch({ type: "back" })}>
              {/* analytics-exempt */}
              ←
            </button>
          )}
          <input
            ref={inputRef}
            className={styles.searchInput}
            role="combobox"
            aria-expanded={total > 0}
            aria-controls={total > 0 ? listboxId : undefined}
            aria-activedescendant={total > 0 ? optionId(state.activeIndex) : undefined}
            aria-autocomplete="list"
            aria-label="Search commands"
            placeholder={fuzzy ? "" : "Press a key, or type to search…"}
            value={state.query}
            onChange={(e) => dispatch({ type: "setQuery", query: e.target.value })}
            data-testid="command-bar-input"
            autoComplete="off"
            spellCheck={false}
          />
          <button type="button" className={styles.iconButton} aria-label="Close command bar" onClick={closeBar} data-testid="command-bar-close">
            {/* analytics-exempt */}
            ✕
          </button>
        </div>
        {breadcrumb && <div className={styles.breadcrumb} data-testid="command-bar-path">{breadcrumb}</div>}
        {total === 0 ? (
          <div className={styles.empty}>No matching commands</div>
        ) : (
          <ul
            ref={listRef}
            id={listboxId}
            role="listbox"
            aria-label={fuzzy ? "Matching commands" : "Next keys"}
            className={styles.list}
            onMouseDown={(e) => e.preventDefault()}
            onScroll={virtual ? (e) => setScrollTop(e.currentTarget.scrollTop) : undefined}
            data-testid="command-bar-list"
          >
            {virtual && win.padTop > 0 && <li aria-hidden="true" style={{ height: win.padTop }} />}
            {visible.map((row, i) => {
              const index = win.start + i;
              return (
                <li
                  key={row.id}
                  id={optionId(index)}
                  role="option"
                  aria-selected={index === state.activeIndex}
                  aria-setsize={total}
                  aria-posinset={index + 1}
                  className={styles.row}
                  data-testid="command-bar-item"
                  data-action-id={row.id}
                  onMouseMove={() => index !== stateRef.current.activeIndex && dispatch({ type: "setActive", index })}
                  onClick={() => execute(row)}
                >
                  <span className={styles.keys}>
                    {row.keys.map((k, ki) => (
                      <kbd key={ki} className={styles.keyCap}>{k}</kbd>
                    ))}
                  </span>
                  <span className={styles.rowLabel}>{row.label}</span>
                  {row.group && <span className={styles.rowGroup}>{row.group}</span>}
                  {row.branchKey !== undefined && <span aria-hidden="true">›</span>}
                </li>
              );
            })}
            {virtual && win.padBottom > 0 && <li aria-hidden="true" style={{ height: win.padBottom }} />}
          </ul>
        )}
        {state.helpOpen && (
          <div className={styles.help} data-testid="command-bar-help" role="note">
            <div>Keys at this level: {rows.map((r) => `${r.keys.join(" ")} ${r.label}`).join(", ") || "none"}.</div>
            <div>j / k or ↑ / ↓ move · Enter runs · Esc goes back (closes at the top) · type to search · ? toggles this help.</div>
            <div>Leader: {formatLeader(leaderCfg)}</div>
          </div>
        )}
        <div className={styles.srOnly} aria-live="polite" role="status">
          {fuzzy ? `${total} matching commands` : breadcrumb ? `${breadcrumb}, ${total} keys` : `${total} groups`}
        </div>
      </div>
    </div>,
    document.body,
  );
}
