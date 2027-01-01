# Roll out batched questions (`ask_owner`)

Plan: [`project_plans/review-queue-questions`](../../project_plans/review-queue-questions/implementation/plan.md). Every stage is off by default and applies without a restart.

## Do not start until

- [PR #2321](https://github.com/tstapler/stapler-squad/pull/2321) (submit and effects), the Review Queue page and redirect (plan tasks F, G) and the prompts (tasks H, E3) are merged and deployed. Without the first two, an agent can ask a question that nobody can answer.
- [`ask_effects.go`](https://github.com/tstapler/stapler-squad/pull/2321) no longer has `!interrupted || true`: at head `f8ca1908` it refuses a retry that a crash interrupted, instead of resuming it.
- `agent_wake_triggers` scope `tool:request_owner_action` is on. It is the agents' fallback when `stage:tool` is off.
- The browser you answer from is signed in. Waive, plan and close/retry answers are refused otherwise ([sign in](sign-in-through-a-trusted-proxy.md)).

## Flip order

Set scopes by name. Do **not** switch the global `ask_owner` toggle in Settings -> Features: it turns on `stage:ui` and `stage:tool` at once and leaves `stage:effects` off. Switching it off does not roll back either: an explicit scope value wins over the global one.

```bash
on() { ssq session update-feature-flag --name "$1" --scope "$2" --mutation FLAG_MUTATION_SET_ENABLED; }
on ask_owner stage:ui                            # 1. the "Needs you" group
on ask_owner stage:effects                       # 2. waive, approve and close answers apply
on agent_wake_triggers trigger:guidance_answered # 3. the asker is woken by the answer
on ask_owner stage:tool                          # 4. agents may ask
```

| After step | Check before the next one |
|---|---|
| 1 | Open `/review-queue` on a phone and a desktop: older pending questions show under "Needs you" and can be answered. `/owner-inbox` redirects. |
| 2 | Nothing can ask yet, so there is nothing to see. `ssq` prints the scope as enabled. |
| 4 | Have one session ask one batch. Check the push and Slack text, the `?ask=<id>` link, one Submit, the per-answer results, and that the asker wakes. |

Before step 4, take the baseline below, and check that existing installs received the new prompt text (seeded pipeline rows).

## What to watch

Log lines in `logs/staplersquad.log`:

| Line | Meaning |
|---|---|
| `[GuidanceRequest] ask effect left pending` | An answer was stored but its effect did not apply; a restart retries it |
| `[GuidanceRequest] could not record ask effect` | The effect's result was not stored |
| `[GuidanceRequest] refused to answer an ask` | Agent caller, or a browser that is not signed in |
| `ask_owner: could not withdraw the ask after a wake refusal` | A row is open whose asker will not be woken |

Success measure (plan "Asking less"): fewer questions per finished item, and about one submit per item. Run this just before step 4 and again two weeks after, against the live database (`sessions.db` in the live workspace directory, see [state isolation](../reference/state-isolation.md)):

```bash
sqlite3 -readonly <sessions.db> "WITH finished AS (
  SELECT item_id FROM backlog_status_events WHERE to_status='done'
  GROUP BY item_id HAVING max(created_at) >= datetime('now','-14 days'))
SELECT count(DISTINCT f.item_id) finished_items, count(g.id) submits,
  coalesce(sum(CASE WHEN g.id IS NULL THEN 0 WHEN g.ask_version>0 THEN json_array_length(g.ask_spec_json,'\$.questions') ELSE 1 END),0) questions
FROM finished f LEFT JOIN guidance_requests g ON g.item_id=f.item_id AND g.answered_at IS NOT NULL;"
```

Also watch the share of pending rows that are mirrored terminal dialogs: batching does not cover them.

## Roll back

```bash
ssq session update-feature-flag --name ask_owner --scope stage:tool --mutation FLAG_MUTATION_SET_DISABLED
```

Run the same command with `--scope stage:effects` or `--scope stage:ui` for the other stages.

- `stage:tool` off: agents get `flag_off` and are told by their prompt to use `request_owner_action`.
- Headless triage files its `questions` as one ask only at `stage:tool` (waive and close questions also need `stage:effects`); otherwise they stay in the triage result as question suggestions. A retriage never files a waive question, and a chat retriage files nothing.
- When triage files a new ask, that run neither auto-spawns the work session nor auto-approves the plan. Answering does not start the item (it is already `ready`): approve the plan and spawn the session yourself, or retrigger triage. Epic children are dispatched by the dequeue sweep, which this does not hold.
- `stage:effects` off: answers are still stored, but every effect is refused (waive, approve, close, keep, revise, retry). A refused effect is not applied when you turn the stage back on; ask again.
- `stage:ui` off: no new batched asks, and `/owner-inbox` works as before. Open batched rows are kept, so answer them **first**.
- Before rolling back the **binary**, submit every open batched entry (skipped questions become "Not now"). There is no cancel action for them, and an older binary reads each as a single short-answer question.

Retiring `request_owner_action` and `request_help` to the owner is a later, separate change, after a soak.
