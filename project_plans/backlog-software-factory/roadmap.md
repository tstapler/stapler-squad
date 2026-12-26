# Backlog software factory: roadmap

Written 2026-12-25 against `origin/main` at `d4ce89f28`.

**Goal:** an item goes from idea to merged PR cheaply and without babysitting. You are asked
only for decisions, asked once, in a form that takes seconds to answer.

**Marks:** ✔ = checked in source or live data. No mark = from a static code audit, confirm
before building. Sizes: **S** one agent session, **M** a few, **L** full SDD run.

## Baseline (30 days to 2026-12-25)

| Measure | Now | Target (proposed) |
|---|---|---|
| Merged items that needed no rework (10 of 22) | 45% | 65% |
| Backlog spend per merged item (all backlog spend, including triage and unmerged work, / 22; rebaseline after M1) | $24 | $15 |
| Median triage cost (item sessions with a recorded cost) | $1.60 | $0.80 |
| Median first request, work and review | ~70k tokens | 40k |
| Share of non-passing reviews that rework could not fix (owner or reviewer breakage) | ≥37% (16 of 43, hand-classified) | under 10% |
| Merged PRs later reverted or followed by a fix | not measured | measure first |
| Cost recorded on item sessions vs transcripts | $185 vs $533 | within 10% |
| Median time in `ready` | 22h | track |
| 90th percentile time in `pr_pending` | 22h | track |

Sources: `get_flow_summary`, the live `sessions.db`, and Claude transcripts priced at list
rates. Transcript attribution is by branch and prompt, so it is approximate.

## Design rules

1. **Stable first, variable last.** Protocol and tools form an identical prefix; item data follows it.
2. **Small prefix before clever caching.** First requests are 40% of work cache writes and 59% of
   review cache writes. Idle gaps over 5 minutes are only about 4% of work cache writes. ✔
3. **Warm for machines, cold for humans.** Waiting on review or CI: keep the session. Waiting on
   you: write a short handoff, end the session, start fresh on your answer.
4. **Code checks what code can check.** Build, test and lint run outside a model.
5. **Questions are data.** Every option has a typed effect the server applies and reports back.
6. **Change prompts only with a measurement.** Compare cost and pass rate before and after.
7. **Only you can grant exceptions.** Waiving a criterion or raising a budget needs your own
   authenticated action with each target named. An agent can propose it, never apply it.

## Target flow

```
idea → triage (flags anything only you can decide)
     → decision batch: questions + plan, one screen   ← you
     → work (lean profile, warm through review)
     → server gates (build, test, lint) → model review (gets the evidence)
     → merge when required checks pass                 (no approval step)
```

## Wave 0: stop the leaks

Small fixes, little design work. Do these first.

| ID | Fix | Evidence | Done when | Size |
|---|---|---|---|---|
| W0.1 | Point the `sonnet` alias at Sonnet 5.6 | ✔ `server/workflows/model_families.go` | Triage runs on 5.6; spot-check 10 results | S |
| W0.2 | Owner answers that waive must apply | ✔ `guidance_answerer.go` applies only an exact option; `verdict_escalation.go` asks about `flagged[0]` only | One answer waives several criteria; unmatched text says "not applied" | M |
| W0.3 | One criterion numbering everywhere | ✔ `get_backlog_item` prints `i+1`; the initial prompt prints 0-based `c.Index` | Same numbers in prompt, tool and `done-N` | S |
| W0.4 | Resumed headless calls keep model, system prompt and cost | ✔ `session/headless/caller.go` passes only `--resume`; done chunk has no cost | Resumed calls are pinned and priced | S |
| W0.5 | Autonomous driver gets its model pin | ✔ key `autonomous_fix-<id>` misses the exact match `autonomous_fix` | Driver calls run on the configured model | S |
| W0.6 | Diff-path re-review stops sharing history across items | `triage/headless_run.go` uses one `review` key | One session per item | S |
| W0.7 | Seeded `sdd` pipeline text reaches existing installs | ✔ seed never updates a row; the live row still says "wait a bit" and "ship anyway" | Versioned reseed that keeps your edits | S |
| W0.8 | `create_guidance_request` wakes its asker and notifies you | ✔ (live data) 66 of 79 agent requests have no asker; `tools_guidance.go` never sets it | Every request notifies; a waiting asker is woken (until Q6, then a fresh session starts) | S |
| W0.9 | One switch stops all auto-merge, and it trips when `main` goes red | ✔ auto-merge is enabled per PR in `backlog_lifecycle_pr.go` | Flipping it, or a red `main`, holds every backlog PR | S |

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
| Q5 | **Ask up front**: extend triage's existing open-question suggestions to owner-only and post-merge criteria, and batch them before work starts | No item reaches review with a known owner-only criterion | M |
| Q6 | While waiting, the agent finishes unblocked work, writes a handoff and exits | No session idles on a human | M |

