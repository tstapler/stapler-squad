import { style, keyframes, globalStyle, styleVariants } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";
import { pulseGlowKeyframes } from "@/styles/animations.css";
import { viewportOverlay, visibleMaxHeight } from "@/styles/viewportOverlay";

const cardFadeSlideIn = keyframes({
  from: { opacity: 0, transform: "translateY(8px)" },
  to: { opacity: 1, transform: "translateY(0)" },
});

const fadeIn = keyframes({
  from: { opacity: 0 },
  to: { opacity: 1 },
});

const slideUp = keyframes({
  from: { transform: "translateY(20px)", opacity: 0 },
  to: { transform: "translateY(0)", opacity: 1 },
});

export const card = style({
  background: vars.color.cardBackground,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.lg,
  padding: vars.space["4"],
  marginBottom: vars.space["3"],
  cursor: "pointer",
  transition: "border-color 0.2s ease, box-shadow 0.2s ease, opacity 0.3s ease, transform 0.3s ease, max-height 0.3s ease",
  position: "relative",
  WebkitTapHighlightColor: "transparent",
  // Container query basis for the narrow-layout overrides below (e.g.
  // `infoRow`/`value`) — sized against the card's own width, not the
  // browser viewport, since a Board column can be narrow inside a wide window.
  containerType: "inline-size",
  containerName: "sessionCard",
  animationName: cardFadeSlideIn,
  animationDuration: "0.35s",
  animationTimingFunction: "ease",
  animationFillMode: "both",
  // Runtime: animation-delay set via --card-index inline style
  // Cap stagger at 5 cards (300ms max) to prevent long lists from having excessive delays
  animationDelay: "calc(min(var(--card-index, 0), 5) * 60ms)",
  "@media": {
    "(prefers-reduced-motion: reduce)": {
      animationDuration: "0.01ms",
      animationDelay: "0ms",
    },
  },
  selectors: {
    "&:hover": {
      borderColor: vars.color.borderHover,
      // Story 4.2: Theme-aware glow on hover
      boxShadow: `0 2px 8px rgba(0, 0, 0, 0.1), 0 0 0 1px ${vars.color.glowSecondary}`,
    },
  },
});

export const cardDeleting = style({
  opacity: 0.4,
  transform: "scale(0.97)",
  borderColor: vars.color.error,
  boxShadow: "0 0 0 2px rgba(239, 68, 68, 0.25)",
  pointerEvents: "none",
});

export const cardSelectMode = style({
  paddingLeft: "52px",
});

export const cardSelected = style({
  borderColor: vars.color.primary,
  background: vars.color.accentBg, // design-token: pending (no alpha-variant token)
});

export const cardExternal = style({
  borderLeft: `4px solid ${vars.color.primary}`,
  backgroundImage: `linear-gradient(to right, ${vars.color.accentBg}, ${vars.color.cardBackground})`,
});

/** Applied to the card root when session is paused — dims to de-emphasize. */
export const cardPaused = style({
  opacity: 0.75,
  "@media": {
    "(prefers-reduced-motion: no-preference)": {
      transition: "opacity 0.3s ease",
    },
  },
});

// Hit target is intentionally bigger than the visible 20px checkbox (padding,
// not a larger box) so the checkbox is easy to click without landing on the
// card behind it — 20px alone was too small to hit reliably. `left` is offset
// by the same amount as CHECKBOX_HIT_PADDING so the visible checkbox doesn't
// shift; both must stay in sync, hence the shared constant.
const CHECKBOX_HIT_PADDING = "8px";
export const checkbox = style({
  position: "absolute",
  left: `calc(${vars.space["4"]} - ${CHECKBOX_HIT_PADDING})`,
  top: "50%",
  transform: "translateY(-50%)",
  padding: CHECKBOX_HIT_PADDING,
  cursor: "pointer",
});

globalStyle(`${checkbox} input[type='checkbox']`, { width: "20px", height: "20px", cursor: "pointer" });

