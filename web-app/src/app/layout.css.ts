import { style } from "@vanilla-extract/css";

export const mainContent = style({
  flex: 1,
  overflow: "hidden",
  display: "flex",
  flexDirection: "column",
  // The expiry banner (components/auth/ExpiryBanner) publishes its height here so a focused control is never scrolled under it.
  scrollPaddingTop: "var(--expiry-banner-height, 0px)",
  selectors: {
    // Programmatic focus target only (tabIndex -1, not in the Tab order); a pane-sized ring after every navigation would be noise.
    "&:focus, &:focus-visible": { outline: "none" },
  },
});
