import { configureStore } from "@reduxjs/toolkit";
// Relative on purpose: jest maps "@/lib/api/guidanceApi" to a mock.
import { guidanceApi } from "./guidanceApi";
import { connectApi } from "./connectApi";

const mockSubmitAskRpc = jest.fn();
const mockListRpc = jest.fn();
const rpc = jest.fn().mockResolvedValue({ applied: true, notAppliedReason: "" });
jest.mock("@connectrpc/connect", () => ({
  ...jest.requireActual("@connectrpc/connect"),
  createClient: () => ({ answerGuidanceRequest: rpc, submitAsk: mockSubmitAskRpc, listAllPendingGuidanceRequests: mockListRpc }),
}));
jest.mock("@/lib/api/transport", () => ({ getConnectTransport: () => ({}) }));

describe("answerGuidanceRequest", () => {
  it("sends freeForm to the server", async () => {
    const store = configureStore({
      reducer: { [connectApi.reducerPath]: connectApi.reducer },
      middleware: (d) => d().concat(connectApi.middleware),
    });
    await store.dispatch(guidanceApi.endpoints.answerGuidanceRequest.initiate({ id: "g1", answer: "typed", freeForm: true })).unwrap();
    expect(rpc).toHaveBeenCalledWith(expect.objectContaining({ id: "g1", answer: "typed", freeForm: true }));
  });
});

describe("submitAsk", () => {
  const newStore = () =>
    configureStore({
      reducer: { [connectApi.reducerPath]: connectApi.reducer },
      middleware: (d) => d().concat(connectApi.middleware),
    });
  const answers = [{ questionId: "ac1", choices: ["waive"], text: "", comment: "why" }];

  beforeEach(() => {
    mockSubmitAskRpc.mockReset();
    mockListRpc.mockReset().mockResolvedValue({ requests: [] });
  });

  it("sends the answers, maps the response and refetches the pending list", async () => {
    mockSubmitAskRpc.mockResolvedValue({
      applied: true,
      request: { id: "g1", status: "answered" },
      results: [{ questionId: "ac1", status: "refused", reason: "changed" }],
    });
    const store = newStore();
    await store.dispatch(guidanceApi.endpoints.listAllPendingGuidanceRequests.initiate()).unwrap();

    const out = await store.dispatch(guidanceApi.endpoints.submitAsk.initiate({ id: "g1", answers })).unwrap();

    expect(mockSubmitAskRpc).toHaveBeenCalledWith(expect.objectContaining({ id: "g1", answers: [expect.objectContaining(answers[0])] }));
    expect(out).toEqual({
      applied: true,
      request: { id: "g1", status: "answered" },
      results: [{ questionId: "ac1", status: "refused", reason: "changed" }],
    });
    await Promise.all(store.dispatch(connectApi.util.getRunningQueriesThunk()));
    expect(mockListRpc).toHaveBeenCalledTimes(2);
  });

  it("rejects with the server's message", async () => {
    mockSubmitAskRpc.mockRejectedValue(new Error("sign in to waive"));
    await expect(newStore().dispatch(guidanceApi.endpoints.submitAsk.initiate({ id: "g1", answers })).unwrap()).rejects.toEqual({
      status: -1,
      error: "sign in to waive",
    });
  });
});
