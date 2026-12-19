import { style, keyframes } from "@vanilla-extract/css";
import { vars, zIndex } from "@/styles/theme.css";
import { VV_HEIGHT, VV_TOP, visibleVh } from "@/styles/viewportOverlay";

const slideUp = keyframes({
  from: { opacity: 0, transform: "translate(-50%, calc(-50% + 8px))" },
  to: { opacity: 1, transform: "translate(-50%, -50%)" },
});

// Same backdrop as ModalFrame (one overlay surface, one z-index slot); only the content panel differs here.
export { frameOverlay as overlay } from "./ModalFrame.css";

export const content = style({
  position: "fixed",
  top: `calc(${VV_TOP} + ${VV_HEIGHT} / 2)`,
  left: "50%",
  transform: "translate(-50%, -50%)",
  background: vars.color.modalBackground,
  border: `1px solid ${vars.color.modalBorder}`,
  borderRadius: vars.radii.lg,
  padding: vars.space["6"],
  width: "90vw",
  maxWidth: "560px",
  maxHeight: visibleVh(85),
  overflowY: "auto",
  animation: `${slideUp} 0.15s ease`,
  zIndex: zIndex.radixModalContent,
  // Safe area for mobile
  paddingBottom: `max(${vars.space["6"]}, var(--safe-area-bottom, 0px))`,
});

export const title = style({
  fontSize: vars.fontSize.lg,
  fontWeight: "600",
  color: vars.color.textPrimary,
  marginBottom: vars.space["2"],
});

export const description = style({
  fontSize: vars.fontSize.sm,
  color: vars.color.textMuted,
  marginBottom: vars.space["4"],
});

export const footer = style({
  display: "flex",
  justifyContent: "flex-end",
  gap: vars.space["2"],
  marginTop: vars.space["6"],
  paddingTop: vars.space["4"],
  borderTop: `1px solid ${vars.color.borderColor}`,
});

export const closeButton = style({
  position: "absolute",
  top: vars.space["4"],
  right: vars.space["4"],
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  width: "32px",
  height: "32px",
  borderRadius: vars.radii.md,
  border: "none",
  background: "transparent",
  color: vars.color.textMuted,
  cursor: "pointer",
  fontSize: "18px",
  selectors: {
    "&:hover": { background: vars.color.hoverBackground, color: vars.color.textPrimary },
    "&:focus-visible": { outline: `2px solid ${vars.color.primary}`, outlineOffset: "2px" },
  },
});
