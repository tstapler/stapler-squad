import {
  DEFAULT_HEADER_PATH,
  WORKSPACE_LABEL_KEY,
  WORKSPACE_PLACEHOLDER,
  parseSignInLink,
  readWorkspaceLabel,
  signInCommand,
  usesDefaultHeaderPath,
  writeWorkspaceLabel,
} from "../signInCommand";

const ORIGIN = "https://app.example.test";
const HOSTILE_LABELS = [
  "a'b",
  "$(id)",
  "`id`",
  "a\nb",
  "a;b",
  'a"b',
  "a b",
  "ws’x",
  "ws＇x",
  "a".repeat(64),
  "-N",
  "-F",
  "--",
];

describe("signInCommand", () => {
  it("signInCommand_should_ContainOriginHeaderPathAndPlaceholder_When_ValidOriginAndNoLabel", () => {
    const cmd = signInCommand(ORIGIN) as string;

    expect(cmd).toContain(WORKSPACE_PLACEHOLDER);
    expect(cmd).not.toMatch(/['"<>`]WORKSPACE_NAME|WORKSPACE_NAME['"<>`]/);
    expect(cmd).toContain("local-api-token.header");
    expect(cmd).toContain(`$HOME/${DEFAULT_HEADER_PATH}`);
    expect(cmd).toContain("https://app.example.test/auth/local-login?code=");
    expect(cmd).not.toMatch(/next/);
    expect(cmd).not.toMatch(/Bearer|[0-9a-f]{32}/);
    expect(cmd.endsWith("\n")).toBe(false);
  });

  it("signInCommand_should_UseLabelAndHeaderHint_When_BothAreValid", () => {
    const hint = ".stapler-squad/workspaces/ab12cd/auth/local-api-token.header";
    const cmd = signInCommand(ORIGIN, "ws1", hint) as string;

    expect(cmd.startsWith("work ssh ws1 -- ")).toBe(true);
    expect(cmd).toContain(`"$HOME/${hint}"`);
    expect(cmd).not.toContain(".stapler-squad/auth/");
  });

  it.each(HOSTILE_LABELS)("signInCommand_should_ReturnPlaceholderForm_When_LabelIsHostileOrLeadingDash %j", (label) => {
    const cmd = signInCommand(ORIGIN, label) as string;

    expect(cmd).toBe(signInCommand(ORIGIN));
    expect(cmd).toContain(`work ssh ${WORKSPACE_PLACEHOLDER} -- `);
    // `--` is the command's own separator, so it cannot be searched for; equality above covers it.
    if (label !== "--") expect(cmd).not.toContain(label);
  });

  it.each(["https://a'b.example.test", "https://a$(id).example.test", "https://a;b.example.test", "ftp://x.example.test", ""])(
    "signInCommand_should_ReturnNull_When_OriginFailsAllowlist %j",
    (origin) => {
      expect(signInCommand(origin, "ws1")).toBeNull();
    },
  );

  it.each(["a'b", "$(id)", "`id`", "a\nb", "a b", "../x", "a/../b", "/etc/x", "a".repeat(300)])(
    "signInCommand_should_UseDefaultPath_When_HeaderHintIsHostile %j",
    (hint) => {
      const cmd = signInCommand(ORIGIN, "ws1", hint) as string;

      expect(cmd).toBe(signInCommand(ORIGIN, "ws1"));
      expect(usesDefaultHeaderPath(hint)).toBe(true);
    },
  );

  it("signInCommand_should_QuoteTheRemotePartAsOneSingleQuotedWord_When_Built", () => {
    const cmd = signInCommand(ORIGIN, "ws1") as string;
    const remote = cmd.slice("work ssh ws1 -- ".length);

    expect(remote.startsWith("'")).toBe(true);
    expect(remote.endsWith("'")).toBe(true);
    expect(remote.slice(1, -1)).not.toContain("'");
  });
});

describe("workspaceLabelStorage", () => {
  beforeEach(() => window.localStorage.clear());

  it("workspaceLabelStorage_should_DiscardStoredValue_When_ItFailsAllowlist", () => {
    window.localStorage.setItem(WORKSPACE_LABEL_KEY, "a'b;rm -rf");

    expect(readWorkspaceLabel()).toBeUndefined();
    expect(window.localStorage.getItem(WORKSPACE_LABEL_KEY)).toBeNull();
  });

  it("workspaceLabelStorage_should_RoundTrip_When_LabelIsValid", () => {
    writeWorkspaceLabel("ws1");

    expect(window.localStorage.getItem(WORKSPACE_LABEL_KEY)).toBe("ws1");
    expect(readWorkspaceLabel()).toBe("ws1");
  });
});

describe("parseSignInLink", () => {
  it("parseSignInLink_should_ReturnRebuiltRelativeUrl_When_SameOriginPathAndSafeCode", () => {
    expect(parseSignInLink("https://app.example.test/auth/local-login?code=abc123_-XYZ", ORIGIN)).toBe(
      "/auth/local-login?code=abc123_-XYZ",
    );
    expect(parseSignInLink("  https://app.example.test/auth/local-login?code=abc  ", ORIGIN)).toBe("/auth/local-login?code=abc");
  });

  it.each([
    "https://evil.example.test/auth/local-login?code=a",
    "https://app.example.test/api/x?code=a",
    "/api/x?code=a",
    "https://app.example.test/auth/local-login",
    "https://app.example.test/auth/local-login?code=",
    "https://app.example.test/auth/local-login?code=a&next=/",
    "https://app.example.test/auth/local-login?code=a#frag",
    "https://app.example.test/auth/local-login?code=a b",
    "https://app.example.test/auth/local-login?code=a\u0007b",
    "https://app.example.test/auth/local-login?code=a\nb",
    `https://app.example.test/auth/local-login?code=${"a".repeat(257)}`,
    "https://user:pw@app.example.test/auth/local-login?code=a",
    "http://app.example.test/auth/local-login?code=a",
    "javascript:alert(1)",
    "",
  ])("parseSignInLink_should_ReturnNull_When_OriginPathCodeOrSchemeIsWrong %j", (input) => {
    expect(parseSignInLink(input, ORIGIN)).toBeNull();
  });
});
