# Plan: epic-item-decomposition

**Date**: 2026-11-30
**plan_version**: 1

## Overview

Implement epic item decomposition in four sequential phases. Each phase is independently shippable behind a feature flag (`epic_items_enabled`). Phases 1-2 are prerequisite schema + planner; phases 3-4 add the smart dispatch and re-plan loop.

## Rollout

`epic_items_enabled` is off by default. Keep it off until the owner enables it.

---

## Phase 1 — Schema and proto

### 1.1 Add fields to `backlog_item` schema
File: `session/ent/schema/backlog_item.go`

New fields (all optional / nullable with defaults):
- `item_type string` — `""` treated as `"task"`, `"epic"` enables epic behavior
- `item_subtype string` — `""`, `"contract"`, `"tracer_bullet"`, `"slice"`, `"integration"`
- `parent_id uuid` (nullable FK, self-referential) — child → epic
- `plan_version int` default 1
- `plan_log string` (nullable, JSON text) — append-only `[{version,reason,changed_children,timestamp}]`
- `needs_split bool` default false
- `epic_concurrency_cap int` default 3
- `epic_budget_tokens int64` nullable

Run `go run -mod=mod entgo.io/ent/cmd/ent generate --feature sql/upsert ./session/ent/schema`.

### 1.2 Extend proto
File: `proto/session/v1/backlog.proto`

- Add `item_type`, `item_subtype`, `parent_id`, `plan_version`, `plan_log`, `needs_split` to `BacklogItem` message.
- Add `epic_concurrency_cap`, `epic_budget_tokens` to `CreateBacklogItemRequest`.
- Add `ListEpicChildrenRequest` / `ListEpicChildrenResponse` RPC.
- Run `make proto-gen`.

### 1.3 Registry
Run `make registry-generate` and commit changed feature JSON.

---

## Phase 2 — Planner pipeline stage

As built, 2.1 and 2.2 differ: there is no seeded pipeline mode. Triage of an `item_type=epic` item uses the planner prompt in code (`pipeline.BuildEpicPlannerPrompt`).

### 2.1 Epic planner pipeline mode
New function `EnsureEpicPlannerPipelineMode` in `session/pipelinemode/pipeline_mode_seed.go`.

Fields:
- `triage_prompt_template`: decomposition prompt instructing the agent to call `create_backlog_item` for each child (with `item_subtype`, `file_boundaries`, `acceptance_criteria`, `depends_on`), and finally `create_epic_integration_child`.
- `done_command_template`: shell command that validates required subtypes (contract+tracer_bullet present, no dependency cycles, `integration_child_id` set).
- `review_prompt_template`: review prompt for the planner session.

### 2.2 Route `item_type=epic` to planner stage
File: `server/services/backlogsvc/backlog_service_triage.go`

In `claimAndSpawnCandidate`, if `item.ItemType == "epic"` and `item.PlanVersion == 1` and no children exist yet, attach the `epic_planner` pipeline mode before spawning the session.

### 2.3 Auto-create integration child after planner done
File: `session/backlog/chains/firer.go` or a new `session/backlogstore/epic_planner_done.go`

On epic's `triage → review` transition (planner session done), call `CreateEpicIntegrationChild` automatically if `integration_child_id` is not yet set.

### 2.4 MCP tool: `list_epic_children`
Exposes `ListEpicChildrenRequest` so the planner session (and the UI) can read back created children.

---

## Phase 3 — Topological dispatch with file-overlap and concurrency cap

### 3.1 Per-epic concurrency cap in `DequeueNextQueuedItems`
File: `server/services/backlogsvc/backlog_service_triage.go` (around line 845)

After the existing `blocked_by_dependency` check, add:
```
countInProgress := s.storage.CountEpicChildrenInProgress(ctx, candidate.ParentID)
if countInProgress >= epic.EpicConcurrencyCapOrDefault() {
    setStuck(candidate, "blocked_by_epic_cap")
    continue
}
```
New query: `session/backlogstore/epic_queries.go:CountEpicChildrenInProgress`.

### 3.2 File-overlap block
After concurrency cap check:
```
if s.epicFileOverlapConflict(ctx, candidate) {
    setStuck(candidate, "blocked_by_file_overlap")
    continue
}
```
Implementation in `server/services/backlogsvc/epic_overlap.go`:
- Fetch `file_boundaries` for all in-progress siblings of `candidate.ParentID`.
- Intersect with `candidate.FileBoundaries`; block if non-empty.
- Reuse `integration_attribution.go`'s file-set intersection helper.

### 3.3 Auto-advance on child done
File: `session/backlog/chains/firer.go` (or `backlogsvc/epic_child_done_hook.go`)

Existing chain-firer fires when a done-transition occurs. For epic children, also call `s.dequeueEpicChildren(ctx, epic)` to immediately re-evaluate siblings.

