// Geometry that decides whether a gap above the soft keyboard comes from our CSS or from what Chrome reports, shipped on the
// `[viewport]` transition line so one real-device report is enough. All lengths are CSS px.
type VirtualKeyboardLike = { boundingRect: DOMRect; overlaysContent: boolean };

const num = (n: number | null | undefined): string => (n === null || n === undefined || Number.isNaN(n) ? "na" : String(Math.round(n)));

/** Heights of 100lvh / 100svh / 100dvh: they differ exactly by the browser controls Chrome shows or hides. */
function unitHeights(doc: Document): string {
  const probe = doc.createElement("div");
  probe.style.cssText = "position:fixed;top:0;left:0;width:0;visibility:hidden;pointer-events:none;";
  doc.body.appendChild(probe);
  try {
    return (["lvh", "svh", "dvh"] as const)
      .map((unit) => {
        probe.style.height = `100${unit}`;
        return `${unit}=${num(probe.getBoundingClientRect().height)}`;
      })
      .join(" ");
  } finally {
    probe.remove();
  }
}

/** `gap` is the visual viewport's bottom minus the last open labelled dialog's bottom: 0 means our CSS adds no band of its own. */
export function describeKeyboardReport(win: Window = window): string {
  const doc = win.document;
  const vv = win.visualViewport;
  // Last labelled dialog with a real box: DOM order is not z-order, but one modal is open at a time in practice.
  const boxes = Array.from(doc.querySelectorAll('[role="dialog"][aria-label]'), (d) => d.getBoundingClientRect()).filter((b) => b.height > 0);
  const dialogBottom = boxes.length ? boxes[boxes.length - 1].bottom : undefined;
  const vvBottom = vv ? vv.offsetTop + vv.height : undefined;
  const vk = (win.navigator as Navigator & { virtualKeyboard?: VirtualKeyboardLike }).virtualKeyboard;
  // Meaningful only for Android page zoom; desktop browser zoom changes both sides.
  const zoom = win.innerWidth > 0 ? win.screen.width / win.innerWidth : undefined;
  return [
    `outer=${win.outerWidth}x${win.outerHeight}`,
    `zoom=${zoom === undefined ? "na" : zoom.toFixed(2)}`,
    `vk=${vk ? `${num(vk.boundingRect.top)}/${num(vk.boundingRect.height)}${vk.overlaysContent ? "+o" : ""}` : "na"}`,
    unitHeights(doc),
    `dlgBottom=${num(dialogBottom)}`,
    `vvBottom=${num(vvBottom)}`,
    `gap=${dialogBottom === undefined || vvBottom === undefined ? "na" : num(vvBottom - dialogBottom)}`,
  ].join(" ");
}
