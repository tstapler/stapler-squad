# Roll out batched questions (`ask_owner`)

Plan: [`project_plans/review-queue-questions`](../../project_plans/review-queue-questions/implementation/plan.md). Every stage is off by default and applies without a restart.

## Do not start until

- [PR #2321](https://github.com/tstapler/stapler-squad/pull/2321) (submit and effects), the Review Queue page and redirect (plan tasks F, G) and the prompts (tasks H, E3) are merged and deployed. Without the first two, an agent can ask a question that nobody can answer.
- The browser you answer from is signed in. Waive, plan and close/retry answers are refused otherwise ([sign in](sign-in-through-a-trusted-proxy.md)).

## Flip order

Set scopes by name. Do **not** switch the global `ask_owner` toggle in Settings -> Features: it turns on `stage:ui` and `stage:tool` at once and leaves `stage:effects` off.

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

Success measure (plan "Asking less"): fewer questions per finished item, and about one submit per item. Compare two weeks before step 4 with two weeks after, against the live database (`sessions.db` in the live workspace directory, see [state isolation](../reference/state-isolation.md)):

```bash
sqlite3 -readonly <sessions.db> "SELECT count(*) submits,
  sum(CASE WHEN g.ask_version>0 THEN json_array_length(g.ask_spec_json,'\$.questions') ELSE 1 END) questions,
  count(DISTINCT g.item_id) items
FROM guidance_requests g JOIN backlog_items b ON b.id=g.item_id
WHERE b.status='done' AND g.answered_at >= datetime('now','-14 days');"
```

Also watch the share of pending rows that are mirrored terminal dialogs: batching does not cover them.

## Roll back

```bash
ssq session update-feature-flag --name ask_owner --scope stage:tool --mutation FLAG_MUTATION_SET_DISABLED
```

- `stage:tool` off: agents get `flag_off` and are told by their prompt to use `request_owner_action`.
- `stage:effects` off: answers are still stored, but every effect is refused (waive, approve, close, keep, revise, retry). A refused effect is not applied when you turn the stage back on; ask again.
- `stage:ui` off: no new batched asks, and `/owner-inbox` works as before. Open batched rows are kept, so answer them **first**.
- Before rolling back the **binary**, submit every open batched entry (skipped questions become "Not now"). There is no cancel action for them, and an older binary reads each as a single short-answer question.

Retiring `request_owner_action` and `request_help` to the owner is a later, separate change, after a soak.
