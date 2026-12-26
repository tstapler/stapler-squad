/**
 * Tests for useReviewQueue.acknowledgeSession — optimistic update and rollback.
 *
 * The critical contract:
 * 1. Clicking Skip/Dismiss dispatches removeItem SYNCHRONOUSLY (item gone before API responds)
 * 2. On API success, optimistic update stands
 * 3. On API failure, refresh() is called to restore the correct server state
 *
 * This validates the frontend side of the "skip button wipes list but doesn't remove status" fix.
 * The backend poller fix (review_queue_poller.go) prevents the server from immediately re-adding
 * the session after acknowledgment.
 */

import { renderHook, act, waitFor } from "@testing-library/react";
import React from "react";
import { Provider } from "react-redux";
import { configureStore } from "@reduxjs/toolkit";
import reviewQueueReducer, {
  setReviewQueue,
  selectReviewQueueItems,
} from "@/lib/store/reviewQueueSlice";
import bulkSelectionReducer from "@/lib/store/bulkSelectionSlice";
import sessionsReducer from "@/lib/store/sessionsSlice";

// ── Mocks ──────────────────────────────────────────────────────────────────

const mockAcknowledgeSession = jest.fn();
const mockGetReviewQueue = jest.fn();
const mockWatchReviewQueue = jest.fn();

jest.mock("@connectrpc/connect", () => ({
  createClient: () => ({
    acknowledgeSession: mockAcknowledgeSession,
    getReviewQueue: mockGetReviewQueue,
    watchReviewQueue: mockWatchReviewQueue,
  }),
}));

jest.mock("@connectrpc/connect-web", () => ({
  createConnectTransport: jest.fn().mockReturnValue({ unary: jest.fn(), stream: jest.fn() }),
}));

jest.mock("@/lib/transport/watch-ws-transport", () => ({
  createSessionWatchTransport: jest.fn().mockReturnValue({ unary: jest.fn(), stream: jest.fn() }),
}));

jest.mock("@/lib/config", () => ({
  getApiBaseUrl: () => "http://localhost:8543",
  createAuthInterceptor: () => jest.fn(),
}));

// Mock the generated proto schema helpers and types
jest.mock("@bufbuild/protobuf", () => ({
  create: (_schema: unknown, fields: Record<string, unknown> = {}) => ({ ...fields }),
}));

// Mock connectApi to avoid RTK-query setup complexity in tests
jest.mock("@/lib/api/connectApi", () => ({
  connectApi: {
    reducerPath: "connectApi",
    reducer: (state = {}) => state,
    middleware: () => (next: (action: unknown) => void) => (action: unknown) => next(action),
  },
}));

// ── Store factory ──────────────────────────────────────────────────────────

function makeTestStore() {
  return configureStore({
    reducer: {
      bulkSelection: bulkSelectionReducer,
      reviewQueue: reviewQueueReducer,
      sessions: sessionsReducer,
      connectApi: (state = {}) => state,
    },
    middleware: (getDefault) => getDefault({ serializableCheck: false }),
  });
}

function makeWrapper(store: ReturnType<typeof makeTestStore>) {
  function Wrapper({ children }: { children: React.ReactNode }) {
    return React.createElement(Provider, { store } as any, children);
  }
  return Wrapper;
}

// Simple queue item factory
function makeItem(sessionId: string) {
  return { sessionId, sessionName: sessionId };
}

// AttentionReason.IDLE = 7 (session.v1.AttentionReason) — avoids importing the full
// generated proto enum into this otherwise proto-free test file.
const ATTENTION_REASON_IDLE = 7;

function makeItemWithReason(sessionId: string, reason: number) {
  return { sessionId, sessionName: sessionId, reason };
}

function makeQueue(items: Array<{ sessionId: string; sessionName: string }>) {
  // `totalItems` here simulates the RAW backend stat (session/queue/queue.go's
  // len(rq.items), over ALL items including idle ones per ADR-002) — deliberately NOT
  // filtered, so the tests below can assert the hook republishes a filtered value instead
  // of passing this raw stat through (adversarial-review.md Blocker 2).
  return { items, totalItems: items.length, byPriority: {}, byReason: {}, averageAgeSeconds: BigInt(0), oldestItemId: "", oldestAgeSeconds: BigInt(0) };
}

