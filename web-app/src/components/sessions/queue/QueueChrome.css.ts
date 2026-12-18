import { style } from "@vanilla-extract/css";
import { vars, zIndex } from "@/styles/theme.css";

// Chrome budget (R1): the strip is one reserved 52 px element; chips and buttons are >= 44 px with >= 8 px gaps.
export const strip = style({
  display: "flex",
  alignItems: "center",
  gap: "8px",
  minHeight: "52px",
  padding: "0 12px",
  boxSizing: "border-box",
  borderBottom: `1px solid ${vars.color.borderSubtle}`,
  background: vars.color.background,
});

export const stripTitle = style({ margin: 0, fontSize: vars.fontSize.lg, fontWeight: vars.fontWeight.bold });
export const stripMeta = style({ fontSize: vars.fontSize.sm, color: vars.color.textSecondary, whiteSpace: "nowrap" });
export const spacer = style({ flex: 1 });

export const touchButton = style({
  minWidth: "44px",
  minHeight: "44px",
  padding: "0 12px",
  font: "inherit",
  color: vars.color.textPrimary,
  background: vars.color.cardBackground,
  border: `1px solid ${vars.color.borderStrong}`,
  borderRadius: vars.radii.md,
  cursor: "pointer",
  selectors: {
    "&:focus-visible": { outline: `3px solid ${vars.color.primary}`, outlineOffset: "2px" },
    "&[aria-pressed='true'], &[aria-expanded='true']": { background: vars.color.primary, color: vars.color.primaryText },
    "&:disabled": { color: vars.color.textDisabled, cursor: "not-allowed" },
  },
});

export const laneRow = style({
  display: "flex",
  gap: "8px",
  padding: "8px 12px",
  overflowX: "auto",
});

export const lanePanel = style({ display: "flex", flexDirection: "column", gap: "8px", padding: "0 12px 8px" });

export const laneEntry = style({
  display: "flex",
  justifyContent: "space-between",
  gap: "12px",
  minHeight: "44px",
  alignItems: "center",
  padding: "0 8px",
  font: "inherit",
  textAlign: "left",
  color: vars.color.textPrimary,
  background: "none",
  border: "none",
  borderRadius: vars.radii.md,
  cursor: "pointer",
  selectors: {
    "&:hover": { background: vars.color.hoverBackground },
    "&:focus-visible": { outline: `3px solid ${vars.color.primary}`, outlineOffset: "2px" },
  },
});

export const statusSlot = style({
  display: "flex",
  alignItems: "center",
  gap: "8px",
  padding: "0 12px",
  minHeight: "44px",
  fontSize: vars.fontSize.sm,
  background: vars.color.warningBg,
  color: vars.color.warningText,
});

export const sheetBackdrop = style({
  position: "fixed",
  inset: 0,
  zIndex: zIndex.modal,
  display: "flex",
  alignItems: "flex-end",
  justifyContent: "center",
  background: vars.color.overlayBackground,
});

export const sheet = style({
  width: "100%",
  maxWidth: "480px",
  maxHeight: "80%",
  overflowY: "auto",
  padding: "12px 16px",
  paddingBottom: "max(12px, var(--safe-area-bottom, 0px))",
  boxSizing: "border-box",
  background: vars.color.modalBackground,
  borderRadius: `${vars.radii.lg} ${vars.radii.lg} 0 0`,
});

export const sheetHeader = style({ display: "flex", alignItems: "center", gap: "8px", marginBottom: "8px" });

export const snackbar = style({
  position: "fixed",
  left: "50%",
  bottom: "24px",
  transform: "translateX(-50%)",
  zIndex: zIndex.toast,
  display: "flex",
  alignItems: "center",
  gap: "12px",
  maxWidth: "min(480px, calc(100vw - 24px))",
  padding: "6px 8px 6px 16px",
  boxSizing: "border-box",
  fontSize: vars.fontSize.sm,
  color: vars.color.textPrimary,
  background: vars.color.modalBackground,
  border: `1px solid ${vars.color.borderStrong}`,
  borderRadius: vars.radii.lg,
  "@media": {
    // Clear the fixed BottomNav and the detail tray (about 110 px) on a phone.
    "(max-width: 900px)": { bottom: "calc(var(--bottom-nav-height, 72px) + 128px)" },
  },
});