export const header = style({
  marginBottom: vars.space["3"],
});

export const titleRow = style({
  display: "flex",
  justifyContent: "space-between",
  alignItems: "center",
  marginBottom: vars.space["2"],
});

export const title = style({
  margin: 0,
  fontSize: "1.125rem",
  fontWeight: 600,
  color: vars.color.textPrimary,
  "@media": {
    "(max-width: 768px)": { fontSize: "1rem" },
  },
});

export const inlineTitleInput = style({
  margin: 0,
  fontSize: "1.125rem",
  fontWeight: 600,
  color: vars.color.textPrimary,
  background: vars.color.hoverBackground,
  border: `1px solid ${vars.color.primary}`,
  borderRadius: vars.radii.sm,
  padding: "2px 6px",
  outline: "none",
  width: "100%",
  "@media": {
    "(max-width: 768px)": { fontSize: "1rem" },
  },
});

export const badges = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space["2"],
});

export const externalBadge = style({
  display: "inline-flex",
  alignItems: "center",
  gap: vars.space["1"],
  padding: `${vars.space["1"]} 10px`,
  background: vars.color.primary,
  color: vars.color.primaryText,
  borderRadius: vars.radii.full,
  fontSize: vars.fontSize.sm,
  fontWeight: 600,
  border: `1px solid ${vars.color.primaryDark}`,
});

// hostBadge shows which SSH remote a session is running on (ssh-remote-workspaces
// Epic 6.2, Story 6.2.1). Mirrors externalBadge's shape (same shell) but uses
// the neutral surface tokens rather than the primary-color pill -- a host
// badge is informational, not a call-to-action the way externalBadge's
// "this is a mux-attached external session" signal is.
export const hostBadge = style({
  display: "inline-flex",
  alignItems: "center",
  gap: vars.space["1"],
  padding: `${vars.space["1"]} 10px`,
  background: vars.color.surfaceSubtle,
  color: vars.color.textSecondary,
  borderRadius: vars.radii.full,
  fontSize: vars.fontSize.sm,
  fontWeight: 600,
  border: `1px solid ${vars.color.borderColor}`,
});

// piHealthBadge shows the pi approval-extension's health state (loaded/failed/
// unknown, pi-support Epic 4.2). Mirrors hostBadge's neutral pill shape; the
// per-state color lives on piHealthBadgeLoaded/Failed/Unknown below -- color
// is never the only signal (design/ux.md AC3), the icon and aria-label also
// differ per state (piHealthBadgeInfo() keeps the visible label text "pi"
// constant across all three states).
export const piHealthBadge = style({
  display: "inline-flex",
  alignItems: "center",
  gap: vars.space["1"],
  padding: `${vars.space["1"]} 10px`,
  borderRadius: vars.radii.full,
  fontSize: vars.fontSize.sm,
  fontWeight: 600,
  border: `1px solid ${vars.color.borderColor}`,
});

export const piHealthBadgeLoaded = style({
  background: vars.color.surfaceSubtle,
  color: vars.color.textSecondary,
});

export const piHealthBadgeFailed = style({
  background: vars.color.warningBg,
  color: vars.color.warning,
  borderColor: vars.color.warning,
});

export const piHealthBadgeUnknown = style({
  background: vars.color.surfaceSubtle,
  color: vars.color.textMuted,
});

export const muxIndicator = style({
  fontSize: "0.625rem",
  background: "rgba(255, 255, 255, 0.3)", // intentional: translucent white overlay on colored badge bg
  padding: `2px ${vars.space["1"]}`,
  borderRadius: vars.radii.sm,
  marginLeft: vars.space["1"],
});

export const reviewInfo = style({
  marginTop: vars.space["2"],
  padding: vars.space["2"],
  background: vars.color.warningBg,
  borderLeft: `3px solid ${vars.color.warning}`,
  borderRadius: vars.radii.sm,
  display: "flex",
  flexDirection: "column",
  gap: "6px",
});

