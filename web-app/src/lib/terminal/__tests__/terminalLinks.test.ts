import { openLinkInNewWindow } from "../terminalLinks";

describe("openLinkInNewWindow", () => {
  afterEach(() => jest.restoreAllMocks());

  function stubWindow() {
    const popup = { opener: {} as unknown, location: { href: "" } };
    const open = jest.spyOn(window, "open").mockReturnValue(popup as unknown as Window);
    return { popup, open };
  }

  it("opens an http(s) link in a window with no opener", () => {
    const { popup, open } = stubWindow();
    expect(openLinkInNewWindow("https://example.com/a?b=1")).toBe(true);
    expect(open).toHaveBeenCalledTimes(1);
    expect(popup.opener).toBeNull();
    expect(popup.location.href).toBe("https://example.com/a?b=1");
  });

  it.each([[" HTTPS://A.com", "https://a.com/"], ["https:\t//a.com/x", "https://a.com/x"]])("navigates to the normalized href for %p", (raw, href) => {
    const { popup } = stubWindow();
    expect(openLinkInNewWindow(raw)).toBe(true);
    expect(popup.location.href).toBe(href);
  });

  it.each(["javascript:alert(document.cookie)", "data:text/html,<script>1</script>", "file:///etc/passwd", "mailto:a@b.c", "not a url", ""])(
    "refuses %p without opening a window",
    (uri) => {
      const { open } = stubWindow();
      jest.spyOn(console, "warn").mockImplementation(() => {});
      expect(openLinkInNewWindow(uri)).toBe(false);
      expect(open).not.toHaveBeenCalled();
    },
  );

  it("reports a blocked popup", () => {
    jest.spyOn(window, "open").mockReturnValue(null);
    expect(openLinkInNewWindow("https://example.com")).toBe(false);
  });
});