---

## Phase 4 — Re-plan loop and escalation

### 4.1 Trigger `needs_split` on rework cap hit
File: `session/backlog/reviewgate/gate.go` (near line 665, `notifyReworkCapHit`)

When `item.ParentID != nil && rework_count >= item.EpicNeedsSplitThresholdOrDefault(2)`, set `needs_split = true` on the item and publish a `NeedsSplit` event on the epic.

### 4.2 Re-plan loop
New handler `server/services/backlogsvc/epic_replan.go`:

- Subscribes to `NeedsSplit` and `DiscoveredFrom` events on epic children.
- Serialized via a per-epic mutex (`map[string]*sync.Mutex` keyed by epic ID) stored in BacklogService.
- Increments `plan_version`, appends a `plan_log` entry, spawns a new planner session on the epic with the updated context (which children finished, which needs_split).
- Max `plan_version` cap (default 10) triggers escalation instead of another re-plan.

### 4.3 Escalation paths
Using existing `GuidanceRequest` on the epic item:

| Trigger | Guidance question |
|---|---|
| Criteria ambiguity (second occurrence) | "Child X cannot determine done: &lt;criteria&gt;. Please clarify." |
| Dependency cycle detected on add | "Re-plan would introduce a cycle involving: &lt;items&gt;. How should this be resolved?" |
| Budget exceeded (`epic_budget_tokens`) | "Epic has consumed N tokens (budget: B). Continue, increase budget, or stop?" |
| Unattributable integration failure | "Integration check failed; could not attribute to a specific child. Please review." |

Escalation pauses `DequeueNextQueuedItems` for the epic's children while guidance is pending.

---

## Phase 5 (V1 scope) — UI

### 5.1 Children tab on epic item detail
File: `web-app/src/components/backlog/`

- New `EpicChildrenTab.tsx` using `ListEpicChildren` RPC.
- Shows child items with status, subtype badge, `plan_version`, last `plan_log` entry.
- Concurrency-cap indicator: "2/3 in-flight".
- Read-only for V1 (no interactive graph editor).

### 5.2 Epic badge in backlog list
Add "Epic" badge to `BacklogItemCard.tsx` when `item_type == "epic"`.

---

## Implementation order and sequencing

| Step | Phase | Category | Estimate |
|---|---|---|---|
| Schema fields + ent generate | 1 | backend | 3h |
| Proto changes + make proto-gen | 1 | backend | 2h |
| Epic planner pipeline mode seed | 2 | backend | 4h |
| Route epic to planner stage | 2 | backend | 3h |
| Auto-create integration child on planner done | 2 | backend | 2h |
| `list_epic_children` MCP tool + RPC | 2 | backend | 2h |
| `CountEpicChildrenInProgress` query + cap filter | 3 | backend | 3h |
| File-overlap block in dequeue | 3 | backend | 3h |
| Auto-advance siblings on child done | 3 | backend | 2h |
| `needs_split` trigger on rework cap | 4 | backend | 2h |
| Re-plan loop + plan versioning | 4 | backend | 5h |
| Escalation via GuidanceRequest | 4 | backend | 3h |
| Children tab UI + epic badge | 5 | frontend | 4h |
| Unit + e2e tests | all | test | 6h |

**Total estimated cost**: ~44h of engineering (not wall-clock; re-plan loop and tests are the heavyweight items).

---

## Adversarial review

**Concern 1 — Re-plan + dispatch race**: a re-plan could add a new child item between `DequeueNextQueuedItems`'s scan of siblings and the actual spawn. Mitigation: re-plan holds a per-epic write lock that also gates dequeue's read of the epic's children; the same lock already needed for the concurrency cap.

**Concern 2 — `file_boundaries` accuracy**: if the planner hallucinate tight boundaries but a child session edits outside them, the file-overlap check creates false negatives (concurrent dispatch proceeds incorrectly). Mitigation: file_boundaries is advisory for dispatch ordering, not a correctness guarantee; integration child catches cross-slice breakage.

**Concern 3 — Plan log growth**: JSONB append in SQLite requires a read-modify-write. For deeply re-planned epics (many re-plans), this could grow large. Mitigation: cap `plan_log` at 50 entries; prune oldest entries on overflow (keep first + last N).

**Concern 4 — Planner prompt quality**: the entire feature's value rests on the planner session producing correct `depends_on` edges and `file_boundaries`. If the prompt produces a star DAG (everything depends on the contract child) or no edges at all, topological dispatch degrades to serial. Mitigation: `done_command_template` validation must check for meaningful structure; consider a plan review step before dispatch begins.

**Concern 5 — Self-referential FK performance**: `parent_id` FK on `backlog_item` creates a self-join; `CountEpicChildrenInProgress` and `ListEpicChildren` both need `WHERE parent_id = ?`. Add an index on `parent_id` in the ent schema.
