"use client";
// +feature: review-queue

import { useCallback, useRef, useState, type ReactNode, type RefObject } from "react";
import { useCoarsePointer } from "@/lib/hooks/useCoarsePointer";
import { useMediaQuery } from "@/lib/hooks/useMediaQuery";
import { AskPanel } from "./AskPanel";
import { QueueActionTray } from "./QueueActionTray";
import { QueueDecisionActions } from "./QueueDecisionActions";
import { QueueDetailHeader } from "./QueueDetailHeader";
import { QueueTerminalState } from "./QueueTerminalState";
import { WIDE_DETAIL_QUERY } from "./queueDetailMode";
import type { QueueDetailConfig } from "./queueDetail";
import { useSuppressTouchTerminalFocus } from "./useSuppressTouchTerminalFocus";

interface Context {
  sessionId: string;
  title: string;
  position: number;
  total: number;
  onClose: () => void;
  onMore: () => void;
  moreRef: RefObject<HTMLButtonElement | null>;
  onPrevious?: () => void;
  onNext?: () => void;
  containerRef: RefObject<HTMLElement | null>;
  activeTab: string;
}

/** Collapsed, not display:none: the toast dock reads this row's position, which a hidden row would report as 0. */
export const COLLAPSED_BAND_STYLE = { height: 0, overflow: "hidden", visibility: "hidden" } as const;

export interface QueueDetailView {
  header: ReactNode;
  askPanel: ReactNode;
  tray: ReactNode;
  /** False in ask-first mode until the operator opens the terminal; the terminal pool must not mount before. */
  terminalGateOpen: boolean;
  /** The tab band is collapsed in queue detail until Details is pressed. */
  tabsHidden: boolean;
  /** Ask-first with the terminal not opened: the ask panel takes the whole detail and the tab content collapses. */
  askFills: boolean;
}

/**
 * Builds the queue-specific pieces `SessionDetailView` splices in (compact header, ask panel, phone tray,
 * terminal gate). With no config it returns the legacy answer for every field, so callers need no branching.
 */
export function useQueueDetailView(cfg: QueueDetailConfig | undefined, ctx: Context): QueueDetailView {
  const wide = useMediaQuery(WIDE_DETAIL_QUERY);
  const coarse = useCoarsePointer();
  const [userOpened, setUserOpened] = useState(false);
  const [tabsExpanded, setTabsExpanded] = useState(false);
  const toggleTabs = useCallback(() => setTabsExpanded((v) => !v), []);
  const openTerminal = useCallback(() => {
    setUserOpened(true);
    cfg?.onOpenTerminal();
  }, [cfg]);
  useSuppressTouchTerminalFocus(ctx.containerRef, !!cfg && (coarse || wide)); // wide = the desktop pane: the list keeps keyboard focus

  if (!cfg) return { header: null, askPanel: null, tray: null, terminalGateOpen: true, tabsHidden: false, askFills: false };

  const gateOpen = cfg.mode !== "ask" || userOpened;
  const askFills = !gateOpen && ctx.activeTab === "terminal";
  const terminalSlot = <QueueTerminalState sessionId={ctx.sessionId} opened={gateOpen} onOpen={openTerminal} />;
  const showTray = !wide;
  return {
    header: (
      <QueueDetailHeader
        ref={ctx.moreRef}
        title={ctx.title}
        position={ctx.position}
        total={ctx.total}
        onClose={ctx.onClose}
        onMore={ctx.onMore}
        tabsExpanded={tabsExpanded}
        onToggleTabs={toggleTabs}
        onPrevious={showTray ? undefined : ctx.onPrevious}
        onNext={showTray ? undefined : ctx.onNext}
      />
    ),
    askPanel: (
      <AskPanel
        item={cfg.item}
        fill={askFills}
        actions={showTray ? undefined : <QueueDecisionActions item={cfg.item} api={cfg.decisions} />}
        terminalSlot={terminalSlot}
      />
    ),
    tray: showTray && ctx.onPrevious && ctx.onNext ? (
      <QueueActionTray
        item={cfg.item}
        api={cfg.decisions}
        position={ctx.position}
        total={ctx.total}
        nextTitle={cfg.nextTitle}
        onPrevious={ctx.onPrevious}
        onNext={ctx.onNext}
      />
    ) : null,
    terminalGateOpen: gateOpen,
    tabsHidden: !tabsExpanded,
    askFills,
  };
}
