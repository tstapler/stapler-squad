import { resolveJulesDispatchGate, suggestBranchName, type JulesConfigForGate } from "./julesDispatchGate";
import type { LinkedSession } from "@/lib/hooks/useBacklogService";

const ITEM = { id: "bl_01M9Q70QNMS0PF1J2A57Q9GFZK", status: "ready", planApproved: false, skipPlanning: true };

function makeConfig(overrides: Partial<JulesConfigForGate> = {}): JulesConfigForGate {
  return { enabled: true, hasApiKey: true, ...overrides };
}

function makeSession(overrides: Partial<LinkedSession> = {}): LinkedSession {
  return {
    entityId: "entity-1",
    sessionId: "session-1",
    role: "work",
    endedAt: "2026-08-01T00:00:00Z",
    estimatedCostUsd: 0,
    ...overrides,
  };
}

describe("resolveJulesDispatchGate", () => {
  it("resolveJulesDispatchGate_should_ReturnHidden_When_JulesConfigIsNull", () => {
    expect(resolveJulesDispatchGate(null, [], ITEM)).toEqual({ hidden: true, disabled: true, reason: null, branch: "" });
  });

  it("resolveJulesDispatchGate_should_ReturnHidden_When_EnabledFalse", () => {
    expect(resolveJulesDispatchGate(makeConfig({ enabled: false }), [], ITEM)).toEqual({
      hidden: true,
      disabled: true,
      reason: null,
      branch: "",
    });
  });

  it("resolveJulesDispatchGate_should_DisableWithAddKeyReason_When_HasApiKeyFalse", () => {
    const gate = resolveJulesDispatchGate(makeConfig({ hasApiKey: false }), [], ITEM);
    expect(gate).toEqual({
      hidden: false,
      disabled: true,
      reason: "Add a Jules API key in Settings to enable cloud sessions.",
      branch: "",
    });
  });

  it("resolveJulesDispatchGate_should_DisableWithAlreadyRunningReason_When_OpenJulesSessionPresent", () => {
    const sessions = [makeSession({ role: "jules_work", endedAt: undefined, worktreeBranch: "backlog/item-1" })];
    const gate = resolveJulesDispatchGate(makeConfig(), sessions, ITEM);
    expect(gate).toEqual({
      hidden: false,
      disabled: true,
      reason: "A Jules session is already running for this item.",
      branch: "backlog/item-1",
    });
  });

  it("resolveJulesDispatchGate_should_NotCountEndedJulesSession_When_CheckingOpenSession", () => {
    const sessions = [
      makeSession({ role: "jules_work", endedAt: "2026-08-01T00:00:00Z", worktreeBranch: "backlog/item-1" }),
    ];
    const gate = resolveJulesDispatchGate(makeConfig(), sessions, ITEM);
    expect(gate?.disabled).toBe(false);
  });

  it("resolveJulesDispatchGate_should_EnableWithSuggestedBranch_When_ZeroSessionsCarryWorktreeBranch", () => {
    for (const sessions of [[], [makeSession({ role: "work", worktreeBranch: undefined })]]) {
      expect(resolveJulesDispatchGate(makeConfig(), sessions, ITEM)).toEqual({
        hidden: false,
        disabled: false,
        reason: null,
        branch: "jules/01M9Q70QNMS0",
        needsBranchCreation: true,
      });
    }
  });

  it("resolveJulesDispatchGate_should_Enable_When_ConfiguredWithOpenBranchAndNoOpenSession", () => {
    const sessions = [makeSession({ role: "work", worktreeBranch: "backlog/item-1" })];
    const gate = resolveJulesDispatchGate(makeConfig(), sessions, ITEM);
    expect(gate).toEqual({ hidden: false, disabled: false, reason: null, branch: "backlog/item-1" });
  });

  it("resolveJulesDispatchGate_should_PickNewestNonEmptyBranch_When_MultipleSessionsCarryOne", () => {
    const sessions = [
      makeSession({ entityId: "e1", worktreeBranch: "backlog/older" }),
      makeSession({ entityId: "e2", worktreeBranch: undefined }),
      makeSession({ entityId: "e3", worktreeBranch: "backlog/newest" }),
    ];
    const gate = resolveJulesDispatchGate(makeConfig(), sessions, ITEM);
    expect(gate?.branch).toBe("backlog/newest");
  });

  it("resolveJulesDispatchGate_should_ShowOnlyNoKeyReason_When_BothNoKeyAndNoBranchApply", () => {
    // Precedence: the key check runs before the branch check, so a config
    // with neither a key nor a known branch must surface only the key
    // reason — never both, and never the branch reason instead.
    const gate = resolveJulesDispatchGate(makeConfig({ hasApiKey: false }), [], ITEM);
    expect(gate?.reason).toBe("Add a Jules API key in Settings to enable cloud sessions.");
  });

  it("resolveJulesDispatchGate_should_ShowOnlyOpenSessionReason_When_BothOpenSessionAndNoBranchApply", () => {
    // Precedence: an open Jules session wins over the no-branch check.
    // Neither session here carries a worktreeBranch, so "no branch" would
    // also match if the open-session check ran second instead of first.
    const sessions = [makeSession({ role: "jules_work", endedAt: undefined, worktreeBranch: undefined })];
    const gate = resolveJulesDispatchGate(makeConfig(), sessions, ITEM);
    expect(gate?.reason).toBe("A Jules session is already running for this item.");
  });

  it("resolveJulesDispatchGate_should_KeepEnabledWithBlockedReason_When_ServerWouldRefuseTheItem", () => {
    const blocked = [{ status: "idea" }, { status: "review" }, { status: "ready", skipPlanning: false }];
    for (const overrides of blocked) {
      const gate = resolveJulesDispatchGate(makeConfig(), [], { ...ITEM, ...overrides });
      expect(gate?.disabled).toBe(false);
      expect(gate?.blockedReason).toBeTruthy();
    }
    for (const overrides of [{ status: "in_progress", skipPlanning: false }, { planApproved: true }]) {
      expect(resolveJulesDispatchGate(makeConfig(), [], { ...ITEM, ...overrides })?.blockedReason).toBeUndefined();
    }
  });

  it("resolveJulesDispatchGate_should_Block_When_EpicOrLocalSessionRunning", () => {
    const epic = resolveJulesDispatchGate(makeConfig(), [], { ...ITEM, itemType: "epic" });
    expect(epic?.blockedReason).toMatch(/epic/);
    const open = [makeSession({ endedAt: undefined })];
    const running = resolveJulesDispatchGate(makeConfig(), open, { ...ITEM, status: "in_progress" });
    expect(running?.blockedReason).toMatch(/still running/);
    expect(resolveJulesDispatchGate(makeConfig(), open, ITEM)?.blockedReason).toBeUndefined();
  });

  it("suggestBranchName_should_MatchTheGoSlug_When_IdIsAUuid", () => {
    expect(suggestBranchName("51f5bda2-b7d3-4649-9f0d-fd78592b7f66")).toBe("jules/51f5bda2-b7d");
  });
});
