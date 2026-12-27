import { keyframes, style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";

export const fieldset = style({
  border: "none",
  margin: 0,
  padding: 0,
  display: "flex",
  flexDirection: "column",
  gap: vars.space["2"],
});

export const legend = style({
  fontSize: vars.fontSize.sm,
  fontWeight: 600,
  color: vars.color.textPrimary,
  padding: 0,
});

export const radioRow = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space["2"],
  fontSize: vars.fontSize.sm,
  color: vars.color.textPrimary,
  minHeight: "44px",
});

export const reason = style({
  fontSize: vars.fontSize.xs,
  color: vars.color.warningText,
  margin: 0,
});

export const argvRow = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space["2"],
});

export const argvInput = style({
  flex: 1,
  minWidth: 0,
  padding: `${vars.space["2"]} ${vars.space["3"]}`,
  background: vars.color.inputBackground,
  border: `1px solid ${vars.color.inputBorder}`,
  borderRadius: vars.radii.sm,
  color: vars.color.inputText,
  fontFamily: vars.font.mono,
  fontSize: vars.fontSize.sm,
  minHeight: "44px",
  selectors: {
    '&[aria-invalid="true"]': { borderColor: vars.color.error },
  },
  ":focus": { borderColor: vars.color.inputFocusBorder, outline: "none" },
  ":disabled": { opacity: 0.6, cursor: "not-allowed" },
});

export const smallBtn = style({
  padding: `${vars.space["1"]} ${vars.space["2"]}`,
  borderRadius: vars.radii.sm,
  fontSize: vars.fontSize.sm,
  cursor: "pointer",
  border: `1px solid ${vars.color.borderColor}`,
  background: "transparent",
  color: vars.color.textPrimary,
  minHeight: "44px",
  minWidth: "44px",
  ":hover": { background: vars.color.hoverBackground },
  ":disabled": { opacity: 0.5, cursor: "not-allowed" },
});

export const fieldError = style({
  fontSize: vars.fontSize.xs,
  color: vars.color.errorText,
  margin: 0,
});

export const pasteArea = style({
  padding: vars.space["2"],
  background: vars.color.inputBackground,
  border: `1px solid ${vars.color.inputBorder}`,
  borderRadius: vars.radii.sm,
  color: vars.color.inputText,
  fontFamily: vars.font.mono,
  fontSize: vars.fontSize.sm,
  minHeight: "64px",
});

export const previewList = style({
  display: "flex",
  flexWrap: "wrap",
  gap: vars.space["1"],
  listStyle: "none",
  margin: 0,
  padding: 0,
});

export const previewArg = style({
  fontFamily: vars.font.mono,
  fontSize: vars.fontSize.xs,
  color: vars.color.textPrimary,
  background: vars.color.surfaceSubtle,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.sm,
  padding: `${vars.space["1"]} ${vars.space["2"]}`,
});

export const note = style({
  display: "flex",
  alignItems: "flex-start",
  gap: vars.space["2"],
  fontSize: vars.fontSize.xs,
  color: vars.color.textMuted,
  margin: 0,
});

export const noteLabel = style({
  fontWeight: 600,
  color: vars.color.textPrimary,
});

export const probeBox = style({
  display: "flex",
  flexDirection: "column",
  gap: vars.space["2"],
  padding: vars.space["3"],
  background: vars.color.surfaceSubtle,
  border: `1px solid ${vars.color.borderColor}`,
  borderRadius: vars.radii.md,
});

export const probeSteps = style({
  listStyle: "none",
  margin: 0,
  padding: 0,
  display: "flex",
  flexDirection: "column",
  gap: vars.space["1"],
  fontSize: vars.fontSize.sm,
  color: vars.color.textPrimary,
});

export const stepFail = style({ color: vars.color.errorText });
export const stepWarn = style({ color: vars.color.warningText });
export const stepMuted = style({ color: vars.color.textMuted });

export const stderrPre = style({
  margin: 0,
  padding: vars.space["2"],
  background: vars.color.inputBackground,
  border: `1px solid ${vars.color.inputBorder}`,
  borderRadius: vars.radii.sm,
  fontFamily: vars.font.mono,
  fontSize: vars.fontSize.xs,
  color: vars.color.textPrimary,
  overflow: "auto",
  maxHeight: "160px",
  whiteSpace: "pre-wrap",
});

const spin = keyframes({ to: { transform: "rotate(360deg)" } });

export const spinner = style({
  display: "inline-block",
  width: "14px",
  height: "14px",
  border: `2px solid ${vars.color.borderColor}`,
  borderTopColor: vars.color.primary,
  borderRadius: "50%",
  animation: `${spin} 0.8s linear infinite`,
  "@media": {
    "(prefers-reduced-motion: reduce)": { animation: "none" },
  },
});

export const statusLine = style({
  display: "flex",
  alignItems: "center",
  gap: vars.space["2"],
  fontSize: vars.fontSize.sm,
  color: vars.color.textPrimary,
});

export const stepIcon = style({
  display: "inline-block",
  width: "1.25em",
  fontWeight: 700,
});
