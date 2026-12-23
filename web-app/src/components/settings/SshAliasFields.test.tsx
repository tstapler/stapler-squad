import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { SshAliasFields, type SshAliasApi } from "./SshAliasFields";

jest.mock("./AddRemoteForm.css", () => new Proxy({}, { get: () => "x" }));
jest.mock("./SshAliasFields.css", () => new Proxy({}, { get: () => "x" }));

function makeApi(overrides: Partial<SshAliasApi> = {}): SshAliasApi {
  return {
    listSshAliases: jest.fn().mockResolvedValue({ aliases: ["ci-box", "dev-box"], blockedReason: "" }),
    resolveSshAlias: jest.fn().mockResolvedValue({
      errorMessage: "",
      info: {
        hostEntry: "dev-box",
        host: "dev.example.com",
        port: 2222,
        user: "u",
        identityFiles: ["~/.ssh/id_ed25519"],
        proxyVia: "jump.example.com",
        unsupported: ["certificatefile"],
      },
    }),
    ...overrides,
  };
}

describe("SshAliasFields", () => {
  it("offers dev-box when typing 'de' (ARIA 1.2 combobox) and selects it", async () => {
    const api = makeApi();
    const onChange = jest.fn();
    render(<SshAliasFields api={api} value="" onChange={onChange} />);
    await waitFor(() => expect(api.listSshAliases).toHaveBeenCalled());

    const combo = screen.getByRole("combobox");
    await userEvent.type(combo, "de");

    expect(combo).toHaveAttribute("aria-expanded", "true");
    expect(combo).toHaveAttribute("aria-autocomplete", "list");
    const options = screen.getAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual(["dev-box"]);
    expect(combo).toHaveAttribute("aria-controls", screen.getByRole("listbox").id);

    await userEvent.keyboard("{Enter}");
    expect(onChange).toHaveBeenCalledWith("dev-box");
  });

  it("shows the resolved block with host, port, user, identity, reached via and warnings", async () => {
    const api = makeApi();
    render(<SshAliasFields api={api} value="dev-box" onChange={jest.fn()} />);

    const block = await screen.findByTestId("alias-resolved");
    expect(api.resolveSshAlias).toHaveBeenCalledWith("dev-box", expect.anything());
    expect(block).toHaveTextContent("dev.example.com");
    expect(block).toHaveTextContent("2222");
    expect(block).toHaveTextContent("u");
    expect(block).toHaveTextContent("~/.ssh/id_ed25519");
    expect(block).toHaveTextContent("Reached via");
    expect(block).toHaveTextContent("jump.example.com");
    expect(screen.getByTestId("alias-unsupported")).toHaveTextContent("certificatefile");
  });

  it("never selects free-typed text that is not in the list", async () => {
    const api = makeApi();
    const onChange = jest.fn();
    render(<SshAliasFields api={api} value="" onChange={onChange} />);
    await waitFor(() => expect(api.listSshAliases).toHaveBeenCalled());

    const combo = screen.getByRole("combobox");
    await userEvent.type(combo, "evil.example.com{Enter}");

    expect(screen.queryAllByRole("option")).toHaveLength(0);
    expect(onChange).not.toHaveBeenCalled();
    expect(api.resolveSshAlias).not.toHaveBeenCalled();
  });

  it("reports a blocked config", async () => {
    const api = makeApi({ listSshAliases: jest.fn().mockResolvedValue({ aliases: [], blockedReason: "ssh config uses Match exec" }) });
    render(<SshAliasFields api={api} value="" onChange={jest.fn()} />);
    expect(await screen.findByTestId("alias-blocked")).toHaveTextContent("Match exec");
    fireEvent.focus(screen.getByRole("combobox"));
    expect(screen.queryByRole("listbox")).toBeNull();
  });
});
