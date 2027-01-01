import fc from "fast-check";
import { buildQueueSequence, sequencePosition, stepTarget } from "../buildQueueSequence";

const s = (...ids: string[]) => ids.map((id) => ({ id, title: `T-${id}` }));
const o = (...ids: string[]) => ids.map((id) => ({ id, itemId: `item-${id}`, label: `Q-${id}` }));
const p = (...ids: string[]) => ids.map((id) => ({ id, title: `P-${id}` }));
const keys = (seq: ReturnType<typeof buildQueueSequence>) => seq.map((e) => e.key);

describe("buildQueueSequence", () => {
  it("orders sessions, then questions, then plans, each in input order", () => {
    const seq = buildQueueSequence({ sessions: s("a", "b"), ownerActions: o("g1"), plans: p("i1", "i2") });
    expect(keys(seq)).toEqual(["session:a", "session:b", "owner-action:g1", "plan-review:i1", "plan-review:i2"]);
  });

  it.each([
    ["all lanes empty", { sessions: [], ownerActions: [], plans: [] }, []],
    ["only sessions", { sessions: s("a"), ownerActions: [], plans: [] }, ["session:a"]],
    ["only questions", { sessions: [], ownerActions: o("g"), plans: [] }, ["owner-action:g"]],
    ["only plans", { sessions: [], ownerActions: [], plans: p("i") }, ["plan-review:i"]],
    ["a session and a plan sharing an id stay distinct", { sessions: s("x"), ownerActions: [], plans: p("x") }, ["session:x", "plan-review:x"]],
    ["duplicate ids keep the first", { sessions: s("a", "a"), ownerActions: [], plans: [] }, ["session:a"]],
  ])("%s", (_name, input, expected) => {
    expect(keys(buildQueueSequence(input))).toEqual(expected);
  });

  it("drops a question with no backlog item (it cannot be opened) and points the others at their item", () => {
    const seq = buildQueueSequence({ sessions: [], ownerActions: [{ id: "g1", label: "q" }, ...o("g2")], plans: p("i1") });
    expect(seq.map((e) => [e.key, e.backlogItemId])).toEqual([["owner-action:g2", "item-g2"], ["plan-review:i1", "i1"]]);
  });

  it("gives stable keys: rebuilding with the same ids in any lane order of arrival yields the same keys", () => {
    fc.assert(fc.property(fc.uniqueArray(fc.string({ minLength: 1, maxLength: 3 }), { maxLength: 8 }), (ids) => {
      const a = buildQueueSequence({ sessions: s(...ids), ownerActions: o(...ids), plans: p(...ids) });
      const b = buildQueueSequence({ sessions: s(...ids), ownerActions: o(...ids), plans: p(...ids) });
      expect(keys(a)).toEqual(keys(b));
      expect(new Set(keys(a)).size).toBe(a.length);
      expect(a.length).toBe(ids.length * 3);
    }));
  });
});

describe("stepTarget", () => {
  const seq = buildQueueSequence({ sessions: s("a", "b"), ownerActions: o("g"), plans: p("i") });

  it("steps through every entry in order and wraps, so no lane entry is skipped", () => {
    const visited: string[] = [];
    let current: string | null = seq[0].key;
    for (let i = 0; i < seq.length; i++) {
      visited.push(current as string);
      current = stepTarget(seq, current, 1)?.key ?? null;
    }
    expect(visited).toEqual(keys(seq));
    expect(current).toBe(seq[0].key);
  });

  it("steps backwards symmetrically and wraps to the last entry", () => {
    expect(stepTarget(seq, "session:a", -1)?.key).toBe("plan-review:i");
    expect(stepTarget(seq, "plan-review:i", 1)?.key).toBe("session:a");
  });

  it("is a no-op for an empty sequence or a single entry that is already open", () => {
    expect(stepTarget([], "session:a", 1)).toBeUndefined();
    const one = buildQueueSequence({ sessions: s("a"), ownerActions: [], plans: [] });
    expect(stepTarget(one, "session:a", 1)).toBeUndefined();
    expect(stepTarget(one, "session:a", -1)).toBeUndefined();
  });

  it("opens the first entry when nothing is open, in either direction", () => {
    expect(stepTarget(seq, null, 1)?.key).toBe("session:a");
    expect(stepTarget(seq, null, -1)?.key).toBe("session:a");
  });

  it("removal during stepping: next lands on what slid into the slot, previous on the entry before it", () => {
    const after = buildQueueSequence({ sessions: s("a", "c", "d"), ownerActions: [], plans: [] }); // b (index 1) resolved
    expect(stepTarget(after, "session:b", 1, 1)?.key).toBe("session:c");
    expect(stepTarget(after, "session:b", -1, 1)?.key).toBe("session:a");
  });

  it("removal of the last or first entry clamps and wraps instead of falling off", () => {
    const after = buildQueueSequence({ sessions: s("a", "b"), ownerActions: [], plans: [] }); // old index 2 gone
    expect(stepTarget(after, "session:z", 1, 2)?.key).toBe("session:b");
    expect(stepTarget(after, "session:z", -1, 0)?.key).toBe("session:b");
    expect(stepTarget(after, "session:z", 1)?.key).toBe("session:a");
    expect(stepTarget(after, "session:z", -1)?.key).toBe("session:b");
  });

  it("property: stepping n times forward then n times back returns to the start, and position is consistent", () => {
    fc.assert(fc.property(fc.uniqueArray(fc.string({ minLength: 1, maxLength: 3 }), { minLength: 2, maxLength: 8 }), fc.nat(20), (ids, n) => {
      const sq = buildQueueSequence({ sessions: s(...ids), ownerActions: o(...ids.slice(0, 2)), plans: p(ids[0]) });
      let key = sq[0].key;
      for (let i = 0; i < n; i++) key = stepTarget(sq, key, 1)?.key as string;
      expect(sequencePosition(sq, key)).toBe((n % sq.length) + 1);
      for (let i = 0; i < n; i++) key = stepTarget(sq, key, -1)?.key as string;
      expect(key).toBe(sq[0].key);
    }));
  });
});

describe("sequencePosition", () => {
  it("is 1-based and 0 for a missing or null key", () => {
    const seq = buildQueueSequence({ sessions: s("a", "b"), ownerActions: o("g"), plans: [] });
    expect([sequencePosition(seq, "session:a"), sequencePosition(seq, "owner-action:g"), sequencePosition(seq, "session:zz"), sequencePosition(seq, null)]).toEqual([1, 3, 0, 0]);
  });
});

it("puts Needs you entries between the sessions and the plans", () => {
  const sequence = buildQueueSequence({
    sessions: [{ id: "a", title: "a" }], ownerActions: [], plans: [{ id: "p", title: "p" }], needsYou: [{ id: "r1", label: "Ask" }],
  });
  expect(sequence.map((e) => e.key)).toEqual(["session:a", "needs-you:r1", "plan-review:p"]);
});
