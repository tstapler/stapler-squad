import { style } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";

export const page = style({ padding: vars.space["4"], maxWidth: "48rem", margin: "0 auto" });
export const title = style({ fontSize: vars.fontSize.xl, color: vars.color.textPrimary, margin: `0 0 ${vars.space["4"]}` });
export const count = style({ fontSize: vars.fontSize.sm, color: vars.color.textSecondary });
export const muted = style({ color: vars.color.textMuted });
export const error = style({ color: vars.color.errorText });
