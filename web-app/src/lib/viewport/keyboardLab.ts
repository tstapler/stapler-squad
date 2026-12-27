// Opt-in on-device experiment (`?kbdebug=lab`): switch keyboard-resize modes live and see, per mode, which API reports the true keyboard top.
// Off by default; loaded on demand from ViewportProvider. Each reading ships as one `[kbdebug-lab]` line through the client-log shipper.
import { formatKeyboardGeometry, readKeyboardGeometry } from "@/lib/viewport/keyboardDebug";

export const LAB_PARAM_VALUE = "lab";
const MAX_SHIPPED = 60;
const WIDGETS = ["resizes-visual", "resizes-content", "overlays-content"] as const;
type VirtualKeyboardLike = EventTarget & { overlaysContent: boolean; boundingRect: DOMRect };

export function detectZoom(win: Pick<Window, "innerWidth" | "screen">): number {
  return win.innerWidth > 0 ? Math.round((win.screen.width / win.innerWidth) * 100) / 100 : 0;
}

/** Replaces (or adds) `interactive-widget` in the viewport meta, keeping every other token. */
export function withInteractiveWidget(content: string, widget: string): string {
  const rest = content.split(",").map((t) => t.trim()).filter((t) => t && !t.startsWith("interactive-widget"));
  return [...rest, `interactive-widget=${widget}`].join(", ");
}

export function installKeyboardLab(win: Window = window): () => void {
  const doc = win.document;
  const vv = win.visualViewport;
  const vk = (win.navigator as Navigator & { virtualKeyboard?: VirtualKeyboardLike }).virtualKeyboard;
  const style = "position:fixed;left:0;right:0;z-index:2147483647;margin:0;font:11px/1.25 monospace;";
  const box = doc.createElement("div");
  box.setAttribute("data-testid", "kbdebug-lab");
  box.style.cssText = `${style}padding:4px;background:rgba(0,0,0,.85);color:#0f0;`;
  const out = doc.createElement("pre");
  out.style.cssText = "margin:0;white-space:pre-wrap;pointer-events:none;";
  const note = doc.createElement("div");
  note.textContent = "Lines: red=vv bottom, lime=innerHeight, magenta=vk.boundingRect.top, orange=innerHeight-vk.height, cyan=our frame. Repeat once at Chrome page zoom 100% (Chrome menu > Settings > Accessibility > Default zoom).";
  const vkLine = doc.createElement("div");
  vkLine.setAttribute("data-testid", "kbdebug-line-vk-top");
  const vkLineStyle = (color: string) => `position:fixed;left:0;right:0;height:0;border-top:2px solid ${color};z-index:2147483647;pointer-events:none;`;
  vkLine.style.cssText = vkLineStyle("magenta");
  // innerHeight minus boundingRect.height: a keyboard top that does not trust boundingRect.top (wrong under page zoom on Chrome 113).
  const vkHeightLine = doc.createElement("div");
  vkHeightLine.setAttribute("data-testid", "kbdebug-line-vk-height-top");
  vkHeightLine.style.cssText = vkLineStyle("orange");
  const input = doc.createElement("input");
  input.setAttribute("data-testid", "kbdebug-lab-input");
  input.setAttribute("aria-label", "Open the keyboard");
  input.placeholder = "tap here to open Gboard";
  input.style.cssText = "width:100%;box-sizing:border-box;font-size:16px;min-height:44px;margin-top:4px;";
  const state = { meta: "default", vk: "default" };
  const modeLabel = () => `meta:${state.meta}/vk:${state.vk}`;
  let shipped = 0;
  let last = "";
  let timer = 0;

  const read = (): string => {
    const g = readKeyboardGeometry(win);
    const r = vk?.boundingRect;
    const fields = {
      mode: modeLabel(),
      zoom: String(detectZoom(win)),
      docClientH: g.clientH,
      vvBottom: String(Math.round(((vv?.offsetTop ?? 0) + (vv?.height ?? win.innerHeight)) * 10) / 10),
      innerBottom: String(win.innerHeight),
      vkBox: r ? `${Math.round(r.top)}..${Math.round(r.bottom)} h=${Math.round(r.height)} overlays=${vk.overlaysContent}` : "none",
    };
    return `${Object.entries(fields).map(([k, v]) => `${k}=${v}`).join(" ")} ${formatKeyboardGeometry(g)}`;
  };
  const draw = (ev: string) => {
    const text = read();
    out.textContent = text;
    const top = vk?.boundingRect.height ? vk.boundingRect.top : -10;
    vkLine.style.top = `${top - 2}px`;
    vkHeightLine.style.top = `${vk?.boundingRect.height ? win.innerHeight - vk.boundingRect.height - 2 : -10}px`;
    box.style.top = `${vv?.offsetTop ?? 0}px`;
    if (text !== last && shipped < MAX_SHIPPED) {
      last = text;
      shipped += 1;
      console.warn(`[kbdebug-lab] ev=${ev} ${text}`);
    }
  };
  const settle = (ev: string) => {
    win.clearTimeout(timer);
    draw(ev);
    timer = win.setTimeout(() => draw(`${ev}+700ms`), 700);
  };
  const apply = (label: string, fn: () => void) => {
    fn();
    shipped = 0; // each mode switch gets its own shipping budget
    settle(`click:${label}`);
  };
  const button = (label: string, fn: () => void): HTMLButtonElement => {
    const b = doc.createElement("button");
    b.type = "button";
    b.textContent = label;
    b.setAttribute("data-testid", `kbdebug-lab-${label.replace(/\W+/g, "-")}`);
    b.style.cssText = "min-height:44px;min-width:44px;margin:2px;padding:4px 8px;font:12px monospace;";
    b.addEventListener("mousedown", (e) => e.preventDefault()); // keep the input focused so the keyboard stays open while switching modes
    b.addEventListener("click", () => apply(label, fn));
    return b;
  };
  const meta = (widget: string) => () => {
    let el = doc.querySelector<HTMLMetaElement>('meta[name="viewport"]');
    if (!el) {
      el = doc.createElement("meta");
      el.name = "viewport";
      doc.head.append(el);
    }
    state.meta = widget;
    el.content = withInteractiveWidget(el.content || "width=device-width, initial-scale=1", widget);
  };
  const buttons = [
    ...WIDGETS.map((w) => button(`meta ${w}`, meta(w))),
    button("vk.overlaysContent=true", () => { state.vk = "overlays=true"; if (vk) vk.overlaysContent = true; }),
    button("vk.overlaysContent=false", () => { state.vk = "overlays=false"; if (vk) vk.overlaysContent = false; }),
    button("log now", () => {}),
  ];
  box.append(...buttons, input, out, note);
  doc.body.append(box, vkLine, vkHeightLine);

  const targets: Array<[EventTarget | null | undefined, string]> = [[vv, "resize"], [vv, "scroll"], [win, "resize"], [vk, "geometrychange"], [doc, "focusin"], [doc, "focusout"]];
  const onEvent = (e: Event) => settle(e.type);
  targets.forEach(([t, ev]) => t?.addEventListener(ev, onEvent));
  settle("install");
  return () => {
    targets.forEach(([t, ev]) => t?.removeEventListener(ev, onEvent));
    win.clearTimeout(timer);
    box.remove();
    vkLine.remove();
    vkHeightLine.remove();
  };
}
