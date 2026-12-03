import { targetKeyOf } from "./notificationTarget";

describe("targetKeyOf", () => {
  it("differs per approval, question and backlog item on one record", () => {
    const base = { id: "n0", timestamp: 1 };
    const keys = [
      targetKeyOf({ ...base, metadata: { approval_id: "a0" } }),
      targetKeyOf({ ...base, metadata: { approval_id: "a1" } }),
      targetKeyOf({ ...base, metadata: { guidance_request_id: "g0" } }),
      targetKeyOf({ ...base, metadata: { item_id: "i0" } }),
    ];
    expect(new Set(keys).size).toBe(keys.length);
  });

  it("ignores the timestamp, which a held row keeps while the live record moves on", () => {
    const held = { id: "n0", timestamp: 1 };
    const live = { id: "n0", timestamp: 2 };
    expect(targetKeyOf(held)).toBe(targetKeyOf(live));
  });

  it("is stable for the same target", () => {
    const n = { id: "n0", timestamp: 1, metadata: { approval_id: "a0" } };
    expect(targetKeyOf(n)).toBe(targetKeyOf({ ...n }));
  });
});
