import { style, keyframes } from "@vanilla-extract/css";
import { vars, breakpoints, zIndex } from "@/styles/theme.css";
import { SHORT_LANDSCAPE } from "@/styles/shortTouch";

// Mirrors ViewportProvider's isMobile||isFoldable (< breakpoints.inner, 900px, or
// SHORT_LANDSCAPE), which PaneSplitRenderer uses for mobile pane chrome. Keep in
// sync — a mismatch reintroduces the 768-900px gap where the tab row and pane
// chrome disagreed on whether the viewport is "mobile".
const mobileMediaQuery = `screen and (max-width: ${parseInt(breakpoints.inner, 10) - 1}px), ${SHORT_LANDSCAPE}`;

const tabFadeIn = keyframes({
  from: { opacity: 0, transform: "translateY(4px)" },
  to: { opacity: 1, transform: "translateY(0)" },
});

export const container = style({
  display: "flex",
  flexDirection: "column",
  height: "calc(var(--viewport-height, 100dvh) - var(--header-height))",
  minHeight: 0,
  overflow: "hidden",
  background: vars.color.terminalBackground,
});

export const fullscreen = style({
  height: "var(--viewport-height, 100dvh)",
});

export const header = style({
  display: "flex",
  alignItems: "center",
  justifyContent: "space-between",
  padding: "0.375rem 0.75rem",
  borderBottom: `1px solid ${vars.color.borderColor}`,
  background: vars.color.cardBackground,
  position: "sticky",
  top: 0,
  zIndex: zIndex.raised,
  flexShrink: 0,
  minHeight: "40px",
  selectors: {
    [`.${fullscreen} &`]: {
      padding: "0.25rem 0.75rem",
    },
  },
  "@media": {
    [mobileMediaQuery]: {
      padding: "0.4rem 0.75rem",
      flexWrap: "nowrap",
      gap: "0.25rem",
      minHeight: 0,
    },
  },
});

export const title = style({
  margin: 0,
  fontSize: "0.9375rem",
  fontWeight: 600,
  color: vars.color.textPrimary,
  overflow: "hidden",
  textOverflow: "ellipsis",
  whiteSpace: "nowrap",
  selectors: {
    [`.${fullscreen} &`]: {
      fontSize: "0.875rem",
    },
  },
  "@media": {
    [mobileMediaQuery]: {
      fontSize: "0.9rem",
      flex: "1 1 auto",
      minWidth: 0,
    },
  },
});

export const statusBadge = style({
  display: "inline-flex",
  alignItems: "center",
  padding: "0.0625rem 0.375rem",
  borderRadius: "9999px",
  fontSize: vars.fontSize.xs,
  fontWeight: 600,
  flexShrink: 0,
  marginLeft: "0.375rem",
  background: vars.color.surfaceSubtle,
  color: vars.color.textMuted,
  border: `1px solid ${vars.color.borderColor}`,
});

export const headerActions = style({
  display: "flex",
  alignItems: "center",
  gap: "0.25rem",
  "@media": {
    [mobileMediaQuery]: {
      flexShrink: 0,
    },
  },
});

export const fullscreenButton = style({
  background: "transparent",
  border: "none",
  fontSize: "1.1rem",
  cursor: "pointer",
  color: vars.color.textMuted,
  padding: "0.25rem 0.375rem",
  lineHeight: 1,
  transition: "color 0.2s, background 0.2s",
  borderRadius: vars.radii.sm,
  minWidth: "32px",
  minHeight: "32px",
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  selectors: {
    "&:hover": {
      color: vars.color.textPrimary,
      background: vars.color.hoverBackground,
    },
  },
});

export const switchWorkspaceButton = style({
  display: "flex",
  alignItems: "center",
  gap: "0.25rem",
  background: vars.color.primary,
  border: "none",
  fontSize: vars.fontSize.xs,
  fontWeight: 500,
  cursor: "pointer",
  color: vars.color.primaryText,
  padding: "0.25rem 0.5rem",
  lineHeight: 1,
  transition: "background 0.2s, transform 0.1s",
  borderRadius: vars.radii.sm,
  selectors: {
    "&:hover": {
      background: vars.color.primaryDark,
      transform: "translateY(-1px)",
    },
    "&:active": {
      transform: "translateY(0)",
    },
  },
});

export const queuePosition = style({
  fontSize: vars.fontSize.xs,
  color: vars.color.textMuted,
  padding: "0.125rem 0.375rem",
  background: vars.color.hoverBackground,
  borderRadius: vars.radii.sm,
  whiteSpace: "nowrap",
  userSelect: "none",
});

