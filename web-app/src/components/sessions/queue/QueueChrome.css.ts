import { style } from "@vanilla-extract/css";
import { vars, zIndex } from "@/styles/theme.css";
import { viewportOverlay } from "@/styles/viewportOverlay";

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

export const stripSticky = style({ position: "sticky", top: 0, zIndex: zIndex.raised });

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
  ...viewportOverlay,
  // A full-page dialog: above the fixed BottomNav so the sheet's last controls are not covered by it.
  zIndex: zIndex.dialog,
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
    "(max-width: 899px)": { bottom: "calc(var(--bottom-nav-height, 72px) + 128px)" },
  },
});

export const menuAnchor = style({ position: "relative" });

export const menu = style({
  position: "absolute",
  top: "100%",
  right: 0,
  zIndex: zIndex.dropdown,
  display: "flex",
  flexDirection: "column",
  minWidth: "220px",
  padding: "4px",
  background: vars.color.modalBackground,
  border: `1px solid ${vars.color.borderStrong}`,
  borderRadius: vars.radii.md,
  boxShadow: "0 8px 24px rgba(0, 0, 0, 0.3)",
});

export const menuItem = style({
  display: "flex",
  alignItems: "center",
  justifyContent: "space-between",
  gap: "12px",
  minHeight: "44px",
  padding: "0 12px",
  font: "inherit",
  textAlign: "left",
  color: vars.color.textPrimary,
  background: "none",
  border: "none",
  borderRadius: vars.radii.sm,
  cursor: "pointer",
  selectors: {
    "&:hover": { background: vars.color.hoverBackground },
    "&:focus-visible": { outline: `3px solid ${vars.color.primary}`, outlineOffset: "-3px" },
    "&[aria-disabled='true']": { color: vars.color.textDisabled, cursor: "not-allowed" },
  },
});

export const lanesBar = style({ borderBottom: `1px solid ${vars.color.borderSubtle}` });

// Dense surface: the panel card's border and 20 px padding are chrome the phone cannot spare. `&&` outranks the legacy `panel` class.
export const densePanel = style({
  selectors: { "&&": { border: "none", borderRadius: 0, padding: 0 } },
});

// The row's own action group once decisions have moved to the tray or pane: a compact row, not the legacy side column.
export const denseItemActions = style({ display: "flex", flexWrap: "wrap", justifyContent: "flex-end", alignItems: "center", gap: "8px", minWidth: 0 });

// The help overlay's footnote: small and muted, inside the card's padding like the hints above it.
export const helpNote = style({ margin: "12px 0 0", fontSize: vars.fontSize.sm, color: vars.color.textSecondary });

// Dense empty tier with informational items below: one muted line, not the legacy centered block.
export const denseEmptyNote = style({ margin: 0, padding: "8px 12px", fontSize: vars.fontSize.sm, color: vars.color.textSecondary });
