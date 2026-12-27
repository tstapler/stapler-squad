import { computeWarmSet, shouldSkipWarm } from "./warmPolicy";

const ids = ["a", "b", "c", "d", "e"];

describe("computeWarmSet", () => {
  it("warmSet_should_BeNextTwoThenPrevious_When_ItemIsInTheMiddle", () => {
    expect(computeWarmSet(ids, "c", 2)).toEqual(["d", "e", "b"]);
  });

  it("warmSet_should_BeNextOnePlusPrevious_When_CapIsOne", () => {
    expect(computeWarmSet(ids, "c", 1)).toEqual(["d", "b"]);
  });

  it("warmSet_should_OmitPrevious_When_SelectedIsHead", () => {
    expect(computeWarmSet(ids, "a", 2)).toEqual(["b", "c"]);
  });

  it("warmSet_should_BeShorter_When_SelectedIsNearTheTail", () => {
    expect(computeWarmSet(ids, "e", 2)).toEqual(["d"]);
  });

  it("warmSet_should_BeTheQueueHead_When_NothingIsSelected", () => {
    expect(computeWarmSet(ids, null, 2)).toEqual(["a", "b"]);
  });

  it("warmSet_should_BeEmpty_When_CapIsZeroOrSelectionLeftTheQueue", () => {
    expect(computeWarmSet(ids, "c", 0)).toEqual([]);
    expect(computeWarmSet(ids, "gone", 2)).toEqual([]);
    expect(computeWarmSet([], null, 2)).toEqual([]);
  });

  it("warmSet_should_NeverExceedThree_When_CapIsTwo", () => {
    const long = Array.from({ length: 30 }, (_, i) => `s${i}`);
    for (const id of long) expect(computeWarmSet(long, id, 2).length).toBeLessThanOrEqual(3);
  });
});

describe("shouldSkipWarm", () => {
  it("skip_should_BeTrue_When_HiddenOrSaveData", () => {
    expect(shouldSkipWarm({ hidden: true, saveData: false })).toBe(true);
    expect(shouldSkipWarm({ hidden: false, saveData: true })).toBe(true);
    expect(shouldSkipWarm({ hidden: false, saveData: false })).toBe(false);
  });
});
