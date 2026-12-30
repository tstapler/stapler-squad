import { style, keyframes, globalStyle } from "@vanilla-extract/css";
import { vars, zIndex } from "@/styles/theme.css";
import { SHORT_LANDSCAPE } from "@/styles/shortTouch";

const pulse = keyframes({
  "0%, 100%": { opacity: 1 },
  "50%": { opacity: 0.5 },
});

const spin = keyframes({
  "0%": { transform: "rotate(0deg)" },
  "100%": { transform: "rotate(360deg)" },
});

export const container = style({
  display: "flex",
  flexDirection: "column",
  height: "100%",
  minHeight: 0,
  flex: 1,
  background: vars.color.terminalBackground,
  color: vars.color.terminalForeground,
  fontFamily: "'Monaco', 'Menlo', 'Ubuntu Mono', 'Consolas', 'source-code-pro', monospace",
});

export const toolbar = style({
  display: "flex",
  alignItems: "center",
  justifyContent: "space-between",
  padding: "0.75rem 1rem",
  background: vars.color.cardBackground,
  borderBottom: `1px solid ${vars.color.borderColor}`,
  flexShrink: 0,
  "@media": {
    "screen and (max-width: 768px)": {
      padding: "0.5rem 0.75rem",
    },
    "(pointer: coarse)": { flexWrap: "wrap", gap: "0.25rem" },
  },
  selectors: { ':root[data-vkb="1"] &': { paddingTop: "2px", paddingBottom: "2px" } },
});
globalStyle(toolbar, { "@media": { [SHORT_LANDSCAPE]: { padding: "2px 8px" } } });

// Typing on a very short screen (landscape, 320x568): a connected toolbar gives its height to the terminal until the
// keyboard closes. Its children are hidden one by one so the live regions keep announcing, and a disconnected
// toolbar stays whole so Reconnect is reachable.
const SHORT_TYPING = "(pointer: coarse) and (max-height: 640px)";
const typingToolbar = `:root[data-vkb="1"] ${toolbar}[data-connected="true"]`;
globalStyle(typingToolbar, { "@media": { [SHORT_TYPING]: { paddingTop: 0, paddingBottom: 0, borderBottom: "none" } } });

export const status = style({
  display: "flex",
  alignItems: "center",
  gap: "0.5rem",
});

export const statusIndicator = style({
  width: "8px",
  height: "8px",
  borderRadius: "50%",
  animation: `${pulse} 2s infinite`,
});

export const connected = style({
  background: vars.color.success,
  boxShadow: `0 0 8px ${vars.color.success}`,
});

export const disconnected = style({
  background: vars.color.error,
  boxShadow: `0 0 8px ${vars.color.error}`,
  animationName: "none",
});

export const stabilizing = style({
  background: vars.color.warning,
  boxShadow: `0 0 8px ${vars.color.warning}`,
  animation: `${pulse} 0.8s infinite`,
});

export const statusText = style({
  fontSize: "0.875rem",
  color: vars.color.textSecondary,
  "@media": {
    // Keep a compact label visible so connectivity state isn't color-only (WCAG 1.4.1)
    "screen and (max-width: 768px)": {
      fontSize: "0.7rem",
    },
  },
});

export const externalLabel = style({
  fontSize: "12px",
  fontWeight: 600,
  color: vars.color.primary,
  padding: "2px 8px",
  background: vars.color.accentBg,
  borderRadius: "4px",
  border: `1px solid ${vars.color.borderSubtle}`,
});

export const errorText = style({
  fontSize: "0.875rem",
  color: vars.color.error,
  marginLeft: "0.5rem",
});

export const actions = style({
  display: "flex",
  gap: "0.5rem",
  "@media": {
    "screen and (max-width: 768px)": {
      gap: "0.25rem",
      overflowX: "auto",
      WebkitOverflowScrolling: "touch" as "auto",
      whiteSpace: "nowrap",
      scrollbarWidth: "none",
      msOverflowStyle: "none",
    },
    // Wrap rather than scroll: every control stays on screen.
    "(pointer: coarse)": { flexWrap: "wrap", justifyContent: "flex-end", overflowX: "visible" },
  },
});

