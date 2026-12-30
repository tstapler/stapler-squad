import { fireEvent, render, screen } from "@testing-library/react";
import { tapKey } from "../tapKey";

describe("tapKey", () => {
  const action = jest.fn();
  const key = () => screen.getByRole("button");
  beforeEach(() => {
    action.mockClear();
    render(<button type="button" {...tapKey(action)}>^C</button>);
  });

  it("fires on release, not on press", () => {
    fireEvent.pointerDown(key());
    expect(action).not.toHaveBeenCalled();
    fireEvent.pointerUp(key());
    expect(action).toHaveBeenCalledTimes(1);
  });

  it("stays silent when the browser takes the press for a scroll", () => {
    fireEvent.pointerDown(key());
    fireEvent.pointerCancel(key());
    fireEvent.pointerUp(key());
    expect(action).not.toHaveBeenCalled();
  });

  it("stays silent on a release with no press", () => {
    fireEvent.pointerUp(key());
    expect(action).not.toHaveBeenCalled();
  });

  it("fires once for Enter, Space or switch access, which arrive as a click with detail 0", () => {
    fireEvent.click(key(), { detail: 0 });
    expect(action).toHaveBeenCalledTimes(1);
  });

  it("does not fire again on the click that follows a tap", () => {
    fireEvent.pointerDown(key());
    fireEvent.pointerUp(key());
    fireEvent.click(key(), { detail: 1 });
    expect(action).toHaveBeenCalledTimes(1);
  });

  // jsdom has no PointerEvent, so coordinates need a MouseEvent carrying the pointer event's name.
  const pointer = (type: string, clientX: number) => fireEvent(key(), new MouseEvent(type, { bubbles: true, clientX }));

  it.each([[10, 1], [11, 0]])("allows %ipx of finger travel: %i fire(s)", (travel, fires) => {
    pointer("pointerdown", 100);
    pointer("pointerup", 100 + travel);
    expect(action).toHaveBeenCalledTimes(fires);
  });

  it("forgets a mouse press that leaves the key", () => {
    fireEvent.pointerDown(key());
    fireEvent.pointerLeave(key());
    fireEvent.pointerUp(key());
    expect(action).not.toHaveBeenCalled();
  });
});
