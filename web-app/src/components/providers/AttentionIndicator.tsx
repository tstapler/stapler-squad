"use client";

import { useEffect } from "react";
import { useNotificationState } from "@/lib/contexts/notificationContexts";
import { setAttentionFavicon, titleWithCount } from "@/lib/utils/attentionIndicator";

/**
 * Mirrors the count of unread notifications that still need a decision into the tab title
 * and favicon, so a backgrounded tab signals it. A page navigation rewrites the title, so a
 * MutationObserver on <head> re-applies the prefix (the <title> node itself may be replaced).
 */
export function AttentionIndicator() {
  const { notificationHistory } = useNotificationState();
  // Completions and other FYIs stay out of the tab title.
  const unreadCount = notificationHistory.filter((n) => !n.isRead && n.isPendingDecision).length;

  useEffect(() => {
    const apply = () => {
      const next = titleWithCount(document.title, unreadCount);
      if (next !== document.title) document.title = next;
    };
    apply();
    setAttentionFavicon(unreadCount);
    const observer = new MutationObserver(apply);
    observer.observe(document.head, { childList: true, characterData: true, subtree: true });
    return () => {
      observer.disconnect();
      document.title = titleWithCount(document.title, 0);
    };
  }, [unreadCount]);

  return null;
}
