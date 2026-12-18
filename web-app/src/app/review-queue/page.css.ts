import { style, keyframes } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";
import { PHONE_MODAL_QUERY } from "@/components/sessions/queue/phoneModalQuery";
import { viewportOverlay } from "@/styles/viewportOverlay";

export const page = style({
  display: "flex",
  flexDirection: "column",
  height: "var(--rq-page-height, calc(var(--viewport-height, 100dvh) - var(--header-height)))",
  overflow: "hidden",
  background: vars.color.background,
});

export const main = style({
  flex: 1,
  display: "flex",
  flexDirection: "column",
  maxWidth: "1400px",
  width: "100%",
  margin: "0 auto",
  padding: "2rem",
  paddingRight: "calc(var(--tray-clearance, 0px) + 2rem)",
  paddingLeft: "calc(var(--tray-clearance-left, 0px) + 2rem)",
  gap: "1rem",
  overflow: "hidden",
  "@media": {
    "screen and (max-width: 768px)": {
      padding: "1rem",
      paddingRight: "calc(var(--tray-clearance, 0px) + 1rem)",
      paddingLeft: "calc(var(--tray-clearance-left, 0px) + 1rem)",
    },
  },
});

export const modal = style({
  position: "fixed",
  top: "var(--rq-modal-top, 0px)",
  left: 0,
  right: 0,
  bottom: "var(--rq-modal-bottom, 0px)",
  height: "var(--rq-modal-height, auto)",
  boxSizing: "border-box",
  background: "rgba(0, 0, 0, 0.8)",
  display: "flex",
  alignItems: "var(--rq-modal-align, center)",
  justifyContent: "center",
  padding: "2rem",
  paddingTop: "var(--header-height)",
  zIndex: 1000,
  backdropFilter: "blur(4px)",
  "@media": {
    [PHONE_MODAL_QUERY]: {
      padding: "0",
      paddingTop: "var(--header-height)",
      paddingBottom: "var(--rq-modal-pad-bottom, 0px)",
    },
  },
});

export const modalContent = style({
  maxWidth: "90vw",
  width: "90vw",
  maxHeight: "calc(var(--rq-vh, 100dvh) - var(--header-height) - 4rem)",
  height: "calc(var(--rq-vh, 100dvh) - var(--header-height) - 4rem)",
  display: "flex",
  flexDirection: "column",
  overflow: "hidden",
  background: vars.color.cardBackground,
  borderRadius: "0.5rem",
  border: `1px solid ${vars.color.borderColor}`,
  "@media": {
    [PHONE_MODAL_QUERY]: {
      maxWidth: "100vw",
      width: "100vw",
      maxHeight: "var(--rq-modal-content-height, calc(var(--viewport-height, 100dvh) - var(--header-height)))",
      height: "var(--rq-modal-content-height, calc(var(--viewport-height, 100dvh) - var(--header-height)))",
      borderRadius: "0",
    },
  },
});

export const modalContentFullscreen = style({
  maxWidth: "98vw",
  width: "98vw",
  maxHeight: "calc(var(--rq-vh, 100dvh) - var(--header-height))",
  height: "calc(var(--rq-vh, 100dvh) - var(--header-height))",
  borderRadius: "0",
  "@media": {
    "screen and (max-width: 768px)": {
      maxWidth: "100vw",
      width: "100vw",
    },
  },
});

const shimmer = keyframes({
  "0%": { backgroundPosition: "200% 0" },
  "100%": { backgroundPosition: "-200% 0" },
});

export const skeletonHeader = style({
  height: "2rem",
  width: "40%",
  borderRadius: "6px",
  background: `linear-gradient(90deg, ${vars.color.cardBackground} 25%, ${vars.color.hoverBackground} 50%, ${vars.color.cardBackground} 75%)`,
  backgroundSize: "200% 100%",
  animationName: shimmer,
  animationDuration: "1.5s",
  animationIterationCount: "infinite",
  "@media": {
    "(prefers-reduced-motion: reduce)": {
      animationName: "none",
      background: vars.color.cardBackground,
    },
  },
});

export const skeletonList = style({
  display: "flex",
  flexDirection: "column",
  gap: "12px",
  marginTop: "1rem",
});

