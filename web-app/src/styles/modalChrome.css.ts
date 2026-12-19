import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";

// ── Animated modal chrome ───────────────────────────────────────────────────
// Header/title/subtitle used inside the ModalFrame session dialogs (ConfirmKillDialog,
// ResumeSessionModal).

export const animatedHeader = style({
  padding: "24px 24px 16px 24px",
  borderBottom: `1px solid ${vars.color.modalBorder}`,
});

export const animatedTitle = style({
  margin: "0 0 4px 0",
  fontSize: "20px",
  fontWeight: 600,
  color: vars.color.textPrimary,
});

/** Base subtitle style — compose with `style([animatedSubtitleBase, {...}])` for per-site tweaks. */
export const animatedSubtitleBase = style({
  margin: 0,
  fontSize: "14px",
  color: vars.color.textSecondary,
});

// ── Static confirm-dialog surface ───────────────────────────────────────────
// Token-based content/heading/body shared by the ModalFrame confirm dialogs.

/** Inner content of a `ModalFrame` confirm dialog; the frame owns the surface, this owns padding and scrolling. */
export const confirmContent = style({
  padding: vars.space["6"],
  display: "flex",
  flexDirection: "column",
  gap: vars.space["4"],
  flex: 1,
  minHeight: 0,
  overflowY: "auto",
});

export const confirmHeading = style({
  fontSize: vars.fontSize.lg,
  fontWeight: vars.fontWeight.semibold,
  color: vars.color.textPrimary,
  margin: 0,
});

export const confirmBody = style({
  color: vars.color.textSecondary,
  fontSize: vars.fontSize.base,
  margin: 0,
  lineHeight: "1.5",
});

// ── Static confirm-dialog action row ────────────────────────────────────────
// Token-based (non-animated) footer buttons shared by the backlog/settings
// confirm dialogs (VaguenessPromptModal, BackwardSyncConfirmDialog).

export const confirmActions = style({
  display: "flex",
  gap: vars.space["3"],
  justifyContent: "flex-end",
  marginTop: vars.space["2"],
});

export const confirmPrimaryButton = style({
  backgroundColor: vars.color.primary,
  color: vars.color.primaryText,
  border: "none",
  borderRadius: vars.radii.md,
  padding: `${vars.space["2"]} ${vars.space["4"]}`,
  fontSize: vars.fontSize.base,
  fontWeight: vars.fontWeight.medium,
  cursor: "pointer",
  transition: vars.transition.fast,
  ":hover": {
    backgroundColor: vars.color.primaryHover,
  },
  ":focus-visible": {
    outline: `2px solid ${vars.color.primary}`,
    outlineOffset: "2px",
  },
});

export const confirmSecondaryButton = style({
  backgroundColor: "transparent",
  color: vars.color.textSecondary,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.md,
  padding: `${vars.space["2"]} ${vars.space["4"]}`,
  fontSize: vars.fontSize.base,
  fontWeight: vars.fontWeight.medium,
  cursor: "pointer",
  transition: vars.transition.fast,
  ":hover": {
    backgroundColor: vars.color.hoverBackground,
    borderColor: vars.color.borderHover,
  },
  ":focus-visible": {
    outline: `2px solid ${vars.color.primary}`,
    outlineOffset: "2px",
  },
});