export const toolbarButton = style({
  padding: "0.5rem 0.75rem",
  background: vars.color.hoverBackground,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: "4px",
  color: vars.color.textPrimary,
  fontSize: "0.875rem",
  cursor: "pointer",
  transition: "background 0.2s, border-color 0.2s",
  selectors: {
    "&:hover": {
      background: vars.color.panelBgSecondary,
      borderColor: vars.color.borderHover,
    },
    "&:active": {
      background: vars.color.cardBackground,
    },
  },
  "@media": {
    "screen and (max-width: 768px)": {
      padding: "0.4rem 0.6rem",
      fontSize: "0.8rem",
      minHeight: "var(--min-touch-target, 44px)",
      minWidth: "var(--min-touch-target, 44px)",
    },
    "screen and (max-width: 480px)": {
      padding: "0.4rem",
    },
  },
});

export const debugActive = style({});

// Text half of a toolbar button; drops to icon-only on portrait phones.
export const toolbarButtonLabel = style({
  "@media": {
    "screen and (max-width: 480px)": {
      display: "none",
    },
  },
});

// Wraps the inline Gallery/Files/Camera buttons: transparent to layout on desktop,
// gone on mobile where the same buttons render in mobileOverflowRow instead.
export const desktopOnlyUploads = style({
  display: "contents",
  "@media": {
    "screen and (max-width: 768px)": {
      display: "none",
    },
  },
});

// Camera button — hidden on fine-pointer devices (mouse/trackpad), visible on touch screens.
// @media (pointer: fine) targets mice; touch-only devices have pointer: coarse.
export const mobileOnlyUpload = style({
  "@media": {
    "(pointer: fine)": {
      display: "none",
    },
  },
});

// Toolbar toggle button — visible on all screen sizes
export const toolbarToggle = style({
  padding: "0.5rem",
  background: vars.color.hoverBackground,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: "4px",
  color: vars.color.textPrimary,
  fontSize: "0.75rem",
  cursor: "pointer",
  minWidth: "var(--min-touch-target, 44px)",
  minHeight: "var(--min-touch-target, 44px)",
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  flexShrink: 0,
  selectors: {
    "&:hover": {
      background: vars.color.panelBgSecondary,
      borderColor: vars.color.borderHover,
    },
  },
});

// Container for collapsible toolbar buttons
export const toolbarActions = style({
  display: "flex",
  gap: "0.5rem",
  flexWrap: "wrap",
  "@media": {
    "screen and (max-width: 768px)": {
      gap: "0.25rem",
      overflowX: "auto",
      WebkitOverflowScrolling: "touch" as "auto",
      whiteSpace: "nowrap",
      scrollbarWidth: "none",
      msOverflowStyle: "none",
      // Fade the right edge to signal swipeable overflow content
      maskImage: "linear-gradient(to right, black calc(100% - 32px), transparent 100%)" as string,
      WebkitMaskImage: "linear-gradient(to right, black calc(100% - 32px), transparent 100%)" as string,
    },
    "(pointer: coarse)": { overflowX: "visible", justifyContent: "flex-end", maskImage: "none", WebkitMaskImage: "none" },
  },
});

export const devOnly = style({
  "@media": {
    "screen and (max-width: 768px)": {
      display: "none",
    },
  },
});

export const devGroupPanel = style({
  display: "flex",
  alignItems: "center",
  gap: "0.5rem",
  paddingLeft: "0.5rem",
  borderLeft: `1px solid ${vars.color.borderColor}`,
  "@media": {
    "screen and (max-width: 768px)": { display: "none" },
  },
});

export const devGroup = style({
  display: "flex",
  alignItems: "center",
  gap: "0.5rem",
});

// Secondary actions group — inline on desktop, hidden on mobile (actions in overflow row instead)
export const secondaryGroup = style({
  display: "flex",
  gap: "0.5rem",
  "@media": {
    "screen and (max-width: 768px)": {
      display: "none",
    },
  },
});

