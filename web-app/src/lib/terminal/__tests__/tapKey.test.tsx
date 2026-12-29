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
});
