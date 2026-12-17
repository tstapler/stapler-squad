import { GhosttyWebLinksAddon, OWN_LINK, removeBuiltinUrlProvider, resetWebLinksWarnings } from "../ghosttyWebLinks";
import { ghosttyBuffer, screen, type Row } from "./webLinksHarness";
import * as links from "../terminalLinks";

type Provider = { provideLinks(y: number, cb: (l: any[] | undefined) => void): void };

function makeTerm(rows: Row[], opts: { selection?: boolean; tracking?: boolean; builtin?: boolean } = {}) {
  const builtin = { lineToText: () => "" };
  const providers: unknown[] = opts.builtin === false ? [] : [builtin];
  const el = document.createElement("div");
  const resizeCbs: Array<() => void> = [];
  const term: any = {
    element: el,
    buffer: { active: ghosttyBuffer(rows) },
    hasSelection: () => !!opts.selection,
    hasMouseTracking: () => !!opts.tracking,
    linkDetector: { providers, invalidateCache: jest.fn() },
    registerLinkProvider: (p: unknown) => void providers.push(p),
    onResize: (cb: () => void) => {
      resizeCbs.push(cb);
      return { dispose: () => resizeCbs.splice(resizeCbs.indexOf(cb), 1) };
    },
  };
  return { term, providers, builtin, el, resizeCbs };
}

const find = (provider: Provider, y: number) => {
  let out: any[] | undefined;
  provider.provideLinks(y, (l) => (out = l));
  return out;
};
const click = (init: Partial<MouseEventInit> = {}) => new MouseEvent("click", { button: 0, ...init });
const rows = () => screen(["go https://example.com/a now", false]);