export const navButton = style({
  background: "transparent",
  border: "none",
  fontSize: "1.1rem",
  cursor: "pointer",
  color: vars.color.textMuted,
  padding: "0.25rem 0.375rem",
  lineHeight: 1,
  transition: "color 0.2s, background 0.2s",
  borderRadius: vars.radii.sm,
  fontWeight: "bold",
  minWidth: "32px",
  minHeight: "32px",
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  selectors: {
    "&:hover": {
      color: vars.color.textPrimary,
      background: vars.color.hoverBackground,
    },
    "&:disabled": {
      opacity: 0.3,
      cursor: "not-allowed",
    },
  },
});

export const navButtonWithLabel = style({
  display: "flex",
  flexDirection: "column",
  alignItems: "center",
  gap: "1px",
});

export const navSessionLabel = style({
  fontSize: "0.6rem",
  color: vars.color.textMuted,
  maxWidth: "72px",
  overflow: "hidden",
  textOverflow: "ellipsis",
  whiteSpace: "nowrap",
  lineHeight: 1,
  userSelect: "none",
});

export const closeButton = style({
  background: "transparent",
  border: "none",
  fontSize: "1.1rem",
  cursor: "pointer",
  color: vars.color.textMuted,
  padding: "0.25rem 0.375rem",
  lineHeight: 1,
  transition: "color 0.2s, background 0.2s",
  borderRadius: vars.radii.sm,
  minWidth: "32px",
  minHeight: "32px",
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  selectors: {
    "&:hover": {
      color: vars.color.error,
      background: vars.color.errorBg,
    },
  },
});

export const tabsWrapper = style({
  position: "relative",
  flexShrink: 0,
});

export const tabs = style({
  display: "flex",
  borderBottom: `1px solid ${vars.color.borderColor}`,
  background: vars.color.background,
  padding: "0 0.5rem",
  gap: "0.125rem",
  flexShrink: 0,
  // Scrollable at every width; thin visible scrollbar on desktop so mouse users can drag it.
  overflowX: "auto",
  overflowY: "hidden",
  scrollbarWidth: "thin",
  "@media": {
    [mobileMediaQuery]: {
      padding: "0 0.25rem",
      gap: "0",
      scrollbarWidth: "none",
      selectors: {
        "&::-webkit-scrollbar": { display: "none" },
      },
    },
  },
});

// ponytail: static fade, not scroll-position-aware — good enough to signal
// "more tabs" on mobile without a ResizeObserver/scroll-listener.
export const tabsFade = style({
  display: "none",
  "@media": {
    [mobileMediaQuery]: {
      display: "block",
      position: "absolute",
      top: 0,
      bottom: "1px", // sit above the tabs' borderBottom
      right: 0,
      width: "20px",
      pointerEvents: "none",
      background: `linear-gradient(to right, transparent, ${vars.color.background})`,
    },
  },
});

export const tab = style({
  display: "flex",
  alignItems: "center",
  gap: "0.375rem",
  padding: "0.5rem 0.75rem",
  border: "none",
  background: "transparent",
  color: vars.color.textMuted,
  fontSize: vars.fontSize.sm,
  fontWeight: 500,
  cursor: "pointer",
  transition: "color 0.2s, border-color 0.2s",
  borderBottom: "2px solid transparent",
  position: "relative",
  flexShrink: 0,
  whiteSpace: "nowrap",
  selectors: {
    "&:hover": {
      color: vars.color.textPrimary,
    },
    // Inset so the scrolling tab row can't clip the ring.
    "&:focus-visible": {
      outline: `2px solid ${vars.color.primary}`,
      outlineOffset: "-2px",
    },
  },
  "@media": {
    [mobileMediaQuery]: {
      padding: "0.5rem 0.6rem",
      fontSize: "0.75rem",
      whiteSpace: "nowrap",
      minHeight: "44px", // WCAG 2.5.5 AA minimum touch target
      display: "flex",
      alignItems: "center",
    },
  },
});

export const active = style({
  color: vars.color.primary,
  borderBottomColor: vars.color.primary,
});

export const tabIcon = style({
  fontSize: "1rem",
  lineHeight: 1,
  "@media": {
    [mobileMediaQuery]: {
      fontSize: "0.875rem",
    },
  },
});

export const tabLabel = style({
  lineHeight: 1,
});

