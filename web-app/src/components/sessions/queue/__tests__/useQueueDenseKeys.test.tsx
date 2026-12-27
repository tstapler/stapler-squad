import { fireEvent, render } from "@testing-library/react";
import { useQueueDenseKeys } from "../useQueueDenseKeys";
import { registry } from "@/lib/shortcuts/shortcutRegistry";
import { setSingleCharEnabled } from "@/lib/shortcuts/singleCharConfig";

function Harness(p: { enabled?: boolean; blocked?: boolean; onStep: (d: 1 | -1) => void; onToggleHelp: () => void; onCloseHelp?: () => void; foreign?: boolean; nested?: boolean; tray?: boolean; openMenu?: boolean; trigger?: boolean }) {
  useQueueDenseKeys({ enabled: p.enabled ?? true, blocked: p.blocked ?? false, onStep: p.onStep, onToggleHelp: p.onToggleHelp, onCloseHelp: p.onCloseHelp ?? (() => undefined) });
  return (
    <div>
      <input data-testid="field" />
      <div className="xterm"><textarea data-testid="term" /></div>
      <div data-context="terminal"><button data-testid="term-button">t</button></div>
      <button data-testid="row">row</button>
      <select data-testid="select"><option>x</option></select>
      <div contentEditable suppressContentEditableWarning data-testid="editable" />
      <div role="dialog" aria-modal="true" data-testid="foreign-dialog" hidden={!p.foreign}><button data-testid="in-dialog">ok</button></div>
      <div role="dialog" data-queue-owned="" data-testid="owned-dialog"><button data-testid="in-owned">ok</button>{p.nested && <div role="dialog" data-testid="nested-dialog"><button data-testid="in-nested">n</button></div>}</div>
      {p.tray && <div role="dialog" data-testid="notification-tray"><button>t</button></div>}
      {p.openMenu && <div role="menu" data-testid="open-menu"><button data-testid="in-menu">m</button></div>}
      {p.trigger && <button aria-haspopup="menu" aria-expanded="true">more</button>}

    </div>
  );
}

const setup = (props: Partial<Parameters<typeof Harness>[0]> = {}) => {
  const onStep = jest.fn();
  const onToggleHelp = jest.fn();
  const view = render(<Harness onStep={onStep} onToggleHelp={onToggleHelp} {...props} />);
  return { onStep, onToggleHelp, ...view };
};

