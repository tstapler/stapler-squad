import { SessionStatus } from "@/gen/session/v1/types_pb";

/**
 * Only a session that is starting, restoring or live can have a terminal stream still coming up. Stopped,
 * crashed, hibernated and permanently failed sessions never will, so they get no "Connecting..." overlay.
 * An unresolved status (not in the list yet) is treated as not awaiting.
 */
export function isAwaitingTerminal(status: SessionStatus | undefined): boolean {
  return status === SessionStatus.CREATING || status === SessionStatus.RESTORING || status === SessionStatus.ACTIVE;
}
