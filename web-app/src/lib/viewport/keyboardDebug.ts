// Opt-in on-device diagnostic for the soft-keyboard layout: `?kbdebug=1` draws the numbers Chrome reports and where our frame
// ends, and ships one `[kbdebug]` line per change through the client-log shipper. Off by default; no cost when the param is absent.
import { describeDevice } from "@/lib/telemetry/clientLogShipper";

export const KBDEBUG_PARAM = "kbdebug";
const MAX_SHIPPED = 20;

export function kbdebugRequested(search: string): boolean {
  return new URLSearchParams(search).get(KBDEBUG_PARAM) === "1";
}

const r = (n: number | undefined | null): string => (n === undefined || n === null || Number.isNaN(n) ? "na" : String(Math.round(n * 10) / 10));

/** Reads every geometry input that could explain a gap above the keyboard, in CSS px. */
export function readKeyboardGeometry(win: Window = window): Record<string, string> {
  const vv = win.visualViewport;
  const de = win.document.documentElement;
  const cs = win.getComputedStyle(de);
  const box = (el: Element | null): string => {
    if (!el) return "none";
    const b = el.getBoundingClientRect();
    return `${r(b.top)}..${r(b.bottom)}`;
  };
  const dialog = win.document.querySelector('[role=dialog]');
  const vk = (win.navigator as Navigator & { virtualKeyboard?: { boundingRect: DOMRect; overlaysContent: boolean } }).virtualKeyboard;
  return {
    inner: `${win.innerWidth}x${win.innerHeight}`,
    outer: `${win.outerWidth}x${win.outerHeight}`,
    screen: `${win.screen.width}x${win.screen.height}`,
    availH: String(win.screen.availHeight),
    clientH: String(de.clientHeight),
    vvH: r(vv?.height),
    vvTop: r(vv?.offsetTop),
    vvPageTop: r(vv?.pageTop),
    vvScale: r(vv?.scale),
    dpr: String(win.devicePixelRatio),
    kbVar: cs.getPropertyValue("--keyboard-height").trim(),
    vvTopVar: cs.getPropertyValue("--vv-top").trim(),
    vvHeightVar: cs.getPropertyValue("--vv-height").trim(),
    safeBottomVar: cs.getPropertyValue("--safe-area-bottom").trim(),
    dialog: box(dialog),
    vkRect: vk ? `${r(vk.boundingRect.top)}..${r(vk.boundingRect.bottom)} overlays=${vk.overlaysContent}` : "none",
  };
}

export function formatKeyboardGeometry(g: Record<string, string>): string {
  return Object.entries(g).map(([k, v]) => `${k}=${v}`).join(" ");
}

/** Installs the overlay and returns its uninstall function. */
export function installKeyboardDebug(win: Window = window, withPanel = true): () => void {
  const doc = win.document;
  const vv = win.visualViewport;
  const panel = doc.createElement("pre");
  panel.setAttribute("data-testid", "kbdebug-panel");
  panel.style.cssText = "position:fixed;left:0;right:0;z-index:2147483647;margin:0;padding:2px 4px;pointer-events:none;font:10px/1.2 monospace;color:#0f0;background:rgba(0,0,0,.8);white-space:pre-wrap;";
  const line = (color: string, label: string): HTMLElement => {
    const el = doc.createElement("div");
    el.setAttribute("data-testid", `kbdebug-line-${label}`);
    el.style.cssText = `position:fixed;left:0;right:0;height:0;border-top:2px solid ${color};z-index:2147483647;pointer-events:none;font:10px monospace;color:${color};`;
    el.textContent = label;
    return el;
  };
  const vvLine = line("red", "vv-bottom");
  const innerLine = line("lime", "inner-bottom");
  const frameLine = line("cyan", "frame-bottom");
  doc.body.append(...(withPanel ? [panel] : []), vvLine, innerLine, frameLine);

  let shipped = 0;
  let last = "";
  let frame = 0;
  const draw = () => {
    const g = readKeyboardGeometry(win);
    const vvTop = vv?.offsetTop ?? 0;
    vvLine.style.top = `${vvTop + (vv?.height ?? win.innerHeight) - 2}px`;
    innerLine.style.top = `${win.innerHeight - 2}px`;
    const frameBottom = parseFloat(g.vvTopVar) + parseFloat(g.vvHeightVar);
    frameLine.style.top = `${Number.isNaN(frameBottom) ? -10 : frameBottom - 2}px`;
    panel.style.top = `${vvTop}px`;
    const text = formatKeyboardGeometry(g);
    panel.textContent = text;
    if (text !== last && shipped < MAX_SHIPPED) {
      last = text;
      shipped += 1;
      console.warn(`[kbdebug] ${text} ${describeDevice()}`);
    }
  };
  const schedule = () => {
    win.cancelAnimationFrame(frame);
    frame = win.requestAnimationFrame(draw);
  };
  const targets: Array<[EventTarget | null | undefined, string]> = [[vv, "resize"], [vv, "scroll"], [win, "resize"], [doc, "focusin"], [doc, "focusout"]];
  targets.forEach(([t, ev]) => t?.addEventListener(ev, schedule));
  const timer = win.setInterval(schedule, 1000);
  schedule();
  return () => {
    targets.forEach(([t, ev]) => t?.removeEventListener(ev, schedule));
    win.clearInterval(timer);
    win.cancelAnimationFrame(frame);
    panel.remove();
    vvLine.remove();
    innerLine.remove();
    frameLine.remove();
  };
}
