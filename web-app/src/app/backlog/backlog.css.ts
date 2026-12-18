import { keyframes, style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";
import { detailPaneBase } from "@/styles/pane/detailPaneShell.css";
import { viewportOverlay, visibleVh } from "@/styles/viewportOverlay";

export const pageWrapper = style({
  display: "flex",
  flexDirection: "column",
  height: "100%",
  overflowX: "hidden",
  overflowY: "auto",
  background: vars.color.background,
});

export const pageHeader = style({
  display: "flex",
  alignItems: "center",
  justifyContent: "space-between",
  padding: `${vars.space["4"]} ${vars.space["6"]}`,
  borderBottom: `1px solid ${vars.color.borderColor}`,
  gap: vars.space["3"],
  flexShrink: 0,
  flexWrap: "wrap",
});

export const pageTitle = style({
  fontSize: vars.fontSize.xl,
  fontWeight: vars.fontWeight.bold,
  color: vars.color.textPrimary,
});

export const headerActions = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space["2"],
});

export const newItemButton = style({
  display: "inline-flex",
  alignItems: "center",
  gap: vars.space["1"],
  padding: `${vars.space["2"]} ${vars.space["3"]}`,
  background: vars.color.primary,
  color: vars.color.primaryText,
  border: "none",
  borderRadius: vars.radii.md,
  fontSize: vars.fontSize.sm,
  fontWeight: vars.fontWeight.medium,
  cursor: "pointer",
  transition: "background 0.1s ease",
  ":hover": {
    background: vars.color.primaryHover,
  },
});

export const helpButton = style({
  display: "inline-flex",
  alignItems: "center",
  justifyContent: "center",
  width: "28px",
  height: "28px",
  padding: 0,
  background: "transparent",
  color: vars.color.textSecondary,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.full,
  fontSize: vars.fontSize.sm,
  fontWeight: vars.fontWeight.medium,
  cursor: "pointer",
  transition: "background 0.1s ease",
  ":hover": {
    background: vars.color.hoverBackground,
    borderColor: vars.color.borderStrong,
  },
});

export const contentArea = style({
  display: "flex",
  flex: 1,
  overflow: "hidden",
  // On short screens the header and filters fill the page: it scrolls rather than squeezing the
  // list until the sticky table head covers every row.
  minHeight: "min(20rem, 100%)",
  "@media": {
    // Short phones get one scroller, so a swipe on the list also moves the filters away. Limited to
    // widths where the detail pane is a fixed overlay (detailPaneBase), not stretched by this.
    "screen and (max-width: 768px) and (max-height: 700px)": { flex: "1 0 auto" },
  },
});

export const listPane = style({
  flex: 1,
  overflow: "auto",
  padding: vars.space["4"],
  paddingRight: `calc(var(--tray-clearance, 0px) + ${vars.space["4"]})`,
  paddingLeft: `calc(var(--tray-clearance-left, 0px) + ${vars.space["4"]})`,
});

// width is set via inline style (resizable) on top of the shared base.
export const detailPane = detailPaneBase;

export const table = style({
  width: "100%",
  borderCollapse: "collapse",
  fontSize: vars.fontSize.sm,
});

export const tableHead = style({
  position: "sticky",
  top: 0,
  background: vars.color.background,
  zIndex: 1,
});

export const tableHeaderCell = style({
  padding: `${vars.space["2"]} ${vars.space["3"]}`,
  textAlign: "left",
  fontSize: vars.fontSize.xs,
  fontWeight: vars.fontWeight.semibold,
  color: vars.color.textMuted,
  textTransform: "uppercase",
  letterSpacing: "0.05em",
  fontFamily: vars.font.mono,
  borderBottom: `1px solid ${vars.color.borderColor}`,
  whiteSpace: "nowrap",
});

// Sortable header cells delegate padding/sizing to tableHeaderSortButton so the
// entire cell stays clickable (not just the text) while the interactive
// control is a real <button> nested inside the <th> — see the WAI-ARIA APG
// "sortable table" pattern: aria-sort stays on the columnheader, and the
// operable control is a child with button semantics so screen readers
// announce it as clickable, not just as a column header.
export const tableHeaderCellSortable = style({
  padding: 0,
});

