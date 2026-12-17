import { ShortcutRegistry } from "../shortcutRegistry";

describe("ShortcutRegistry sequences", () => {
  let reg: ShortcutRegistry;
  beforeEach(() => {
    reg = new ShortcutRegistry();
  });
  afterEach(() => reg.destroy());

  const base = { context: "global" as const, action: () => {} };

  it("getTree_should_nestActionsUnderGroupedFirstKey", () => {
    reg.register("a", { ...base, label: "Next window", sequence: ["w", "n"], group: "Windows" });
    reg.register("b", { ...base, label: "Prev window", sequence: ["w", "p"], group: "Windows" });
    reg.register("c", { ...base, label: "Toggle tray", sequence: ["n", "t"], group: "Notifications" });
    const tree = reg.getTree();
    expect(tree.map((n) => [n.key, n.label])).toEqual([["w", "Windows"], ["n", "Notifications"]]);
    expect(tree[0].children.map((n) => n.key)).toEqual(["n", "p"]);
    expect(tree[0].children[0].shortcut?.label).toBe("Next window");
  });

  it("getAll_should_keepSignatureAndExcludeHidden", () => {
    reg.register("v", { ...base, key: "x", label: "Visible" });
    reg.register("h", { ...base, key: "y", label: "Hidden", hidden: true });
    const all = reg.getAll();
    expect(Object.keys(all).sort()).toEqual(["approval", "cockpit", "diff", "global", "omnibar", "session-list", "terminal"]);
    expect(all.global.map((s) => s.label)).toEqual(["Visible"]);
  });

  it("register_should_rejectReservedNavigationKeysInSequence", () => {
    const warn = jest.spyOn(console, "warn").mockImplementation(() => {});
    reg.register("bad", { ...base, label: "Bad", sequence: ["w", "j"] });
    expect(reg.getTree()).toEqual([]);
    warn.mockRestore();
  });

  it("getPalette_should_includeUnsequencedActionsButNotHidden", () => {
    reg.register("direct", { ...base, key: "[", label: "Toggle drawer" });
    reg.register("seq", { ...base, label: "Seq", sequence: ["s", "x"] });
    reg.register("h", { ...base, key: "q", label: "H", hidden: true });
    expect(reg.getPalette().map((e) => e.id)).toEqual(["direct", "seq"]);
  });

  it("sequenceOnlyActions_should_neverFireFromDirectKeydown", () => {
    const action = jest.fn();
    reg.register("seq", { ...base, label: "Seq", sequence: ["s", "x"], action });
    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "s", bubbles: true }));
    expect(action).not.toHaveBeenCalled();
  });

  it("singleKeys_should_stayOffOtherCheckboxes_So_ModalsAndSwitchesKeepThem", () => {
    const action = jest.fn();
    reg.register("drawer", { ...base, key: "[", label: "Drawer", action });
    for (const role of [null, "switch"]) {
      const box = document.createElement("input");
      box.type = "checkbox";
      if (role) box.setAttribute("role", role);
      document.body.appendChild(box);
      box.dispatchEvent(new KeyboardEvent("keydown", { key: "[", bubbles: true }));
      box.remove();
    }
    expect(action).not.toHaveBeenCalled();
  });

  it("singleKeys_should_fireFromAnOptedInCheckbox_But_LeaveSpaceAndEnterToIt", () => {
    const action = jest.fn();
    reg.register("w", { ...base, key: "w", label: "W", action });
    reg.register("space", { ...base, key: " ", label: "Space", action });
    reg.register("enter", { ...base, key: "Enter", label: "Enter", action });
    const box = document.createElement("input");
    box.type = "checkbox";
    box.setAttribute("data-shortcuts", "keep");
    document.body.appendChild(box);
    for (const key of [" ", "Enter"]) box.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true }));
    expect(action).not.toHaveBeenCalled();
    box.dispatchEvent(new KeyboardEvent("keydown", { key: "w", bubbles: true }));
    expect(action).toHaveBeenCalledTimes(1);
    box.remove();
  });

  it("codeBinding_should_matchWhenKeyIsASymbol", () => {
    const action = jest.fn();
    reg.register("w", { ...base, key: "w", code: "KeyW", modifiers: { alt: true }, label: "W", action });
    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "∑", code: "KeyW", altKey: true, bubbles: true }));
    expect(action).toHaveBeenCalledTimes(1);
  });

  it("lazyProviders_should_registerOnlyWhenResolvedAndReleaseAfter", () => {
    const provider = jest.fn(() => [{ id: "r1", shortcut: { ...base, label: "Reply 1", sequence: ["n", "r", "1"] } }]);
    reg.registerLazy("reply", ["n"], provider);
    expect(provider).not.toHaveBeenCalled();
    reg.resolveLazy(["w"]);
    expect(provider).not.toHaveBeenCalled();
    reg.resolveLazy(["n"]);
    expect(reg.getPalette().map((e) => e.id)).toEqual(["r1"]);
    reg.releaseLazy();
    expect(reg.getPalette()).toEqual([]);
  });

  it.each([["leafFirst"], ["branchFirst"]])("getTree_should_preferBranchOverPrefixLeaf_%s", (order) => {
    const warn = jest.spyOn(console, "warn").mockImplementation(() => {});
    const leaf = () => reg.register("leaf", { ...base, label: "Leaf", sequence: ["n", "r"] });
    const branch = () => reg.register("branch", { ...base, label: "Reply 1", sequence: ["n", "r", "1"] });
    if (order === "leafFirst") { leaf(); branch(); } else { branch(); leaf(); }
    const r = reg.getTree()[0].children[0];
    expect(r.key).toBe("r");
    expect(r.children.map((c) => c.key)).toEqual(["1"]);
    expect(r.shortcut).toBeUndefined();
    warn.mockRestore();
  });
});

