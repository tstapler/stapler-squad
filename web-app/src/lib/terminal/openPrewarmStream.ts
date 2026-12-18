import { createClient } from "@connectrpc/connect";
import { create } from "@bufbuild/protobuf";
import { SessionService } from "@/gen/session/v1/session_pb";
import { CurrentPaneRequestSchema, TerminalDataSchema } from "@/gen/session/v1/events_pb";
import { createWebsocketBasedTransport } from "@/lib/transport/websocket-transport";
import { createAuthInterceptor, getApiBaseUrl } from "@/lib/config";
import { MessageQueue } from "./MessageQueue";
import type { OpenWarmStream } from "./StreamWarmer";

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
    // The server sends no output for a prewarm, so iteration ends when the stream does.
    for await (const _ of client.streamTerminal(queue, { signal })) void _;
  } finally {
    queue.close();
  }
};
