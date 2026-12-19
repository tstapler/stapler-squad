import { style, globalStyle } from "@vanilla-extract/css";
import { vars } from "@/styles/theme.css";

/** Inner content of the `ModalFrame` panel (the frame owns the surface). */
export const dialogBody = style({ padding: vars.space["6"], flex: 1, minHeight: 0, overflowY: "auto" });
export const dialogHeading = style({ margin: `0 0 ${vars.space["4"]} 0`, color: vars.color.textPrimary, fontSize: "1.25rem" });
globalStyle(`${dialogBody} p`, { margin: `${vars.space["3"]} 0`, color: vars.color.textSecondary, fontSize: "0.875rem" });