// "More ▾" trigger — only visible on mobile, hidden on desktop
export const mobileMoreButton = style({
  display: "none",
  "@media": {
    "screen and (max-width: 768px)": {
      display: "flex",
      alignItems: "center",
      justifyContent: "center",
      minWidth: "var(--min-touch-target, 44px)",
      minHeight: "var(--min-touch-target, 44px)",
      whiteSpace: "nowrap",
    },
  },
});

// Active state for the More button when overflow is open
export const mobileMoreActive = style({
  background: `${vars.color.panelBgSecondary} !important`,
  borderColor: `${vars.color.borderHover} !important`,
});

// Overflow row — rendered below the toolbar when More is open; never shown on desktop.
// Default: row-reverse so right-handed users reach Copy/Paste/Clear with their right thumb.
// Left-handed override: :root[data-left-handed] flips to row so left thumb can reach them.
export const mobileOverflowRow = style({
  display: "none",
  "@media": {
    "screen and (max-width: 768px)": {
      display: "flex",
      flexDirection: "row-reverse",
      flexWrap: "wrap",
      gap: "0.25rem",
      padding: "0.3rem 0.75rem 0.4rem",
      background: vars.color.cardBackground,
      borderBottom: `1px solid ${vars.color.borderColor}`,
      flexShrink: 0,
    },
  },
  selectors: {
    ":root[data-left-handed] &": {
      flexDirection: "row",
    },
  },
});

// Keep each button at natural width: shrunk buttons wrap their labels and drop below the 44px target.
globalStyle(`${mobileOverflowRow} > button`, {
  flexShrink: 0,
  whiteSpace: "nowrap",
});

// Always visible — keyboard toggle and mouse mode toggle are useful on all screen sizes.
export const mobileKeyboardToggle = style({
  display: "inline-flex",
  alignItems: "center",
  "@media": {
    "screen and (max-width: 768px)": {
      minHeight: "var(--min-touch-target, 44px)",
      minWidth: "var(--min-touch-target, 44px)",
    },
  },
});

// Sticky modifier active state (CTRL / ALT armed)
export const mobileKeyActive = style({
  background: `${vars.color.accentBg} !important`,
  borderColor: `${vars.color.primary} !important`,
  color: `${vars.color.primaryText} !important`,
});

// Mouse-mode toolbar button active state
export const mouseModeActive = style({
  background: `${vars.color.accentBg} !important`,
  borderColor: `${vars.color.primary} !important`,
  color: `${vars.color.primaryText} !important`,
});

export const error = style({
  padding: "1rem",
  background: vars.color.errorBg,
  borderBottom: `1px solid ${vars.color.error}`,
  color: vars.color.error,
  fontSize: "0.875rem",
});

export const terminal = style({
  flex: 1,
  minHeight: 0,
  margin: 0,
  padding: 0,
  background: vars.color.terminalBackground,
  color: vars.color.terminalForeground,
  overflow: "hidden",
  position: "relative",
  // Safe-area padding for landscape notch (horizontal insets only)
  paddingLeft: "var(--safe-area-left, 0px)",
  paddingRight: "var(--safe-area-right, 0px)",
  "@media": {
    // Keep zero top/bottom padding — FitAddon measures the container; padding
    // causes it to undercount rows. Only respect horizontal safe-area insets.
    "screen and (max-width: 768px)": {
      padding: 0,
      paddingLeft: "var(--safe-area-left, 0px)",
      paddingRight: "var(--safe-area-right, 0px)",
    },
  },
});

export const dropZoneOverlay = style({
  position: "absolute",
  inset: 0,
  zIndex: zIndex.terminalBanner,
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  backgroundColor: "rgba(0, 0, 0, 0.45)",
  // Must not intercept drag events, or enter/leave on the overlay would unbalance the counter.
  pointerEvents: "none",
});

export const dropZoneLabel = style({
  // White on the fixed dark scrim above, in every theme (textInverse flips to dark in dark themes).
  color: "rgb(255, 255, 255)",
  fontSize: "1rem",
  fontWeight: 600,
  padding: "8px 16px",
  borderRadius: 6,
  border: "2px dashed rgba(255, 255, 255, 0.7)",
  background: "rgba(0, 0, 0, 0.3)",
  userSelect: "none",
});

