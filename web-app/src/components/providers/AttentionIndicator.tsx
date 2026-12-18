"use client";

import { useEffect } from "react";
import { useNotificationState } from "@/lib/contexts/notificationContexts";
import { setAttentionFavicon, titleWithCount } from "@/lib/utils/attentionIndicator";

/**
 * Mirrors the Alerts count (unread server notifications) into the tab title and favicon so
 * a backgrounded tab still signals that something needs a decision. A page navigation
 * rewrites the title, so a MutationObserver re-applies the prefix.
 */
export function AttentionIndicator() {
  const { unreadCount } = useNotificationState();

  useEffect(() => {
    const apply = () => {
      const next = titleWithCount(document.title, unreadCount);
      if (next !== document.title) document.title = next;
    };
    apply();
    setAttentionFavicon(unreadCount);
    const titleEl = document.querySelector("title");
    if (!titleEl) return;
    const observer = new MutationObserver(apply);
    observer.observe(titleEl, { childList: true, characterData: true, subtree: true });
    return () => {
      observer.disconnect();
      document.title = titleWithCount(document.title, 0);
    };
  }, [unreadCount]);

  return null;
}
