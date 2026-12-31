# Requirements: questions in the Review Queue

**Date**: 2026-12-29. **Backlog item**: 903cb6d5-20f8-4b5a-8e35-e02f2be031d7.
**Gate**: the owner approves the plan before any implementation.

## Owner ask (verbatim intent)
- The owner inbox should be part of the review queue.
- The questions UX needs iteration; there must be a way to type free-form input.
- Questions are often dumb and repetitive; batch them as multiple-choice items.
- Give agents more dynamic UI/UX to ask with, perhaps the A2UI protocol.

## Direction the owner approved
1. One "Needs you" section in the Review Queue; `/owner-inbox` redirects there.
2. One card per item or session, one Submit. Each question: choices, a recommended default, a comment box. Question kinds: single, multi, free text, waive-criterion, approve/revise a plan.
3. One agent tool `ask_owner` replacing `request_owner_action` and `create_guidance_request`, with optional context (markdown, diff, links).
4. Rendering via A2UI v1.0 (`@a2ui/react`) with a small catalog of our own components. The server validates payloads against the catalog. Effects (waive, approve, close, retry) are applied only by the server from typed answers, never from agent-authored action names.
5. Fewer questions: agents batch, give a default, and do not ask what policy settles.

**Superseded 2026-12-29**: item 4 (A2UI) was dropped after the trial; see `implementation/plan.md` D1.

## Existing decisions that bind this work
- Questions reach the owner by web inbox, phone push and Slack.
- `project_plans/backlog-software-factory/roadmap.md` rows Q1, Q3, Q4, Q5.
- `project_plans/attention-inbox-consolidation/decisions/ADR-001`: `ReviewQueuePanel` stays the durable list; the tray is transient.
- `project_plans/review-queue-revamp/`: dense layout behind flags; mobile and desktop are both required.
- Rollout flags are live-settable through the feature-flag service, never env vars.

## Measured baseline (2026-12-29, live instance, ListAllPendingGuidanceRequests)
- 50 pending: 16 owner-action (all on done or archived items), 34 mirrored AskUserQuestion across 14 sessions, created Oct to Dec.
- Waivers are asked one criterion per request (up to 4 per item, which is also the pending cap).
- The Owner Inbox renders only the agent's option buttons.

Fixes for stale rows (840343de) and missing free text (855cd616) are queued separately; the plan assumes they land.
