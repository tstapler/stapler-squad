import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { create } from "@bufbuild/protobuf";
import { SessionService } from "@/gen/session/v1/session_pb";
import { CurrentPaneRequestSchema, TerminalDataSchema } from "@/gen/session/v1/events_pb";
import { createWebsocketBasedTransport } from "@/lib/transport/websocket-transport";
import { createAuthInterceptor, getApiBaseUrl } from "@/lib/config";
import { MessageQueue } from "./MessageQueue";
import { PrewarmSkippedError, type OpenWarmStream } from "./StreamWarmer";

let client: ReturnType<typeof createClient<typeof SessionService>> | null = null;

/** Opens one prewarm stream (`CurrentPaneRequest.prewarm`); the server sizes the hub and ends it without sending output. */
export const openPrewarmStream: OpenWarmStream = async (sessionId, size, signal) => {
  client ??= createClient(SessionService, createWebsocketBasedTransport({
    baseUrl: getApiBaseUrl(),
    useBinaryFormat: true,
    interceptors: [createAuthInterceptor()],
  }));
  const queue = new MessageQueue();
  queue.push(create(TerminalDataSchema, {
    sessionId,
    shellId: "",
    data: {
      case: "currentPaneRequest",
      value: create(CurrentPaneRequestSchema, { lines: 50, includeEscapes: true, targetCols: size.cols, targetRows: size.rows, prewarm: true }),
    },
  }));
  try {
    // A clean end means the server holds the size; it sends no output.
    for await (const _ of client.streamTerminal(queue, { signal })) void _;
  } catch (err) {
    // The server ends a prewarm it did not perform with FailedPrecondition; success is a clean end.
    if (ConnectError.from(err).code === Code.FailedPrecondition) throw new PrewarmSkippedError();
    throw err;
  } finally {
    queue.close();
  }
};
