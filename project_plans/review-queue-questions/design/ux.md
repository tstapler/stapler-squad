# "Needs you": three mockups

Open `mockups.html`. The top bar switches variant, phone frame (390x844), theme and empty state. Screenshots are in `screenshots/`. Content is invented; nothing calls a server.

| | A Cards | B Split | C Guided |
|---|---|---|---|
| Shape | Item cards stacked above the queue, one open | List left, questions and context right; phone: list, then full screen | Banner in the queue, then one question per screen and a check step |
| Context | Above the questions | Beside them (desktop), above (phone) | Below each question |
| Good at | Smallest change; answers in place | Matches the dense master-detail layout; context visible while choosing | Phone thumbs; hard to miss a question |
| Cost | Long cards; on the phone the footer hides much of the card | Two layouts to build; the phone list adds a tap | Most taps; slow to compare the four waivers |

Common to all: one Submit per item; unanswered questions stay waiting; the footer says what Submit will do; the result lists what each answer did; "Bump xterm" shows a failed effect.

## Recommendation
**B.** It reuses the structure already chosen for the dense queue (`review-queue-revamp/design/mockups/r1-structure/decision.md`), so "Needs you" is a lane in one sequence, not a second inbox. Borrow C's check step only for items with irreversible effects, if the footer summary proves too easy to skim. B depends on the dense layout, which is behind a flag; the legacy layout would need A or nothing.

## Proposed rules (please confirm)
- Recommendations are preselected only for harmless, reversible choices. Waive, approve and close need a tap or "Accept all recommended", then Submit.
- Typed text never waives, approves or closes. The UI says so while typing and again in the result.

## Open UX risks
- "Accept all recommended" plus Submit can waive several criteria in two taps, on the agent's advice.
- The mockup says waive and close cannot be undone from here. Whether an undo exists or should be built is not checked.
- Agent-written labels may be long or slanted. The effect line under each option should come from the server, not the agent.
- Drafts live in memory only here. The real build must keep them across reload and device switch.
- Not drawn: a question changing while you type, offline, answered elsewhere, Slack and push entry, the `/owner-inbox` redirect, 50-item volume.
- Result wording about delivery ("a new session starts") is assumed, not verified against server behaviour.
- Not tested: screen reader, real phone, on-screen keyboard over the sticky footer, axe.