export const reviewContext = style({
  fontSize: "0.8125rem",
  color: vars.color.textSecondary,
  fontStyle: "italic",
});

export const status = style({
  padding: `${vars.space["1"]} 12px`,
  borderRadius: vars.radii.full,
  fontSize: vars.fontSize.sm,
  fontWeight: 600,
  textTransform: "uppercase",
});

export const statusRunning = style({
  background: vars.statusBadge.completeBg,
  color: vars.statusBadge.completeFg,
});

export const statusReady = style({
  background: vars.statusBadge.inputBg,
  color: vars.statusBadge.inputFg,
});

export const statusPaused = style({
  background: vars.statusBadge.uncommittedBg,
  color: vars.statusBadge.uncommittedFg,
});

/** Distinct style for PAUSED sessions — uses warning colors to distinguish from STOPPED/HIBERNATED.
 *  Do NOT change statusPaused (shared with STOPPED, HIBERNATED). */
export const statusPausedDistinct = style({
  background: vars.color.warningBg,
  color: vars.color.warningText,
  border: `1px solid ${vars.color.warning}`,
});

export const statusLoading = style({
  background: vars.statusBadge.processingBg,
  color: vars.statusBadge.processingFg,
});

export const statusNeedsApproval = style({
  background: vars.color.errorBg,
  color: vars.color.errorText,
  // Story 4.2: Use theme-aware glow pulse from animations.css.ts
  "@media": {
    "(prefers-reduced-motion: no-preference)": {
      animationName: pulseGlowKeyframes,
      animationDuration: "2s",
      animationTimingFunction: "ease-in-out",
      animationIterationCount: "infinite",
    },
  },
});

export const statusUnknown = style({
  background: vars.statusBadge.idleBg,
  color: vars.statusBadge.idleFg,
});

/** Distinct style for CRASHED sessions — reuses the error palette (not the
 *  pulsing NEEDS_APPROVAL animation, since a crash isn't an active prompt). */
export const statusCrashed = style({
  background: vars.color.errorBg,
  color: vars.color.errorText,
  border: `1px solid ${vars.color.error}`,
});

/** Distinct style for FAILED (async creation pipeline failure) sessions.
 *  Deliberately a NEW token, not a reuse of statusCrashed -- plan.md's Pattern
 *  Decisions table ("Failed-state visual token"): a failed-before-running
 *  session and a crashed-after-running session are different enough states
 *  that conflating their color token would make a future visual split harder
 *  to discover later. Uses the warning palette (vs. statusCrashed's error
 *  palette) so the two are also visually distinguishable, not just
 *  differently-named -- contrast against warningBg verified >=4.5:1 (WCAG AA)
 *  in every theme.css.ts variant (light 6.37:1, dark variants 5.43-14.99:1). */
export const statusCreationFailed = style({
  background: vars.color.warningBg,
  color: vars.color.warningText,
  border: `1px solid ${vars.color.warning}`,
});

/** Warning-glyph icon shown inside the CRASHED/FAILED status pills so the
 *  two states are distinguishable by more than color alone (WCAG 1.4.1).
 *  Static/no animation by design -- satisfies the reduced-motion requirement
 *  for the Failed icon without needing an explicit prefers-reduced-motion
 *  media query (there is no motion to guard in the first place). */
export const statusGlyphIcon = style({
  marginRight: "4px",
});

/** Icon for the persistent Failed-state message row (distinct from the
 *  status-pill glyph above, which sits inside the pill itself). Static, no
 *  animation -- see statusGlyphIcon's comment for why that alone satisfies
 *  the reduced-motion requirement. */
export const failureMessageIcon = style({
  color: vars.color.warningText,
});

export const category = style({
  display: "inline-block",
  padding: `${vars.space["1"]} ${vars.space["2"]}`,
  background: vars.color.surfaceSubtle,
  color: vars.color.textSecondary,
  borderRadius: vars.radii.sm,
  fontSize: vars.fontSize.sm,
  fontWeight: 500,
});

