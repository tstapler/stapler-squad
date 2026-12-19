import { style, styleVariants, keyframes } from "@vanilla-extract/css";
import { vars, zIndex } from "@/styles/theme.css";
import { VV_HEIGHT, VV_TOP, viewportOverlay, visibleMaxHeight, visibleVh } from "@/styles/viewportOverlay";

const fadeIn = keyframes({ from: { opacity: 0 }, to: { opacity: 1 } });
const popIn = keyframes({
  from: { opacity: 0, transform: "translate(-50%, calc(-50% + 8px))" },
  to: { opacity: 1, transform: "translate(-50%, -50%)" },
});
const sheetIn = keyframes({ from: { transform: "translateY(24px)", opacity: 0 }, to: { transform: "translateY(0)", opacity: 1 } });
const drawerFromRight = keyframes({ from: { transform: "translateX(24px)", opacity: 0 }, to: { transform: "translateX(0)", opacity: 1 } });
const drawerFromLeft = keyframes({ from: { transform: "translateX(-24px)", opacity: 0 }, to: { transform: "translateX(0)", opacity: 1 } });

const noMotion = { "(prefers-reduced-motion: reduce)": { animation: "none" } } as const;

export const frameOverlay = style({
  ...viewportOverlay,
  background: vars.color.overlayBackground,
  animation: `${fadeIn} 0.15s ease`,
  zIndex: zIndex.radixModalOverlay,
  "@media": noMotion,
});

/** Panel surface shared by every variant; the caller's own header/body/footer styles live inside it. */
const panel = style({
  position: "fixed",
  display: "flex",
  flexDirection: "column",
  background: vars.color.modalBackground,
  border: `1px solid ${vars.color.modalBorder}`,
  boxShadow: "0 20px 60px rgba(0, 0, 0, 0.3)",
  overflow: "hidden",
  zIndex: zIndex.radixModalContent,
  outline: "none",
  boxSizing: "border-box",
});

export const frameVariant = styleVariants({
  dialog: [
    panel,
    {
      top: `calc(${VV_TOP} + ${VV_HEIGHT} / 2)`,
      left: "50%",
      transform: "translate(-50%, -50%)",
      width: "90vw",
      maxHeight: visibleVh(85),
      borderRadius: vars.radii.lg,
      animation: `${popIn} 0.15s ease`,
      "@media": noMotion,
    },
  ],
  // Anchors to the bottom edge, above the soft keyboard (--keyboard-height is the gap under the visual viewport).
  sheet: [
    panel,
    {
      left: 0,
      right: 0,
      bottom: "var(--keyboard-height, 0px)",
      width: "100%",
      maxHeight: visibleMaxHeight("0.5rem"),
      maxWidth: "none",
      borderRadius: `${vars.radii.lg} ${vars.radii.lg} 0 0`,
      paddingBottom: "env(safe-area-inset-bottom)",
      animation: `${sheetIn} 0.2s ease`,
      "@media": noMotion,
    },
  ],
  drawerRight: [
    panel,
    {
      top: VV_TOP,
      right: 0,
      height: VV_HEIGHT,
      width: "min(100vw, 480px)",
      borderRadius: 0,
      animation: `${drawerFromRight} 0.2s ease`,
      "@media": noMotion,
    },
  ],
  drawerLeft: [
    panel,
    {
      top: VV_TOP,
      left: 0,
      height: VV_HEIGHT,
      width: "min(100vw, 480px)",
      borderRadius: 0,
      animation: `${drawerFromLeft} 0.2s ease`,
      "@media": noMotion,
    },
  ],
});

/** Declared after `frameVariant` so a size overrides the variant's default width and height. */
export const frameSize = styleVariants({
  sm: { maxWidth: "420px" },
  md: { maxWidth: "520px" },
  lg: { maxWidth: "720px" },
  xl: { maxWidth: "960px" },
  // Near-fullscreen workspace (a session peek, a diff): 94% of the visible area, edge to edge below the fold breakpoint.
  full: {
    width: "94vw",
    maxWidth: "none",
    height: visibleVh(94),
    maxHeight: visibleVh(94),
    "@media": { "screen and (max-width: 599.98px)": { width: "100vw", height: VV_HEIGHT, maxHeight: "none", borderRadius: 0 } },
  },
});
