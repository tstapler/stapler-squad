# Plan: batched questions in the Review Queue (`ask_owner`)

**Status**: approved by the owner 2026-12-29 (D1-D5 as recommended). Code references are to 970df6652; nothing here has been run.
**Inputs**: `../requirements.md`, `../research/a2ui-trial.md`, `../design/{mockups.html,ux.md}`.

## Decisions (approved)
| # | Decision | Recommendation |
|---|---|---|
| D1 | A2UI (replaces direction item 4) | No. The trial: works, but +~105 KiB gzip (+409 KB minified vs a ~49 KB growth allowance), pre-1.0, no server work saved |
| D2 | Layout: A cards, B split, C guided | B in the dense layout, with A's card as the legacy-layout fallback |
| D3 | Preselect recommendations | Only harmless, reversible ones; never waive, approve or close |
| D4 | Skipping a question | Every question gets an answer; "Not now" is one. Submit closes the whole row and nothing is applied for a skipped question |
| D5 | Require a signed-in browser for waive and approve | Yes: owner-only actions need the signed-in browser (tracked as its own backlog item) |

## Data model
One row is one batch. New `guidance_request` columns with defaults, so old rows need no backfill: `ask_version`, `ask_spec_json`, `ask_spec_hash` (coalescing key, replacing `question_text` for new rows), `ask_answers_json`, `ask_effects_json` (`pending|applied|refused` plus reason), `context_json` (redacted markdown, diff, links).
- Old-reader columns: `question_text` = title, type `short-answer`, source `agent_mcp`, `answer` = server summary.
- Answers and pending effects are written in one conditional update; a startup pass finishes pending effects.
- Legacy answer paths reject or skip new rows, so a plain string cannot bypass validation or be parsed as a directive.
- Domain type with a validating constructor in `session/domain/ask_spec.go`.
- A row is answered exactly once (the existing `answered_at IS NULL` guard), so there is no partly answered state; `ask_effects_json` is a list with one status per question. The answered wake fires as today, with new wording (below).
- Coalescing: at most one open new-format row per (scope, scope_key) — the item, or the session when there is no `item_id` — whatever its hash or asker; a second call returns it. `ask_spec_hash` is only for rejecting already-answered questions. The legacy `question_text` match excludes `ask_version > 0`, and the pending cap counts new rows separately.

