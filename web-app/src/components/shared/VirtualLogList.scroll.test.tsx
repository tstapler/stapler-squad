import { render } from "@testing-library/react";
import { VirtualLogList } from "./VirtualLogList";
import type { LogEntry } from "@/lib/hooks/useLogViewer";

const mounts: Array<number | undefined> = [];

jest.mock("react-virtuoso", () => {
  const { useState } = jest.requireActual("react");
  return {
    // initialTopMostItemIndex is read only at mount, as in the real list.
    Virtuoso: ({ initialTopMostItemIndex }: { initialTopMostItemIndex?: number }) => {
      useState(() => mounts.push(initialTopMostItemIndex));
      return null;
    },
  };
});

const entry = (i: number): LogEntry => ({ id: `e${i}`, timestamp: "", level: "INFO", message: `m${i}`, raw: `m${i}` });

function list(entries: LogEntry[]) {
  return (
    <VirtualLogList
      entries={entries}
      isFollowing
      expandedRowIndex={null}
      selectedRowIndex={null}
      searchQuery=""
      onAtBottomStateChange={() => {}}
      onToggleRow={() => {}}
    />
  );
}

describe("VirtualLogList initial scroll position", () => {
  beforeEach(() => (mounts.length = 0));

  it("opens at the newest row once the first rows arrive, and does not remount on appends", () => {
    const { rerender } = render(list([]));
    rerender(list([entry(0), entry(1), entry(2)]));
    rerender(list([entry(0), entry(1), entry(2), entry(3)]));

    expect(mounts).toEqual([0, 2]);
  });
});