export const tableHeaderSortButton = style({
  all: "unset",
  boxSizing: "border-box",
  display: "block",
  width: "100%",
  padding: `${vars.space["2"]} ${vars.space["3"]}`,
  cursor: "pointer",
  fontFamily: "inherit",
  fontSize: "inherit",
  fontWeight: "inherit",
  color: "inherit",
  textTransform: "inherit",
  letterSpacing: "inherit",
  textAlign: "left",
  whiteSpace: "inherit",
  selectors: {
    "&:focus-visible": {
      outline: `2px solid ${vars.color.primary}`,
      outlineOffset: "-2px",
    },
  },
});

export const tableRow = style({
  cursor: "pointer",
  borderBottom: `1px solid ${vars.color.borderSubtle}`,
  transition: "background 0.1s ease",
  ":hover": {
    background: vars.color.hoverBackground,
  },
  ":focus-visible": {
    outline: `2px solid ${vars.color.primary}`,
    outlineOffset: "-2px",
  },
});

export const checkboxCell = style({
  width: 32,
  paddingRight: 0,
});

// Hidden until the row is hovered/focused, checked, or select mode is on.
export const rowCheckbox = style({
  opacity: 0,
  cursor: "pointer",
  selectors: {
    [`${tableRow}:hover &`]: { opacity: 1 },
    [`${tableRow}:focus-within &`]: { opacity: 1 },
    "&:checked": { opacity: 1 },
  },
  "@media": { "(hover: none)": { opacity: 1 } },
});

export const rowCheckboxVisible = style({
  selectors: { "&&": { opacity: 1 } },
});

export const srOnly = style({
  position: "absolute",
  width: 1,
  height: 1,
  overflow: "hidden",
  clip: "rect(0 0 0 0)",
  whiteSpace: "nowrap",
});

export const tableRowActive = style({
  background: vars.color.accentBg,
});

// Sweep fix (backlog-event-driven-updates Phase 5 compliance sweep,
// 2026-07-22): ux.md UX AC #6 requires list rows to get "a background flash
// that fades within ~1 second" on a genuine live update, mirroring
// BacklogItemCard.css.ts's `justChanged` (used by the Kanban board) — the
// original list-page implementation wired liveVersion tracking for the exit
// transition (Epic 6.3, tableRowExiting below) but never added the in-place
// flash treatment itself for rows that stay visible.
const rowFlashKeyframes = keyframes({
  "0%": { backgroundColor: vars.color.accentHover },
  "100%": { backgroundColor: "transparent" },
});

export const tableRowJustChanged = style({
  "@media": {
    "(prefers-reduced-motion: no-preference)": {
      animationName: rowFlashKeyframes,
      animationDuration: "250ms",
      animationTimingFunction: "ease-out",
      animationFillMode: "forwards",
    },
    // Reduced motion: no animation — flat instant tint, cleared by the same
    // timeout that removes the class (mirrors BacklogItemCard.css.ts).
    "(prefers-reduced-motion: reduce)": {
      backgroundColor: vars.color.accentHover,
    },
  },
});

// Epic 6.3 (backlog-event-driven-updates): brief fade-out for a row whose
// item just stopped matching the active filter due to a genuine live status
// change (ux.md §7 — "reads as moved, not vanished"), instead of an instant
// disappearance. Composed with `tableRow`, same pattern as
// BacklogItemCard.css.ts's `justChanged`.
const rowExitKeyframes = keyframes({
  "0%": { opacity: 1 },
  "100%": { opacity: 0 },
});

export const tableRowExiting = style({
  pointerEvents: "none",
  "@media": {
    "(prefers-reduced-motion: no-preference)": {
      animationName: rowExitKeyframes,
      animationDuration: "200ms",
      animationTimingFunction: "ease-out",
      animationFillMode: "forwards",
    },
    // Reduced motion: removal is already instant (driven by JS, see
    // page.tsx), so no transition/animation is applied here — just avoid a
    // stray opaque flash of the row before it's removed from the DOM.
    "(prefers-reduced-motion: reduce)": {
      opacity: 1,
    },
  },
});