export const loadingOverlay = style({
  position: "absolute",
  top: 0,
  left: 0,
  right: 0,
  bottom: 0,
  background: vars.color.overlayBackground,
  display: "flex",
  flexDirection: "column",
  alignItems: "center",
  justifyContent: "center",
  gap: "1rem",
  zIndex: zIndex.raised,
  backdropFilter: "blur(2px)",
});

export const loadingSpinner = style({
  width: "48px",
  height: "48px",
  border: `4px solid ${vars.color.terminalBorder}`,
  borderTop: `4px solid ${vars.color.success}`,
  borderRadius: "50%",
  animation: `${spin} 1s linear infinite`,
});

export const loadingText = style({
  fontSize: "0.875rem",
  color: vars.color.terminalForeground,
  fontWeight: 500,
});

export const unavailableOverlay = style({
  position: "absolute",
  top: 0,
  left: 0,
  right: 0,
  bottom: 0,
  background: vars.color.overlayBackground,
  display: "flex",
  flexDirection: "column",
  alignItems: "center",
  justifyContent: "center",
  gap: "0.5rem",
  zIndex: zIndex.raised,
});

export const unavailableIcon = style({
  fontSize: "2rem",
  color: vars.color.textMuted,
});

export const unavailableText = style({
  fontSize: "1rem",
  color: vars.color.textSecondary,
  fontWeight: 600,
});

export const unavailableSubtext = style({
  fontSize: "0.8125rem",
  color: vars.color.textMuted,
});

// ---- Resize overlay (Task 4.2.1 / R1.4) ----
// Non-blocking dimmed overlay shown while the server waits for tmux quiescence after resize.
// pointer-events: none ensures the user can still interact with the terminal.
export const resizingOverlay = style({
  position: "absolute",
  inset: 0,
  background: "rgba(0, 0, 0, 0.3)",
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  pointerEvents: "none",
  zIndex: zIndex.terminalDim,
});

const resizeSpin = keyframes({
  "0%": { transform: "rotate(0deg)" },
  "100%": { transform: "rotate(360deg)" },
});

export const resizingSpinner = style({
  width: "32px",
  height: "32px",
  border: `3px solid ${vars.color.terminalBorder}`,
  borderTop: `3px solid ${vars.color.primary}`,
  borderRadius: "50%",
  animation: `${resizeSpin} 0.8s linear infinite`,
});

export const mobileKeyboard = style({
  // React gates rendering via isKeyboardVisible — CSS provides layout only.
  // No media-query hiding here so foldable/tablet widths (>768px) still work
  // when the user explicitly enables the keyboard via the toggle button.
  display: "flex",
  flexDirection: "column",
  gap: "0.25rem",
  // No side padding beyond the notch insets: the key row needs the full width.
  padding: "0.4rem var(--safe-area-right, 0px) 0.4rem var(--safe-area-left, 0px)",
  paddingBottom: "max(var(--safe-area-bottom, 0px), 0.4rem)",
  background: vars.color.terminalTabsBg,
  borderTop: `1px solid ${vars.color.terminalBorder}`,
  flexShrink: 0,
  "@media": {
    // Too short for every key row (landscape, small phones): two rows show and the rest scroll into view.
    "(pointer: coarse) and (max-height: 640px)": {
      // Two rows, the 2px gap and 2px padding each side, and the top border.
      maxHeight: "calc(2 * var(--min-touch-target, 44px) + 8px)",
      paddingTop: "2px",
      paddingBottom: "max(var(--safe-area-bottom, 0px), 2px)",
      gap: "2px",
      overflowY: "auto",
      // Give way inside a crushed pane instead of spilling under the action tray.
      flexShrink: 1,
      minHeight: 0,
    },
  },
  selectors: { ':root[data-vkb="1"] &': { paddingTop: "2px", paddingBottom: "2px", gap: "2px" } },
});

