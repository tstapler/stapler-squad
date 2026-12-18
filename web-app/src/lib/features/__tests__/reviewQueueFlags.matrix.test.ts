import type { FeatureFlag } from "@/gen/session/v1/session_pb";
import {
  REVIEW_QUEUE_DENSE_LAYOUT_FLAG as DENSE,
  REVIEW_QUEUE_PREFETCH_FLAG as PREFETCH,
  REVIEW_QUEUE_SNAPSHOT_FIRST_FLAG as SNAP,
} from "../flagStore";
import { REVIEW_QUEUE_FLAGS_OFF, resolveReviewQueueFlags } from "../reviewQueueFlags";

const flags = (on: string[]) =>
  on.map((name) => ({ name, enabled: true, description: "", statusDetail: "", scopes: [] })) as unknown as FeatureFlag[];

const NAMES = [DENSE, PREFETCH, SNAP];
const COMBINATIONS = Array.from({ length: 8 }, (_, bits) => NAMES.filter((_, i) => bits & (1 << i)));

describe("review-queue flag matrix (pre-mortem P1 #2)", () => {
  it("covers all 8 combinations", () => {
    expect(new Set(COMBINATIONS.map((c) => c.join("+"))).size).toBe(8);
  });

  describe.each(COMBINATIONS.map((on) => [on.join("+") || "all-off", on] as const))("%s", (_label, on) => {
    const resolved = resolveReviewQueueFlags(flags(on));

    it("keeps prefetch at zero whenever snapshot-first is off", () => {
      if (!on.includes(SNAP)) expect(resolved.prefetchCap).toBe(0);
    });

    it("reads each flag independently of the other two", () => {
      expect(resolved.density).toBe(on.includes(DENSE) ? "dense" : "legacy");
      expect(resolved.snapshotFirst).toBe(on.includes(SNAP));
      expect(resolved.prefetchCap > 0).toBe(on.includes(SNAP) && on.includes(PREFETCH));
    });

    it("caps prefetch at one without the terminal pool and two with it", () => {
      if (!(on.includes(SNAP) && on.includes(PREFETCH))) return;
      expect(resolved.prefetchCap).toBe(1);
      expect(resolveReviewQueueFlags(flags([...on, "terminal_ws_pool"])).prefetchCap).toBe(2);
    });
  });

  it("resolves the all-off state to exactly the legacy value, also when flags are unavailable", () => {
    expect(resolveReviewQueueFlags(flags([]))).toEqual(REVIEW_QUEUE_FLAGS_OFF);
    expect(resolveReviewQueueFlags(null)).toEqual(REVIEW_QUEUE_FLAGS_OFF);
  });

  // Needs Epic 3's TerminalPool prewarm and snapshot paths (worktree rq-lat); added with that merge.
  it.todo("sends no input bytes to a prewarmed or placeholder Terminal until live attach, in every combination");
});