export const tagsContainer = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space["3"],
  marginTop: vars.space["2"],
  flexWrap: "wrap",
});

export const tags = style({
  display: "flex",
  flexWrap: "wrap",
  gap: "6px",
});

export const tag = style({
  display: "inline-block",
  padding: `${vars.space["1"]} 10px`,
  fontSize: "0.6875rem",
  fontWeight: 500,
  background: vars.statusBadge.inputBg,
  color: vars.statusBadge.inputFg,
  borderRadius: vars.radii.full,
  transition: "background 0.2s ease",
  selectors: {
    "&:hover": { background: vars.color.accentHover },
  },
});

/**
 * Unclassified pill (ux.md Surface 2): dashed border + muted color as one of
 * two signals, per WCAG 1.4.1 (use of color) — the `?` glyph rendered inline
 * in SessionCard.tsx is the required second, non-color signal.
 */
export const tagUnclassified = style({
  border: `1px dashed ${vars.color.borderMuted}`,
  background: "transparent",
  color: vars.color.textMuted,
});

export const editTagsButton = style({
  padding: `${vars.space["1"]} 12px`,
  fontSize: "0.6875rem",
  fontWeight: 600,
  background: "transparent",
  color: vars.color.textSecondary,
  border: `1px solid ${vars.color.primary}`,
  borderRadius: vars.radii.full,
  cursor: "pointer",
  opacity: 0,
  transition: "background-color 0.2s ease, border-color 0.2s ease, color 0.2s ease, transform 0.2s ease, box-shadow 0.2s ease, opacity 0.15s ease",
  "@media": {
    "(hover: none)": { opacity: 1 },
  },
  selectors: {
    [`${card}:hover &`]: { opacity: 1 },
    [`${card}:focus-within &`]: { opacity: 1 },
    "&:focus-visible": { opacity: 1 },
    "&:hover": { background: vars.color.primary, color: vars.color.primaryText },
  },
});

export const body = style({
  marginBottom: vars.space["3"],
});

export const info = style({
  display: "flex",
  flexDirection: "column",
  gap: "6px",
});

// Narrow-card breakpoint. Uses a container query against `card`'s
// containerName above, so this activates based on the card's own width
// (e.g. a narrow Board column), not the browser viewport.
const CARD_NARROW = "(max-width: 260px)";

export const infoRow = style({
  display: "flex",
  gap: vars.space["2"],
  fontSize: "0.875rem",
  "@container": {
    [`sessionCard ${CARD_NARROW}`]: {
      flexDirection: "column",
      gap: "2px",
    },
  },
});

export const label = style({
  color: vars.color.textSecondary,
  fontWeight: 500,
  minWidth: "100px",
});

export const value = style({
  color: vars.color.textPrimary,
  overflow: "hidden",
  textOverflow: "ellipsis",
  whiteSpace: "nowrap",
  "@container": {
    [`sessionCard ${CARD_NARROW}`]: {
      whiteSpace: "normal",
      overflowWrap: "anywhere",
      textOverflow: "clip",
    },
  },
});

export const githubLink = style({
  color: vars.color.primary,
  textDecoration: "none",
  fontWeight: 500,
  transition: "color 0.2s ease",
  selectors: {
    "&:hover": { color: vars.color.primaryDark, textDecoration: "underline" },
  },
});

export const diffStats = style({
  display: "flex",
  gap: vars.space["3"],
  marginTop: vars.space["2"],
  fontFamily: "monospace",
  fontSize: "0.875rem",
});

export const diffAdded = style({
  color: vars.color.success, // was #16a34a
  fontWeight: 600,
});

export const diffRemoved = style({
  color: vars.color.error, // was #dc2626
  fontWeight: 600,
});

export const lastActivityRow = style({
  display: "flex",
  alignItems: "center",
  gap: "4px",
  marginTop: "6px",
  fontSize: vars.fontSize.sm,
  color: vars.color.textSecondary,
});

