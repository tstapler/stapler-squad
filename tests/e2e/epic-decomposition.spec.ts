// @feature backlog:create-item, backlog:create-epic-integration-child, backlog:transition-status, backlog:epic-children-tab, backlog:epic-badge
/**
 * Epic decomposition: epic created (routed to the epic_planner stage) -> planner's children exist
 * (contract + tracer_bullet first, slice depending on the contract) -> plan validated and the
 * integration child created -> children finish in dependency order -> epic closes via the
 * integration child.
 *
 * The planner session itself (a headless LLM call) and real session spawns are not run in e2e: the
 * children are seeded through the debug endpoint exactly as the planner's create_backlog_item calls
 * would store them, and the dequeue mechanics (concurrency cap, file overlap, auto-advance) are
 * covered by Go tests (epic_decomposition_test.go). What this spec pins is the wiring a user sees:
 * item_type routing, plan validation over the real RPC, dispatch eligibility (only the contract and
 * tracer_bullet children are unblocked), the Children tab and Epic badge, and the done gate.
 */
import { test, expect, type APIRequestContext } from "@playwright/test";
import { BacklogPage } from "./pages/BacklogPage";
import { BacklogItemDetailPage } from "./pages/BacklogItemDetailPage";
import {
  deleteBacklogItemsByTitlePrefix,
  enableBacklogFeatureFlag,
  transitionBacklogItemDirect,
} from "./pages/BacklogMutations";
import { baseUrl } from "./helpers/base-url";
import { setFlag } from "./helpers/feature-flag";

const BASE_URL = baseUrl();
const PREFIX = "e2e epic decomposition";
const json = { "Content-Type": "application/json" };
const backlogRpc = (name: string) => `${BASE_URL}/api/session.v1.BacklogService/${name}`;

interface ItemJson {
  id: string;
  status: string;
  itemType?: string;
  itemSubtype?: string;
  parentId?: string;
  pipelineMode?: string;
  planVersion?: number;
  integrationChildId?: string;
  blockedBy?: { itemId: string }[];
}

async function getItem(request: APIRequestContext, itemId: string): Promise<ItemJson> {
  const res = await request.post(backlogRpc("GetBacklogItem"), { headers: json, data: { itemId } });
  expect(res.ok(), await res.text()).toBeTruthy();
  return (await res.json()).item as ItemJson;
}

async function createEpic(request: APIRequestContext, title: string): Promise<string> {
  const res = await request.post(backlogRpc("CreateBacklogItem"), {
    headers: json,
    data: {
      title,
      itemType: "epic",
      skipTriage: true,
      acceptanceCriteria: [
        { index: 0, text: "the feature works", status: "pending" },
        { index: 1, text: "e2e: true", status: "pending" },
      ],
    },
  });
  expect(res.ok(), await res.text()).toBeTruthy();
  return (await res.json()).item.id as string;
}

async function createChild(
  request: APIRequestContext,
  epicId: string,
  title: string,
  itemSubtype: string,
  fileBoundaries: string[],
  dependsOn: string[] = [],
): Promise<string> {
  const res = await request.post(`${BASE_URL}/api/debug/backlog/mutate-create`, {
    headers: json,
    data: { title, parentId: epicId, itemSubtype, fileBoundaries, acCriteria: ["it works"], status: "ready" },
  });
  expect(res.ok(), await res.text()).toBeTruthy();
  const id = ((await res.json()) as { itemId: string }).itemId;
  for (const blocker of dependsOn) {
    const dep = await request.post(backlogRpc("AddBacklogItemDependency"), {
      headers: json,
      data: { blockerItemId: blocker, blockedItemId: id },
    });
    expect(dep.ok(), await dep.text()).toBeTruthy();
  }
  return id;
}

async function planEpic(request: APIRequestContext, epicItemId: string) {
  return request.post(backlogRpc("CreateEpicIntegrationChild"), { headers: json, data: { epicItemId, siblingItemIds: [] } });
}

