"use client";
// +feature: ui:bottom-nav

import { useState, useEffect, useRef, useMemo } from "react";
import {
  Bell,
  Plus,
  MoreHorizontal,
  User,
  Hand,
} from "lucide-react";
import { AppLink } from "@/components/ui/AppLink";
import { usePathname } from "@/lib/nav";
import { ReviewQueueNavBadge } from "@/components/sessions/ReviewQueueNavBadge";
import { MoreSheetAuthRow } from "@/components/layout/LazyMoreSheetAuthRow";
import { InstallCard } from "@/components/pwa/InstallCard";
import { useOmnibar } from "@/lib/contexts/OmnibarContext";
import { useAnalytics } from "@/lib/contexts/AnalyticsContext";
import { useAuth } from "@/lib/contexts/AuthContext";
import { useNotifications } from "@/lib/contexts/NotificationContext";
import { useNotificationState } from "@/lib/contexts/notificationContexts";
import { capBadgeCount } from "@/lib/utils/notificationMapping";
import { countNeedsAttention } from "@/lib/utils/notificationGrouping";
import { routes } from "@/lib/routes";
import { BOTTOM_NAV_PRIMARY, BOTTOM_NAV_MORE, groupNavPages, NAV_GROUP_LABELS, NAV_GROUP_SORT_ORDER, type NavPage } from "@/lib/nav-pages";
import * as styles from "./BottomNav.css";
import { useHandedness } from "@/lib/hooks/useHandedness";
import { useFeatureFlags } from "@/lib/contexts/FeatureFlagsContext";