export const lastActivityLabel = style({
  fontWeight: 600,
  color: vars.color.textMuted,
  textTransform: "uppercase",
  letterSpacing: "0.05em",
  fontSize: vars.fontSize.xs,
});

export const lastActivityTime = style({
  color: vars.color.textSecondary,
});

export const footer = style({
  display: "flex",
  justifyContent: "space-between",
  alignItems: "center",
  paddingTop: vars.space["3"],
  borderTop: `1px solid ${vars.color.borderColor}`,
});

export const timestamps = style({
  display: "flex",
  flexDirection: "column",
  gap: vars.space["1"],
});

export const timestamp = style({
  fontSize: vars.fontSize.sm,
  color: vars.color.textSecondary,
});

export const desktopActions = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space["2"],
});

export const overflowContainer = style({
  position: "relative",
});

export const overflowButton = style({
  padding: `6px 10px`,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.md,
  background: vars.color.cardBackground,
  color: vars.color.textPrimary,
  fontSize: "1.1rem",
  fontWeight: 700,
  cursor: "pointer",
  letterSpacing: "2px",
  lineHeight: 1,
  minHeight: "44px",
  minWidth: "44px",
  transition: "background 0.2s ease",
  selectors: {
    "&:hover": { background: vars.color.hoverBackground },
  },
});

export const overflowMenu = style({
  position: "fixed",
  minWidth: "180px",
  background: vars.color.cardBackground,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.lg,
  boxShadow: "0 8px 24px rgba(0, 0, 0, 0.15)",
  // eslint-disable-next-line no-restricted-syntax -- pre-existing slot, not yet in theme-contract zIndex
  zIndex: 1000,
  padding: "4px",
  display: "flex",
  flexDirection: "column",
  maxHeight: visibleMaxHeight("16px"),
  overflowY: "auto",
});

export const overflowMenuItem = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space["2"],
  padding: `8px 12px`,
  border: "none",
  borderRadius: vars.radii.md,
  background: "transparent",
  color: vars.color.textPrimary,
  fontSize: "0.875rem",
  textAlign: "left",
  cursor: "pointer",
  width: "100%",
  transition: "background 0.15s ease",
  selectors: {
    "&:hover": { background: vars.color.hoverBackground },
    "&:disabled": { opacity: 0.5, cursor: "not-allowed" },
  },
});

// WCAG 2.5.5 / mobile: 44px minimum touch target for coarse pointers.
export const overflowMenuItemTouch = style({
  "@media": {
    "(pointer: coarse), (max-width: 768px)": { minHeight: "44px" },
  },
});

export const overflowMenuItemDanger = style({
  color: vars.color.errorText, // was #991b1b
  selectors: {
    "&:hover": { background: vars.color.errorBg }, // was #fee2e2
  },
});

export const actionButton = style({
  padding: `6px ${vars.space["4"]}`,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.md,
  background: vars.color.cardBackground,
  color: vars.color.textPrimary,
  fontSize: "0.875rem",
  fontWeight: 500,
  cursor: "pointer",
  transition: "background-color 0.2s ease, border-color 0.2s ease, color 0.2s ease, opacity 0.2s ease, transform 0.2s ease, box-shadow 0.2s ease",
  selectors: {
    "&:hover:not(:disabled)": {
      background: vars.color.hoverBackground,
      borderColor: vars.color.borderHover,
    },
    "&:disabled": {
      cursor: "default",
      opacity: 0.6,
    },
  },
  "@media": {
    "(max-width: 768px)": {
      minHeight: "44px",
      padding: `10px ${vars.space["2"]}`,
      justifyContent: "center",
      fontSize: "0.8125rem",
      textAlign: "center",
    },
  },
});

// Size-override modifier for actionButton: the Cancel/Retry creation-lifecycle
// buttons (Epic 5.4, async-session-creation) sit in a tight inline row next
// to the creation-progress spinner / failure message, not actionsBar's
// spacious button grid, so they need a visually smaller resting size. Applied
// together with actionButton (not standalone) so the WCAG 2.5.5 44px
// min-height touch-target rule and hover states below 768px still apply.
export const actionButtonCompact = style({
  padding: "4px 10px",
  fontSize: "0.8125rem",
});

