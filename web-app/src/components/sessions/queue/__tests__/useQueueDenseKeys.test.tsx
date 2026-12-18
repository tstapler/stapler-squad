import { fireEvent, render } from "@testing-library/react";
import { useQueueDenseKeys } from "../useQueueDenseKeys";
import { registry } from "@/lib/shortcuts/shortcutRegistry";

function Harness(p: { enabled?: boolean; blocked?: boolean; onStep: (d: 1 | -1) => void; onToggleHelp: () => void; onCloseHelp?: () => void }) {
  useQueueDenseKeys({ enabled: p.enabled ?? true, blocked: p.blocked ?? false, onStep: p.onStep, onToggleHelp: p.onToggleHelp, onCloseHelp: p.onCloseHelp ?? (() => undefined) });
  return (
    <div>
      <input data-testid="field" />
      <div className="xterm"><textarea data-testid="term" /></div>
      <div data-context="terminal"><button data-testid="term-button">t</button></div>
      <button data-testid="row">row</button>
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
