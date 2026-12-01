package pipelinemode

// epic_planner_seed.go: boot-time, idempotent seed for the "epic_planner" PipelineMode. An item
// with item_type=epic is routed to this mode instead of the default triage stage: its triage
// session decomposes the epic into child items rather than producing an implementation plan.

import (
	"context"
	"errors"
	"fmt"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/stagecfg"
)

// EpicPlannerPipelineModeSlug is the slug of the seeded planner pipeline mode.
const EpicPlannerPipelineModeSlug = "epic_planner"

// EnsureEpicPlannerPipelineMode creates the "epic_planner" row if no row with that slug exists.
// Like EnsureDefaultSDDPipelineMode it never updates an existing row, so an operator's edit
// survives restarts, and a lost create race counts as success.
func EnsureEpicPlannerPipelineMode(ctx context.Context, repo stagecfg.PipelineModeRepository) error {
	if repo == nil {
		return nil
	}
	if _, err := repo.GetBySlug(ctx, EpicPlannerPipelineModeSlug); err == nil {
		return nil
	} else if !errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("EnsureEpicPlannerPipelineMode: GetBySlug: %w", err)
	}
	input := EpicPlannerPipelineModeInput()
	if err := ValidatePipelineModeContent(contentFieldsOf(input)); err != nil {
		return fmt.Errorf("EnsureEpicPlannerPipelineMode: seed content failed validation (a bug in EpicPlannerPipelineModeInput): %w", err)
	}
	if _, err := repo.Create(ctx, input); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			return nil
		}
		return fmt.Errorf("EnsureEpicPlannerPipelineMode: Create: %w", err)
	}
	log.Info("[PipelineEngine] seeded the epic_planner pipeline mode")
	return nil
}

func contentFieldsOf(in stagecfg.PipelineModeCreateInput) PipelineModeContentFields {
	return PipelineModeContentFields{
		Slug: in.Slug, ValidateSlug: true,
		StatusCommandTemplate: in.StatusCommandTemplate, DoneCommandTemplate: in.DoneCommandTemplate,
		FailCommandTemplate: in.FailCommandTemplate, ReviewCommandTemplate: in.ReviewCommandTemplate,
		ShipCommandTemplate: in.ShipCommandTemplate, HelpCommandTemplate: in.HelpCommandTemplate,
		TriagePromptTemplate: in.TriagePromptTemplate, ReviewPromptTemplate: in.ReviewPromptTemplate,
		InitialPromptTemplate: in.InitialPromptTemplate,
	}
}

// EpicPlannerPipelineModeInput is the seed content. It reuses the sdd mode's command and review
// templates (an epic never gets a work session) and replaces the triage prompt with the
// decomposition prompt. The plan rules in the done template are enforced again in Go when the
// planner finishes (backlogsvc.CompleteEpicPlanning), so a planner that ignores them is sent back.
func EpicPlannerPipelineModeInput() stagecfg.PipelineModeCreateInput {
	in := defaultSDDPipelineModeInput()
	in.Slug = EpicPlannerPipelineModeSlug
	in.Name = "Epic planner"
	in.Description = "Routes an epic item to a planner session that decomposes it into child items " +
		"(contract and tracer-bullet first, then slices) instead of triaging it as one unit of work."
	in.DoneCommandTemplate = epicPlannerDoneCommandTemplate
	in.TriagePromptTemplate = epicPlannerTriagePromptTemplate
	return in
}

const epicPlannerDoneCommandTemplate = `Before you finish planning epic {{item_id}}, check the plan against these rules.
Call the list_backlog_items MCP tool with parent_id={{item_id}} to read your children back.
At least one child must have item_subtype contract and at least one must have item_subtype tracer_bullet.
Contract and tracer_bullet children must have no depends_on. Every slice child must depend on every contract child.
The dependency graph must have no cycle. The platform re-checks these rules when you finish and sends the plan back if one fails.
`

var epicPlannerTriagePromptTemplate = `# Epic: {{item_title}}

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
