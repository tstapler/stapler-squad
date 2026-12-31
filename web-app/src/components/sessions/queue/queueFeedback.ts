import { Code, ConnectError } from "@connectrpc/connect";
/** Copy and gating for queue writes (R3: stale after 60 s, writes off past a hook approval's 4 minute timeout). */
export const STALE_AFTER_SECONDS = 60;
export const WRITES_OFF_AFTER_SECONDS = 240;

export const COPY = {
  needsConnection: "Needs connection",
  needsFreshData: "Needs fresh data",
  resolvedElsewhere: "Resolved elsewhere",
  alreadyHandled: "Already handled",
  couldNotSend: "Could not send. Try again.",
  cannotUndo: "Can't undo: already resolved",
} as const;

export interface WriteGate {
  blocked: boolean;
  /** Plain reason shown beside the disabled actions; undefined while writes are allowed. */
  reason?: string;
}

interface GateInputs {
  online: boolean;
  /** Seconds since the last good fetch while a refresh is failing; null when the data is fresh. */
  staleSeconds: number | null;
}

/** Approve and Deny stay off while offline or once the data is too old to trust; Skip and navigation are not gated. */
export function selectWriteGate({ online, staleSeconds }: GateInputs): WriteGate {
  if (!online) return { blocked: true, reason: COPY.needsConnection };
  if (staleSeconds !== null && staleSeconds >= WRITES_OFF_AFTER_SECONDS) return { blocked: true, reason: COPY.needsFreshData };
  return { blocked: false };
}

/** An RPC error that means somebody else already decided the item; shown calmly, not as a failure. */
export function isAlreadyHandled(err: unknown): boolean {
  // By code, not message text: a proxy "not found" or a DNS "could not be resolved" must stay a failure.
  const e = ConnectError.from(err);
  // The CI-failing block is also FailedPrecondition, but nobody else decided: it must surface as a failure.
  if (e.code === Code.FailedPrecondition) return !e.rawMessage.startsWith("Approval blocked");
  return e.code === Code.NotFound || e.code === Code.AlreadyExists;
}

const RESOLVED_HERE_TTL_MS = 30_000;
const resolvedHere = new Map<string, number>();

/** The detail pane acted on this item, so the list behind it must not announce it as "Resolved elsewhere". */
export function markResolvedHere(sessionId: string): void {
  resolvedHere.set(sessionId, Date.now());
}

export function unmarkResolvedHere(sessionId: string): void {
  resolvedHere.delete(sessionId);
}

export function consumeResolvedHere(sessionId: string): boolean {
  const at = resolvedHere.get(sessionId);
  resolvedHere.delete(sessionId);
  return at !== undefined && Date.now() - at < RESOLVED_HERE_TTL_MS;
}