test.describe("epic decomposition", () => {
  test.beforeAll(async ({ request }) => {
    await enableBacklogFeatureFlag(request);
    await setFlag(request, "epic_items_enabled", true);
  });

  test.afterAll(async ({ request }) => {
    await deleteBacklogItemsByTitlePrefix(request, [PREFIX, "Integration check: " + PREFIX]);
    await setFlag(request, "epic_items_enabled", false);
  });

  test.beforeEach(async ({ page }) => {
    await page.addInitScript(() => {
      localStorage.setItem("stapler-squad:backlog-onboarded", "true");
      localStorage.setItem("stapler-squad:onboarded", "true");
    });
  });

  test("epic is routed to the planner, decomposed, dispatched in order and closed via its integration child", async ({ page, request }) => {
    const stamp = Date.now();
    const epicTitle = `${PREFIX} ${stamp}`;
    const epicId = await createEpic(request, epicTitle);

    // The epic goes through the epic_planner stage, not normal triage.
    const epic = await getItem(request, epicId);
    expect(epic.itemType).toBe("epic");
    expect(epic.pipelineMode).toBe("epic_planner");
    expect(epic.planVersion).toBe(1);

    // The planner has not produced a valid plan yet: an empty decomposition is rejected.
    const empty = await planEpic(request, epicId);
    expect(empty.status()).toBe(400);
    expect((await getItem(request, epicId)).integrationChildId ?? "").toBe("");

    // Planner output: contract + tracer_bullet first, slices depend on the contract.
    const contract = await createChild(request, epicId, `${PREFIX} contract ${stamp}`, "contract", ["api/types"]);
    const tracer = await createChild(request, epicId, `${PREFIX} tracer ${stamp}`, "tracer_bullet", ["cmd/e2e"]);
    const slice = await createChild(request, epicId, `${PREFIX} slice ${stamp}`, "slice", ["feature/a"], [contract]);

    // Dispatch eligibility: only the first wave is unblocked.
    expect((await getItem(request, contract)).blockedBy ?? []).toHaveLength(0);
    expect((await getItem(request, tracer)).blockedBy ?? []).toHaveLength(0);
    expect((await getItem(request, slice)).blockedBy?.map((b) => b.itemId)).toEqual([contract]);

    // Plan accepted: exactly one integration child, parented to the epic.
    const planned = await planEpic(request, epicId);
    expect(planned.ok(), await planned.text()).toBeTruthy();
    const integrationId = ((await planned.json()).item as { id: string }).id;
    expect((await getItem(request, epicId)).integrationChildId).toBe(integrationId);
    const integration = await getItem(request, integrationId);
    expect(integration.parentId).toBe(epicId);
    expect(integration.itemSubtype).toBe("integration");
    expect(integration.blockedBy?.map((b) => b.itemId).sort()).toEqual([contract, tracer, slice].sort());

    // UI: Epic badge in the list, Children tab on the detail view.
    const backlogPage = new BacklogPage(page);
    await backlogPage.goto();
    await backlogPage.waitForItemCards();
    await expect(page.getByTestId("backlog-table-row").filter({ hasText: epicTitle }).getByTestId("epic-badge")).toBeVisible({ timeout: 20_000 });
    const detail = new BacklogItemDetailPage(page);
    await detail.openItemByTitle(epicTitle);
    const children = page.getByTestId("epic-children");
    await expect(children.getByTestId("epic-child-row")).toHaveCount(4);
    await expect(children.getByTestId("epic-child-subtype").filter({ hasText: "Contract" })).toHaveCount(1);
    await expect(children.getByTestId("epic-child-subtype").filter({ hasText: "Tracer bullet" })).toHaveCount(1);
    await expect(children.getByTestId("epic-concurrency")).toContainText("0/3 in-flight");
    await expect(children.getByTestId("epic-plan-version")).toContainText("Plan version 1");

    // Children finish in dependency order; the integration check then gates the epic.
    await transitionBacklogItemDirect(request, epicId, "review");
    await transitionBacklogItemDirect(request, contract, "done");
    await transitionBacklogItemDirect(request, tracer, "done");
    await transitionBacklogItemDirect(request, slice, "done");
    const blocked = await request.post(`${BASE_URL}/api/debug/backlog/mutate-transition`, {
      headers: json,
      data: { itemId: epicId, targetStatus: "done" },
    });
    expect(blocked.status()).toBe(500);
    expect(await blocked.text()).toContain("integration check is still pending");

    await transitionBacklogItemDirect(request, integrationId, "done");
    await transitionBacklogItemDirect(request, epicId, "done");
    expect((await getItem(request, epicId)).status).toBe("done");
  });

  test("a plan without a tracer-bullet child is sent back", async ({ request }) => {
    const stamp = Date.now();
    const epicId = await createEpic(request, `${PREFIX} no-tracer ${stamp}`);
    await createChild(request, epicId, `${PREFIX} lone contract ${stamp}`, "contract", ["api"]);

    const res = await planEpic(request, epicId);
    expect(res.status()).toBe(400);
    expect(await res.text()).toContain("tracer_bullet");
    expect((await getItem(request, epicId)).integrationChildId ?? "").toBe("");
  });
});
