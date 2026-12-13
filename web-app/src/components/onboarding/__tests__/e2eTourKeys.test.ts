import * as fs from "fs";
import * as path from "path";
import { ONBOARDED_KEY } from "../useOnboarding";
import { BACKLOG_ONBOARDED_KEY } from "@/components/backlog/useBacklogTour";

// tests/e2e/helpers/local-sign-in.ts copies these keys (Playwright cannot import the React hooks cheaply).
describe("e2e tour keys", () => {
  it("e2eTourKeys_should_MatchWebAppConstants_When_LocalSignInHelperCopiesThem", () => {
    const helper = fs.readFileSync(path.join(__dirname, "../../../../../tests/e2e/helpers/local-sign-in.ts"), "utf8");
    expect(helper).toContain(`const ONBOARDED_KEY = '${ONBOARDED_KEY}';`);
    expect(helper).toContain(`const BACKLOG_ONBOARDED_KEY = '${BACKLOG_ONBOARDED_KEY}';`);
  });
});
