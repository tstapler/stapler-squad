import { safeNextPath } from "../safeNextPath";

// Hand-mirror of TestSafeNextPath_* in server/auth/safenext_test.go (and server/safenext_drift_test.go): keep the tables in step.
const rootVectors = [
  "",
  "evil",
  "/auth/local-login?code=c9",
  "/login",
  "/login/x",
  "/login?x=1",
  "%2Flogin",
  "/auth/status",
  "/auth",
  "//evil.example.test",
  "/\\evil.example.test",
  "/a\\b",
  "/a%5Cb",
  "/%2f%2fevil.example.test",
  "/a\r\nSet-Cookie: x=1",
  "/a\tb",
  "/a\x00b",
  "/" + "a".repeat(3000),
  "https://evil.example.test",
  "javascript:alert(1)",
  "/%252fLogin",
  "/%2561uth/status",
  "/x/../login",
  "/./login",
  "/%2e/login",
  "/x/%2e%2e/login",
  "/login#frag",
  "/auth#frag",
  "/login%23x",
  "/a/../auth/status",
  "/%6cogin?%",
  "/%6cogin?q=%zz",
  "/%2fauth?%2",
  "/%zz",
  "/a#%",
  "/a?%zz#%",
];

const preserved = ["/sessions/abc?tab=diff", "/sessions/abc?tab=diff#term", "/backlog?item=1", "/", "/Login", "/authx", "/search?q=100%", "/%ff"];

describe("safeNextPath", () => {
  it.each(rootVectors)("safeNextPath_should_MirrorServerVectors_When_SameTableRun (root) %j", (vector) => {
    expect(safeNextPath(vector)).toBe("/");
  });

  it.each(preserved)("safeNextPath_should_MirrorServerVectors_When_SameTableRun (kept) %s", (ok) => {
    expect(safeNextPath(ok)).toBe(ok);
  });

  it("safeNextPath_should_ReturnRoot_When_NullOrUndefined", () => {
    expect(safeNextPath(null)).toBe("/");
    expect(safeNextPath(undefined)).toBe("/");
  });
});
