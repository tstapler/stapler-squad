# Backlog software factory: roadmap

Written 2026-12-25 against `origin/main` at `d4ce89f28`.

**Goal:** an item goes from idea to merged PR cheaply and without babysitting. You are asked
only for decisions, asked once, in a form that takes seconds to answer.

**Marks:** ✔ = checked in source or live data. No mark = from a static code audit, confirm
before building. Sizes: **S** one agent session, **M** a few, **L** full SDD run.

## Baseline (30 days to 2026-12-25)

| Measure | Now | Target (proposed) |
|---|---|---|
| Merged with no rework | 45% | 65% |
| Backlog spend per merged item (rough: $533 / 22) | $24 | $15 |
| Median first request, work and review | ~70k tokens | 40k |
| Reviews that rework could not fix (owner or reviewer breakage) | ≥16 of 43 non-passing | 0 repeats per item |
| Cost recorded on item sessions vs transcripts | $185 vs $533 | within 10% |
| Time in `ready` / slowest 10% of PR waits | 22h median / 22h | track, no target yet |

Sources: `get_flow_summary`, the live `sessions.db`, and Claude transcripts priced at list
rates. Transcript attribution is by branch and prompt, so it is approximate.

## Design rules

1. **Stable first, variable last.** Protocol and tools form an identical prefix; item data follows it.
2. **Small prefix before clever caching.** First requests are 40% of work cache writes and 59% of
   review cache writes. Idle gaps over 5 minutes are only about 4% of work cache writes. ✔
3. **Warm for machines, cold for humans.** Waiting on review or CI: keep the session. Waiting on
   you: write a short handoff, end the session, start fresh on your answer.
4. **Code checks what code can check.** Build, test and lint run in the server, not in a model.
5. **Questions are data.** Every option has a typed effect the server applies and reports back.
6. **Change prompts only with a measurement.** Compare cost and pass rate before and after.

## Target flow

```
idea → triage (flags anything only you can decide)
     → decision batch: questions + plan, one screen   ← you
     → work (lean profile, warm through review)
     → server gates (build, test, lint) → model review (gets the evidence)
     → merge by risk tier                              ← you, for risky tiers only
```

## Wave 0: stop the leaks

Small fixes, no design work. Do these first.

| ID | Fix | Evidence | Done when | Size |
|---|---|---|---|---|
| W0.1 | Point the `sonnet` alias at Sonnet 5.6 | ✔ `server/workflows/model_families.go` | Triage runs on 5.6; spot-check 10 results | S |
| W0.2 | Owner answers that waive must apply | ✔ `guidance_answerer.go` applies only an exact option; `verdict_escalation.go` asks about `flagged[0]` only | One answer waives several criteria; unmatched text says "not applied" | M |
| W0.3 | One criterion numbering everywhere | ✔ `get_backlog_item` prints `i+1`; the initial prompt prints 0-based `c.Index` | Same numbers in prompt, tool and `done-N` | S |
| W0.4 | Resumed headless calls keep model, system prompt and cost | ✔ `session/headless/caller.go` passes only `--resume`; done chunk has no cost | Resumed calls are pinned and priced | S |
| W0.5 | Autonomous driver gets its model pin | ✔ key `autonomous_fix-<id>` misses the exact match `autonomous_fix` | Driver calls run on the configured model | S |
| W0.6 | Headless review stops sharing history across items | `triage/headless_run.go` uses one `review` key | One session per item | S |
| W0.7 | Seeded `sdd` pipeline text reaches existing installs | ✔ seed never updates a row; the live row still says "wait a bit" and "ship anyway" | Versioned reseed that keeps your edits | S |
| W0.8 | Questions wake their asker and notify you | `tools_guidance.go` never sets the asker | Every request notifies; the asker is woken | S |

Already filed and related: `b216e38a` (cold-restored work session sits idle).

## Wave 1: see cost, and cap it

| ID | Feature | Done when | Size |
|---|---|---|---|
| M1 | Record usage for every backlog session, including work and subagents, from transcripts | Item total within 10% of transcript pricing | M |
| M2 | Per-item budget that pauses and asks (today `cost_budget_threshold_usd` only logs) | Over-budget item stops and raises a decision | M |
| M3 | Flow dashboard shows cost, cache-read share and first-request size per stage | `compare_flow_windows` covers cost | M |
| M4 | Replay set of ~10 finished items to test prompt and model changes | One command reports pass rate and cost | M |

M1 comes before M2: a budget built on today's figures would not fire.

## Wave 2: decisions that take seconds

Today: 1-4 structured questions exist, but answers are one string, context is clamped plain
text, the plan shows only as a file path, and three overlapping ask tools compete with
`AskUserQuestion`.