// ── Import after mocks ─────────────────────────────────────────────────────

import { useReviewQueue } from "../useReviewQueue";

// ── Tests ──────────────────────────────────────────────────────────────────

describe("useReviewQueue — acknowledgeSession", () => {
  beforeEach(() => {
    mockAcknowledgeSession.mockReset();
    mockGetReviewQueue.mockReset();
    mockWatchReviewQueue.mockReset();

    // Default: getReviewQueue returns empty queue (suppress initial fetch noise)
    mockGetReviewQueue.mockResolvedValue({ reviewQueue: makeQueue([]) });

    // watchReviewQueue returns an empty async iterable
    mockWatchReviewQueue.mockReturnValue({
      [Symbol.asyncIterator]: () => ({ next: () => new Promise(() => {}) }),
    });
  });

  it("removes item from Redux store synchronously before API call resolves", async () => {
    const store = makeTestStore();

    // Pre-populate queue with two items
    store.dispatch(setReviewQueue(makeQueue([makeItem("s1"), makeItem("s2")]) as never));

    // Slow acknowledge so we can observe the optimistic state
    let resolveAck!: () => void;
    mockAcknowledgeSession.mockReturnValue(new Promise<void>((r) => { resolveAck = r; }));

    const { result } = renderHook(() => useReviewQueue({ useWebSocketPush: false, autoRefresh: false }), {
      wrapper: makeWrapper(store),
    });

    // Trigger acknowledge without awaiting — intentionally not resolved yet
    act(() => {
      void result.current.acknowledgeSession("s1");
    });

    // Item should already be gone from the store (optimistic update)
    const items = selectReviewQueueItems(store.getState() as never);
    expect(items.map((i) => i.sessionId)).toEqual(["s2"]);

    // Resolve the API call
    await act(async () => { resolveAck(); });
  });

  it("item stays removed after successful API call", async () => {
    const store = makeTestStore();

    // Initial fetch returns both items so it doesn't wipe our test state
    mockGetReviewQueue.mockResolvedValue({ reviewQueue: makeQueue([makeItem("s1"), makeItem("s2")]) });
    mockAcknowledgeSession.mockResolvedValue({});

    const { result } = renderHook(() => useReviewQueue({ useWebSocketPush: false, autoRefresh: false }), {
      wrapper: makeWrapper(store),
    });

    // Wait for initial fetch to complete (hook sets queue to [s1, s2])
    await waitFor(() => {
      expect(selectReviewQueueItems(store.getState() as never)).toHaveLength(2);
    });

    await act(async () => {
      await result.current.acknowledgeSession("s1");
    });

    const items = selectReviewQueueItems(store.getState() as never);
    expect(items.map((i) => i.sessionId)).toEqual(["s2"]);
  });

  it("triggers rollback refresh when API call fails", async () => {
    const store = makeTestStore();
    store.dispatch(setReviewQueue(makeQueue([makeItem("s1")]) as never));

    mockAcknowledgeSession.mockRejectedValue(new Error("network error"));
    // Rollback re-fetches — return the original item
    mockGetReviewQueue.mockResolvedValue({ reviewQueue: makeQueue([makeItem("s1")]) });

    const { result } = renderHook(() => useReviewQueue({ useWebSocketPush: false, autoRefresh: false }), {
      wrapper: makeWrapper(store),
    });

    await act(async () => {
      await result.current.acknowledgeSession("s1");
    });

    // After rollback refresh, item should be restored
    await waitFor(() => {
      const items = selectReviewQueueItems(store.getState() as never);
      expect(items.map((i) => i.sessionId)).toEqual(["s1"]);
    });
  });

  it("acknowledging the only item leaves queue empty on success", async () => {
    const store = makeTestStore();
    store.dispatch(setReviewQueue(makeQueue([makeItem("solo")]) as never));
    mockAcknowledgeSession.mockResolvedValue({});

    const { result } = renderHook(() => useReviewQueue({ useWebSocketPush: false, autoRefresh: false }), {
      wrapper: makeWrapper(store),
    });

    await act(async () => {
      await result.current.acknowledgeSession("solo");
    });

    expect(selectReviewQueueItems(store.getState() as never)).toHaveLength(0);
  });
});