export const mobileKeyRow = style({
  display: "flex",
  gap: "1px",
  justifyContent: "center",
  // Eight 44px keys and their gaps need 359px; a narrower pane wraps instead of shrinking them.
  flexWrap: "wrap",
  "@media": {
    // A grid keeps wrapped keys the same width as the rest; flex:1 stretched them across the row.
    "(pointer: coarse)": {
      display: "grid",
      gridTemplateColumns: "repeat(auto-fit, minmax(var(--min-touch-target, 44px), 1fr))",
      // No column gap (the keys have borders): eight 44px keys must fit a 360px screen.
      columnGap: 0,
    },
  },
});

// The Ctrl-combo row: always shown with a mouse; on touch screens behind the "^…" key, to save terminal rows.
export const mobileKeyExtraRow = style({
  "@media": {
    "(pointer: coarse)": { selectors: { '&:not([data-expanded="true"])': { display: "none" } } },
  },
});

export const mobileKeyMore = style({
  "@media": { "(pointer: fine)": { display: "none" } },
});

// Under 360px only seven 44px keys fit, so rows run on into one another instead of leaving a key stranded.
// Declared after mobileKeyRow: the same specificity, so order decides.
globalStyle(`${mobileKeyRow}:not(${mobileKeyExtraRow}:not([data-expanded="true"]))`, {
  "@media": { "(pointer: coarse) and (max-width: 359px)": { display: "contents" } },
});

// On its side a phone is wide enough for both key rows next to each other (16 keys of 44px), which gives the
// terminal a row back.
const WIDE_SHORT = `${SHORT_LANDSCAPE} and (min-width: 780px)`;
globalStyle(mobileKeyboard, {
  "@media": { [WIDE_SHORT]: { flexDirection: "row", flexWrap: "wrap", maxHeight: "calc(var(--min-touch-target, 44px) + 5px)" } },
});
globalStyle(`${mobileKeyboard}:has(${mobileKeyExtraRow}[data-expanded="true"])`, {
  "@media": { [WIDE_SHORT]: { maxHeight: "calc(2 * var(--min-touch-target, 44px) + 8px)" } },
});
globalStyle(`${mobileKeyRow}:not(${mobileKeyExtraRow})`, { "@media": { [WIDE_SHORT]: { flex: "1 1 352px" } } });
globalStyle(`${mobileKeyExtraRow}[data-expanded="true"]`, { "@media": { [WIDE_SHORT]: { flex: "1 1 100%" } } });

export const mobileKey = style({
  flex: 1,
  padding: "0.45rem 0.25rem",
  minWidth: "var(--min-touch-target, 44px)",
  minHeight: "var(--min-touch-target, 44px)",
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  background: vars.color.terminalHoverBg,
  border: `1px solid ${vars.color.terminalBorder}`,
  borderBottom: `3px solid ${vars.color.terminalBorder}`,
  borderRadius: "5px",
  color: vars.color.terminalForeground,
  fontFamily: "inherit",
  fontSize: "0.8rem",
  fontWeight: 500,
  cursor: "pointer",
  userSelect: "none",
  WebkitUserSelect: "none",
  touchAction: "manipulation",
  textAlign: "center",
  whiteSpace: "nowrap",
  transition: "background 0.08s, border-bottom-width 0.08s, transform 0.08s",
  selectors: {
    "&:active": {
      background: vars.color.terminalHoverBg,
      borderBottomWidth: "1px",
      transform: "translateY(2px)",
    },
  },
});

// Highlight ^C so users can find the interrupt key instantly
export const mobileKeyCtrlC = style({
  background: `${vars.color.errorBg} !important`,
  borderColor: `${vars.color.error} !important`,
  color: `${vars.color.errorText} !important`,
  fontWeight: "700",
  boxShadow: `0 0 0 1px ${vars.color.error}`,
});