export const skeletonCard = style({
  height: "120px",
  borderRadius: "8px",
  background: `linear-gradient(90deg, ${vars.color.cardBackground} 25%, ${vars.color.hoverBackground} 50%, ${vars.color.cardBackground} 75%)`,
  backgroundSize: "200% 100%",
  animationName: shimmer,
  animationDuration: "1.5s",
  animationIterationCount: "infinite",
  border: `1px solid ${vars.color.borderColor}`,
  "@media": {
    "(prefers-reduced-motion: reduce)": {
      animationName: "none",
      background: vars.color.cardBackground,
    },
  },
});

export const helpButton = style({
  position: "fixed",
  bottom: "1.5rem",
  right: "1.5rem",
  width: "2.25rem",
  height: "2.25rem",
  borderRadius: "50%",
  background: vars.color.primary,
  color: vars.color.primaryText,
  border: "none",
  fontSize: "1rem",
  fontWeight: 600,
  cursor: "pointer",
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  zIndex: 900,
  opacity: 0.8,
  transition: "opacity 0.15s",
  selectors: {
    "&:hover": {
      opacity: 1,
    },
  },
  "@media": {
    "screen and (max-width: 768px)": {
      display: "none",
    },
  },
});

export const helpOverlay = style({
  ...viewportOverlay,
  background: "rgba(0, 0, 0, 0.7)",
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  zIndex: 2000,
  padding: "2rem",
});

export const helpOverlayContent = style({
  background: vars.color.cardBackground,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: "0.5rem",
  padding: "1.5rem",
  minWidth: "22rem",
  maxWidth: "32rem",
  width: "100%",
});

export const helpOverlayHeader = style({
  display: "flex",
  justifyContent: "space-between",
  alignItems: "center",
  marginBottom: "1.25rem",
});

export const inlineSection = style({
  flexShrink: 0,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: "0.5rem",
  background: vars.color.cardBackground,
  padding: "0.75rem 1rem",
});

export const inlineSectionTitle = style({
  margin: 0,
  fontSize: "0.9375rem",
  fontWeight: 600,
  color: vars.color.textPrimary,
  display: "flex",
  alignItems: "center",
  gap: "0.5rem",
});

export const inlineSectionCount = style({
  fontSize: "0.75rem",
  fontWeight: 500,
  color: vars.color.textSecondary,
  background: vars.color.hoverBackground,
  borderRadius: "999px",
  padding: "0.0625rem 0.5rem",
});

export const inlineSectionList = style({
  display: "flex",
  flexDirection: "column",
  gap: "0.25rem",
  marginTop: "0.5rem",
  maxHeight: "9rem",
  overflowY: "auto",
});

export const inlineSectionRow = style({
  display: "flex",
  alignItems: "center",
  justifyContent: "space-between",
  gap: "0.75rem",
  padding: "0.375rem 0.5rem",
  borderRadius: "0.375rem",
  cursor: "pointer",
  background: "none",
  border: "none",
  width: "100%",
  textAlign: "left",
  font: "inherit",
  color: vars.color.textPrimary,
  selectors: {
    "&:hover": {
      background: vars.color.hoverBackground,
    },
  },
});

export const inlineSectionRowMeta = style({
  fontSize: "0.75rem",
  color: vars.color.textSecondary,
  whiteSpace: "nowrap",
});

export const helpOverlayCloseButton = style({
  background: "transparent",
  border: "none",
  color: vars.color.textSecondary,
  fontSize: "1.1rem",
  cursor: "pointer",
  padding: "0.25rem",
  lineHeight: "1",
  selectors: {
    "&:hover": {
      color: vars.color.textPrimary,
    },
  },
});

// Dense desktop master-detail (R1 V3): the list stays on the left and the detail is a pane on the right
// instead of a fixed overlay. At 960 px and below the same detail is the modal above.
export const pageSplit = style({ flexDirection: "row" });

export const mainSplit = style({
  flex: "0 0 clamp(440px, 38%, 600px)",
  minWidth: 0,
  maxWidth: "none",
  margin: 0,
  padding: "1rem",
  paddingRight: "1rem",
  paddingLeft: "calc(var(--tray-clearance-left, 0px) + 1rem)",
});

export const pane = style({
  flex: 1,
  minWidth: 0,
  display: "flex",
  flexDirection: "column",
  borderLeft: `1px solid ${vars.color.borderColor}`,
  background: vars.color.cardBackground,
});

export const paneContent = style({ flex: 1, minHeight: 0, display: "flex", flexDirection: "column", overflow: "hidden" });

export const panePlaceholder = style({
  margin: "auto",
  padding: "2rem",
  color: vars.color.textSecondary,
  textAlign: "center",
});
