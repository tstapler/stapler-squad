import { act, render, screen } from "@testing-library/react";
import { CommandBar } from "../CommandBar";
import { useShortcut } from "@/lib/shortcuts/useShortcut";
import { registry } from "@/lib/shortcuts/shortcutRegistry";
import { LEADER_STORAGE_KEY, resetLeaderConfig, setLeaderConfig } from "@/lib/shortcuts/leaderConfig";

function press(init: KeyboardEventInit & { key: string }, target: EventTarget = document.body) {
  const ev = new KeyboardEvent("keydown", { bubbles: true, cancelable: true, ...init });
  act(() => {
    target.dispatchEvent(ev);
  });
  return ev;
}
const leader = { key: ";", code: "Semicolon", altKey: true };
const lateAction = () => {};

function LateShortcut() {
  useShortcut("t.late", { context: "global", group: "Late", label: "Late command", sequence: ["z", "l"], action: lateAction });
  return null;
}

const rowIds = () => screen.getAllByTestId("command-bar-item").map((i) => i.getAttribute("data-action-id"));

describe("CommandBar", () => {
  const cleanups: Array<() => void> = [];
  let next: jest.Mock;
  let rename: jest.Mock;
  const bubble = jest.fn();

  beforeEach(() => {
    localStorage.removeItem(LEADER_STORAGE_KEY);
    next = jest.fn();
    rename = jest.fn();
    const base = { context: "global" as const, group: "Windows" };
    cleanups.push(
      registry.register("t.next", { ...base, label: "Next window", sequence: ["w", "n"], action: next }),
      registry.register("t.rename", { ...base, label: "Rename window", sequence: ["w", ","], action: rename }),
      registry.register("t.tray", { context: "global", group: "Notifications", label: "Toggle notification tray", sequence: ["n", "t"], action: jest.fn() })
    );
    document.addEventListener("keydown", bubble);
  });

  afterEach(() => {
    act(() => cleanups.splice(0).forEach((c) => c()));
    jest.restoreAllMocks();
    document.removeEventListener("keydown", bubble);
    bubble.mockClear();
    jest.useRealTimers();
  });

  it("leader_should_openBarAndNeverReachBubblePhase", () => {
    render(<CommandBar />);
    const ev = press(leader);
    expect(screen.getByTestId("command-bar")).toBeInTheDocument();
    expect(ev.defaultPrevented).toBe(true);
    expect(bubble).not.toHaveBeenCalled();
  });

  it("leader_should_beNoOpDuringComposition", () => {
    render(<CommandBar />);
    const ev = press({ ...leader, isComposing: true });
    expect(screen.queryByTestId("command-bar")).toBeNull();
    expect(ev.defaultPrevented).toBe(false);
  });

  it("leader_should_beNoOpWhileAnotherDialogIsOpen", () => {
    const dlg = document.createElement("div");
    dlg.setAttribute("role", "dialog");
    document.body.appendChild(dlg);
    render(<CommandBar />);
    press(leader);
    expect(screen.queryByTestId("command-bar")).toBeNull();
    dlg.remove();
  });

  it("whichKey_should_descendOnBranchKeyAndExecuteLeaf", () => {
    jest.useFakeTimers();
    render(<CommandBar />);
    press(leader);
    press({ key: "w" });
    expect(screen.getByTestId("command-bar-path")).toHaveTextContent("Windows");
    press({ key: "n" });
    act(() => {
      jest.runAllTimers();
    });
    expect(next).toHaveBeenCalledTimes(1);
    expect(screen.queryByTestId("command-bar")).toBeNull();
  });

  it("jk_should_moveAriaActiveDescendantAndEscBacksOutThenCloses", () => {
    render(<CommandBar />);
    press(leader);
    const input = screen.getByTestId("command-bar-input");
    const first = input.getAttribute("aria-activedescendant");
    press({ key: "j" });
    expect(input.getAttribute("aria-activedescendant")).not.toBe(first);
    press({ key: "k" });
    expect(input.getAttribute("aria-activedescendant")).toBe(first);
    press({ key: "w" });
    press({ key: "Escape" });
    expect(screen.getByTestId("command-bar")).toBeInTheDocument();
    expect(screen.queryByTestId("command-bar-path")).toBeNull();
    press({ key: "Escape" });
    expect(screen.queryByTestId("command-bar")).toBeNull();
  });

  it("unboundPrintable_should_switchToFuzzyAndFilter", () => {
    render(<CommandBar />);
    press(leader);
    press({ key: "r" });
    press({ key: "e" });
    press({ key: "n" });
    expect(screen.getByTestId("command-bar")).toHaveAttribute("data-mode", "fuzzy");
    const items = screen.getAllByTestId("command-bar-item");
    expect(items.map((i) => i.textContent)).toEqual([expect.stringContaining("Rename window")]);
  });

  it("question_should_toggleHelpForCurrentLevel", () => {
    render(<CommandBar />);
    press(leader);
    press({ key: "?" });
    expect(screen.getByTestId("command-bar-help")).toBeInTheDocument();
  });

  it("unknownKeys_should_beSwallowedWhileOpen", () => {
    render(<CommandBar />);
    press(leader);
    const ev = press({ key: "F5" });
    expect(ev.defaultPrevented).toBe(true);
    expect(bubble).not.toHaveBeenCalled();
  });

  it("palette_should_virtualiseWhenOverThreshold", () => {
    const many = Array.from({ length: 300 }, (_, i) =>
      registry.register(`t.bulk.${i}`, { context: "global", label: `Bulk action ${i}`, action: () => {} })
    );
    render(<CommandBar />);
    press(leader);
    press({ key: "b" });
    const rendered = screen.getAllByTestId("command-bar-item").length;
    expect(rendered).toBeGreaterThan(0);
    expect(rendered).toBeLessThan(60);
    expect(screen.getAllByTestId("command-bar-item")[0]).toHaveAttribute("aria-setsize", "300");
    act(() => many.forEach((c) => c()));
  });

  it("idle_should_closeBarAfterThreeSecondsWithNoAction", () => {
    jest.useFakeTimers();
    render(<CommandBar />);
    press(leader);
    expect(screen.getByTestId("command-bar")).toBeInTheDocument();
    act(() => {
      jest.advanceTimersByTime(3000);
    });
    expect(screen.queryByTestId("command-bar")).toBeNull();
    expect(next).not.toHaveBeenCalled();
  });

  it("heldLeader_should_notToggleBarClosedOnAutoRepeat", () => {
    render(<CommandBar />);
    press(leader);
    press({ ...leader, repeat: true });
    expect(screen.getByTestId("command-bar")).toBeInTheDocument();
  });

  it("leaderPressedAgain_should_closeBar", () => {
    render(<CommandBar />);
    press(leader);
    press(leader);
    expect(screen.queryByTestId("command-bar")).toBeNull();
  });

  it("closedTrayDialog_should_notBlockLeader", () => {
    const tray = document.createElement("div");
    tray.setAttribute("role", "dialog");
    tray.setAttribute("data-state", "closed");
    document.body.appendChild(tray);
    render(<CommandBar />);
    press(leader);
    expect(screen.getByTestId("command-bar")).toBeInTheDocument();
    tray.remove();
  });

  it("tab_should_passThroughSoFocusTrapCanCycle", () => {
    render(<CommandBar />);
    press(leader);
    const ev = press({ key: "Tab" });
    expect(ev.defaultPrevented).toBe(false);
  });

  it("enterOnCloseButton_should_activateItNotRunTheActiveRow", () => {
    render(<CommandBar />);
    press(leader);
    const close = screen.getByTestId("command-bar").querySelector("button") as HTMLElement;
    const ev = press({ key: "Enter" }, close);
    expect(ev.defaultPrevented).toBe(false);
    expect(bubble).not.toHaveBeenCalled();
  });

  it("modifierCombosInQueryInput_should_keepNativeDefaultButNotPropagate", () => {
    render(<CommandBar />);
    press(leader);
    const input = screen.getByRole("combobox");
    const ev = press({ key: "v", ctrlKey: true }, input);
    expect(ev.defaultPrevented).toBe(false);
    expect(bubble).not.toHaveBeenCalled();
  });

  it("openBar_should_listAndRemoveShortcuts_When_AComponentMountsAndUnmounts", () => {
    const view = render(<CommandBar />);
    press(leader);
    expect(rowIds()).toEqual([".w", ".n"]);
    view.rerender(
      <>
        <CommandBar />
        <LateShortcut />
      </>
    );
    expect(rowIds()).toEqual([".w", ".n", ".z"]);
    view.rerender(<CommandBar />);
    expect(rowIds()).toEqual([".w", ".n"]);
  });

  it("fuzzyBar_should_listALateUnsequencedShortcut", () => {
    render(<CommandBar />);
    press(leader);
    press({ key: "q" });
    expect(screen.queryByTestId("command-bar-item")).toBeNull();
    act(() => {
      cleanups.push(registry.register("t.q", { context: "global", label: "Quit late", action: lateAction }));
    });
    expect(rowIds()).toEqual(["t.q"]);
  });

  it("activeRow_should_stayInRange_When_TheLastRowDeregisters", () => {
    render(<CommandBar />);
    press(leader);
    press({ key: "End" });
    act(() => {
      cleanups.splice(-1).forEach((c) => c()); // t.tray, the only entry under `n`
    });
    const only = screen.getByTestId("command-bar-item");
    expect(screen.getByTestId("command-bar-input")).toHaveAttribute("aria-activedescendant", only.id);
  });

  it("registrationBurst_should_updateTheBarWithoutUnstableSnapshotErrors", () => {
    const error = jest.spyOn(console, "error").mockImplementation(() => {});
    render(<CommandBar />);
    press(leader);
    act(() => {
      for (let i = 0; i < 30; i++) {
        cleanups.push(registry.register(`t.burst.${i}`, { context: "global", label: `Burst ${i}`, sequence: ["b", String.fromCharCode(65 + i)], action: lateAction }));
      }
    });
    expect(rowIds()).toEqual([".w", ".n", ".b"]);
    const unstable = error.mock.calls.filter((c) => /getSnapshot|Maximum update depth/.test(String(c[0])));
    expect(unstable).toEqual([]);
  });

  it("highlight_should_stayOnTheSameCommand_When_ARowAboveItDeregisters", () => {
    act(() => {
      cleanups.unshift(registry.register("t.last", { context: "global", group: "Last", label: "Last", sequence: ["z", "z"], action: lateAction }));
    });
    render(<CommandBar />);
    press(leader);
    press({ key: "j" }); // rows are w, n, z: highlights `n`
    act(() => cleanups.splice(1, 2).forEach((c) => c())); // both `w` entries
    expect(rowIds()).toEqual([".n", ".z"]);
    press({ key: "Enter" });
    expect(screen.getByTestId("command-bar-path")).toHaveTextContent("Notifications");
  });

  it.each([
    ["descending into the branch", ["n"]],
    ["seeding the fuzzy query", ["R", "e", "p"]],
  ])("lazyRows_should_appearWhen_%s", (_name, keys) => {
    const unregister = registry.registerLazy("t.lazy", ["n"], () => [
      { id: "t.reply", shortcut: { context: "global", label: "Reply 1", sequence: ["n", "r"], action: lateAction } },
    ]);
    cleanups.push(unregister);
    render(<CommandBar />);
    press(leader);
    keys.forEach((key) => press({ key }));
    expect(rowIds()).toContain(keys.length === 1 ? "n.r" : "t.reply");
    press(leader); // close releases the lazy entry
    expect(registry.getPalette().map((e) => e.id)).not.toContain("t.reply");
  });

  it("leaderConfigChange_should_rerenderTheOpenBar", () => {
    render(<CommandBar />);
    press(leader);
    press({ key: "?" });
    act(() => {
      setLeaderConfig({ enabled: true, chord: { code: "Comma", alt: true } });
    });
    expect(screen.getByTestId("command-bar-help")).toHaveTextContent("Alt+,");
    act(() => resetLeaderConfig());
  });

  const registerAbove = () =>
    act(() => {
      cleanups.push(
        registry.register("t.above", { context: "global", group: "Above", label: "Above", sequence: ["a", "a", "a"], action: lateAction })
      );
    });

  /** jsdom has no layout: a writable scrollTop and a one-row viewport. */
  const oneRowList = (scrollTop = 0) => {
    const list = screen.getByTestId("command-bar-list");
    Object.defineProperty(list, "scrollTop", { configurable: true, writable: true, value: scrollTop });
    Object.defineProperty(list, "clientHeight", { configurable: true, value: 44 });
    return list;
  };

  it("liveUpdate_should_keepTheUsersScrollPosition", () => {
    render(<CommandBar />);
    press(leader);
    const list = oneRowList(500);
    registerAbove();
    expect(list.scrollTop).toBe(500);
    press({ key: "j" }); // a user move scrolls the active row back into view
    expect(list.scrollTop).toBe(88); // third row
  });

  it("liveUpdate_should_notRestartTheIdleTimer", () => {
    jest.useFakeTimers();
    render(<CommandBar />);
    press(leader);
    act(() => jest.advanceTimersByTime(2000));
    registerAbove(); // moves the highlighted command down a row
    act(() => jest.advanceTimersByTime(1000));
    expect(screen.queryByTestId("command-bar")).toBeNull();
  });

  it("typing_should_resetTheHighlightToTheTopHit", () => {
    render(<CommandBar />);
    press(leader);
    press({ key: "w" }); // descend
    press({ key: "i" }); // fuzzy: both "window" rows match
    press({ key: "ArrowDown" });
    press({ key: "n" });
    const [first] = screen.getAllByTestId("command-bar-item");
    expect(screen.getByTestId("command-bar-input")).toHaveAttribute("aria-activedescendant", first.id);
  });

  it("lateRow_should_beHighlighted_When_TheListWasEmpty", () => {
    render(<CommandBar />);
    press(leader);
    press({ key: "q" }); // no match
    act(() => {
      cleanups.push(registry.register("t.q", { context: "global", label: "Quit late", action: lateAction }));
    });
    expect(screen.getByTestId("command-bar-item")).toHaveAttribute("aria-selected", "true");
  });

  it("liveUpdate_should_keepAVisibleHighlightInView", () => {
    render(<CommandBar />);
    press(leader);
    const list = oneRowList();
    registerAbove();
    expect(list.scrollTop).toBe(44);
  });

  it("liveUpdate_should_notPullTheListDown_When_TheHighlightIsBelowTheViewport", () => {
    render(<CommandBar />);
    press(leader);
    const list = oneRowList();
    press({ key: "j" }); // highlights the second row
    list.scrollTop = 0; // wheel back to the top
    registerAbove();
    expect(list.scrollTop).toBe(0);
  });

  it.each([
    ["Home is pressed on the first row", "Home"],
    ["typing seeds a fuzzy query", "r"],
    ["descending into a branch", "w"],
  ])("highlight_should_comeBackIntoView_When_%s", (_name, key) => {
    render(<CommandBar />);
    press(leader);
    const list = oneRowList();
    list.scrollTop = 500; // wheel away; the highlight index stays 0
    press({ key });
    expect(list.scrollTop).toBe(0);
  });

  it.each(["j", "End"])("userMove_should_restartTheIdleTimer_When_%sIsPressed", (key) => {
    jest.useFakeTimers();
    render(<CommandBar />);
    press(leader);
    act(() => jest.advanceTimersByTime(2000));
    press({ key });
    act(() => jest.advanceTimersByTime(2000));
    expect(screen.getByTestId("command-bar")).toBeInTheDocument();
  });

  /** 20 fuzzy rows in an 8-row viewport, row 10 highlighted; `scrollTop` is capped as a browser caps it. */
  function scrollableList(scrollTop: number) {
    const items = Array.from({ length: 20 }, (_, i) =>
      registry.register(`t.item.${i}`, { context: "global", label: `item ${i}`, action: lateAction })
    );
    cleanups.push(...items);
    render(<CommandBar />);
    press(leader);
    press({ key: "i" });
    press({ key: "t" });
    for (let i = 0; i < 10; i++) press({ key: "ArrowDown" });
    const list = screen.getByTestId("command-bar-list");
    let stored = scrollTop;
    const max = () => list.querySelectorAll('[role="option"]').length * 44 - 352;
    Object.defineProperty(list, "clientHeight", { configurable: true, value: 352 });
    Object.defineProperty(list, "scrollTop", {
      configurable: true,
      get: () => Math.max(0, Math.min(stored, max())),
      set: (v: number) => (stored = v),
    });
    const removeAbove = (n: number) => act(() => items.slice(0, n).forEach((c) => c()));
    return { list, removeAbove };
  }

  it.each([5, 10])("liveUpdate_should_keepTheHighlightInView_When_%i_RowsAboveItAreRemoved", (removed) => {
    const { list, removeAbove } = scrollableList(440); // highlight at the top of the viewport
    removeAbove(removed);
    const top = (10 - removed) * 44;
    expect(screen.getByRole("option", { selected: true })).toHaveTextContent("item 10");
    expect(list.scrollTop).toBeLessThanOrEqual(top);
    expect(list.scrollTop + 352).toBeGreaterThanOrEqual(top + 44);
  });

  it("liveUpdate_should_notFollowAHighlightTheUserScrolledAwayFrom_When_TheListShrinks", () => {
    const { list, removeAbove } = scrollableList(0); // highlight (row 10) is below the viewport
    removeAbove(2);
    expect(list.scrollTop).toBe(0);
  });
});