export const content = style({
  flex: 1,
  minHeight: 0,
  overflowY: "auto",
  padding: "1rem",
  display: "flex",
  flexDirection: "column",
  "@media": {
    [mobileMediaQuery]: {
      padding: "0.75rem",
    },
  },
  // On touch screens the terminal takes the full width and height of its tab: thumb-sized keys need both.
  selectors: { "&:has(> [data-terminal-visible])": { "@media": { "(pointer: coarse)": { padding: 0 } } } },
});

export const fullscreenContent = style({
  padding: 0,
  overflow: "hidden",
});

export const tabContent = style({
  flex: 1,
  minHeight: 0,
  height: "100%",
  display: "flex",
  flexDirection: "column",
  animation: `${tabFadeIn} 0.2s ease-out both`,
  selectors: {
    // Used by always-mounted tab panels (e.g. Files) that stay in the DOM
    // across tab switches to preserve internal state (tree/scroll/editor)
    // instead of unmounting. See ADR-009 / css-architecture.md — layout
    // visibility is expressed via a data attribute, not an inline style.
    '&[data-active="false"]': {
      display: "none",
    },
  },
});

export const placeholder = style({
  padding: "2rem",
  textAlign: "center",
  color: vars.color.textMuted,
  fontStyle: "italic",
});

export const infoGrid = style({
  display: "grid",
  gridTemplateColumns: "repeat(auto-fit, minmax(300px, 1fr))",
  gap: "1rem",
  userSelect: "text",
  "@media": {
    [mobileMediaQuery]: {
      gridTemplateColumns: "1fr",
      gap: "0.75rem",
    },
  },
});

export const infoItem = style({
  display: "flex",
  flexDirection: "column",
  gap: "0.5rem",
  padding: "0.75rem",
  background: vars.color.cardBackground,
  borderRadius: vars.radii.md,
  border: `1px solid ${vars.color.borderColor}`,
  "@media": {
    [mobileMediaQuery]: {
      padding: "0.625rem",
    },
  },
});

export const infoLabel = style({
  fontSize: vars.fontSize.xs,
  fontWeight: 600,
  color: vars.color.textMuted,
  textTransform: "uppercase",
  letterSpacing: "0.05em",
});

export const infoValue = style({
  fontSize: vars.fontSize.sm,
  color: vars.color.textPrimary,
  wordBreak: "break-all",
  fontWeight: 500,
  display: "flex",
  alignItems: "center",
  gap: "0.5rem",
});

export const editButton = style({
  background: "transparent",
  border: "none",
  cursor: "pointer",
  padding: "0.25rem",
  fontSize: "0.875rem",
  opacity: 0.6,
  transition: "opacity 0.2s",
  selectors: {
    "&:hover": {
      opacity: 1,
    },
  },
});

export const editContainer = style({
  display: "flex",
  alignItems: "center",
  gap: "0.5rem",
  width: "100%",
});

export const editInput = style({
  flex: 1,
  padding: "0.375rem 0.5rem",
  fontSize: vars.fontSize.sm,
  border: `1px solid ${vars.color.inputBorder}`,
  borderRadius: vars.radii.sm,
  background: vars.color.inputBackground,
  color: vars.color.inputText,
  fontFamily: "inherit",
  selectors: {
    "&:focus": {
      outline: "none",
      borderColor: vars.color.inputFocusBorder,
    },
  },
});

export const saveButton = style({
  padding: "0.375rem 0.625rem",
  border: "none",
  borderRadius: vars.radii.sm,
  cursor: "pointer",
  fontSize: vars.fontSize.sm,
  fontWeight: 600,
  transition: "background 0.2s, transform 0.1s",
  background: vars.color.primary,
  color: vars.color.primaryText,
  selectors: {
    "&:hover": {
      background: vars.color.primaryDark,
      transform: "translateY(-1px)",
    },
    "&:active": {
      transform: "translateY(0)",
    },
  },
});

export const cancelButton = style({
  padding: "0.375rem 0.625rem",
  border: "none",
  borderRadius: vars.radii.sm,
  cursor: "pointer",
  fontSize: vars.fontSize.sm,
  fontWeight: 600,
  transition: "background 0.2s",
  background: vars.color.cardBackground,
  color: vars.color.textMuted,
  selectors: {
    "&:hover": {
      background: vars.color.hoverBackground,
      color: vars.color.textPrimary,
    },
  },
});

export const noTerminalPlaceholder = style({
  display: "flex",
  flexDirection: "column",
  alignItems: "center",
  justifyContent: "center",
  height: "100%",
  minHeight: "200px",
  gap: "0.75rem",
  padding: "2rem",
  textAlign: "center",
  color: vars.color.textMuted,
});

