/** Every way the page changes the selected session must stamp select-to-ready with the right origin. */
import React from "react";
import { render, act } from "@testing-library/react";
import type { ReviewItem, Session } from "@/gen/session/v1/types_pb";

const mockBegin = jest.fn();
let mockSessionParam: string | null = null;
let onSessionClick: ((id: string) => void) | undefined;
let onAcknowledged: ((id: string) => void) | undefined;
let onItemsChange: ((items: ReviewItem[]) => void) | undefined;
let onNext: (() => void) | undefined;
let onPrevious: (() => void) | undefined;

jest.mock("@/lib/telemetry/selectToReady", () => ({
  selectToReady: { begin: (...a: unknown[]) => mockBegin(...a), setSink: jest.fn() },
}));
jest.mock("@/lib/nav", () => ({
  useSearchParams: () => ({ get: (k: string) => (k === "session" ? mockSessionParam : null) }),
  useRouter: () => ({ push: jest.fn() }),
}));
jest.mock("@/lib/analytics/usePageView", () => ({ usePageView: jest.fn() }));
jest.mock("@/lib/hooks/useFocusTrap", () => ({ useFocusTrap: jest.fn() }));
jest.mock("@/lib/hooks/useKeyboard", () => ({ useKeyboard: jest.fn() }));
jest.mock("@/lib/hooks/useWatchBacklogItems", () => ({ useWatchBacklogItems: jest.fn(() => ({ items: [], connectionState: "live" })) }));
jest.mock("@/lib/api/guidanceApi", () => ({ useAnswerGuidanceRequestMutation: () => [jest.fn(), {}], useListAllPendingGuidanceRequestsQuery: () => ({ data: [] }) }));
jest.mock("@/components/sessions/ReviewQueuePanel", () => ({
  ReviewQueuePanel: (p: { onItemsChange?: typeof onItemsChange; onAcknowledged?: typeof onAcknowledged; onSessionClick?: typeof onSessionClick }) => {
    onItemsChange = p.onItemsChange;
    onAcknowledged = p.onAcknowledged;
    onSessionClick = p.onSessionClick;
    return null;
  },
}));
jest.mock("@/components/sessions/SessionDetail", () => ({
  SessionDetail: (p: { onNext?: () => void; onPrevious?: () => void }) => {
    onNext = p.onNext;
    onPrevious = p.onPrevious;
    return <div data-testid="session-detail" />;
  },
}));
jest.mock("@/lib/contexts/ReviewQueueContext", () => ({ useReviewQueueContext: jest.fn() }));
jest.mock("@/lib/contexts/SessionServiceContext", () => ({ useSessionServiceContext: jest.fn() }));

import { useReviewQueueContext } from "@/lib/contexts/ReviewQueueContext";
import { useSessionServiceContext } from "@/lib/contexts/SessionServiceContext";
import ReviewQueuePage from "../page";

const session = (id: string) => ({ id, title: id, path: `/w/${id}`, workingDir: `/w/${id}`, branch: "main", program: "claude", tags: [] }) as unknown as Session;
const item = (id: string) => ({ sessionId: id, sessionName: id, path: `/w/${id}`, workingDir: `/w/${id}`, branch: "main", program: "claude", tags: [] }) as unknown as ReviewItem;
const IDS = ["s1", "s2", "s3"];

function mount() {
  const items = IDS.map(item);
  (useReviewQueueContext as jest.Mock).mockReturnValue({ items, loading: false, error: null, acknowledgeSession: jest.fn().mockResolvedValue(undefined) });
  (useSessionServiceContext as jest.Mock).mockReturnValue({ sessions: IDS.map(session), loading: false, error: null, connectionState: "connected", systemMemoryPct: 0 });
  const view = render(<ReviewQueuePage />);
  act(() => onItemsChange?.(items));
  return view;
}

describe("ReviewQueueContent select-to-ready stamping", () => {
  beforeEach(() => {
    jest.useFakeTimers();
    jest.clearAllMocks();
    localStorage.clear();
    mockSessionParam = null;
  });
  afterEach(() => jest.useRealTimers());

  it("page_should_StampClick_When_QueueRowClicked", () => {
    mount();
    act(() => onSessionClick?.("s1"));
    expect(mockBegin).toHaveBeenCalledWith("s1", "click");
  });

  it("page_should_StampStep_When_NextAndPreviousPressed", () => {
    mount();
    act(() => onSessionClick?.("s1"));
    mockBegin.mockClear();
    act(() => onNext?.());
    expect(mockBegin).toHaveBeenLastCalledWith("s2", "step");
    act(() => onPrevious?.());
    expect(mockBegin).toHaveBeenLastCalledWith("s1", "step");
  });

  it("page_should_StampAutoAdvance_When_SelectedSessionAcknowledged", () => {
    mount();
    act(() => onSessionClick?.("s1"));
    mockBegin.mockClear();
    act(() => onAcknowledged?.("s1"));
    act(() => { jest.advanceTimersByTime(400); });
    expect(mockBegin).toHaveBeenCalledWith("s2", "auto_advance");
  });

  it("page_should_StampDeepLink_When_SessionParamOpensModal", () => {
    mockSessionParam = "s3";
    mount();
    expect(mockBegin).toHaveBeenCalledWith("s3", "deep_link");
  });

  it("page_should_NotStamp_When_ReselectingTheOpenSession", () => {
    mount();
    act(() => onSessionClick?.("s1"));
    mockBegin.mockClear();
    act(() => onSessionClick?.("s1"));
    expect(mockBegin).not.toHaveBeenCalled();
  });
});
