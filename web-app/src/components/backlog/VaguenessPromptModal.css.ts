import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";

export const content = style({
  flex: 1,
  minHeight: 0,
  overflowY: "auto",
  padding: vars.space["8"],
  display: "flex",
  flexDirection: "column",
  gap: vars.space["4"],
});

export const heading = style({
  fontSize: vars.fontSize.lg,
  fontWeight: vars.fontWeight.semibold,
  color: vars.color.textPrimary,
  margin: 0,
});

export const itemTitle = style({
  fontStyle: "italic",
  color: vars.color.textSecondary,
  fontSize: vars.fontSize.base,
  margin: 0,
});

export const body = style({
  color: vars.color.textSecondary,
  fontSize: vars.fontSize.base,
  margin: 0,
  lineHeight: "1.5",
});

export const prompt = style({
  color: vars.color.textPrimary,
  fontWeight: vars.fontWeight.medium,
  margin: 0,
});

export {
  confirmActions as actions,
  confirmPrimaryButton as primaryButton,
  confirmSecondaryButton as secondaryButton,
} from "@/styles/modalChrome.css";
