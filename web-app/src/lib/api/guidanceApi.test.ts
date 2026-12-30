import { configureStore } from "@reduxjs/toolkit";
// Relative on purpose: jest maps "@/lib/api/guidanceApi" to a mock.
import { guidanceApi } from "./guidanceApi";
import { connectApi } from "./connectApi";

const rpc = jest.fn().mockResolvedValue({ applied: true, notAppliedReason: "" });
jest.mock("@connectrpc/connect", () => ({
  ...jest.requireActual("@connectrpc/connect"),
  createClient: () => ({ answerGuidanceRequest: rpc }),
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