describe("GhosttyWebLinksAddon", () => {
  let open: jest.SpyInstance;
  beforeEach(() => {
    resetWebLinksWarnings();
    open = jest.spyOn(links, "openLinkInNewWindow").mockReturnValue(true);
  });
  afterEach(() => jest.restoreAllMocks());

  it("replaces the built-in provider with its own", () => {
    const { term, providers, builtin } = makeTerm(rows());
    new GhosttyWebLinksAddon().activate(term);
    expect(providers).not.toContain(builtin);
    expect(providers).toHaveLength(1);
  });

  it("warns once and keeps going when the built-in provider is missing", () => {
    const warn = jest.spyOn(console, "warn").mockImplementation(() => {});
    const { term } = makeTerm(rows(), { builtin: false });
    expect(removeBuiltinUrlProvider(term)).toBe(false);
    removeBuiltinUrlProvider(term);
    expect(warn).toHaveBeenCalledTimes(1);
  });

  it("stays inert instead of throwing when registerLinkProvider is missing", () => {
    jest.spyOn(console, "warn").mockImplementation(() => {});
    const { term } = makeTerm(rows());
    delete term.registerLinkProvider;
    const addon = new GhosttyWebLinksAddon();
    expect(() => addon.activate(term)).not.toThrow();
    expect(() => addon.dispose()).not.toThrow();
  });

  it("returns undefined for rows without links and tagged links otherwise", () => {
    const { term, providers } = makeTerm(rows());
    new GhosttyWebLinksAddon().activate(term);
    const p = providers[0] as Provider;
    expect(find(p, 1)).toBeUndefined();
    const found = find(p, 0) ?? [];
    expect(found[0].text).toBe("https://example.com/a");
    expect(found[0][OWN_LINK]).toBe(true);
    expect(found[0].range).toEqual({ start: { x: 3, y: 0 }, end: { x: 23, y: 0 } });
  });

  it("opens the link on a plain click through the default handler", () => {
    const { term, providers } = makeTerm(rows());
    new GhosttyWebLinksAddon().activate(term);
    find(providers[0] as Provider, 0)?.[0].activate(click());
    expect(open).toHaveBeenCalledWith("https://example.com/a");
  });

  it("passes the event and uri to a custom handler instead", () => {
    const handler = jest.fn();
    const { term, providers } = makeTerm(rows());
    new GhosttyWebLinksAddon(handler).activate(term);
    const ev = click();
    find(providers[0] as Provider, 0)?.[0].activate(ev);
    expect(handler).toHaveBeenCalledWith(ev, "https://example.com/a");
    expect(open).not.toHaveBeenCalled();
  });

  it.each([
    ["a non-primary button", { button: 1 }, {}],
    ["an active selection", {}, { selection: true }],
    ["mouse tracking without a modifier", {}, { tracking: true }],
  ])("does not activate on %s", (_n, init, opts) => {
    const { term, providers } = makeTerm(rows(), opts);
    new GhosttyWebLinksAddon().activate(term);
    find(providers[0] as Provider, 0)?.[0].activate(click(init));
    expect(open).not.toHaveBeenCalled();
  });

  it("activates under mouse tracking with Ctrl or Cmd", () => {
    const { term, providers } = makeTerm(rows(), { tracking: true });
    new GhosttyWebLinksAddon().activate(term);
    const link = find(providers[0] as Provider, 0)?.[0];
    link.activate(click({ ctrlKey: true }));
    link.activate(click({ metaKey: true }));
    expect(open).toHaveBeenCalledTimes(2);
  });

  it("treats a press-to-release move over the slop as a drag", () => {
    const { term, providers, el } = makeTerm(rows());
    new GhosttyWebLinksAddon().activate(term);
    el.dispatchEvent(new MouseEvent("mousedown", { clientX: 10, clientY: 10 }));
    find(providers[0] as Provider, 0)?.[0].activate(click({ clientX: 40, clientY: 10 }));
    expect(open).not.toHaveBeenCalled();
    el.dispatchEvent(new MouseEvent("mousedown", { clientX: 10, clientY: 10 }));
    find(providers[0] as Provider, 0)?.[0].activate(click({ clientX: 12, clientY: 11 }));
    expect(open).toHaveBeenCalledTimes(1);
  });

  it("treats a move of exactly the slop as a click and just past it as a drag", () => {
    const { term, providers, el } = makeTerm(rows());
    new GhosttyWebLinksAddon().activate(term);
    const link = () => find(providers[0] as Provider, 0)?.[0];
    el.dispatchEvent(new MouseEvent("mousedown", { clientX: 0, clientY: 0 }));
    link().activate(click({ clientX: 4, clientY: 0 }));
    expect(open).toHaveBeenCalledTimes(1);
    link().activate(click({ clientX: 5, clientY: 0 }));
    expect(open).toHaveBeenCalledTimes(1);
  });

  it("records the press in the capture phase, before a bubbling handler can stop it", () => {
    const { term, providers, el } = makeTerm(rows());
    new GhosttyWebLinksAddon().activate(term);
    el.addEventListener("mousedown", (e) => e.stopPropagation());
    el.dispatchEvent(new MouseEvent("mousedown", { clientX: 0, clientY: 0 }));
    find(providers[0] as Provider, 0)?.[0].activate(click({ clientX: 50, clientY: 0 }));
    expect(open).not.toHaveBeenCalled();
  });

  it("calls hover and leave with the last mouse event and a 1-based range", () => {
    const hover = jest.fn();
    const leave = jest.fn();
    const { term, providers, el } = makeTerm(rows());
    new GhosttyWebLinksAddon(undefined, { hover, leave }).activate(term);
    const link = find(providers[0] as Provider, 0)?.[0];
    link.hover(true);
    expect(hover).not.toHaveBeenCalled();
    const move = new MouseEvent("mousemove");
    el.dispatchEvent(move);
    link.hover(true);
    expect(hover).toHaveBeenCalledWith(move, "https://example.com/a", { start: { x: 4, y: 1 }, end: { x: 24, y: 1 } });
    link.hover(false);
    expect(leave).toHaveBeenCalledWith(move, "https://example.com/a");
  });

  it("honours a custom urlRegex", () => {
    const { term, providers } = makeTerm(screen(["see ftp://x.org/a ok", false]));
    new GhosttyWebLinksAddon(undefined, { urlRegex: /ftp:\/\/\S+/ }).activate(term);
    expect(find(providers[0] as Provider, 0)?.[0].text).toBe("ftp://x.org/a");
  });

  it("drops ghostty's link cache on resize and stops after dispose", () => {
    const { term, resizeCbs } = makeTerm(rows());
    const addon = new GhosttyWebLinksAddon();
    addon.activate(term);
    term.linkDetector.invalidateCache.mockClear();
    resizeCbs.forEach((cb) => cb());
    expect(term.linkDetector.invalidateCache).toHaveBeenCalledTimes(1);
    addon.dispose();
    expect(resizeCbs).toHaveLength(0);
  });

  it("ignores a click on a link that outlives dispose()", () => {
    const handler = jest.fn();
    const { term, providers } = makeTerm(rows());
    const addon = new GhosttyWebLinksAddon(handler);
    addon.activate(term);
    const link = find(providers[0] as Provider, 0)?.[0];
    addon.dispose();
    link.activate(click());
    expect(handler).not.toHaveBeenCalled();
  });

  it("accepts a urlRegex that already has the g flag", () => {
    const { term, providers } = makeTerm(screen(["see ftp://x.org/a ok", false]));
    new GhosttyWebLinksAddon(undefined, { urlRegex: /ftp:\/\/\S+/g }).activate(term);
    expect(find(providers[0] as Provider, 0)?.[0].text).toBe("ftp://x.org/a");
  });

  it("ignores a click that lands after the terminal was disposed", () => {
    const handler = jest.fn();
    const { term, providers } = makeTerm(rows());
    new GhosttyWebLinksAddon(handler).activate(term);
    term.hasSelection = () => {
      throw new Error("terminal is not open");
    };
    expect(() => find(providers[0] as Provider, 0)?.[0].activate(click())).not.toThrow();
    expect(handler).not.toHaveBeenCalled();
  });

  it("dispose removes the provider and the listeners", () => {
    const { term, providers, el } = makeTerm(rows());
    const addon = new GhosttyWebLinksAddon();
    addon.activate(term);
    const link = find(providers[0] as Provider, 0)?.[0];
    addon.dispose();
    expect(providers).toHaveLength(0);
    expect(term.linkDetector.invalidateCache).toHaveBeenCalled();
    const hover = jest.fn();
    const probe = new GhosttyWebLinksAddon(undefined, { hover });
    const t2 = makeTerm(rows());
    probe.activate(t2.term);
    const l2 = find(t2.providers[0] as Provider, 0)?.[0];
    probe.dispose();
    t2.el.dispatchEvent(new MouseEvent("mousemove"));
    l2.hover(true);
    expect(hover).not.toHaveBeenCalled();
    expect(() => addon.dispose()).not.toThrow();
  });
});
