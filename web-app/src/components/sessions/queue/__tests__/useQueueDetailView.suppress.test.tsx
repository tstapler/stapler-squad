import { createRef } from "react";
import { renderHook } from "@testing-library/react";
import { useQueueDetailView } from "../useQueueDetailView";
import { useSuppressTouchTerminalFocus } from "../useSuppressTouchTerminalFocus";
import { makeApprovalItem } from "./queueFixtures";

jest.mock("../useSuppressTouchTerminalFocus", () => ({ useSuppressTouchTerminalFocus: jest.fn() }));
let wide = false;
let coarse = false;
jest.mock("@/lib/hooks/useMediaQuery", () => ({ useMediaQuery: () => wide }));
jest.mock("@/lib/hooks/useCoarsePointer", () => ({ useCoarsePointer: () => coarse }));

const ctx = { sessionId: "s", title: "t", position: 1, total: 1, onClose: jest.fn(), onMore: jest.fn(), moreRef: createRef<HTMLButtonElement>(), containerRef: createRef<HTMLElement>(), activeTab: "terminal" };
const cfg = { mode: "ask" as const, item: makeApprovalItem("s"), decisions: {} as never, onOpenTerminal: jest.fn() };
const enabledArg = () => (useSuppressTouchTerminalFocus as jest.Mock).mock.calls.at(-1)?.[1];

describe("useQueueDetailView terminal focus suppression", () => {
  it.each([
    [false, false, false],
    [true, false, true],
    [false, true, true],
  ])("wide=%s coarse=%s enables suppression=%s", (w, c, expected) => {
    wide = w;
    coarse = c;
    renderHook(() => useQueueDetailView(cfg, ctx));
    expect(enabledArg()).toBe(expected);
  });

  it("is off without a queue config", () => {
    wide = true;
    renderHook(() => useQueueDetailView(undefined, ctx));
    expect(enabledArg()).toBe(false);
  });
});
