// Cross-tab hint over BroadcastChannel: "auth changed, refetch status". It carries no state; a tab that
// misses it (or has no BroadcastChannel) catches up on the next focus refresh.

const CHANNEL_NAME = "ssq-auth";
const SIGNED_OUT = "signed-out";

export interface AuthChannel {
  /** Tells the other tabs to refetch status. */
  notifySignedOut(): void;
  close(): void;
}

const NOOP_CHANNEL: AuthChannel = { notifySignedOut: () => undefined, close: () => undefined };

/** Opens the channel and calls `onHint` when another tab signs out. Returns a no-op where BroadcastChannel is missing. */
export function openAuthChannel(onHint: () => void): AuthChannel {
  if (typeof BroadcastChannel === "undefined") return NOOP_CHANNEL;
  const channel = new BroadcastChannel(CHANNEL_NAME);
  channel.addEventListener("message", (event: MessageEvent) => {
    if (event.data === SIGNED_OUT) onHint();
  });
  return {
    notifySignedOut: () => channel.postMessage(SIGNED_OUT),
    close: () => channel.close(),
  };
}
