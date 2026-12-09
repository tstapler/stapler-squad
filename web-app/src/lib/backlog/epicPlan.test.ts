import { concurrencyState, lastPlanLogEntry, parsePlanLog } from "./epicPlan";

describe("epicPlan", () => {
  it("parses a plan log and tolerates empty or malformed input", () => {
    expect(parsePlanLog(undefined)).toEqual([]);
    expect(parsePlanLog("")).toEqual([]);
    expect(parsePlanLog("{oops")).toEqual([]);
    expect(parsePlanLog('{"not":"an array"}')).toEqual([]);
    expect(lastPlanLogEntry('[{"version":2,"reason":"a","changed_children":[],"timestamp":"t"},{"version":3,"reason":"b","changed_children":[],"timestamp":"t"}]')?.reason).toBe("b");
  });

  it("counts only in_progress children against the cap", () => {
    expect(concurrencyState({}, [{ status: "in_progress" }, { status: "review" }, { status: "done" }])).toEqual({ inFlight: 1, cap: 3 });
    expect(concurrencyState({ epicConcurrencyCap: 4 }, [])).toEqual({ inFlight: 0, cap: 4 });
  });
});