export const noTerminalIcon = style({
  fontSize: "2.5rem",
  opacity: 0.5,
});

export const noTerminalText = style({
  margin: 0,
  fontSize: "1.125rem",
  fontWeight: 600,
  color: vars.color.textPrimary,
  opacity: 0.7,
});

export const noTerminalSubtext = style({
  margin: 0,
  fontSize: vars.fontSize.sm,
  color: vars.color.textMuted,
  maxWidth: "400px",
  lineHeight: 1.5,
});

export const moreActionsButton = style({
  background: "transparent",
  border: "none",
  fontSize: "1.25rem",
  cursor: "pointer",
  color: vars.color.textMuted,
  padding: "0.25rem 0.375rem",
  lineHeight: 1,
  transition: "color 0.2s, background 0.2s",
  borderRadius: vars.radii.sm,
  minWidth: "32px",
  minHeight: "32px",
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  selectors: {
    "&:hover": {
      color: vars.color.textPrimary,
      background: vars.color.hoverBackground,
    },
  },
});

export const actionSheet = style({
  display: "flex",
  flexDirection: "column",
  gap: "4px",
  marginTop: "0.5rem",
});

export const actionSheetItem = style({
  minHeight: "52px",
  padding: "0 16px",
  textAlign: "left",
  fontSize: "16px",
  borderRadius: vars.radii.md,
  background: "transparent",
  border: "none",
  cursor: "pointer",
  color: vars.color.textPrimary,
  display: "flex",
  alignItems: "center",
  transition: "background 0.12s",
  selectors: {
    "&:hover": {
      background: vars.color.hoverBackground,
    },
    "&:active": {
      background: vars.color.hoverBackground,
    },
  },
});

export const actionSheetItemDestructive = style({
  color: vars.color.error,
});

export const actionDivider = style({
  border: "none",
  borderTop: `1px solid ${vars.color.borderColor}`,
  margin: "8px 0",
});

export const actionButton = style({
  padding: "0.375rem 0.75rem",
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.sm,
  background: vars.color.cardBackground,
  color: vars.color.textPrimary,
  cursor: "pointer",
  fontSize: vars.fontSize.sm,
  transition: "background 0.15s",
  selectors: {
    "&:hover": {
      background: vars.color.hoverBackground,
    },
  },
});

export const actionButtonDanger = style({
  background: vars.color.error,
  color: vars.color.primaryText,
  border: "none",
  selectors: {
    "&:hover": {
      opacity: 0.9,
    },
  },
});

export const actionButtonSave = style({
  background: vars.color.primary,
  color: vars.color.primaryText,
  border: "none",
  selectors: {
    "&:hover": {
      background: vars.color.primaryDark,
    },
  },
});

export const fullscreenMobileHeader = style({
  "@media": {
    [mobileMediaQuery]: {
      padding: "0.25rem 0.5rem",
      flexWrap: "nowrap",
      rowGap: 0,
    },
  },
});

export const fullscreenMobileTitle = style({
  "@media": {
    [mobileMediaQuery]: {
      flex: "1 1 auto",
      fontSize: "0.875rem",
      whiteSpace: "nowrap",
      overflow: "hidden",
      textOverflow: "ellipsis",
      minWidth: 0,
    },
  },
});

export const fullscreenMobileHeaderActions = style({
  "@media": {
    [mobileMediaQuery]: {
      flexShrink: 0,
    },
  },
});

export const fullscreenMobileTabs = style({
  "@media": {
    [mobileMediaQuery]: {
      padding: "0 0.25rem",
      borderBottom: `1px solid ${vars.color.borderColor}`,
    },
  },
});

export const tabDisabled = style({
  opacity: 0.4,
  cursor: "not-allowed",
});

export const disabledTabHint = style({
  position: "absolute",
  top: "100%",
  right: "0.5rem",
  zIndex: zIndex.raised,
  marginTop: "0.25rem",
  padding: "0.375rem 0.625rem",
  borderRadius: vars.radii.sm,
  background: vars.color.cardBackground,
  border: `1px solid ${vars.color.borderColor}`,
  color: vars.color.textPrimary,
  fontSize: vars.fontSize.xs,
  maxWidth: "min(280px, 90vw)",
  boxShadow: "0 2px 8px rgba(0, 0, 0, 0.15)",
  cursor: "pointer",
});

export const workflowSection = style({
  display: "contents",
});
