import { act, fireEvent, render, screen, within } from "@testing-library/react";
import type { Terminal as GhosttyWebTerminal } from "ghostty-web";
import { GhosttyCopyPasteUi } from "../GhosttyCopyPasteUi";
import type { ClipboardActions } from "@/lib/terminal/terminalClipboard";
import { resetPopoverStoreForTests } from "@/lib/terminal/selectionPopoverStore";

jest.mock("../TerminalContextMenu", () => ({ TerminalContextMenu: () => null }));
jest.mock("../XtermTerminal.css", () => new Proxy({}, { get: (_t, key) => String(key) }));
jest.mock("@/lib/clipboard", () => ({ copyToClipboard: jest.fn(async () => true) }));
// eslint-disable-next-line @typescript-eslint/no-require-imports
const { copyToClipboard } = require("@/lib/clipboard") as { copyToClipboard: jest.Mock };

function makeTerminal() {
  const listeners: Array<() => void> = [];
  let text = "";
  const selectionManager = {
    copyToClipboard: async () => {},
    hasSelection: () => text !== "",
    clearSelection() {
      text = "";
    },
    selectionChangedEmitter: { fire: () => listeners.forEach((l) => l()) },
  };
  const element = document.createElement("div");
  element.appendChild(document.createElement("canvas"));
  const terminal = {
    cols: 80,
    rows: 24,
    element,
    selectionManager,
    getSelection: () => text,
    getSelectionPosition: () => (text ? { start: { x: 0, y: 1 }, end: { x: 4, y: 1 } } : undefined),
    onSelectionChange: (l: () => void) => {
      listeners.push(l);
      return { dispose: () => listeners.splice(listeners.indexOf(l), 1) };
    },
    clearSelection: () => selectionManager.clearSelection(),
  };
  return {
    terminal: terminal as unknown as GhosttyWebTerminal,
    select: (t: string) => {
      text = t;
      selectionManager.selectionChangedEmitter.fire();
    },
  };
}

const makeActions = () =>
  ({ copySelection: jest.fn(), copyAll: jest.fn(), paste: jest.fn(), interceptCopyKey: jest.fn(), canOpenMenu: () => true }) as unknown as ClipboardActions & {
    copySelection: jest.Mock;
  };
type Term = ReturnType<typeof makeTerminal>;

function pane(t: Term | null, actions = makeActions(), active = true) {
  return <GhosttyCopyPasteUi terminal={t?.terminal ?? null} actions={actions} toast={null} showToast={jest.fn()} active={active} />;
}
const popovers = () => screen.queryAllByTestId("terminal-selection-popover");

const originalSize = { w: window.innerWidth, h: window.innerHeight };
beforeEach(() => resetPopoverStoreForTests());
afterEach(() => {
  window.innerWidth = originalSize.w;
  window.innerHeight = originalSize.h;
});

