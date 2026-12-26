import { bottomExtra, createLvhProbe, isIosLike, type BottomExtraInput } from "../keyboardExtra";

// The owner's phone, 2026-12-24 (Chrome 159, page zoom 0.67): keyboard open, 100lvh 1203 against innerHeight 1119.
const OWNER: BottomExtraInput = { keyboardHeight: 413, keyboardOpen: true, zoomed: false, ios: false, innerHeight: 1119, lvh: 1203 };

describe("bottomExtra", () => {
  it("is lvh - innerHeight (84) on the owner's numbers", () => {
    expect(bottomExtra(OWNER)).toBe(84);
  });

  it.each<[string, Partial<BottomExtraInput>]>([
    ["keyboard closed (lvh 1323 against 1119 is the browser controls)", { keyboardOpen: false, keyboardHeight: 0, lvh: 1323 }],
    ["a keyboard height reported while the caller says closed", { keyboardOpen: false }],
    ["lvh equals innerHeight (desktop, the Chrome 113 emulator)", { lvh: 1119 }],
    ["lvh below innerHeight (probe unsupported or stale)", { lvh: 0 }],
    ["pinch zoom", { zoomed: true }],
    ["iOS, where lvh - innerHeight is the toolbar", { ios: true }],
    ["extra equal to the keyboard (the phone's browser-controls line: kb 204, extra 204)", { keyboardHeight: 204, lvh: 1119 + 204 }],
    ["extra over half the keyboard (kb 250, extra 204)", { keyboardHeight: 250, lvh: 1119 + 204 }],
  ])("is 0 for %s", (_name, patch) => {
    expect(bottomExtra({ ...OWNER, ...patch })).toBe(0);
  });

  it("caps the extra at 25% of innerHeight", () => {
    expect(bottomExtra({ ...OWNER, keyboardHeight: 900, lvh: 1119 + 400 })).toBe(279);
  });
});

describe("isIosLike", () => {
  const win = (userAgent: string, platform = "Linux armv8l", maxTouchPoints = 5) =>
    ({ navigator: { userAgent, platform, maxTouchPoints } }) as unknown as Window;

  it("recognises iPhone and iPadOS-as-Mac, not Android or desktop", () => {
    expect(isIosLike(win("Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)"))).toBe(true);
    expect(isIosLike(win("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", "MacIntel", 5))).toBe(true);
    expect(isIosLike(win("Mozilla/5.0 (Linux; Android 10; K) Chrome/159.0.0.0 Mobile Safari/537.36"))).toBe(false);
    expect(isIosLike(win("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", "MacIntel", 0))).toBe(false);
  });
});

describe("createLvhProbe", () => {
  it("reuses one hidden 100lvh element until disposed", () => {
    const probe = createLvhProbe();
    probe.read();
    probe.read();
    expect(document.body.querySelectorAll("div")).toHaveLength(1);
    expect((document.body.firstElementChild as HTMLElement).style.height).toBe("100lvh");
    probe.dispose();
    expect(document.body.querySelectorAll("div")).toHaveLength(0);
  });
});