describe("ShortcutRegistry owner-token cleanup (Task 4.1.3d)", () => {
  it("register_should_KeepActiveWindowShortcut_When_HiddenWindowSameIdUnmounts", () => {
    const reg = new ShortcutRegistry();
    const warn = jest.spyOn(console, "warn").mockImplementation(() => {});
    const hiddenAction = jest.fn();
    const activeAction = jest.fn();
    const base = { context: "global" as const, key: "k", label: "K" };
    const cleanupHidden = reg.register("dup", { ...base, action: hiddenAction });
    reg.register("dup", { ...base, action: activeAction });
    cleanupHidden(); // hidden window unmounts after the active one re-registered
    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "k", bubbles: true }));
    expect(activeAction).toHaveBeenCalledTimes(1);
    expect(hiddenAction).not.toHaveBeenCalled();
    warn.mockRestore();
    reg.destroy();
  });

  it("register_should_RemoveOwnRegistration_When_CleanupRunsWithoutOverwrite", () => {
    const reg = new ShortcutRegistry();
    const action = jest.fn();
    const cleanup = reg.register("solo", { context: "global", key: "j", label: "J", action });
    cleanup();
    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "j", bubbles: true }));
    expect(action).not.toHaveBeenCalled();
    reg.destroy();
  });
});

describe("ShortcutRegistry subscriptions", () => {
  let reg: ShortcutRegistry;
  let listener: jest.Mock;
  beforeEach(() => {
    reg = new ShortcutRegistry();
    listener = jest.fn();
    reg.subscribe(listener);
  });
  afterEach(() => reg.destroy());

  const shortcut = { context: "global" as const, label: "L", action: () => {} };
  const provider = () => ["1", "2", "3"].map((n) => ({ id: `r${n}`, shortcut: { ...shortcut, sequence: ["n", n] } }));

  it("subscribe_should_notifyOncePerRegisterAndCleanup", () => {
    const cleanup = reg.register("a", shortcut);
    expect(listener).toHaveBeenCalledTimes(1);
    cleanup();
    expect(listener).toHaveBeenCalledTimes(2);
    cleanup(); // already gone: nothing changed
    expect(listener).toHaveBeenCalledTimes(2);
  });

  it("subscribe_should_notifyOncePerLazyBatch", () => {
    const unregister = reg.registerLazy("reply", ["n"], provider);
    reg.releaseLazy();
    expect(listener).not.toHaveBeenCalled();
    reg.resolveLazy(["n"]);
    expect(listener).toHaveBeenCalledTimes(1);
    reg.resolveLazy(["n"]); // replaces the previous three
    expect(listener).toHaveBeenCalledTimes(2);
    reg.releaseLazy();
    expect(listener).toHaveBeenCalledTimes(3);
    reg.resolveLazy(["n"]);
    unregister();
    expect(listener).toHaveBeenCalledTimes(5);
  });

  it("subscribe_should_keepNotifying_When_ALazyProviderThrows", () => {
    reg.registerLazy("bad", ["n"], () => {
      throw new Error("boom");
    });
    expect(() => reg.resolveLazy(["n"])).toThrow("boom");
    reg.register("a", shortcut);
    expect(listener).toHaveBeenCalledTimes(1);
  });

  it("subscribe_should_stopNotifying_When_Unsubscribed", () => {
    const other = jest.fn();
    reg.subscribe(other)();
    reg.register("a", shortcut);
    expect(other).not.toHaveBeenCalled();
    expect(listener).toHaveBeenCalledTimes(1);
  });

  it("getTreeAndPalette_should_keepTheSameReference_Until_AMutation", () => {
    const cleanup = reg.register("a", { ...shortcut, sequence: ["a"] });
    const tree = reg.getTree();
    const palette = reg.getPalette();
    expect(reg.getTree()).toBe(tree);
    expect(reg.getPalette()).toBe(palette);
    cleanup();
    expect(reg.getTree()).not.toBe(tree);
    expect(reg.getPalette()).not.toBe(palette);
  });

  it("destroy_should_dropSubscribers", () => {
    reg.destroy();
    reg.register("a", shortcut);
    expect(listener).not.toHaveBeenCalled();
  });
});
