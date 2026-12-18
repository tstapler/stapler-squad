import { AttentionReason, Priority } from "@/gen/session/v1/types_pb";
import type { ReviewItem } from "@/gen/session/v1/types_pb";
import type { Timestamp } from "@bufbuild/protobuf/wkt";

export const NOW_MS = 1_800_000_000_000;

/** A `detectedAt` Timestamp stub `secondsAgo` before NOW_MS. */
export function detectedAgo(secondsAgo: number): Timestamp {
  return { seconds: BigInt(Math.floor(NOW_MS / 1000) - secondsAgo), nanos: 0 } as unknown as Timestamp;
}

export function makeReviewItem(overrides: Partial<ReviewItem> = {}): ReviewItem {
  return {
    sessionId: "sess-1",
    sessionName: "Session one",
    reason: AttentionReason.IDLE,
    priority: Priority.MEDIUM,
    context: "",
    askSnippet: "",
    metadata: {},
    tags: [],
    detectedAt: detectedAgo(420),
    ...overrides,
  } as unknown as ReviewItem;
}

export function makeApprovalItem(sessionId: string, metadata: Record<string, string> = {}, overrides: Partial<ReviewItem> = {}): ReviewItem {
  return makeReviewItem({
    sessionId,
    sessionName: `Session ${sessionId}`,
    reason: AttentionReason.APPROVAL_PENDING,
    priority: Priority.HIGH,
    metadata: { pending_approval_id: `appr-${sessionId}`, tool_input_command: "rm -rf build/", ...metadata },
    ...overrides,
  });
}