describe("useQueueDenseKeys", () => {
  beforeEach(() => localStorage.clear());

  it("]/[/? do nothing and are left unclaimed while single-character shortcuts are off; Escape still works", () => {
    const onCloseHelp = jest.fn();
    const { onStep, onToggleHelp, getByTestId } = setup({ blocked: true, onCloseHelp });
    setSingleCharEnabled(false);
    for (const key of ["]", "[", "?"]) expect(fireEvent.keyDown(getByTestId("row"), { key })).toBe(true);
    expect(onStep).not.toHaveBeenCalled();
    expect(onToggleHelp).not.toHaveBeenCalled();
    fireEvent.keyDown(getByTestId("row"), { key: "Escape" });
    expect(onCloseHelp).toHaveBeenCalledTimes(1);
  });

  it("] steps forward, [ steps back, ? toggles help", () => {
    const { onStep, onToggleHelp, getByTestId } = setup();
    fireEvent.keyDown(getByTestId("row"), { key: "]" });
    fireEvent.keyDown(getByTestId("row"), { key: "[" });
    fireEvent.keyDown(getByTestId("row"), { key: "?", shiftKey: true });
    expect(onStep.mock.calls).toEqual([[1], [-1]]);
    expect(onToggleHelp).toHaveBeenCalledTimes(1);
  });

  it("stays silent while typing, in the terminal, with chords, or during IME composition", () => {
    const { onStep, onToggleHelp, getByTestId } = setup();
    fireEvent.keyDown(getByTestId("field"), { key: "]" });
    fireEvent.keyDown(getByTestId("term"), { key: "[" });
    fireEvent.keyDown(getByTestId("term-button"), { key: "?" });
    fireEvent.keyDown(getByTestId("row"), { key: "]", ctrlKey: true });
    fireEvent.keyDown(getByTestId("row"), { key: "]", metaKey: true });
    fireEvent.keyDown(getByTestId("row"), { key: "]", isComposing: true });
    expect(onStep).not.toHaveBeenCalled();
    expect(onToggleHelp).not.toHaveBeenCalled();
  });

  it("Escape closes the help even with a row (a button) focused, and does nothing when the help is not up", () => {
    const onCloseHelp = jest.fn();
    const closed = setup({ blocked: true, onCloseHelp });
    fireEvent.keyDown(closed.getByTestId("row"), { key: "Escape" });
    expect(onCloseHelp).toHaveBeenCalledTimes(1);
    closed.unmount();
    const idle = setup({ onCloseHelp });
    fireEvent.keyDown(idle.getByTestId("row"), { key: "Escape" });
    expect(onCloseHelp).toHaveBeenCalledTimes(1);
  });

  it.each([["select", "select"], ["contenteditable", "editable"]])("stays silent in a %s", (_n, id) => {
    const { onStep, onToggleHelp, getByTestId } = setup();
    fireEvent.keyDown(getByTestId(id), { key: "]" });
    fireEvent.keyDown(getByTestId(id), { key: "?" });
    expect(onStep).not.toHaveBeenCalled();
    expect(onToggleHelp).not.toHaveBeenCalled();
  });

  it("stays silent on the keyCode 229 IME path", () => {
    const { onStep, getByTestId } = setup();
    fireEvent.keyDown(getByTestId("row"), { key: "]", keyCode: 229 });
    expect(onStep).not.toHaveBeenCalled();
  });

  it("does not step, toggle help or claim while a foreign dialog (or the command bar) is open, even with a button inside focused", () => {
    const drawer = jest.fn();
    const off = registry.register("t:drawer3", { key: "[", context: "global", label: "drawer", action: drawer });
    try {
      const { onStep, onToggleHelp, getByTestId } = setup({ foreign: true });
      for (const key of ["]", "[", "?"]) fireEvent.keyDown(getByTestId("in-dialog"), { key });
      for (const key of ["]", "?"]) fireEvent.keyDown(getByTestId("row"), { key });
      expect(onStep).not.toHaveBeenCalled();
      expect(onToggleHelp).not.toHaveBeenCalled();
      fireEvent.keyDown(getByTestId("in-dialog"), { key: "[" });
      expect(drawer).toHaveBeenCalled(); // not claimed: the dialog's own owner decides
    } finally {
      off();
    }
  });

  it("stays silent inside a menu, but keeps working inside the queue's own dialogs", () => {
    const { onStep, getByTestId, unmount } = setup({ openMenu: true });
    fireEvent.keyDown(getByTestId("in-menu"), { key: "]" });
    expect(onStep).not.toHaveBeenCalled();
    unmount();
    const plain = setup();
    fireEvent.keyDown(plain.getByTestId("in-owned"), { key: "]" });
    expect(plain.onStep).toHaveBeenCalledWith(1);
  });

  it("a foreign dialog nested inside the queue's own modal still blocks the keys", () => {
    const { onStep, onToggleHelp, getByTestId } = setup({ nested: true });
    fireEvent.keyDown(getByTestId("in-nested"), { key: "]" });
    fireEvent.keyDown(getByTestId("in-owned"), { key: "]" });
    fireEvent.keyDown(getByTestId("in-owned"), { key: "?" });
    expect(onStep).not.toHaveBeenCalled();
    expect(onToggleHelp).not.toHaveBeenCalled();
  });

  it("the notification tray (non-modal) does not disable the keys", () => {
    const { onStep, getByTestId } = setup({ tray: true });
    fireEvent.keyDown(getByTestId("row"), { key: "]" });
    expect(onStep).toHaveBeenCalledWith(1);
  });

  it.each([["a visible role=menu elsewhere", { openMenu: true }], ["an expanded popup trigger", { trigger: true }]])("%s blocks the keys even when focus is on a row", (_n, props) => {
    const { onStep, getByTestId } = setup(props);
    fireEvent.keyDown(getByTestId("row"), { key: "]" });
    expect(onStep).not.toHaveBeenCalled();
  });

  it("does nothing when disabled (legacy keeps its own handlers)", () => {
    const { onStep, onToggleHelp, getByTestId } = setup({ enabled: false });
    fireEvent.keyDown(getByTestId("row"), { key: "]" });
    fireEvent.keyDown(getByTestId("row"), { key: "?" });
    expect(onStep).not.toHaveBeenCalled();
    expect(onToggleHelp).not.toHaveBeenCalled();
  });

  it("ignores [ and ] behind the help overlay but still toggles help", () => {
    const { onStep, onToggleHelp, getByTestId } = setup({ blocked: true });
    fireEvent.keyDown(getByTestId("row"), { key: "]" });
    fireEvent.keyDown(getByTestId("row"), { key: "?" });
    expect(onStep).not.toHaveBeenCalled();
    expect(onToggleHelp).toHaveBeenCalledTimes(1);
  });

  it("claims the event so the global registry's [ (nav drawer) and ? (overlay) do not also fire; other keys still reach it", () => {
    const drawer = jest.fn();
    const other = jest.fn();
    const off = [
      registry.register("t:drawer", { key: "[", context: "global", label: "drawer", action: drawer }),
      registry.register("t:other", { key: "x", context: "global", label: "x", action: other }),
    ];
    try {
      const { getByTestId } = setup();
      fireEvent.keyDown(getByTestId("row"), { key: "[" });
      expect(drawer).not.toHaveBeenCalled();
      fireEvent.keyDown(getByTestId("row"), { key: "x" });
      expect(other).toHaveBeenCalledTimes(1);
    } finally {
      off.forEach((f) => f());
    }
  });

  it("does not claim [ when disabled, so other routes still toggle the drawer", () => {
    const drawer = jest.fn();
    const off = registry.register("t:drawer2", { key: "[", context: "global", label: "drawer", action: drawer });
    try {
      const { getByTestId } = setup({ enabled: false });
      fireEvent.keyDown(getByTestId("row"), { key: "[" });
      expect(drawer).toHaveBeenCalledTimes(1);
    } finally {
      off();
    }
  });
});
