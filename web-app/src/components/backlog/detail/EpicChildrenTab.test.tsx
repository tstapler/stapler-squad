import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { EpicChildrenTab } from "./EpicChildrenTab";
import type { BacklogItem } from "@/lib/hooks/useBacklogService";

const mockListBacklogItems = jest.fn();
jest.mock("@/lib/hooks/useBacklogService", () => ({
  ...jest.requireActual("@/lib/hooks/useBacklogService"),
  useBacklogService: () => ({ listBacklogItems: mockListBacklogItems }),
}));

const child = (id: string, status: string, itemSubtype: string, extra: Partial<BacklogItem> = {}) =>
  ({ id, title: `title-${id}`, status, itemSubtype, parentId: "epic-1", ...extra }) as unknown as BacklogItem;

const epic = (extra: Partial<BacklogItem> = {}) =>
  ({ id: "epic-1", itemType: "epic", status: "ready", planVersion: 1, ...extra }) as unknown as BacklogItem;

describe("EpicChildrenTab", () => {
  beforeEach(() => mockListBacklogItems.mockReset());

  it("renders nothing for a plain item and never lists children", () => {
    const { container } = render(<EpicChildrenTab item={{ id: "x", status: "idea" } as unknown as BacklogItem} />);
    expect(container).toBeEmptyDOMElement();
    expect(mockListBacklogItems).not.toHaveBeenCalled();
  });

  it("lists the epic's children with subtype badges and statuses", async () => {
    mockListBacklogItems.mockResolvedValue([
      child("c1", "done", "contract"),
      child("c2", "in_progress", "tracer_bullet"),
      child("c3", "ready", "slice", { needsSplit: true }),
    ]);
    render(<EpicChildrenTab item={epic()} />);
    await waitFor(() => expect(screen.getAllByTestId("epic-child-row")).toHaveLength(3));
    expect(mockListBacklogItems).toHaveBeenCalledWith({ parentId: "epic-1", includeTerminal: true, includeArchived: true });
    expect(screen.getAllByTestId("epic-child-subtype").map((n) => n.textContent)).toEqual(["Contract", "Tracer bullet", "Slice"]);
    expect(screen.getByText("needs split")).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: /Children \(3\)/ })).toHaveAttribute("aria-selected", "true");
  });

  it("shows plan_version and the last plan_log entry", async () => {
    mockListBacklogItems.mockResolvedValue([]);
    const planLog = JSON.stringify([
      { version: 2, reason: "first", changed_children: [], timestamp: "2026-11-30T00:00:00Z" },
      { version: 3, reason: "child c3 needs to be split", changed_children: ["c3"], timestamp: "2026-11-30T01:00:00Z" },
    ]);
    render(<EpicChildrenTab item={epic({ planVersion: 3, planLog })} />);
    await waitFor(() => expect(screen.getByTestId("epic-plan-version")).toHaveTextContent("Plan version 3"));
    expect(screen.getByTestId("epic-plan-version")).toHaveTextContent("child c3 needs to be split");
    expect(screen.getByTestId("epic-plan-version")).not.toHaveTextContent("first");
  });

  it("shows the N/cap in-flight indicator, defaulting the cap to 3", async () => {
    mockListBacklogItems.mockResolvedValue([child("c1", "in_progress", "slice"), child("c2", "in_progress", "slice"), child("c3", "review", "slice")]);
    const { rerender } = render(<EpicChildrenTab item={epic()} />);
    await waitFor(() => expect(screen.getByTestId("epic-concurrency")).toHaveTextContent("2/3 in-flight"));
    rerender(<EpicChildrenTab item={epic({ epicConcurrencyCap: 5 })} />);
    await waitFor(() => expect(screen.getByTestId("epic-concurrency")).toHaveTextContent("2/5 in-flight"));
  });

  it("explains an epic with no children yet", async () => {
    mockListBacklogItems.mockResolvedValue([]);
    render(<EpicChildrenTab item={epic()} />);
    await waitFor(() => expect(screen.getByText(/planner has not decomposed/)).toBeInTheDocument());
  });

  it("opens a child and toggles the panel from the tab", async () => {
    mockListBacklogItems.mockResolvedValue([child("c1", "ready", "contract")]);
    const onItemClick = jest.fn();
    render(<EpicChildrenTab item={epic()} onItemClick={onItemClick} />);
    fireEvent.click(await screen.findByRole("button", { name: "title-c1" }));
    expect(onItemClick).toHaveBeenCalledWith("c1");
    const tab = screen.getByRole("tab", { name: /Children/ });
    fireEvent.click(tab);
    expect(tab).toHaveAttribute("aria-selected", "false");
    expect(screen.getByRole("tabpanel", { hidden: true })).not.toBeVisible();
  });
});