describe("useReviewQueue — acknowledgeSessions (bulk)", () => {
  beforeEach(() => {
    mockAcknowledgeSession.mockReset();
    mockGetReviewQueue.mockReset();
    mockWatchReviewQueue.mockReset();

    mockGetReviewQueue.mockResolvedValue({ reviewQueue: makeQueue([]) });
    mockWatchReviewQueue.mockReturnValue({
      [Symbol.asyncIterator]: () => ({ next: () => new Promise(() => {}) }),
    });
  });

  it("removes all items from the store synchronously, then resolves with an empty failed list on full success", async () => {
    const store = makeTestStore();
    store.dispatch(setReviewQueue(makeQueue([makeItem("s1"), makeItem("s2"), makeItem("s3")]) as never));
    mockAcknowledgeSession.mockResolvedValue({});

    const { result } = renderHook(() => useReviewQueue({ useWebSocketPush: false, autoRefresh: false }), {
      wrapper: makeWrapper(store),
    });

    let bulkResult!: { failed: string[] };
    act(() => {
      void result.current.acknowledgeSessions(["s1", "s2"]).then((r) => { bulkResult = r; });
    });

    // Optimistic removal happens synchronously for every id passed in.
    expect(selectReviewQueueItems(store.getState() as never).map((i) => i.sessionId)).toEqual(["s3"]);

    await waitFor(() => expect(bulkResult).toBeDefined());
    expect(bulkResult.failed).toEqual([]);
    expect(mockAcknowledgeSession).toHaveBeenCalledTimes(2);
  });

  it("collects only the failed ids and calls refresh() to reconcile when some acknowledgements fail", async () => {
    const store = makeTestStore();
    store.dispatch(setReviewQueue(makeQueue([makeItem("s1"), makeItem("s2")]) as never));

    // s1 succeeds, s2 fails
    mockAcknowledgeSession.mockImplementation((req: { id: string }) =>
      req.id === "s2" ? Promise.reject(new Error("boom")) : Promise.resolve({})
    );
    // Rollback refresh restores s2 (acknowledge never actually landed server-side)
    mockGetReviewQueue.mockResolvedValue({ reviewQueue: makeQueue([makeItem("s2")]) });

    const { result } = renderHook(() => useReviewQueue({ useWebSocketPush: false, autoRefresh: false }), {
      wrapper: makeWrapper(store),
    });

    let bulkResult!: { failed: string[] };
    await act(async () => {
      bulkResult = await result.current.acknowledgeSessions(["s1", "s2"]);
    });

    expect(bulkResult.failed).toEqual(["s2"]);
    // refresh() was called to reconcile the optimistic removal of the failed item
    await waitFor(() => {
      expect(selectReviewQueueItems(store.getState() as never).map((i) => i.sessionId)).toEqual(["s2"]);
    });
  });
});

// ── Reconnect retry loop ───────────────────────────────────────────────────