describe("terminal selection popover lifecycle", () => {
  it("is a single popover even when five pooled terminals each hold a selection", () => {
    const terms = Array.from({ length: 5 }, makeTerminal);
    terms.forEach((t) => render(pane(t)));
    terms.forEach((t) => act(() => t.select("hello")));
    expect(popovers()).toHaveLength(1);
    expect(screen.getAllByLabelText("Copy selected text")).toHaveLength(1);
  });

  it("leaves nothing behind after many select/clear cycles", () => {
    const t = makeTerminal();
    render(pane(t));
    for (let i = 0; i < 25; i++) {
      act(() => t.select(`text ${i}`));
      expect(popovers()).toHaveLength(1);
      act(() => t.terminal.clearSelection());
      expect(popovers()).toHaveLength(0);
    }
  });

  it("goes away on Escape", () => {
    const t = makeTerminal();
    render(pane(t));
    act(() => t.select("hello"));
    fireEvent.keyDown(document, { key: "Escape" });
    expect(popovers()).toHaveLength(0);
  });

  it("goes away on an outside pointerdown but not on one inside the popover", () => {
    const t = makeTerminal();
    render(pane(t));
    act(() => t.select("hello"));
    fireEvent.pointerDown(screen.getByRole("toolbar"));
    expect(popovers()).toHaveLength(1);
    fireEvent.pointerDown(document.body);
    expect(popovers()).toHaveLength(0);
  });

  it.each([
    ["scroll", () => fireEvent.scroll(document)],
    [
      "width-changing resize",
      () => {
        window.innerWidth += 100;
        fireEvent(window, new Event("resize"));
      },
    ],
    ["window blur", () => fireEvent(window, new Event("blur"))],
  ])("goes away on %s", (_name, trigger) => {
    const t = makeTerminal();
    render(pane(t));
    act(() => t.select("hello"));
    act(() => void trigger());
    expect(popovers()).toHaveLength(0);
  });

  it("survives a scroll in an unrelated element but not one inside the terminal", () => {
    const t = makeTerminal();
    render(pane(t));
    act(() => t.select("hello"));
    const unrelated = document.body.appendChild(document.createElement("div"));
    fireEvent.scroll(unrelated);
    expect(popovers()).toHaveLength(1);
    document.body.appendChild(t.terminal.element as HTMLElement);
    const inner = (t.terminal.element as HTMLElement).appendChild(document.createElement("div"));
    fireEvent.scroll(inner);
    expect(popovers()).toHaveLength(0);
    unrelated.remove();
    t.terminal.element?.remove();
  });

  it("goes away when the pane is hidden (session or pane switch) and does not show while hidden", () => {
    const t = makeTerminal();
    const actions = makeActions();
    const { rerender } = render(pane(t, actions, true));
    act(() => t.select("hello"));
    rerender(pane(t, actions, false));
    expect(popovers()).toHaveLength(0);
    act(() => t.select("hello again"));
    expect(popovers()).toHaveLength(0);
    rerender(pane(t, actions, true));
    act(() => t.select("shown again"));
    expect(popovers()).toHaveLength(1);
  });

  it("goes away on terminal swap (reconnect) and on unmount, with no leak across remounts", () => {
    const first = makeTerminal();
    const { rerender, unmount } = render(pane(first));
    act(() => first.select("hello"));
    rerender(pane(null));
    expect(popovers()).toHaveLength(0);

    for (let i = 0; i < 5; i++) {
      const next = makeTerminal();
      const view = render(pane(next));
      act(() => next.select("hello"));
      expect(popovers()).toHaveLength(1);
      view.unmount();
      expect(popovers()).toHaveLength(0);
    }
    unmount();
    expect(document.body.querySelectorAll("[data-terminal-selection-popover]")).toHaveLength(0);
  });

  it("removes its document listeners once dismissed", () => {
    const add = jest.spyOn(document, "addEventListener");
    const remove = jest.spyOn(document, "removeEventListener");
    const t = makeTerminal();
    render(pane(t));
    act(() => t.select("a"));
    act(() => t.select("b"));
    const added = add.mock.calls.filter(([type]) => type === "pointerdown").length;
    expect(added).toBe(1);
    act(() => t.terminal.clearSelection());
    expect(remove.mock.calls.filter(([type]) => type === "pointerdown")).toHaveLength(1);
    add.mockRestore();
    remove.mockRestore();
  });
});

