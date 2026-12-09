import { workspaceDisplayName, uniqueWorkspaceLabels, nextWorkspaceName } from "../workspaceName";

describe("workspaceName", () => {
  it("shows legacy default names as Workspace N and leaves custom names alone", () => {
    expect(workspaceDisplayName("Window 3")).toBe("Workspace 3");
    expect(workspaceDisplayName("Window 3 notes")).toBe("Window 3 notes");
    expect(workspaceDisplayName("api")).toBe("api");
  });

  it("makes display labels unique when a renamed and a legacy default collide", () => {
    expect(uniqueWorkspaceLabels(["Workspace 2", "Window 2", "api"])).toEqual(["Workspace 2", "Workspace 2 (2)", "api"]);
  });

  it("generates a default that does not collide with an existing display name", () => {
    expect(nextWorkspaceName(["Window 1"])).toBe("Workspace 2");
    // two windows -> naive default "Workspace 3" is taken by the renamed one
    expect(nextWorkspaceName(["Window 1", "Workspace 3"])).toBe("Workspace 4");
  });
});
