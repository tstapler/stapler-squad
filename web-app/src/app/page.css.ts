import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";
import { viewportOverlay, visibleVh } from "@/styles/viewportOverlay";

export const page = style({
  // Story 2.2.2: fill remaining height inside CockpitShell so the cockpit grid
  // can use height: 100% to fill the viewport without scrolling.
  flex: 1,
  display: "flex",
  flexDirection: "column",
  minHeight: 0,
  backgroundColor: vars.color.background,
  color: vars.color.textPrimary,
  overflow: "hidden",
});

export const modal = style({
  ...viewportOverlay,
  background: vars.color.overlayBackground,
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  zIndex: 1000,
  padding: "1rem",
  paddingTop: "calc(var(--header-height) + 0.5rem)",
  "@media": {
    "screen and (max-width: 768px)": {
      padding: "0",
      paddingTop: "var(--header-height)",
      // Stretch instead of center — modal fills from header down, no gap above terminal
      alignItems: "stretch",
      justifyContent: "flex-start",
    },
  },
});

export const modalContent = style({
  background: vars.color.cardBackground,
  borderRadius: "12px",
  maxWidth: "1200px",
  width: "100%",
  height: visibleVh(60),
  maxHeight: visibleVh(60),
  overflow: "hidden",
  display: "flex",
  flexDirection: "column",
  boxShadow: "0 20px 25px -5px rgba(0, 0, 0, 0.1), 0 10px 10px -5px rgba(0, 0, 0, 0.04)",
  "@media": {
    "screen and (max-width: 768px)": {
      maxHeight: "calc(var(--viewport-height, 100dvh) - var(--header-height))",
      height: "calc(var(--viewport-height, 100dvh) - var(--header-height))",
      borderRadius: "0",
      maxWidth: "100%",
    },
  },
});

export const modalHeader = style({
  display: "flex",
  alignItems: "center",
  justifyContent: "space-between",
  padding: "1.5rem",
  borderBottom: `1px solid ${vars.color.borderColor}`,
  "@media": {
    "screen and (max-width: 768px)": {
      padding: "1rem",
    },
  },
});

export const closeButton = style({
  background: "transparent",
  border: "none",
  fontSize: "1.5rem",
  cursor: "pointer",
  color: vars.color.textMuted,
  padding: "0.5rem",
  lineHeight: "1",
  transition: "color 0.2s",
  selectors: {
    "&:hover": {
      color: vars.color.textPrimary,
    },
  },
});

export const modalBody = style({
  padding: "1.5rem",
  overflowY: "auto",
  "@media": {
    "screen and (max-width: 768px)": {
      padding: "1rem",
    },
  },
});

export const cancelButton = style({
  padding: `${vars.space["2"]} 20px`,
  borderRadius: vars.radii.lg,
  fontSize: "0.875rem",
  fontWeight: 600,
  cursor: "pointer",
  background: vars.color.cardBackground,
  color: vars.color.textPrimary,
  border: `1px solid ${vars.color.borderColor}`,
  transition: "background-color 0.2s ease, border-color 0.2s ease, color 0.2s ease, opacity 0.2s ease, transform 0.2s ease, box-shadow 0.2s ease",
  selectors: {
    "&:hover": { background: vars.color.hoverBackground, borderColor: vars.color.borderHover },
  },
});

export const dangerButton = style({
  padding: `${vars.space["2"]} 20px`,
  borderRadius: vars.radii.lg,
  fontSize: "0.875rem",
  fontWeight: 600,
  cursor: "pointer",
  background: vars.color.error,
  color: vars.color.primaryText,
  border: `1px solid ${vars.color.error}`,
  transition: "background-color 0.2s ease, border-color 0.2s ease, color 0.2s ease, opacity 0.2s ease, transform 0.2s ease, box-shadow 0.2s ease",
  selectors: {
    "&:hover": { background: vars.color.errorDark },
    "&:disabled": { opacity: 0.5, cursor: "not-allowed" },
  },
});

export const cockpitContainer = style({
  flex: 1,
  minHeight: 0,
  display: "flex",
  flexDirection: "column",
  overflow: "hidden",
});

export const deleteConfirmActions = style({
  display: "flex",
  gap: "0.5rem",
  justifyContent: "flex-end",
  marginTop: "1.5rem",
});