export const deleteButton = style({
  background: vars.color.errorBg, // was #fee2e2
  color: vars.color.errorText, // was #991b1b
  borderColor: vars.color.error, // design-token: pending (no light-error-border token)
  selectors: {
    "&:hover:not(:disabled)": { background: vars.color.errorDark, borderColor: vars.color.errorDark, color: vars.color.primaryText },
    "&:disabled": {
      background: vars.color.errorBg,
      color: vars.color.errorText,
      borderColor: vars.color.error,
      opacity: 0.8,
      cursor: "not-allowed",
    },
  },
  "@media": {
    "(max-width: 768px)": {
      gridColumn: "1 / -1",
    },
  },
});

export const renameDialog = style({
  ...viewportOverlay,
  background: vars.color.overlayBackground,
  display: "flex",
  justifyContent: "center",
  alignItems: "center",
  // eslint-disable-next-line no-restricted-syntax -- pre-existing slot, not yet in theme-contract zIndex
  zIndex: 1000,
  animationName: fadeIn,
  animationDuration: "0.2s",
  animationTimingFunction: "ease",
});

export const confirmDialog = style([renameDialog]);

export const dialogContent = style({
  background: vars.color.cardBackground,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.lg,
  padding: vars.space["6"],
  maxWidth: "400px",
  width: "90%",
  boxShadow: "0 10px 40px rgba(0, 0, 0, 0.2)",
  animationName: slideUp,
  animationDuration: "0.3s",
  animationTimingFunction: "ease",
});

globalStyle(`${dialogContent} h3`, { margin: `0 0 ${vars.space["4"]} 0`, color: vars.color.textPrimary, fontSize: "1.25rem" });
globalStyle(`${dialogContent} p`, { margin: `${vars.space["3"]} 0`, color: vars.color.textSecondary, fontSize: "0.875rem" });

export const warningText = style({
  color: `${vars.color.error} !important` as string,
  fontWeight: 500,
  fontSize: `0.8125rem !important` as string,
});

export const renameInput = style({
  width: "100%",
  padding: `10px 12px`,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.lg,
  background: vars.color.cardBackground,
  color: vars.color.textPrimary,
  fontSize: "0.875rem",
  marginBottom: vars.space["2"],
  transition: "border-color 0.2s ease",
  selectors: {
    "&:focus": {
      outline: "none",
      borderColor: vars.color.primary,
      boxShadow: `0 0 0 3px rgba(0, 112, 243, 0.1)`,
    },
  },
});

export const errorMessage = style({
  display: "block",
  color: vars.color.error,
  fontSize: vars.fontSize.sm,
  margin: `${vars.space["2"]} 0`,
});

export const dialogActions = style({
  display: "flex",
  gap: vars.space["3"],
  marginTop: "20px",
  justifyContent: "flex-end",
});

export const submitButton = style({
  padding: `${vars.space["2"]} 20px`,
  borderRadius: vars.radii.lg,
  fontSize: "0.875rem",
  fontWeight: 600,
  cursor: "pointer",
  transition: "background-color 0.2s ease, border-color 0.2s ease, color 0.2s ease, opacity 0.2s ease, transform 0.2s ease, box-shadow 0.2s ease",
  border: `1px solid ${vars.color.primary}`,
  background: vars.color.primary,
  color: vars.color.primaryText,
  selectors: {
    "&:hover:not(:disabled)": {
      background: vars.color.primaryHover,
      borderColor: vars.color.primaryHover,
    },
    "&:disabled": { opacity: 0.5, cursor: "not-allowed" },
  },
});