// Story 3.2.1 — reconnecting banner overlay
export const reconnectingBanner = style({
  position: "absolute",
  top: vars.space["2"],
  left: "50%",
  transform: "translateX(-50%)",
  zIndex: zIndex.terminalBanner,
  padding: `${vars.space["1"]} ${vars.space["4"]}`,
  borderRadius: "9999px",
  background: vars.color.modalBackground,
  color: vars.color.textPrimary,
  fontSize: "0.8125rem",
  textAlign: "center",
  whiteSpace: "nowrap",
  pointerEvents: "none",
});

// Story 3.2.2 — hard-failed banner overlay
export const hardFailedBanner = style({
  position: "absolute",
  top: vars.space["2"],
  left: "50%",
  transform: "translateX(-50%)",
  zIndex: zIndex.terminalBanner,
  display: "flex",
  alignItems: "center",
  gap: vars.space["2"],
  padding: `${vars.space["1"]} ${vars.space["4"]}`,
  borderRadius: "9999px",
  background: vars.color.errorDark,
  color: vars.color.textInverse,
  fontSize: "0.8125rem",
  whiteSpace: "nowrap",
});

globalStyle(`${hardFailedBanner} button`, {
  background: "transparent",
  border: `1px solid ${vars.color.textInverse}`,
  borderRadius: "4px",
  color: vars.color.textInverse,
  padding: "2px 8px",
  cursor: "pointer",
  fontSize: "0.8125rem",
});

globalStyle(`${hardFailedBanner} button:hover`, {
  background: "rgba(255,255,255,0.2)",
});

// Shared top-centered pill positioning for the Story 1.4.5/1.4.2 surfaces
// below -- both reuse reconnectingBanner's shape/position, so the repeated
// position/transform/zIndex block is factored out once here.
const topCenteredPillPosition = {
  position: "absolute",
  top: vars.space["2"],
  left: "50%",
  transform: "translateX(-50%)",
  zIndex: zIndex.terminalOverlayPill,
} as const;

// Story 1.4.5 — scroll-forward loading pill (design/ux.md Surface 1). Reuses
// reconnectingBanner's exact shape; flex row + gap accommodates the stalled
// Cancel button that only renders once the request has been pending 8s.
export const scrollLoadingPill = style({
  ...topCenteredPillPosition,
  display: "flex",
  alignItems: "center",
  gap: vars.space["2"],
  padding: `${vars.space["1"]} ${vars.space["4"]}`,
  borderRadius: "9999px",
  background: vars.color.modalBackground,
  color: vars.color.textPrimary,
  fontSize: "0.8125rem",
  textAlign: "center",
  whiteSpace: "nowrap",
});

export const scrollLoadingPillCancel = style({
  background: "transparent",
  border: `1px solid ${vars.color.textPrimary}`,
  borderRadius: "4px",
  color: vars.color.textPrimary,
  padding: "2px 8px",
  cursor: "pointer",
  fontSize: "0.75rem",
  pointerEvents: "auto",
});

// Story 1.4.2 — ScrollSourceIndicator banner (design/ux.md Surface 2). Same
// positioning family as scrollLoadingPill but persistent (no auto-dismiss
// timer) — TerminalOutput.tsx only renders it while a forwarded page of
// history is showing, never alongside the pill (the pill unconditionally
// clears before any outcome renders).
export const scrollSourceIndicator = style({
  ...topCenteredPillPosition,
  display: "flex",
  alignItems: "center",
  gap: vars.space["1"],
  padding: `${vars.space["1"]} ${vars.space["4"]}`,
  borderRadius: "9999px",
  background: vars.color.modalBackground,
  color: vars.color.textPrimary,
  fontSize: "0.8125rem",
  textAlign: "center",
  whiteSpace: "nowrap",
  pointerEvents: "none",
});