## Agent tool
`ask_owner { item_id?, title, context?{markdown,diff,links}, questions[1..8]{ id, kind: single|multi|text|waive_criterion|plan_review|item_disposition, prompt, why?, options?, recommended?, criterion?, evidence? } }`
- The agent sends no effect names, action labels or button text. The server writes the choices and effect lines for waive, plan and disposition. Unknown fields are rejected.
- One open ask per item or session (see coalescing above), so rework sessions cannot stack cards.
- `request_help` to the owner also folds in; plan approval requests are the `plan_review` kind. Work, triage and planner sessions may call it; effect kinds need a linked, verified identity.
- The answer wake says to read the request; it does not inline answers (today's wake truncates at 1000 runes).
- `get_guidance_request` returns typed answers, comments and effect results.

## Asking less
- Rejected at ask time: criteria already done or waived; a criterion the owner chose to keep while its text is unchanged (needs a new `owner_kept_text_hash` on the criterion); any question identical to one answered on this item with the same inputs (answered rows keep their hash).
- Triage asks owner-only and post-merge criteria up front, in one batch (roadmap Q5).
- What policy settles stays prompt guidance; it is not enforced.
- Success measure: questions asked per finished item, and submits per item (target: one), read from stored rows for two weeks before and after.

## Effects
Server registry keyed by (stored kind, server-resolved target, owner's choice). Each handler re-checks at apply time: criterion text hash for waive, plan content hash for approve (defined in wave 0: which plan files, how hashed), item status for close/retry. Approve and reject go through `BacklogService.ApprovePlan`/`RejectPlan`, never a storage write, so their checks and dispatch still run. A stale target is reported as failed with "ask me again". Typed text never applies an effect. `SubmitAsk` applies the same caller check as `AnswerGuidanceRequest`, and refusals are audited. `stage:effects` is not turned on until the signed-in-owner item (c71bf4d4) is done.

## UI
"Needs you" group in the Review Queue: one entry per item, else per session; one Submit; comment box on every choice; "Accept all recommended" (skips waive, approve and close); a footer saying what Submit will do; a per-answer result list. With `stage:ui` on, `/owner-inbox` redirects; off, it stays as today. Drafts are kept in local storage (not shared between devices).

Older-format rows (including the server's own escalations, which stay in the old format in this version) render as one-question cards submitted through the old path. An entry holding several rows submits them one by one and reports each result. Other surfaces that answer questions (item and session panel, notification inline buttons) show new rows as "Answer in Review Queue" and offer no input. Context markdown loads no remote images, and links are limited to http and https.

If an item-scoped asker has ended, the answer is written to the item's activity log for the next session.

Without A2UI, "dynamic" means these question kinds plus attached context; agents cannot invent layouts. `plan_review` has no per-line comments in this version and replaces the separate Plan Reviews entry only for plans asked through it. Mirrored terminal dialogs appear with their own send button or "Open session", since only some shapes can be typed into a pane. Extends `GuidanceQuestionForm.tsx`. All targets follow the mobile touch-target test being built on `fix/review-queue-mobile-touch-targets`.

## Phone push and Slack
Built from the typed spec: title, question count, numbered prompts (title and prompts redacted and truncated) and a link to `/review-queue?ask=<id>`.

## Rollout
Live flag `ask_owner`, default off: `stage:ui`, then `stage:effects`, then `stage:tool` (tool and prompt text), so nothing can ask for an effect that is not applied. The tool refuses effect kinds while effects are off. Flag off stops new writes; existing rows stay answerable. Old tools stay until prompts have soaked, then become adapters and are removed. Prompts are compiled constants and cannot follow the flag, so they say: use `ask_owner`; if it is unavailable or reports the flag off, use `request_owner_action`. Check that existing installs receive the new prompt text (seeded pipeline rows), and the live values of `agent_wake_triggers`. Before a binary rollback, cancel open new-format rows.

## Contracts fixed in wave 0
Later tasks build only against these: domain types and validating constructor; the choice values per kind (`waive|keep`, `approve|revise`, `close|retry`, plus `not_now`); server-written labels and effect lines; the server-resolved target and its stale-check hash, with one canonical hash function; `SubmitAsk` request, answer and effect-result messages (with an `Unimplemented` stub so the build passes); new columns carried through `domain/guidance_request_data.go`, `guidanceRequestToData` and `guidanceRequestToProto`; `owner_kept_text_hash` on the criterion with its store writer.

## Tasks
| Wave | Task | Main files |
|---|---|---|
| 0 | Contracts above, schema, proto, flag | `session/domain/`, `session/ent/schema/`, `proto/session/v1/guidance_request.proto`, `server/services/guidance/guidance_request_service.go`, `server/services/flagsvc/` |
| 1 | A store | `session/guidancestore/`, `session/storage_guidance.go` |
| 1 | B cards with fixtures, both layouts | `web-app/src/components/needs-you/`, `components/guidance/GuidanceQuestionForm.tsx` |
| 2 (A) | C submit, effects, answer wake wording (points to the request, inlines nothing) | `server/services/guidance/ask_submit.go`, `ask_effects.go`, answerer files, `server/wakes/sources_guidance.go` and its facts adapter |
| 2 (A) | D MCP tool | `server/mcp/tools_ask_owner.go`, identity gate, tool goldens |
| 2 (A) | E notifications and inline actions | `server/services/notify/`, `server/push/subscriber.go`, `server/services/notifyactions/` |
| 2 (A) | E2 other surfaces and reads | `components/guidance/GuidanceRequestPanel.tsx`, `components/ui/notification-actions/`, `server/mcp/backlogtools/tools_guidance.go` |
| 3 (B,C) | F page integration | `app/review-queue/`, `QueueDenseChrome.tsx`, `queue/useQueueSequence.ts`, `lib/api/guidanceApi.ts` |
| 3 (F) | G redirect | `routes.tsx`, delete `app/owner-inbox/`, nav and registry files |
| 3 (D) | H prompts and goldens | `session/pipelinemode/prompt_sections.go`, `session/backlog/pipeline/`, `server/mcp/backlogtools/tools_backlog.go` |
| 3 (C,D) | E3 triage up-front questions: a `questions` field in the headless triage output, server creates the ask | `session/headless/features.go`, `backlog_service_triage.go` |
| 4 | e2e, soak, flag flips, retire old tools | `tests/e2e/` |

## Tests
Concurrent double submit; effect refused on a stale target; crash between answer and effect; legacy path, inline buttons and panel against a new row; coalescing and cap with mixed rows; each flag stage and rollback; old rows in "Needs you"; the redirect; push and Slack text; phone viewport with keyboard open over the sticky footer; accessibility.

## Depends on (queued separately; wave 1 starts after 855cd616 and 5487ffe1, which touch the same form)
Stale-question cleanup (840343de), free-text field (855cd616), mirrored-answer delivery (5487ffe1).

## Risks
- Batching does not cover mirrored terminal dialogs, the larger share of today's pending rows (34 of 50); cleanup and prompts steering agents to `ask_owner` carry that.
- A batch mixing effects can partly fail; results are reported per question.
- An ended session cannot be woken; its answers are saved for later.
