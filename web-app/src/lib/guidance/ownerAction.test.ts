import { isWaiverRequest } from "./ownerAction";

describe("isWaiverRequest", () => {
  it.each([
    ["[Owner action] [waive criterion 2] no mac?", true],
    ["[Owner action] [waive criterion 1, 3] no mac?", true],
    ["[Owner action] [waive AC 0] no mac?", true],
    ["[waive criterion 1] no owner prefix", false],
    ["[Owner action] should we [waive criterion 1] here?", false],
  ])("%s -> %s", (text, want) => {
    expect(isWaiverRequest(text)).toBe(want);
  });
});