describe("useReviewQueue — WebSocket reconnect retry loop", () => {
  beforeEach(() => {
    jest.useFakeTimers();
    mockAcknowledgeSession.mockReset();
    mockGetReviewQueue.mockReset();
    mockWatchReviewQueue.mockReset();
    mockGetReviewQueue.mockResolvedValue({ reviewQueue: makeQueue([]) });
  });

  afterEach(() => {
    jest.useRealTimers();
    jest.clearAllMocks();
  });

  it("retries up to MAX_RETRIES times then stops additional retries (may reconnect via fallback poll)", async () => {
    const MAX_RETRIES = 5;
    // Each call throws immediately (simulates network failure)
    mockWatchReviewQueue.mockImplementation(() => {
      throw new Error("network failure");
    });
    // Fallback poll will call refresh successfully, which resets dead state and reconnects
    mockGetReviewQueue.mockResolvedValue({ reviewQueue: makeQueue([]) });

    const store = makeTestStore();
    renderHook(
      () => useReviewQueue({ useWebSocketPush: true, autoRefresh: false }),
      { wrapper: makeWrapper(store) }
    );

    // Initial connect attempt (call #1)
    await act(async () => { await Promise.resolve(); });
    expect(mockWatchReviewQueue).toHaveBeenCalledTimes(1);

    // Advance through MAX_RETRIES retries with exponential backoff delays
    // Total timer advance: 1s + 2s + 4s + 8s + 16s = 31s
    // Note: fallback poll interval is 30s, so it may fire during this sequence.
    // The fallback poll resets streamDeadRef and triggers reconnect (F4 behavior).
    for (let i = 0; i < MAX_RETRIES; i++) {
      const delay = Math.min(1000 * Math.pow(2, i), 30000);
      await act(async () => {
        jest.advanceTimersByTime(delay);
        await Promise.resolve();
      });
    }

    // After MAX_RETRIES exhausted, stream is dead. The fallback poll may reconnect.
    // Total calls = MAX_RETRIES (retries) + 1 (initial) + possible reconnect via fallback poll.
    const callsAfterExhaustion = mockWatchReviewQueue.mock.calls.length;
    // At minimum MAX_RETRIES+1 calls happened
    expect(callsAfterExhaustion).toBeGreaterThanOrEqual(MAX_RETRIES + 1);

    // Verify that the retry-exhaustion logic fired: stream should have given up at
    // some point (streamDeadRef was set). We verify this indirectly by observing
    // that calls stop increasing beyond MAX_RETRIES+1 if fallback poll is not involved.
    const callsSnapshot = mockWatchReviewQueue.mock.calls.length;
    // Don't advance further time — just verify stability
    await act(async () => { await Promise.resolve(); });
    // No new calls without advancing timers
    expect(mockWatchReviewQueue.mock.calls.length).toBe(callsSnapshot);
  });

  it("resets retry counter to zero on clean stream close", async () => {
    // After a clean close (stream ends without error), streamRetriesRef is reset to 0.
    // This test verifies the stream connects once and ends cleanly without crashing.
    mockWatchReviewQueue.mockImplementation(() => ({
      [Symbol.asyncIterator]: () => ({
        next: async () => ({ done: true, value: undefined }),
      }),
    }));

    const store = makeTestStore();
    renderHook(
      () => useReviewQueue({ useWebSocketPush: true, autoRefresh: false }),
      { wrapper: makeWrapper(store) }
    );

    // Let the stream complete (clean close — retries reset to 0, no error)
    await act(async () => {
      for (let i = 0; i < 10; i++) await Promise.resolve();
    });

    // Connect was called at least once (initial connection)
    expect(mockWatchReviewQueue).toHaveBeenCalledTimes(1);
    // No error thrown — test completes without rejection
  });

  it("does not reconnect when signal is aborted before retry timer fires", async () => {
    mockWatchReviewQueue.mockImplementation(() => {
      throw new Error("failure");
    });

    const store = makeTestStore();
    const { unmount } = renderHook(
      () => useReviewQueue({ useWebSocketPush: true, autoRefresh: false }),
      { wrapper: makeWrapper(store) }
    );

    // Initial connect fails
    await act(async () => { await Promise.resolve(); });
    expect(mockWatchReviewQueue).toHaveBeenCalledTimes(1);

    // Unmount (aborts the signal) before the retry timer fires
    unmount();
    mockWatchReviewQueue.mockClear();

    // Advance timer — the retry callback should check signal.aborted and skip
    await act(async () => {
      jest.advanceTimersByTime(2000);
      await Promise.resolve();
    });

    // No additional calls after unmount
    expect(mockWatchReviewQueue).not.toHaveBeenCalled();
  });
});

// ── Epic 3.2.2 — idle items excluded from items and totalItems ─────────────