export const tableCell = style({
  padding: `${vars.space["2"]} ${vars.space["3"]}`,
  color: vars.color.textPrimary,
  verticalAlign: "middle",
});

export const titleCell = style({
  maxWidth: "280px",
  overflow: "hidden",
  textOverflow: "ellipsis",
  whiteSpace: "nowrap",
  fontWeight: vars.fontWeight.medium,
});

export const rowWidgets = style({
  display: "flex",
  flexWrap: "wrap",
  alignItems: "center",
  gap: vars.space["1"],
  marginTop: vars.space["1"],
  whiteSpace: "normal",
  fontWeight: vars.fontWeight.normal,
  selectors: { "&:empty": { display: "none" } },
});

export const acProgressCell = style({
  fontFamily: vars.font.mono,
  fontSize: vars.fontSize.xs,
  color: vars.color.textMuted,
  whiteSpace: "nowrap",
});

export const repoPathCell = style({
  maxWidth: "240px",
  overflow: "hidden",
  textOverflow: "ellipsis",
  whiteSpace: "nowrap",
  color: vars.color.textSecondary,
  fontFamily: vars.font.mono,
  fontSize: vars.fontSize.xs,
});

export const groupHeaderCell = style({
  padding: `${vars.space["2"]} ${vars.space["3"]}`,
  fontSize: vars.fontSize.xs,
  fontWeight: vars.fontWeight.semibold,
  color: vars.color.textMuted,
  textTransform: "uppercase",
  letterSpacing: "0.05em",
  fontFamily: vars.font.mono,
  background: vars.color.surfaceMuted,
  borderBottom: `1px solid ${vars.color.borderColor}`,
  borderTop: `1px solid ${vars.color.borderColor}`,
});

// Modal overlay for item form
export const modalOverlay = style({
  ...viewportOverlay,
  background: vars.color.overlayBackground,
  zIndex: "1000",
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  padding: vars.space["4"],
});

export const modalBox = style({
  background: vars.color.modalBackground,
  border: `1px solid ${vars.color.modalBorder}`,
  borderRadius: vars.radii.lg,
  padding: vars.space["6"],
  width: "100%",
  maxWidth: "720px",
  maxHeight: visibleVh(90),
  overflowY: "auto",
  boxShadow: vars.shadow.lg,
});

export const modalTitle = style({
  fontSize: vars.fontSize.lg,
  fontWeight: vars.fontWeight.bold,
  color: vars.color.textPrimary,
  marginBottom: vars.space["4"],
});

export const statusBadge = style({
  display: "inline-flex",
  alignItems: "center",
  borderRadius: vars.radii.sm,
  padding: `2px ${vars.space["2"]}`,
  fontSize: vars.fontSize.xs,
  fontWeight: vars.fontWeight.semibold,
  textTransform: "uppercase",
  letterSpacing: "0.05em",
  fontFamily: vars.font.mono,
});
export {
  statusIdea,
  statusReady,
  statusInProgress,
  statusReview,
  statusDone,
  statusArchived,
  statusRefining,
} from "@/styles/statusBadgeVariants.css";

export const statusQueued = style({
  background: vars.statusBadge.idleBg,
  color: vars.statusBadge.idleFg,
  border: `1px solid ${vars.statusBadge.idleBorder}`,
});

export const priorityBadge = style({
  display: "inline-flex",
  alignItems: "center",
  justifyContent: "center",
  borderRadius: vars.radii.sm,
  padding: `0 ${vars.space["1"]}`,
  fontSize: vars.fontSize.xs,
  fontWeight: vars.fontWeight.bold,
  fontFamily: vars.font.mono,
  minWidth: "24px",
  background: vars.color.accentBg,
  color: vars.color.primary,
  border: `1px solid ${vars.color.borderMuted}`,
});
