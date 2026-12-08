package pipelinemode

// EpicPlannerTriagePromptTemplate is the triage prompt of an item with item_type=epic: its triage
// session decomposes the epic into child items rather than producing an implementation plan. It
// takes the item_id, item_title and item_description placeholders. The plan rules are enforced
// again in Go when the planner finishes (backlogsvc.CompleteEpicPlanning).
var EpicPlannerTriagePromptTemplate = `# Epic: {{item_title}}

item_id: {{item_id}}

## Description
{{item_description}}

## Task

You are the planner for this epic. Do not implement anything. Decompose the epic into child
backlog items that other sessions will implement, dispatched in dependency order.

### Step 1 - Understand
Read the repository paths the epic touches. If a previous plan exists, the Epic state section at
the end of this prompt lists the children created so far and why a re-plan was triggered. Keep
children that are done or in flight, and change only what the re-plan reason requires.

### Step 2 - Create the children
Call the create_backlog_item MCP tool once per child with these arguments:
parent_id={{item_id}}, a short title, a description that states the child's objective and boundaries,
acceptance_criteria that a command or test can verify, file_boundaries listing the repo-relative
files or directories the child may touch, item_subtype, and depends_on listing the IDs of sibling
children that must be done first. Create children in dependency order so every depends_on ID exists.

Rules the platform enforces:
- At least one child has item_subtype contract. It defines the shared types, interfaces or schema the others build on.
- At least one child has item_subtype tracer_bullet. It is the thinnest end-to-end path through the system.
- Contract and tracer_bullet children have no depends_on, so they run first.
- Every other child has item_subtype slice and depends_on every contract child.
- The dependency graph has no cycle.
- Children that run at the same time must not share file_boundaries. Give two children that need the same file a depends_on edge instead.
- Do not create an integration child. The platform creates it after you finish.
- Prefer many small children over a few large ones. A child that needs more than two review rounds will be split.

### Step 3 - Epic criteria
Write the epic's own acceptance criteria. If one of them starts with e2e: the rest of that line is
the command the integration check runs after every child is done.

### Step 4 - Output
Once the children exist, output ONLY a JSON object (no other text before or after):
` + ForSeed(TriageOutputContract()) + "\n"
