import React from "react";
import { render, act } from "@testing-library/react";
import { OmnibarCreationPanel, type OmnibarCreationPanelProps } from "../OmnibarCreationPanel";

const getSessionDefaults = jest.fn();
jest.mock("@connectrpc/connect", () => ({
  ...jest.requireActual("@connectrpc/connect"),
  createClient: () => ({ getSessionDefaults }),
}));
jest.mock("@/lib/hooks/useProbeProgram", () => require("@/lib/hooks/__mocks__/probeProgramMock").hookMockFactory());
jest.mock("@/components/ui/RepoPathInput", () => ({ RepoPathInput: () => null }));

function props(parentDir: string, setFormField: jest.Mock): OmnibarCreationPanelProps {
  return {
    formState: {
      sessionName: "", branch: "", program: "claude", category: "", autoYes: false,
      useTitleAsBranch: true, sessionType: "new_project", existingWorktree: "", workingDir: "",
      parentDir, projectName: "", newProjectSessionType: "new_worktree", firstPrompt: "",
      createIfMissing: false, autonomousMode: false, autoApprove: false, extraArgs: [], fanoutCount: 1,
    },
    setFormField, onSubmit: jest.fn(), onCancel: jest.fn(), worktrees: [], isSubmitting: false,
    canSubmit: true, error: null, showAdvanced: false, onToggleAdvanced: jest.fn(),
    uploadBaseUrl: "/api", onAttachedImagesChange: jest.fn(),
  };
}

describe("new project default parent directory", () => {
  let reply: () => Promise<void>;

  beforeEach(() => {
    let resolve: (value: unknown) => void = () => {};
    getSessionDefaults.mockReturnValue(new Promise((r) => { resolve = r; }));
    reply = () => act(async () => resolve({ defaults: { newProjectBaseDir: "/srv/projects" } }));
  });

  it("fills an empty field", async () => {
    const setFormField = jest.fn();
    render(<OmnibarCreationPanel {...props("", setFormField)} />);
    await reply();
    expect(setFormField).toHaveBeenCalledWith("parentDir", "/srv/projects");
  });

  it("ignores a reply that arrives after the panel is gone", async () => {
    const setFormField = jest.fn();
    render(<OmnibarCreationPanel {...props("", setFormField)} />).unmount();
    await reply();
    expect(setFormField).not.toHaveBeenCalled();
  });

  it("keeps what was typed while the request was in flight", async () => {
    const setFormField = jest.fn();
    const { rerender } = render(<OmnibarCreationPanel {...props("", setFormField)} />);
    rerender(<OmnibarCreationPanel {...props("~/Projects", setFormField)} />);
    await reply();
    expect(setFormField).not.toHaveBeenCalledWith("parentDir", expect.anything());
  });
});
