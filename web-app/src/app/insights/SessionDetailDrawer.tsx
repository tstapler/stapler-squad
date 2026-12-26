// +feature: insights-dashboard
"use client";

import { useRef } from "react";
import { ModalBlurb, ModalFrame } from "@/components/ui/ModalFrame";
import { Link } from "@/lib/nav";
import type { SessionTokenSummary } from "@/gen/session/v1/insights_pb";
import type { BacklogIndexEntry } from "@/lib/hooks/useBacklogService";
import {
  drawerBody,
  drawerHeader,
  drawerTitle,
  sessionIdChip,
  closeButton,
  srOnly,
  openFullPageLink,
} from "./SessionDetailDrawer.css";
import { shortId } from "./insightsFormatters";
import { useSessionTurnTimeline } from "@/lib/hooks/useInsightsService";
import { SessionDetailContent } from "./SessionDetailContent";

interface Props {
  session: SessionTokenSummary | null;
  onClose: () => void;
  backlogEntry?: BacklogIndexEntry;
}

export function SessionDetailDrawer({ session, onClose, backlogEntry }: Props) {
  const closeButtonRef = useRef<HTMLButtonElement>(null);

  const { turns } = useSessionTurnTimeline(session?.conversationId);

  if (!session) return null;

  const displayId = session.sessionId || session.conversationId;
  // Never a bare `?sessionId=` — an orphan session has an empty sessionId,
  // so this must fall back to conversationId (Epic 1.4, Story 1.4.4). Query
  // param, not a `/insights/session/[sessionId]` path segment, so cold
  // navigation resolves under `output: "export"` (see
  // src/app/insights/session-detail/page.tsx).
  const fullPageHref = `/insights/session-detail?sessionId=${encodeURIComponent(
    session.sessionId || session.conversationId
  )}`;

  return (
    <ModalFrame
      onClose={onClose}
      variant="drawer"
      label="Session details"
      described
      focus={{ initial: closeButtonRef }}
      testIds={{ panel: "session-detail-drawer", overlay: "session-detail-overlay" }}
    >
      <ModalBlurb asChild>
        <div className={srOnly}>
          Session token usage details including cost, model, tools used, and skill activations.
        </div>
      </ModalBlurb>
      <div className={drawerHeader}>
        <div className={drawerTitle}>
          <span className={sessionIdChip}>{shortId(displayId)}</span>
          Session Details
        </div>
        <Link href={fullPageHref} className={openFullPageLink}>
          Open full page ↗
        </Link>
        {// analytics-exempt
        <button
          type="button"
          ref={closeButtonRef}
          className={closeButton}
          onClick={onClose}
          aria-label="Close session details"
        >
          ×
        </button>}
      </div>

      <div className={drawerBody}>
        <SessionDetailContent session={session} backlogEntry={backlogEntry} turns={turns} />
      </div>
    </ModalFrame>
  );
}