Unanswered requests stay pending. Never default a waiver or a deletion.

## Wave 3: instructions

| ID | Change | Evidence | Size |
|---|---|---|---|
| I1 | One versioned source per stage; static protocol in the system prompt, item data after it | Item data precedes ~3K of static protocol (`pipeline/context.go`) | M |
| I2 | Resolve contradictions: subagents in triage (forbidden vs "run 4"), triage output schema (hours vs S/M/L), "ship anyway" vs "never ship around a criterion", nudges vs blocker routing | `session/headless/features.go`, `pipelinemode/prompt_sections.go` | M |
| I3 | In `sdd` mode, plan once: work uses triage's plan and does not rerun research, plan and validate | `pipeline_mode_seed.go` orders them in both stages | S |
| I4 | Give custom-mode reviewers the diff, criteria and verification notes | `engine.go` drops them for custom modes | S |
| I5 | Require verification notes in the review command; send failing criteria and evidence with the verdict | `verdict_steer.go` sends only the summary | S |
| I6 | Add missing rules: spend budget, delegate mechanical work to a cheap model, keep tool output small (asking and unmeetable criteria are already covered) | Absent from work and triage prompts | S |
| I7 | Replace polling instructions with wakes | "Poll or re-check" in `tools_guidance.go` | S |

## Wave 4: lean, cache-aware execution

| ID | Feature | Done when | Size |
|---|---|---|---|
| E1 | Launch profile per role: only the MCP servers, tools and skills it needs (the stapler-squad server alone registers ~73 tools) | First request at or below 40k | L |
| E2 | Trim always-loaded instructions (project `CLAUDE.md` is 44 KB) | Under 15 KB, detail moved to docs and skills | M |
| E3 | Warm or cold policy: steer the live session inside the cache window, otherwise fresh start from a handoff file | Respawn does not repeat exploration | M |
| E4 | Model routing: cheap by default, escalate on a failed review; compare cost per merged item, not per token | Routing is configurable per stage and measured on M4 | M |
| E5 | Scale triage to the item: skip or shorten it for well-specified items | Median triage cost under $0.80 (now $1.60) | S |
| E6 | Review gets a file list and reads the changes itself (replaces I4's inline diff) instead of a 40,000-byte cut diff (cut in 56 of 89 reviews ✔) | No "unverifiable" from truncation | M |

## Wave 5: run it as a factory

| ID | Feature | Done when | Size |
|---|---|---|---|
| F1 | Build, test and lint gate before model review, sandboxed with time, memory and network limits and no live state or credentials | A red build never reaches a model reviewer | L |
| F2 | Make merge-on-green dependable: every PR gets auto-merge, transient check failures rerun themselves, reverts and follow-up fixes are tracked | No green PR waits for a person | M |
| F3 | Calibrate quota gating (on here, but with no token budget it only reacts) | Queue pauses before the limit is hit | S |
| F4 | Turn cap review: 28 of 72 work sessions hit the cap of 30 ✔ (after M2) | Cap follows progress, with a hard ceiling on turns and spend | M |
| F6 | Label items by source; text from outside authors runs with least privilege | Outside text cannot change rules, credentials or CI settings | M |
| F5 | Weekly factory report: cost per merged item, first-pass rate, reverts, decisions waiting, top failure causes | Arrives without being asked | S |

## Order and dependencies

```
Wave 0 ──► Wave 1:  M1 → M2, M3;  M4 early
       ├─► Wave 2:  Q1 (+ W0.8) → Q2, Q3, Q4, Q5;  Q4 → Q6
       └─► Wave 3:  I1 first;  I2-I6 wait for M4 so their effect is measured
Wave 4:  needs M3 and M4;  E1 after Q4;  E3 after Q6
Wave 5:  F1, F2, F6 any time after Wave 0;  F4 after M2
```

M4 runs each replay item several times: ten single runs cannot show a small change in pass rate.

## Owner decisions (2026-12-25)

- **Scope:** work the roadmap and the existing open backlog together.
- **Where decisions reach you:** web inbox, phone push and Slack.
- **Merging:** every PR merges once required checks pass. This is what happens today: the
  pipeline turns on auto-merge for each PR it opens, and `main` requires `bazel`,
  `bazel-coverage` and `pr-guards`.
- **Pace:** four work items at a time.
- **Accepted risk:** unattended merges include changes to CI, prompts and approval rules, and
  work started from text other people wrote in this public repo. W0.9 and F6 limit the damage.
- **Still open:** the default spend per item before it stops and asks.

## Not proposed again (already shipped)

Waivers and reviewer-proposed waivers, plan reject and send-back with feedback, durable
guidance requests with 1-4 structured questions, triage cost ceiling, triage model setting,
quota-aware gating, durable wakes, auto-merge, cost ceilings on first headless calls.