describe("terminal selection popover actions", () => {
  it("offers only Copy for plain text", () => {
    const t = makeTerminal();
    render(pane(t));
    act(() => t.select("just words"));
    expect(screen.getByLabelText("Copy selected text")).toBeTruthy();
    expect(screen.queryByLabelText("Open link")).toBeNull();
    expect(screen.queryByLabelText("Copy link")).toBeNull();
  });

  it("offers Open link, Copy link and Copy for a URL and strips trailing punctuation", async () => {
    const t = makeTerminal();
    const actions = makeActions();
    render(pane(t, actions));
    act(() => t.select("https://example.com/a?b=1."));
    const open = jest.spyOn(window, "open").mockReturnValue(null);

    fireEvent.click(screen.getByLabelText("Open link"));
    expect(open).toHaveBeenCalledWith("https://example.com/a?b=1", "_blank", "noopener,noreferrer");
    expect(popovers()).toHaveLength(0);

    act(() => t.select("https://example.com/a?b=1."));
    await act(async () => void fireEvent.pointerDown(screen.getByLabelText("Copy link")));
    expect(copyToClipboard).toHaveBeenCalledWith("https://example.com/a?b=1");
    expect(popovers()).toHaveLength(0);

    act(() => t.select("docs at https://example.com/a"));
    fireEvent.click(screen.getByLabelText("Copy selected text"));
    expect(actions.copySelection).toHaveBeenCalledTimes(1);
    expect(popovers()).toHaveLength(0);
    open.mockRestore();
  });

  it("does not run Open link on pointerdown (touch), only on click", () => {
    const t = makeTerminal();
    render(pane(t));
    act(() => t.select("https://example.com/a"));
    const open = jest.spyOn(window, "open").mockReturnValue(null);
    fireEvent.pointerDown(screen.getByLabelText("Open link"), { pointerType: "touch" });
    expect(open).not.toHaveBeenCalled();
    expect(popovers()).toHaveLength(1);
    fireEvent.click(screen.getByLabelText("Open link"));
    expect(open).toHaveBeenCalledTimes(1);
    open.mockRestore();
  });

  it("does not double-fire Copy when a pointer click follows pointerdown", () => {
    const t = makeTerminal();
    const actions = makeActions();
    render(pane(t, actions));
    act(() => t.select("words"));
    const copy = screen.getByLabelText("Copy selected text");
    fireEvent.pointerDown(copy);
    fireEvent.click(copy, { detail: 1 });
    expect(actions.copySelection).toHaveBeenCalledTimes(1);
  });

  it("offers no link for a hard-wrapped URL or a URL inside prose", () => {
    const t = makeTerminal();
    render(pane(t));
    act(() => t.select("https://example.com/long-\npath"));
    expect(screen.queryByLabelText("Open link")).toBeNull();
    act(() => t.select("docs at https://example.com/a"));
    expect(screen.queryByLabelText("Open link")).toBeNull();
  });

  it("survives a height-only resize (URL bar, soft keyboard) on mobile", () => {
    const t = makeTerminal();
    render(pane(t));
    act(() => t.select("hello"));
    act(() => {
      window.innerHeight -= 300;
      fireEvent(window, new Event("resize"));
    });
    expect(popovers()).toHaveLength(1);
  });

  it("F6 focuses the toolbar, arrows move within it, Escape returns focus to the terminal", () => {
    const t = makeTerminal();
    render(pane(t));
    const input = document.body.appendChild(document.createElement("textarea"));
    input.focus();
    act(() => t.select("https://example.com/a"));
    const terminalKeys = jest.fn();
    input.addEventListener("keydown", terminalKeys);
    fireEvent.keyDown(input, { key: "F6" });
    expect(terminalKeys).not.toHaveBeenCalled();
    const [open, copyLink, copy] = within(screen.getByRole("toolbar")).getAllByRole("button");
    expect(document.activeElement).toBe(open);
    fireEvent.keyDown(open, { key: "ArrowRight" });
    expect(document.activeElement).toBe(copyLink);
    fireEvent.keyDown(copyLink, { key: "End" });
    expect(document.activeElement).toBe(copy);
    fireEvent.keyDown(copy, { key: "ArrowRight" });
    expect(document.activeElement).toBe(open);
    fireEvent.keyDown(document, { key: "Escape" });
    expect(popovers()).toHaveLength(0);
    expect(document.activeElement).toBe(input);
    input.remove();
  });

  it("never offers link actions for javascript: URLs", () => {
    const t = makeTerminal();
    render(pane(t));
    act(() => t.select("javascript:alert(1)"));
    expect(screen.queryByLabelText("Open link")).toBeNull();
    expect(screen.getByLabelText("Copy selected text")).toBeTruthy();
  });
});