export const cancelButton = style({
  padding: `${vars.space["2"]} 20px`,
  borderRadius: vars.radii.lg,
  fontSize: "0.875rem",
  fontWeight: 600,
  cursor: "pointer",
  transition: "background-color 0.2s ease, border-color 0.2s ease, color 0.2s ease, opacity 0.2s ease, transform 0.2s ease, box-shadow 0.2s ease",
  background: vars.color.cardBackground,
  color: vars.color.textPrimary,
  border: `1px solid ${vars.color.borderColor}`,
  selectors: {
    "&:hover:not(:disabled)": {
      background: vars.color.hoverBackground,
      borderColor: vars.color.borderHover,
    },
  },
});

export const dangerButton = style({
  padding: `${vars.space["2"]} 20px`,
  borderRadius: vars.radii.lg,
  fontSize: "0.875rem",
  fontWeight: 600,
  cursor: "pointer",
  transition: "background-color 0.2s ease, border-color 0.2s ease, color 0.2s ease, opacity 0.2s ease, transform 0.2s ease, box-shadow 0.2s ease",
  background: vars.color.error,
  color: vars.color.primaryText,
  border: `1px solid ${vars.color.error}`,
  selectors: {
    "&:hover:not(:disabled)": { background: vars.color.errorDark, borderColor: vars.color.errorDark },
    "&:disabled": { opacity: 0.5, cursor: "not-allowed" },
  },
});

// ── Terminal snapshot preview (from upstream) ────────────────────────────────

/** Container for the terminal snapshot preview section */
export const snapshotSection = style({
  margin: "8px 0 0",
  borderRadius: 6,
  overflow: "hidden",
  border: `1px solid ${vars.color.borderColor}`,
});

/** Toggle button row */
export const snapshotToggle = style({
  display: "flex",
  alignItems: "center",
  justifyContent: "space-between",
  padding: "4px 10px",
  background: vars.color.cardBackground,
  border: "none",
  cursor: "pointer",
  width: "100%",
  fontSize: "0.7rem",
  fontWeight: 600,
  textTransform: "uppercase",
  letterSpacing: "0.05em",
  color: vars.color.textSecondary,
  userSelect: "none",
  selectors: {
    "&:hover": { opacity: 0.85 },
    "&:focus-visible": {
      outline: `2px solid ${vars.color.primary}`,
      outlineOffset: "-2px",
    },
  },
});

export const snapshotToggleIcon = style({
  fontSize: "0.65rem",
  lineHeight: 1,
});

/** Fixed-height preview pane */
export const snapshotPane = style({
  height: 120,
  overflowY: "auto",
  padding: "6px 10px",
  fontFamily: '"Menlo", "Monaco", "Courier New", monospace',
  fontSize: "0.72rem",
  lineHeight: 1.5,
  background: vars.color.terminalBackground,
  color: vars.color.terminalForeground,
  whiteSpace: "pre-wrap",
  wordBreak: "break-all",
});

/** Placeholder shown when terminal was cleared */
export const snapshotEmpty = style({
  height: 120,
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  fontSize: "0.75rem",
  color: vars.color.textSecondary,
  background: vars.color.cardBackground,
  fontStyle: "italic",
});

/** Loading skeleton */
export const snapshotLoading = style({
  height: 120,
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  fontSize: "0.75rem",
  color: vars.color.textSecondary,
  background: vars.color.cardBackground,
});

/** Error state */
export const snapshotError = styleVariants({
  base: {
    height: 120,
    display: "flex",
    alignItems: "center",
    justifyContent: "center",
    fontSize: "0.72rem",
    color: vars.color.error,
    background: vars.color.cardBackground,
    padding: "0 10px",
    textAlign: "center",
  },
});

export const memoryBadge = style({
  display: "inline-flex",
  alignItems: "center",
  fontSize: "0.6875rem",
  color: vars.color.textMuted,
  fontVariantNumeric: "tabular-nums",
});

// Applied over memoryBadge when RSS is 300–500 MB.
export const memoryBadgeWarning = style({
  color: vars.color.warning,
  fontWeight: 600,
});

// Applied over memoryBadge when RSS > 500 MB.
export const memoryBadgeHigh = style({
  color: vars.color.error,
  fontWeight: 700,
});