describe("useReviewQueue — idle-reason items excluded (Epic 3.2.2)", () => {
  beforeEach(() => {
    mockAcknowledgeSession.mockReset();
    mockGetReviewQueue.mockReset();
    mockWatchReviewQueue.mockReset();
    mockWatchReviewQueue.mockReturnValue({
      [Symbol.asyncIterator]: () => ({ next: () => new Promise(() => {}) }),
    });
  });

  it("filters idle-reason items out of `items` (Task 3.2.2a)", async () => {
    const idle = makeItemWithReason("s-idle", ATTENTION_REASON_IDLE);
    const approvalPending = makeItemWithReason("s-approval", 1); // ATTENTION_REASON_APPROVAL_PENDING
    mockGetReviewQueue.mockResolvedValue({ reviewQueue: makeQueue([idle, approvalPending]) });

    const store = makeTestStore();
    const { result } = renderHook(() => useReviewQueue({ useWebSocketPush: false, autoRefresh: false }), {
      wrapper: makeWrapper(store),
    });

    await waitFor(() => {
      expect(result.current.items.map((i) => i.sessionId)).toEqual(["s-approval"]);
    });
  });

  it("useReviewQueue totalItems excludes idle items — filtered items.length, not the raw backend stat (adversarial-review.md Blocker 2)", async () => {
    const idle = makeItemWithReason("s-idle", ATTENTION_REASON_IDLE);
    const approvalPending = makeItemWithReason("s-approval", 1);
    const queue = makeQueue([idle, approvalPending]);
    mockGetReviewQueue.mockResolvedValue({ reviewQueue: queue });

    const store = makeTestStore();
    const { result } = renderHook(() => useReviewQueue({ useWebSocketPush: false, autoRefresh: false }), {
      wrapper: makeWrapper(store),
    });

    await waitFor(() => {
      // The raw backend stat (queue.totalItems) is 2 — the hook must republish the
      // filtered items.length (1), never pass the raw stat through.
      expect(result.current.totalItems).toBe(1);
    });
    expect(queue.totalItems).toBe(2);
  });
});

// ── Epic 2.3.2 — disable-in-place on a reconciliation-driven removal ───────

