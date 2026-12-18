import { Code, ConnectError } from "@connectrpc/connect";
import { PrewarmSkippedError } from "./StreamWarmer";

const streamTerminal = jest.fn();
jest.mock("@connectrpc/connect", () => ({
  ...jest.requireActual("@connectrpc/connect"),
  createClient: () => ({ streamTerminal }),
}));
jest.mock("@/lib/transport/websocket-transport", () => ({ createWebsocketBasedTransport: () => ({}) }));
jest.mock("@/lib/config", () => ({ createAuthInterceptor: () => (next: unknown) => next, getApiBaseUrl: () => "http://x" }));

import { openPrewarmStream } from "./openPrewarmStream";

const SIZE = { cols: 120, rows: 40 };
const run = () => openPrewarmStream("s1", SIZE, new AbortController().signal);

describe("openPrewarmStream", () => {
  it("prewarm_should_Resolve_When_TheServerEndsTheStreamCleanly", async () => {
    streamTerminal.mockReturnValue((async function* () { /* no frames */ })());
    await expect(run()).resolves.toBeUndefined();
  });

  it("prewarm_should_RejectAsSkipped_When_TheServerEndsWithFailedPrecondition", async () => {
    streamTerminal.mockReturnValue((async function* () { throw new ConnectError("prewarm skipped", Code.FailedPrecondition); })());
    await expect(run()).rejects.toBeInstanceOf(PrewarmSkippedError);
  });

  it("prewarm_should_RejectAsFailed_When_TheStreamErrorsOtherwise", async () => {
    streamTerminal.mockReturnValue((async function* () { throw new ConnectError("boom", Code.Internal); })());
    await expect(run()).rejects.toMatchObject({ code: Code.Internal });
  });
});
