// Android Chrome with bottom browser controls can report a visual viewport shorter than the area the soft keyboard leaves
// free: the layout viewport stays sized for `100lvh` while `innerHeight` is smaller. All lengths are CSS px.

/** A panel may grow by at most this share of `innerHeight`; anything larger is a measurement we do not trust. */
const MAX_SHARE = 0.25;

export interface BottomExtraInput {
  /** `innerHeight - visualViewport.height - offsetTop`; the keyboard is open only above the caller's threshold. */
  keyboardHeight: number;
  keyboardOpen: boolean;
  zoomed: boolean;
  /** iOS Safari: `lvh - innerHeight` there is its toolbar, not a viewport the keyboard shrank. */
  ios: boolean;
  innerHeight: number;
  /** Measured height of `100lvh`. */
  lvh: number;
}

/** How far below the visual viewport the free area really ends: `lvh - innerHeight` while the keyboard is open, else 0. */
export function bottomExtra({ keyboardHeight, keyboardOpen, zoomed, ios, innerHeight, lvh }: BottomExtraInput): number {
  if (!keyboardOpen || zoomed || ios) return 0;
  const extra = Math.round(lvh - innerHeight);
  // Past half the reported keyboard height the free area would swallow most of the keyboard: not a consistent reading
  // (the phone's own `inner=1323 vv=1119 lvh=1527` line, browser controls hiding, is extra 204 against kb 204).
  if (!(extra > 0) || extra > keyboardHeight / 2) return 0;
  return Math.min(extra, Math.floor(innerHeight * MAX_SHARE));
}

export function isIosLike(win: Window = window): boolean {
  const nav = win.navigator;
  return /iP(hone|ad|od)/.test(nav.userAgent) || (nav.platform === "MacIntel" && nav.maxTouchPoints > 1);
}

/** A hidden `100lvh` element, created on first read and reused: `lvh` moves with Chrome's browser controls, so it is read live. */
export function createLvhProbe(doc: Document = document): { read: () => number; dispose: () => void } {
  let probe: HTMLElement | undefined;
  return {
    read: () => {
      if (!probe) {
        probe = doc.createElement("div");
        probe.style.cssText = "position:fixed;top:0;left:0;width:0;height:100lvh;visibility:hidden;pointer-events:none;";
        doc.body.appendChild(probe);
      }
      return probe.getBoundingClientRect().height;
    },
    dispose: () => probe?.remove(),
  };
}