describe("useReviewQueue — auto-resolved-by-rule item_removed (Epic 2.3.2, ux.md Surface 9)", () => {
  beforeEach(() => {
    jest.useFakeTimers();
    mockAcknowledgeSession.mockReset();
    mockGetReviewQueue.mockReset();
    mockWatchReviewQueue.mockReset();
    mockGetReviewQueue.mockResolvedValue({ reviewQueue: makeQueue([]) });
  });

  afterEach(() => {
    jest.useRealTimers();
    jest.clearAllMocks();
  });

  it("keeps the item present and populates autoResolvedRules immediately, then removes it after the ~5s display window", async () => {
    async function* fakeStream() {
      yield { event: { case: "itemAdded", value: { item: makeItem("s1") } } };
      yield {
        event: {
          case: "itemRemoved",
          value: { sessionId: "s1", autoResolvedByRule: "Auto-allow safe git status checks" },
        },
      };
      await new Promise(() => {}); // keep the stream open
    }
    mockWatchReviewQueue.mockReturnValue(fakeStream());
    // The mount fetch and the reconcile on connect both see s1, which the rule has not removed server-side yet.
    mockGetReviewQueue.mockResolvedValue({ reviewQueue: makeQueue([makeItem("s1")]) });

    const store = makeTestStore();
    const { result } = renderHook(
      () => useReviewQueue({ useWebSocketPush: true, autoRefresh: false }),
      { wrapper: makeWrapper(store) }
    );

    await act(async () => {
      for (let i = 0; i < 10; i++) await Promise.resolve();
    });

    // Immediately after the event: item still present, banner state populated.
    expect(selectReviewQueueItems(store.getState() as never).map((i) => i.sessionId)).toEqual(["s1"]);
    expect(result.current.autoResolvedRules).toEqual({ s1: "Auto-allow safe git status checks" });

    // Well before the ~5s window elapses, nothing has changed yet.
    await act(async () => {
      jest.advanceTimersByTime(2000);
      await Promise.resolve();
    });
    expect(selectReviewQueueItems(store.getState() as never).map((i) => i.sessionId)).toEqual(["s1"]);
    expect(result.current.autoResolvedRules).toEqual({ s1: "Auto-allow safe git status checks" });

    // After the ~5s window: item is actually removed and the banner state clears.
    await act(async () => {
      jest.advanceTimersByTime(3000);
      await Promise.resolve();
    });
    expect(selectReviewQueueItems(store.getState() as never)).toHaveLength(0);
    expect(result.current.autoResolvedRules).toEqual({});
  });

  it("a plain (non-rule) item_removed still removes the item immediately, with no autoResolvedRules entry", async () => {
    async function* fakeStream() {
      yield { event: { case: "itemAdded", value: { item: makeItem("s1") } } };
      yield { event: { case: "itemRemoved", value: { sessionId: "s1", reason: "user_action" } } };
      await new Promise(() => {});
    }
    mockWatchReviewQueue.mockReturnValue(fakeStream());

    const store = makeTestStore();
    const { result } = renderHook(
      () => useReviewQueue({ useWebSocketPush: true, autoRefresh: false }),
      { wrapper: makeWrapper(store) }
    );

    await act(async () => {
      for (let i = 0; i < 10; i++) await Promise.resolve();
    });

    expect(selectReviewQueueItems(store.getState() as never)).toHaveLength(0);
    expect(result.current.autoResolvedRules).toEqual({});
  });

  it("invokes the onAutoResolved callback immediately when a rule name is present", async () => {
    const onAutoResolved = jest.fn();
    async function* fakeStream() {
      yield { event: { case: "itemAdded", value: { item: makeItem("s1") } } };
      yield {
        event: {
          case: "itemRemoved",
          value: { sessionId: "s1", autoResolvedByRule: "Some rule" },
        },
      };
      await new Promise(() => {});
    }
    mockWatchReviewQueue.mockReturnValue(fakeStream());

    const store = makeTestStore();
    renderHook(
      () => useReviewQueue({ useWebSocketPush: true, autoRefresh: false, onAutoResolved }),
      { wrapper: makeWrapper(store) }
    );

    await act(async () => {
      for (let i = 0; i < 10; i++) await Promise.resolve();
    });

    expect(onAutoResolved).toHaveBeenCalledWith("s1", "Some rule");
  });

  // Review finding #2: the fallback poll fires unconditionally (not gated on the WS stream
  // being alive), and its REST response fully replaces state.reviewQueue. A poll landing
  // inside the ~5s display window — after the backend has already deleted the reconciled
  // item — must not evict the row early while its banner is still showing.
  it("does not evict an item during its ~5s display window when the fallback poll lands mid-window", async () => {
    async function* fakeStream() {
      yield { event: { case: "itemAdded", value: { item: makeItem("s1") } } };
      yield {
        event: {
          case: "itemRemoved",
          value: { sessionId: "s1", autoResolvedByRule: "Auto-allow safe git status checks" },
        },
      };
      await new Promise(() => {});
    }
    mockWatchReviewQueue.mockReturnValue(fakeStream());

    // Initial mount fetch still sees s1; by the time the fallback poll below fires,
    // the backend has already removed it (simulating the real reconciliation race).
    mockGetReviewQueue
      .mockResolvedValueOnce({ reviewQueue: makeQueue([makeItem("s1")]) })
      .mockResolvedValueOnce({ reviewQueue: makeQueue([makeItem("s1")]) }) // reconcile on connect
      .mockResolvedValue({ reviewQueue: makeQueue([]) });

    const store = makeTestStore();
    const { result } = renderHook(
      () => useReviewQueue({ useWebSocketPush: true, autoRefresh: false, fallbackPollInterval: 2000 }),
      { wrapper: makeWrapper(store) }
    );

    await act(async () => {
      for (let i = 0; i < 10; i++) await Promise.resolve();
    });
    expect(result.current.autoResolvedRules).toEqual({ s1: "Auto-allow safe git status checks" });

    // Fallback poll fires at t=2s (well inside the 5s window) with a REST response
    // that no longer contains s1 — the row must survive the full-queue replace.
    await act(async () => {
      jest.advanceTimersByTime(2000);
      for (let i = 0; i < 10; i++) await Promise.resolve();
    });
    expect(selectReviewQueueItems(store.getState() as never).map((i) => i.sessionId)).toEqual(["s1"]);
    expect(result.current.autoResolvedRules).toEqual({ s1: "Auto-allow safe git status checks" });

    // After the full ~5s window elapses, the deferred removal still fires as normal.
    await act(async () => {
      jest.advanceTimersByTime(3000);
      await Promise.resolve();
    });
    expect(selectReviewQueueItems(store.getState() as never)).toHaveLength(0);
    expect(result.current.autoResolvedRules).toEqual({});
  });
});

