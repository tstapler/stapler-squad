import { describeKeyboardReport } from "../keyboardReport";

function setup(opts: { vvHeight: number; dialogBottom?: number; virtualKeyboard?: unknown }) {
  Object.defineProperty(window, "innerWidth", { configurable: true, value: 662 });
  Object.defineProperty(window.screen, "width", { configurable: true, value: 444 });
  Object.defineProperty(window, "visualViewport", { configurable: true, value: { height: opts.vvHeight, offsetTop: 0 } });
  Object.defineProperty(window.navigator, "virtualKeyboard", { configurable: true, value: opts.virtualKeyboard });
  document.body.innerHTML = opts.dialogBottom === undefined ? "" : '<div role="dialog" aria-label="d"></div>';
  const dialog = document.querySelector('[role="dialog"]');
  if (dialog) dialog.getBoundingClientRect = () => ({ bottom: opts.dialogBottom, height: 100 } as DOMRect);
}

describe("describeKeyboardReport", () => {
  it("reports the zoom estimate, the dialog-to-visual-viewport gap and na for an absent VirtualKeyboard API", () => {
    setup({ vvHeight: 706, dialogBottom: 706 });
    const line = describeKeyboardReport();
    expect(line).toContain("zoom=0.67");
    expect(line).toContain("vk=na");
    expect(line).toContain("dlgBottom=706 vvBottom=706 extra=0 gap=0");
  });

  it("shows a positive gap when the dialog ends above the visual viewport's bottom", () => {
    setup({ vvHeight: 706, dialogBottom: 650 });
    expect(describeKeyboardReport()).toContain("gap=56");
  });

  it("reports na for the dialog fields when no dialog is open", () => {
    setup({ vvHeight: 706 });
    expect(describeKeyboardReport()).toContain("dlgBottom=na vvBottom=706 extra=0 gap=na");
  });

  it("reports the VirtualKeyboard rect and the overlays flag, and removes its unit probe", () => {
    setup({ vvHeight: 706, virtualKeyboard: { boundingRect: { top: 700, height: 413 }, overlaysContent: true } });
    expect(describeKeyboardReport()).toContain("vk=700/413+o");
    expect(document.body.children).toHaveLength(0);
  });

  it("counts the published extra into the frame bottom, so a dialog on the true free area reads gap=0", () => {
    setup({ vvHeight: 706, dialogBottom: 790 });
    document.documentElement.style.setProperty("--vv-bottom-extra", "84px");
    try {
      expect(describeKeyboardReport()).toContain("dlgBottom=790 vvBottom=706 extra=84 gap=0");
    } finally {
      document.documentElement.style.removeProperty("--vv-bottom-extra");
    }
  });
});