| ID | Feature | Done when | Size |
|---|---|---|---|
| Q1 | **Decision request**: several questions, markdown and diff context, a recommended option, typed effects (approve, revise, waive criteria, close, retry), optional comment on any choice | Each button states what it will do, then reports what it did | L |
| Q2 | **Plan review screen**: rendered plan, comments on a section or line, approve or send back with all comments | You review a plan without opening a file. Extends the unshipped part of `plan-approval-ux` | L |
| Q3 | **One inbox** for every pending decision, batched per item, usable on a phone, with Slack or push | No decision lives only on an item page | M |
| Q4 | **One agent tool** (`ask_owner`, `submit_plan`) replacing `request_owner_action`, `create_guidance_request` and owner-facing `request_help` | Prompts name one way to ask | M |
| Q5 | **Ask up front**: triage marks criteria that need you or can only be checked after merge, and batches the questions before work starts | No item reaches review with a known owner-only criterion | M |
| Q6 | While waiting, the agent finishes unblocked work, writes a handoff and exits | No session idles on a human | M |

Unanswered requests should stay pending. Never default a waiver, merge or deletion.

## Wave 3: instructions

| ID | Change | Evidence | Size |
|---|---|---|---|
| I1 | One versioned source per stage; static protocol in the system prompt, item data after it | Item data precedes ~3K of static protocol (`pipeline/context.go`) | M |
| I2 | Resolve contradictions: subagents in triage (forbidden vs "run 4"), triage output schema (hours vs S/M/L), "ship anyway" vs "never ship around a criterion", nudges vs blocker routing | `session/headless/features.go`, `pipelinemode/prompt_sections.go` | M |
| I3 | Plan once: the work session uses triage's plan and does not rerun research, plan and validate | `pipeline_mode_seed.go` orders them in both stages | S |
| I4 | Give custom-mode reviewers the diff, criteria and verification notes | `engine.go` drops them for custom modes | S |
| I5 | Require verification notes in the review command; send failing criteria and evidence with the verdict | `verdict_steer.go` sends only the summary | S |
| I6 | Add missing rules: when to ask, when a criterion is unmeetable, budget, delegate mechanical work to a cheap model, keep tool output small | Absent from work and triage prompts | S |
| I7 | Replace polling instructions with wakes | "Poll or re-check" in `tools_guidance.go` | S |

## Wave 4: lean, cache-aware execution

| ID | Feature | Done when | Size |
|---|---|---|---|
| E1 | Launch profile per role: only the MCP servers, tools and skills it needs (the stapler-squad server alone registers ~73 tools) | First request at or below 40k | L |
| E2 | Trim always-loaded instructions (project `CLAUDE.md` is 44 KB) | Under 15 KB, detail moved to docs and skills | M |
| E3 | Warm or cold policy: steer the live session inside the cache window, otherwise fresh start from a handoff file | Respawn does not repeat exploration | M |
| E4 | Model routing: cheap by default, escalate on a failed review; compare cost per merged item, not per token | Routing is configurable per stage and measured on M4 | M |
| E5 | Scale triage to the item: skip or shorten it for well-specified items | Median triage cost under $0.80 (now $1.60) | S |
| E6 | Review reads changed files itself instead of a 40,000-byte cut diff (cut in 56 of 89 reviews ✔) | No "unverifiable" from truncation | M |

## Wave 5: run it as a factory

| ID | Feature | Done when | Size |
|---|---|---|---|
| F1 | Server-run build, test and lint gate before model review | A red build never reaches a model reviewer | L |
| F2 | Merge by risk tier (auto-merge exists): low-risk merges itself, the rest asks in the inbox | Tiers are explicit and audited | M |
| F3 | Turn on quota gating (exists, off by default) and durable wakes (behind flags) | Queue pauses and resumes on quota by itself | S |
| F4 | Turn cap review: 28 of 72 work sessions hit the cap of 30 ✔ | Cap follows progress, not a fixed count | M |
| F5 | Weekly factory report: cost per merged item, first-pass rate, decisions waiting, top failure causes | Arrives without being asked | S |

## Order and dependencies

```
Wave 0 ──► Wave 1 (M1 → M2; M4 early, it guards Waves 3 and 4)
       ├─► Wave 2 (Q1 → Q2, Q3, Q4; Q5 needs Q4)
       └─► Wave 3 (I1 first) ──► Wave 4 (E1, E2 need M3 to prove savings)
Wave 5: F1 any time after Wave 0; F2 needs F1 and Q3
```

## Decisions for you

1. **Where should decisions reach you:** web inbox only, Slack, phone push, or a mix?
2. **What may merge without you?** For example docs, tests and dependency bumps only.
3. **Default budget per item** before it stops and asks.
4. **Is Wave 2 ahead of Wave 1?** Feedback UX is what you feel daily; cost tracking is what
   proves the savings. This plan runs them in parallel after Wave 0.

## Not proposed again (already shipped)

Waivers and reviewer-proposed waivers, plan reject and send-back with feedback, durable
guidance requests with 1-4 structured questions, triage cost ceiling, triage model setting,
quota-aware gating, durable wakes, auto-merge, cost ceilings on first headless calls.
