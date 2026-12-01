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

  it("separates later states of a record that names no target", () => {
    expect(targetKeyOf({ id: "n0", timestamp: 1 })).not.toBe(targetKeyOf({ id: "n0", timestamp: 2 }));
  });

  it("is stable for the same target", () => {
    const n = { id: "n0", timestamp: 1, metadata: { approval_id: "a0" } };
    expect(targetKeyOf(n)).toBe(targetKeyOf({ ...n }));
  });
});