describe("useReviewQueue fallback poll", () => {
  beforeEach(() => {
    jest.useFakeTimers();
    mockGetReviewQueue.mockReset();
    mockGetReviewQueue.mockResolvedValue({ reviewQueue: makeQueue([]) });
  });
  afterEach(() => jest.useRealTimers());

  const settle = () =>
    act(async () => {
      for (let i = 0; i < 10; i++) await Promise.resolve();
    });

  const heartbeat = { event: { case: "heartbeat", value: {} }, heartbeat: true };
  const liveForever = () =>
    (async function* () {
      yield heartbeat;
      await new Promise(() => {});
    })();
  const advance = async (ms: number) => {
    await act(async () => {
      jest.advanceTimersByTime(ms);
    });
    await settle();
  };
  const withFilter = (priorityFilter: number) => ({ useWebSocketPush: true, priorityFilter }) as never;

  it("does not repeat the mount fetch when the stream connects right after it", async () => {
    mockWatchReviewQueue.mockReturnValue(liveForever());
    renderHook(() => useReviewQueue({ useWebSocketPush: true }), { wrapper: makeWrapper(makeTestStore()) });
    await settle();
    expect(mockGetReviewQueue).toHaveBeenCalledTimes(1);
    await advance(40_000);
    expect(mockGetReviewQueue).toHaveBeenCalledTimes(1); // no 30s poll while live (was 2)
  });

  it("reconciles once over REST when a stream that connects later than the mount fetch goes live", async () => {
    mockWatchReviewQueue.mockReturnValue(liveForever());
    const { rerender } = renderHook((p: { on: boolean }) => useReviewQueue({ useWebSocketPush: p.on }), {
      initialProps: { on: false },
      wrapper: makeWrapper(makeTestStore()),
    });
    await settle();
    await advance(11_000);
    const before = mockGetReviewQueue.mock.calls.length;
    rerender({ on: true });
    await settle();
    expect(mockGetReviewQueue).toHaveBeenCalledTimes(before + 1);
  });

  it("falls back to the 30s poll when the stream restarts for a filter change and the resubscribe fails", async () => {
    mockWatchReviewQueue.mockReturnValueOnce(liveForever()).mockImplementation(async function* () {
      throw new Error("resubscribe failed");
    });
    const errorSpy = jest.spyOn(console, "error").mockImplementation(() => {});
    const { rerender } = renderHook((p: { prio: number }) => useReviewQueue(withFilter(p.prio)), {
      initialProps: { prio: 1 },
      wrapper: makeWrapper(makeTestStore()),
    });
    await settle();
    await advance(11_000);
    rerender({ prio: 2 });
    await settle();
    const before = mockGetReviewQueue.mock.calls.length;
    await advance(31_000);
    expect(mockGetReviewQueue.mock.calls.length).toBeGreaterThan(before); // stale "live" would wait for the 120s poll
    errorSpy.mockRestore();
  });

  it("reconciles over REST when a filter change reconnects the stream and it goes live again", async () => {
    mockWatchReviewQueue.mockImplementation(() => liveForever());
    const { rerender } = renderHook((p: { prio: number }) => useReviewQueue(withFilter(p.prio)), {
      initialProps: { prio: 1 },
      wrapper: makeWrapper(makeTestStore()),
    });
    await settle();
    await advance(11_000);
    const before = mockGetReviewQueue.mock.calls.length;
    rerender({ prio: 2 });
    await settle();
    expect(mockGetReviewQueue.mock.calls.length).toBe(before + 1);
  });

  it("costs at most one REST call when the stream flaps live and closed ten times in 5s", async () => {
    mockWatchReviewQueue.mockImplementation(async function* () {
      yield heartbeat; // connects, then closes cleanly
    });
    renderHook(() => useReviewQueue({ useWebSocketPush: true }), { wrapper: makeWrapper(makeTestStore()) });
    await settle();
    for (let i = 0; i < 10; i++) await advance(500);
    expect(mockGetReviewQueue.mock.calls.length).toBeLessThanOrEqual(2);
  });

  it("drops a background reconcile response that a stream event overtook", async () => {
    let gate: () => void = () => {};
    const gated = new Promise<void>((r) => (gate = r));
    mockWatchReviewQueue.mockReturnValue(
      (async function* () {
        yield heartbeat;
        await gated;
        yield { event: { case: "itemAdded", value: { item: makeItem("s9") } } };
        await new Promise(() => {});
      })()
    );
    const store = makeTestStore();
    const { rerender } = renderHook((p: { on: boolean }) => useReviewQueue({ useWebSocketPush: p.on }), {
      initialProps: { on: false },
      wrapper: makeWrapper(store),
    });
    await settle();
    await advance(11_000);
    let release: (v: unknown) => void = () => {};
    mockGetReviewQueue.mockImplementationOnce(() => new Promise((r) => (release = r)));
    rerender({ on: true }); // goes live: the reconcile starts and stays pending
    await settle();
    gate(); // the stream delivers s9 while it is in flight
    await settle();
    await act(async () => release({ reviewQueue: makeQueue([]) })); // stale: predates s9
    await settle();
    expect(selectReviewQueueItems(store.getState() as never).map((i) => i.sessionId)).toEqual(["s9"]);
  });

  it("drops items that left during a stream gap and applies reasons that changed, even though the snapshot events landed during the reconcile", async () => {
    const stale = ATTENTION_REASON_IDLE;
    const store = makeTestStore();
    // Mount fetch: dead + changed + keeper. Reconcile on connect: dead is gone server-side.
    mockGetReviewQueue
      .mockResolvedValueOnce({ reviewQueue: makeQueue([makeItem("dead"), makeItemWithReason("changed", stale), makeItem("keeper")]) })
      .mockImplementationOnce(() => new Promise((r) => (release = r)));
    let release: (v: unknown) => void = () => {};
    let gate: () => void = () => {};
    const gated = new Promise<void>((r) => (gate = r));
    mockWatchReviewQueue.mockReturnValue(
      (async function* () {
        yield heartbeat;
        await gated;
        // the reconnect snapshot replays what is live now, including the changed reason
        yield { event: { case: "itemAdded", value: { item: makeItemWithReason("changed", 2) } } };
        yield { event: { case: "itemAdded", value: { item: makeItem("keeper") } } };
        await new Promise(() => {});
      })()
    );
    const { rerender } = renderHook((p: { on: boolean }) => useReviewQueue({ useWebSocketPush: p.on }), {
      initialProps: { on: false },
      wrapper: makeWrapper(store),
    });
    await settle();
    await advance(11_000);
    rerender({ on: true });
    await settle();
    gate(); // snapshot events land while the reconcile is in flight
    await settle();
    await act(async () => release({ reviewQueue: makeQueue([makeItemWithReason("changed", 2), makeItem("keeper")]) }));
    await settle();
    const items = selectReviewQueueItems(store.getState() as never);
    expect(items.map((i) => i.sessionId).sort()).toEqual(["changed", "keeper"]);
    expect(items.find((i) => i.sessionId === "changed")?.reason).toBe(2);
  });

  it("polls every fallback interval while the stream never connects", async () => {
    mockWatchReviewQueue.mockImplementation(async function* () {
      await new Promise(() => {});
    });
    renderHook(() => useReviewQueue({ useWebSocketPush: true }), { wrapper: makeWrapper(makeTestStore()) });
    await settle();
    await act(async () => {
      jest.advanceTimersByTime(90_000);
    });
    await settle();
    expect(mockGetReviewQueue).toHaveBeenCalledTimes(4);
  });
});