// Story 1.4.3 — Blocked-outcome toast (design/ux.md Surface 3). Deliberately
// warningBg/warningText, not errorDark/textInverse — this is a policy
// boundary the app is enforcing by design, not a failure state.
export const blockedToast = style({
  position: "fixed",
  bottom: vars.space["6"],
  left: "50%",
  transform: "translateX(-50%)",
  // Same page-level fixed-position layer as InputDropBadge's toast.
  zIndex: zIndex.floatingTerminalUI,
  display: "flex",
  alignItems: "center",
  gap: vars.space["3"],
  maxWidth: "min(90vw, 420px)",
  padding: `${vars.space["2"]} ${vars.space["4"]}`,
  borderRadius: vars.radii.md,
  background: vars.color.warningBg,
  color: vars.color.warningText,
  fontSize: "0.8125rem",
  lineHeight: 1.4,
  boxShadow: "0 2px 8px rgba(0,0,0,0.2)",
});

export const blockedToastButton = style({
  flexShrink: 0,
  background: "transparent",
  border: `1px solid ${vars.color.warningText}`,
  borderRadius: "4px",
  color: vars.color.warningText,
  padding: "2px 8px",
  cursor: "pointer",
  fontSize: "0.75rem",
});

// Story 1.4.4 — "No more history available" line (design/ux.md Surface 4,
// Task 1.4.4b). Uses terminalTextMuted (fixed across every UI theme) rather
// than the theme-varying textMuted token: this line sits directly on the
// terminal viewport's own always-dark background (vars.color.terminalBackground,
// #1e1e1e in every theme — see theme.css.ts's terminalTokens), and
// textMuted's light-theme value (#6b6b6b) measures only 3.13:1 against it,
// failing WCAG AA (Task 1.4.4d) — terminalTextMuted (#9ca3af) measures 6.57:1.
export const noMoreHistoryLine = style({
  position: "absolute",
  top: vars.space["2"],
  left: "50%",
  transform: "translateX(-50%)",
  zIndex: zIndex.terminalOverlay,
  color: vars.color.terminalTextMuted,
  fontSize: "0.75rem",
  whiteSpace: "nowrap",
  pointerEvents: "none",
});

// Global styles for xterm.js selectors within the terminal class
globalStyle(`${terminal} .xterm-viewport::-webkit-scrollbar`, {
  width: "12px",
  height: "12px",
});

globalStyle(`${terminal} .xterm-viewport::-webkit-scrollbar-track`, {
  background: vars.color.terminalBackground,
});

globalStyle(`${terminal} .xterm-viewport::-webkit-scrollbar-thumb`, {
  background: vars.color.terminalBorder,
  borderRadius: "6px",
  border: `2px solid ${vars.color.terminalBackground}`,
});

globalStyle(`${terminal} .xterm-viewport::-webkit-scrollbar-thumb:hover`, {
  background: vars.color.terminalHoverBg,
});

globalStyle(`${terminal} .xterm-viewport::-webkit-scrollbar-corner`, {
  background: vars.color.terminalBackground,
});

globalStyle(`${terminal} .xterm-selection`, {
  background: vars.color.accentBg,
});

globalStyle(`${terminal} .xterm-helper-textarea`, {
  fontSize: "16px !important",
});

const SHORT_TOUCH = "(pointer: coarse) and (max-height: 640px)";
// The open "More" row keeps its own toggle, so it can be closed without picking an action.
const openMore = '[data-testid="toolbar-more-button"][aria-expanded="true"]';
globalStyle(
  `${typingToolbar} ${status}, ${typingToolbar} button:not(${openMore}), ${typingToolbar} [data-testid="toolbar-actions"]:not(:has(${openMore}))`,
  { "@media": { [SHORT_TOUCH]: { display: "none" } } },
);
globalStyle(mobileKeyboard, {
  "@media": {
    "(pointer: coarse) and (max-width: 359px)": {
      display: "grid",
      gridTemplateColumns: "repeat(auto-fit, minmax(var(--min-touch-target, 44px), 1fr))",
      columnGap: 0,
      alignContent: "start",
    },
  },
});
// Capped key rows: opening "^…" must show something, so its row and the key that closes it move to the top.
globalStyle(`${mobileKeyExtraRow}[data-expanded="true"]`, { "@media": { [SHORT_TOUCH]: { order: -1 } } });
globalStyle(`${mobileKeyExtraRow}[data-expanded="true"] > *`, { "@media": { [SHORT_TOUCH]: { order: -1 } } });
globalStyle(`${mobileKeyMore}[aria-expanded="true"]`, { "@media": { [SHORT_TOUCH]: { order: -2 } } });

