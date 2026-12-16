import type { Terminal as GhosttyTerminal } from "ghostty-web";
import { guardGhosttyLinkActivation, resetGhosttyLinkWarnings } from "../ghosttyLinkSurface";

type Link = { text: string; range: string; activate: jest.Mock };

function termWith(link: Link | undefined) {
  const detector = { getLinkAt: jest.fn(async (_col: number, _row: number) => link) };
  return { term: { linkDetector: detector } as unknown as GhosttyTerminal, detector };
}

describe("guardGhosttyLinkActivation", () => {
  beforeEach(() => resetGhosttyLinkWarnings());
  afterEach(() => jest.restoreAllMocks());

  it.each(["javascript:alert(1)", "file:///etc/passwd", "data:text/html,x", "mailto:a@b.c"])("hides a %s link so ghostty cannot open it", async (text) => {
    const { term, detector } = termWith({ text, range: "r", activate: jest.fn() });
    expect(guardGhosttyLinkActivation(term)).toBe(true);
    expect(await detector.getLinkAt(1, 1)).toBeUndefined();
  });

  it("routes an http(s) link through the allow-listed opener, only on Ctrl/Cmd+click", async () => {
    const original = jest.fn();
    const popup = { opener: {} as unknown, location: { href: "" } };
    const open = jest.spyOn(window, "open").mockReturnValue(popup as unknown as Window);
    const { term, detector } = termWith({ text: "https://example.com/x", range: "r", activate: original });
    guardGhosttyLinkActivation(term);

    const link = await detector.getLinkAt(1, 1);
    link?.activate({ ctrlKey: false, metaKey: false } as MouseEvent);
    expect(open).not.toHaveBeenCalled();
    link?.activate({ ctrlKey: true, metaKey: false } as MouseEvent);
    expect(open).toHaveBeenCalledTimes(1);
    expect(popup.location.href).toBe("https://example.com/x");
    expect(original).not.toHaveBeenCalled();
    expect(link?.range).toBe("r");
  });

  it("passes through a miss", async () => {
    const { term, detector } = termWith(undefined);
    guardGhosttyLinkActivation(term);
    expect(await detector.getLinkAt(1, 1)).toBeUndefined();
  });

  it("reports and warns once when the private detector is gone", () => {
    const warn = jest.spyOn(console, "warn").mockImplementation(() => {});
    expect(guardGhosttyLinkActivation({} as GhosttyTerminal)).toBe(false);
    expect(guardGhosttyLinkActivation({} as GhosttyTerminal)).toBe(false);
    expect(warn).toHaveBeenCalledTimes(1);
  });
});
