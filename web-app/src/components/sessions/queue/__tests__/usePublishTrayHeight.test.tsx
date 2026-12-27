import React from "react";
import { render } from "@testing-library/react";
import { usePublishTrayHeight } from "../QueueListTray";
import { getQueueTrayHeight, subscribeQueueTrayHeight } from "@/lib/utils/toastDock";

function Tray({ height }: { height: number }) {
  const ref = usePublishTrayHeight();
  return (
    <div
      ref={(el) => {
        if (el) Object.defineProperty(el, "offsetHeight", { configurable: true, value: height });
        ref(el as HTMLDivElement | null);
      }}
    />
  );
}

const read = () => document.documentElement.style.getPropertyValue("--queue-tray-height");

afterEach(() => document.documentElement.style.removeProperty("--queue-tray-height"));

describe("usePublishTrayHeight", () => {
  it("publishes the tray box height and notifies subscribers", () => {
    const seen = jest.fn();
    const off = subscribeQueueTrayHeight(seen);
    const view = render(<Tray height={82} />);
    expect(read()).toBe("82px");
    expect(getQueueTrayHeight()).toBe(82);
    view.unmount();
    expect(read()).toBe("");
    expect(getQueueTrayHeight()).toBe(0);
    expect(seen).toHaveBeenCalled();
    off();
  });

  it("restores the earlier tray's height when a later tray unmounts, instead of clearing it", () => {
    const list = render(<Tray height={40} />);
    const detail = render(<Tray height={82} />);
    expect(read()).toBe("82px");
    detail.unmount();
    expect(read()).toBe("40px");
    list.unmount();
    expect(read()).toBe("");
  });
});