// The "More" row can outgrow a short pane: it scrolls, leaving the terminal room for a whole "Copy all". On the
// shortest screens the soft keys make way for it, since one is picking an action rather than typing.
const withMore = `${container}:has(${mobileOverflowRow})`;
const terminalFloor = { minHeight: "calc(var(--min-touch-target, 44px) + 16px)" };
globalStyle(`${withMore} ${mobileOverflowRow}`, { "@media": { "(pointer: coarse)": { flexShrink: 1, minHeight: 0, overflowY: "auto" } } });
globalStyle(`${withMore} ${terminal}`, { "@media": { "(pointer: coarse)": terminalFloor } });
globalStyle(`${withMore} ${mobileKeyboard}`, { "@media": { [SHORT_TOUCH]: { display: "none" } } });

// Keyboard open: the toolbar is one compact row, and an opened toolbar or panel takes the soft keys' place rather
// than stacking another bar over the terminal. The toolbar's own toggle closes it again.
const typing = `:root[data-vkb="1"] ${container}`;
globalStyle(`${typing} ${toolbar}`, { "@media": { "(pointer: coarse)": { alignItems: "center", padding: "2px 4px" } } });
globalStyle(`${typing} ${actions}`, { "@media": { "(pointer: coarse)": { alignItems: "center" } } });
globalStyle(`${typing} ${toolbar}[data-connected="true"] ${statusText}, ${typing} ${toolbarButtonLabel}`, { "@media": { "(pointer: coarse)": { display: "none" } } });
// A short screen (SHORT_TOUCH) hides an expanded toolbar's actions while typing, so there the keys stay.
globalStyle(`${typing}:has(${toolbarActions}) ${mobileKeyboard}`, { "@media": { "(pointer: coarse) and (min-height: 641px)": { display: "none" } } });
globalStyle(`${typing}:has([data-testid^="scrolling-picker"], [data-testid^="scrolling-full"]) ${mobileKeyboard}`, {
  "@media": { "(pointer: coarse)": { display: "none" } },
});
// The scrolling panel stays within reach of its Close button and leaves ten terminal lines above it,
// but never shrinks below what it takes to show that button.
globalStyle(`${typing} [data-testid^="scrolling-picker"], ${typing} [data-testid^="scrolling-full"]`, {
  "@media": { "(pointer: coarse)": { maxHeight: "max(calc(100% - 240px), min(100%, calc(3 * var(--min-touch-target, 44px)))) !important", minHeight: 0, overflowY: "auto" } },
});
globalStyle(`${typing} [data-testid^="scrolling-"] > button:last-of-type`, {
  "@media": { "(pointer: coarse)": { position: "sticky", bottom: 0, flexShrink: 0, background: vars.color.cardBackground } },
});
// The output filter has its own close button, so the toolbar gives it the room. Children are hidden one by one, as
// above, so the live regions keep announcing.
const filtering = `${typing}:has([data-testid="terminal-output-filter"])`;
globalStyle(`${filtering} ${toolbar}[data-connected="true"]`, { "@media": { "(pointer: coarse)": { padding: 0, borderBottom: "none" } } });
globalStyle(
  `${filtering} ${toolbar}[data-connected="true"] :is(${status}, button, [data-testid="toolbar-actions"])`,
  { "@media": { "(pointer: coarse)": { display: "none" } } },
);
globalStyle(`${filtering} [data-testid="terminal-filter-status"]`, {
  "@media": { "(pointer: coarse)": { whiteSpace: "nowrap", overflow: "hidden", textOverflow: "ellipsis" } },
});
// Two rows of "More" actions, the rest scroll: on a narrow phone the whole set would leave too few terminal lines.
globalStyle(`${typing}:has(${mobileOverflowRow}) ${mobileOverflowRow}`, {
  "@media": { "(pointer: coarse)": { maxHeight: "calc(2 * var(--min-touch-target, 44px) + 16px)" } },
});
