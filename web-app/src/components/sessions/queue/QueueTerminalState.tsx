"use client";
// +feature: review-queue

import { useEffect, useRef } from "react";
import { retryTerminalConnection, useTerminalConnectionStatuses } from "@/lib/terminal/terminalConnectionStatus";
import * as askStyles from "./AskPanel.css";
import * as chrome from "./QueueChrome.css";

interface QueueTerminalStateProps {
  sessionId: string;
  /** False while the terminal has not been asked for: no stream is open and none is implied. */
  opened: boolean;
  onOpen: () => void;
}

/** Terminal status line under the ask: Open terminal, then Connecting, then Unavailable with Retry. The ask stays usable throughout. */
export function QueueTerminalState({ sessionId, opened, onOpen }: QueueTerminalStateProps) {
  const [status] = useTerminalConnectionStatuses([sessionId]);
  const strip = useRef<HTMLDivElement>(null);
  const wasOpened = useRef(opened);
  useEffect(() => {
    // The Open terminal button unmounts on press; without this focus would fall to <body> inside the modal.
    const active = document.activeElement;
    if (opened && !wasOpened.current && (!active || active === document.body)) strip.current?.focus();
    wasOpened.current = opened;
  }, [opened]);
  return (
    <div ref={strip} tabIndex={-1} className={askStyles.terminalStrip} role="status" data-testid="queue-terminal-state" data-state={opened ? status : "closed"}>
      {!opened && (
        <>
          <button type="button" className={chrome.touchButton} onClick={onOpen} data-testid="queue-open-terminal">{/* analytics-exempt */}
            Open terminal
          </button>
          <span>Not loaded. No stream is open.</span>
        </>
      )}
      {opened && status === "connecting" && <span>Connecting terminal… the ask above is ready to use.</span>}
      {opened && status === "failed" && (
        <>
          <strong>Terminal unavailable</strong>
          <button type="button" className={chrome.touchButton} onClick={() => retryTerminalConnection(sessionId)} data-testid="queue-terminal-retry">{/* analytics-exempt */}
            Retry
          </button>
        </>
      )}
    </div>
  );
}