export function BottomNav() {
  const { track } = useAnalytics();
  const pathname = usePathname();
  const { open: openOmnibar } = useOmnibar();
  const { authenticated, authEnabled } = useAuth();
  const { getUnreadCount, togglePanel } = useNotifications();
  const unreadCount = getUnreadCount();
  const { isPanelOpen, quietMode, notificationHistory } = useNotificationState();
  const needsAttention = useMemo(() => countNeedsAttention(notificationHistory ?? []), [notificationHistory]);
  const [moreOpen, setMoreOpen] = useState(false);
  const { leftHanded, toggleHandedness } = useHandedness();
  const { flags } = useFeatureFlags();
  const filterByFlag = (pages: NavPage[]) =>
    pages.filter((p) => !p.featureFlag || flags[p.featureFlag]);
  const primaryPages = filterByFlag(BOTTOM_NAV_PRIMARY);
  const morePages = filterByFlag(BOTTOM_NAV_MORE);

  // Close the more menu on route change
  useEffect(() => {
    setMoreOpen(false);
  }, [pathname]);

  // Close on Escape
  useEffect(() => {
    if (!moreOpen) return;
    const handler = (e: KeyboardEvent) => {
      if (e.key === "Escape") setMoreOpen(false);
    };
    document.addEventListener("keydown", handler);
    return () => document.removeEventListener("keydown", handler);
  }, [moreOpen]);

  // Measure actual nav height (includes safe-area padding) and publish to CSS.
  // Observe the border box: ResizeObserver defaults to the content box, which ignores padding, so a
  // change in the safe-area inset (gesture-nav phones, rotation) left the published height stale and
  // the pane strip above the nav ended up covered by it.
  const navRef = useRef<HTMLElement>(null);
  useEffect(() => {
    const nav = navRef.current;
    if (!nav) return;
    const update = () => {
      document.documentElement.style.setProperty(
        "--bottom-nav-height",
        `${nav.offsetHeight}px`
      );
    };
    const ro = new ResizeObserver(update);
    ro.observe(nav, { box: "border-box" });
    update(); // set immediately on mount
    return () => ro.disconnect();
  }, []);

  const isMoreActive = morePages.some((item) => pathname?.startsWith(item.href));

  const renderPrimaryItem = (item: NavPage) => {
    const isActive =
      item.href === routes.home
        ? pathname === routes.home
        : pathname?.startsWith(item.href);
    const Icon = item.icon;
    const label = item.shortLabel ?? item.label;

    return (
      <AppLink
        key={item.href}
        href={item.href}
        className={`${styles.navItem} ${isActive ? styles.navItemActive : ""}`}
        aria-current={isActive ? "page" : undefined}
      >
        <span className={styles.navItemIcon} aria-hidden="true">
          {item.href === routes.reviewQueue ? (
            <>
              <Icon size={20} />
              <ReviewQueueNavBadge inline={true} />
            </>
          ) : (
            <Icon size={20} />
          )}
        </span>
        <span className={styles.navItemLabel}>{label}</span>
      </AppLink>
    );
  };

  return (
    <>
      {/* Backdrop */}
      {moreOpen && (
        <div
          className={styles.moreBackdrop}
          onClick={() => setMoreOpen(false)}
          aria-hidden="true"
        />
      )}

      {/* More sheet */}
      <div
        className={`${styles.moreSheet} ${moreOpen ? styles.moreSheetOpen : ""}`}
        aria-label="More navigation"
        role="navigation"
      >
        <div className={styles.moreSheetScrollable}>
          {Array.from(groupNavPages(morePages).entries())
            .sort(([a], [b]) => NAV_GROUP_SORT_ORDER.indexOf(a) - NAV_GROUP_SORT_ORDER.indexOf(b))
            .map(([group, pages]) => (
              <section key={group} className={styles.moreSheetSection} aria-label={NAV_GROUP_LABELS[group]}>
                <span className={styles.moreSheetSectionHeader} aria-hidden="true">
                  {NAV_GROUP_LABELS[group]}
                </span>
                {pages.map((item) => {
                  const isActive = pathname?.startsWith(item.href);
                  const Icon = item.icon;
                  return (
                    <AppLink
                      key={item.href}
                      href={item.href}
                      className={`${styles.moreSheetItem} ${isActive ? styles.moreSheetItemActive : ""}`}
                      aria-current={isActive ? "page" : undefined}
                    >
                      <span className={styles.moreSheetItemIcon} aria-hidden="true"><Icon size={20} /></span>
                      <span>{item.label}</span>
                    </AppLink>
                  );
                })}
              </section>
            ))}
          <div className={styles.moreSheetUtilitySection}>
            <button
              className={styles.moreSheetItem}
              data-testid="more-notifications"
              onClick={() => {
                track({ name: "bottom_nav_more_notifications", category: "user_action" });
                setMoreOpen(false);
                togglePanel();
              }}
            >
              <span className={styles.moreSheetItemIcon} aria-hidden="true"><Bell size={20} /></span>
              <span>Notifications ({unreadCount})</span>
            </button>
            <button
              className={styles.moreSheetItem}
              onClick={() => {
                track({ name: "bottom_nav_toggle_handedness", category: "user_action" });
                toggleHandedness();
              }}
              aria-pressed={leftHanded}
            >
              <span className={styles.moreSheetItemIcon} aria-hidden="true"><Hand size={20} /></span>
              <span>{leftHanded ? "Switch to right-handed" : "Switch to left-handed"}</span>
            </button>
            <InstallCard />
            <MoreSheetAuthRow onSignedOut={() => setMoreOpen(false)} />
            {authEnabled && authenticated && (
              <AppLink
                href={routes.account}
                className={`${styles.moreSheetItem} ${pathname === routes.account ? styles.moreSheetItemActive : ""}`}
                aria-current={pathname === routes.account ? "page" : undefined}
              >
                <span className={styles.moreSheetItemIcon} aria-hidden="true"><User size={20} /></span>
                <span>Account</span>
              </AppLink>
            )}
          </div>
        </div>
      </div>

      {/* Bottom nav bar */}
      <nav
        ref={navRef}
        className={styles.nav}
        aria-label="Bottom navigation"
        data-left-handed={leftHanded || undefined}
      >
        {primaryPages.map(renderPrimaryItem)}
        {/* Alerts opens the tray instead of leaving the page (the page stays reachable from the
            tray's "Review all notifications"). preventDefault on mousedown keeps terminal focus,
            so opening it does not drop the soft keyboard. */}
        <button
          type="button"
          className={`${styles.navItem} ${styles.notificationButton} ${isPanelOpen ? styles.navItemActive : ""}`}
          data-testid="nav-alerts"
          aria-expanded={isPanelOpen}
          aria-controls="notification-tray"
          aria-label={`${unreadCount > 0 ? `Notifications (${unreadCount} unread${needsAttention > 0 ? `, ${needsAttention} need you` : ""})` : "Notifications"}${quietMode ? ", quiet mode on" : ""}`}
          onClick={() => {
            track({ name: "bottom_nav_alerts", category: "user_action" });
            togglePanel();
          }}
          onMouseDown={(e) => e.preventDefault()}
        >
          <span className={styles.notificationIconWrap} aria-hidden="true">
            <Bell size={20} />
            {unreadCount > 0 && (
              <span className={needsAttention > 0 ? styles.notificationBadgeAttention : styles.notificationBadge}>{capBadgeCount(unreadCount)}</span>
            )}
          </span>
          <span className={styles.navItemLabel}>{quietMode ? "Quiet" : "Alerts"}</span>
        </button>
        <button
          className={styles.newSessionButton}
          onClick={() => {
            track({ name: "bottom_nav_new_session", category: "user_action" });
            openOmnibar();
          }}
          aria-label="Create new session"
        >
          <span className={styles.newSessionButtonInner} aria-hidden="true"><Plus size={20} /></span>
          <span className={styles.navItemLabel}>New</span>
        </button>
        <button
          className={`${styles.navItem} ${isMoreActive ? styles.navItemActive : ""}`}
          onClick={() => {
            track({ name: "bottom_nav_more_toggle", category: "user_action" });
            setMoreOpen((o) => !o);
          }}
          aria-label="More navigation options"
          aria-expanded={moreOpen}
        >
          <span className={styles.navItemIcon} aria-hidden="true"><MoreHorizontal size={20} /></span>
          <span className={styles.navItemLabel}>More</span>
        </button>
      </nav>
    </>
  );
}