// Only applied when RSS > 500 MB — not for every active session.
export const cardMemoryPressure = style({
  borderLeft: `3px solid ${vars.color.warning}`,
});

export const autonomousBadge = style({
  display: "inline-flex",
  alignItems: "center",
  gap: vars.space["1"],
  padding: `${vars.space["1"]} 8px`,
  background: vars.color.accentBg,
  color: vars.color.textSecondary,
  borderRadius: vars.radii.full,
  fontSize: vars.fontSize.xs,
  fontWeight: 600,
  border: `1px solid ${vars.color.borderColor}`,
});

export const workflowBadge = style({
  display: "inline-flex",
  alignItems: "center",
  gap: vars.space["1"],
  padding: `${vars.space["1"]} ${vars.space["2"]}`,
  borderRadius: vars.radii.sm,
  background: vars.color.accentBg,
  color: vars.color.textSecondary,
  border: `1px solid ${vars.color.borderColor}`,
  fontSize: vars.fontSize.xs,
  fontWeight: 500,
  whiteSpace: "nowrap",
  overflow: "hidden",
  textOverflow: "ellipsis",
  maxWidth: "120px",
});

export const autoApproveBadge = style({
  display: "inline-flex",
  alignItems: "center",
  gap: vars.space["1"],
  padding: `${vars.space["1"]} ${vars.space["2"]}`,
  background: vars.color.warningBg,
  color: vars.color.warningText,
  borderRadius: vars.radii.full,
  fontSize: vars.fontSize.xs,
  fontWeight: 600,
  border: `1px solid ${vars.color.warning}`,
  cursor: "pointer",
});

export const autoApprovePendingBadge = style({
  display: "inline-flex",
  alignItems: "center",
  gap: vars.space["1"],
  padding: `${vars.space["1"]} ${vars.space["2"]}`,
  borderRadius: vars.radii.sm,
  background: vars.color.accentBg,
  color: vars.color.textSecondary,
  border: `1px solid ${vars.color.borderColor}`,
  fontSize: vars.fontSize.xs,
  fontWeight: 500,
});

export const noteBadge = style({
  display: "inline-flex",
  alignItems: "center",
  gap: vars.space["1"],
  padding: `${vars.space["1"]} ${vars.space["2"]}`,
  borderRadius: vars.radii.sm,
  background: vars.color.accentBg,
  color: vars.color.textSecondary,
  border: `1px solid ${vars.color.borderColor}`,
  fontSize: vars.fontSize.xs,
  fontWeight: vars.fontWeight.medium,
  whiteSpace: "nowrap",
});

// Reuses the same warning tokens as backlog-stuck/stuckReason.css.ts's chipStaleWork
// — both flag "no recent activity" states, so they share one visual language.
export const staleBadge = style({
  display: "inline-flex",
  alignItems: "center",
  gap: vars.space["1"],
  padding: `${vars.space["1"]} ${vars.space["2"]}`,
  borderRadius: vars.radii.sm,
  background: vars.color.warningBg,
  color: vars.color.warningText,
  border: `1px solid ${vars.color.warning}`,
  fontSize: vars.fontSize.xs,
  fontWeight: 600,
  whiteSpace: "nowrap",
});

/** Goal row compact display — session list card */
export const taskFraction = style({
  fontSize: vars.fontSize.xs,
  color: vars.color.textSecondary,
  marginLeft: vars.space["1"],
});

const spinKeyframes = keyframes({
  from: { transform: "rotate(0deg)" },
  to: { transform: "rotate(360deg)" },
});

export const creationSpinner = style({
  display: "inline-block",
  width: "14px",
  height: "14px",
  border: `2px solid ${vars.color.primary}`,
  borderTopColor: "transparent",
  borderRadius: "50%",
  "@media": {
    "(prefers-reduced-motion: no-preference)": {
      animationName: spinKeyframes,
      animationDuration: "0.8s",
      animationTimingFunction: "linear",
      animationIterationCount: "infinite",
    },
  },
});
