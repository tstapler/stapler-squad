# FreeDuet — whole product
Source: https://github.com/MarcoDeliaBot/freeduet @ 0598c74 · Licence: MIT ([README.md:64](https://github.com/MarcoDeliaBot/freeduet/blob/0598c74/README.md)) · Surfaces: web, desktop, mobile, cli, chat-app (Slack/Teams via OpenTag, SMS), api, voice

Path convention: `openbot/...` is the server/app/agent tree; top-level paths are the repo root. Line numbers are from the checkout at 0598c74. "read-in-code" means the file header or the cited lines were read; "claimed-in-docs" means the README or docs say it and the code was not checked further.

## Journeys

### freeduet.start-local-install — Start FreeDuet on your own computer
- category: setup
- user: maintainer or a new user on a Linux/WSL2 machine with Docker
- surface: cli
- trigger: cloning the repo and running the start script
- steps: 1. `cp .env.example .env` 2. `bash scripts/start.sh` 3. open `http://localhost:3010` 4. optionally `docker compose exec -it agent-freeduet claude` to sign in
- result: app, team and one computer per member start; `start.sh` writes local secrets into `.env` and writes `FREEDUET_INTELLIGENCE` (`off` unless all three Intelligence settings exist)
- failure cases: a server started without the `FREEDUET_INTELLIGENCE` line refuses to start and says so (README.md:177)
- evidence: read-in-code (README.md:169-177; `scripts/start.sh` exists at root); behaviour claimed-in-docs
- source: README.md:177, scripts/start.sh
- distinctive: no API key needed; the first start generates per-installation tokens and the database password

### freeduet.connect-claude-plan — Connect your Claude plan on the web page
- category: setup
- user: the person (administrator of the installation)
- surface: web
- trigger: Connect your AI page `/settings/connect`
- steps: 1. choose Claude 2. start sign-in (returns an authorize URL) 3. paste the `code#state` the browser shows 4. finish; or cancel
- result: connected status; the sign-in stays in a Docker volume that only the Claude Code CLI reads
- failure cases: a wrong paste returns `{ error }`; cancel route exists (openbot/server/src/freeduet/claude-sign-in-routes.ts:1-7)
- evidence: read-in-code
- source: openbot/server/src/freeduet/claude-sign-in-routes.ts:1-7, openbot/app/src/routes/_authed/settings/connect.tsx
- distinctive: FreeDuet never reads the subscription credential; the member's engine is the Claude Code login

### freeduet.sign-in-exact-address — Sign in only with listed addresses
- category: setup
- user: the person and anyone they allow
- surface: web, mobile
- trigger: opening the app from another device or a tunnel
- steps: 1. request sign-in 2. the address must be on the exact-address list
- result: access is by exact address, not by domain
- failure cases: the list is exact addresses, because a domain-wide rule would admit every account on a public domain such as gmail.com (openbot/server/src/freeduet/signin-allowlist.ts header)
- evidence: read-in-code (header); "not run on a real installation" claimed-in-docs (README.md:223)
- source: openbot/server/src/freeduet/signin-allowlist.ts:header
- distinctive: `SIGNIN_ALLOWED_EMAIL_DOMAINS` is explicitly rejected as too broad

### freeduet.pair-phone-or-browser — Pair a phone or another browser with a one-time code
- category: setup
- user: the person at the computer and their phone
- surface: web, mobile
- trigger: `POST /api/pairings/code` from a paired computer browser
- steps: 1. on the computer browser ask for a code (valid two minutes) 2. enter it on the phone 3. the phone's `POST /api/pairings/redeem` gets its own revocable token
- result: each paired browser has its own token; a phone cannot make a second pairing
- failure cases: a `device` pairing cannot request a code, so a stolen phone cannot pair another; expired code
- evidence: read-in-code (openbot/server/src/auth/browser-pairing-routes.ts:1-12); live pairing on 16 Nov 2026 claimed-in-docs (README.md:223)
- source: openbot/server/src/auth/browser-pairing-routes.ts:1-12
- distinctive: a computer must make the code; a phone cannot escalate

### freeduet.remote-answer-once — An unpaired signed-in browser answers ordinary approvals once
- category: decide
- user: the person, away from the computer
- surface: web
- trigger: an approval request opened while the browser is remote
- steps: 1. see the full request 2. answer `allow_once` or `deny` 3. anything that is the person's to do, a rule, or a change to what members may do is refused
- result: ordinary request answered once; the rest stays pending for the computer
- failure cases: a request that cannot be classified stays pending; the person is told why and where to answer (openbot/server/src/approvals/remote-answer.ts:1-11)
- evidence: read-in-code
- source: openbot/server/src/approvals/remote-answer.ts:1-11
- distinctive: the answer is rechecked with the built-in safety check at the moment of answering

### freeduet.engines-page-admin — Set each member's engine chain on the Engines page
- category: setup
- user: administrator at the computer
- surface: web
- trigger: `/admin/engines`
- steps: 1. view each engine and its state 2. set a member's chain with automatic or ask-first 3. set plan cap, masking, usage view; check Claude
- result: chain saved
- failure cases: Engines changes refused unless the request comes from this machine's loopback with no proxy or tunnel headers (openbot/server/src/freeduet/at-the-computer.ts:1-12)
- evidence: read-in-code (routes: openbot/server/src/freeduet/engines-routes.ts `GET /`, `PUT /members/:id`, `PUT /plan-cap`, `GET /usage`, `POST /claude/check`, `PUT /masking`; at-the-computer.ts header); status "built, not yet run live" claimed-in-docs (README.md:76)
- source: openbot/server/src/freeduet/engines-routes.ts, openbot/server/src/freeduet/at-the-computer.ts:1-12, openbot/app/src/routes/_authed/admin/engines.tsx
- distinctive: "at the computer" check reads the socket peer, not a header, and rejects proxy headers
- not verified: the order, pin and off controls are not built yet per README.md:76

### freeduet.engine-failover — When one engine hits a limit or fails, the next takes over and says so
- category: recover
- user: the person in a chat
- surface: web, chat-app
- trigger: an engine fails or reaches its limit during a turn
- steps: 1. the router tries the next engine in the member's chain 2. the conversation says which engine answered
- result: turn continues on the next engine
- failure cases: engine_notices.py:434 covers a run with no person in it when no allowed engine is left (its wording is cut off in the header); the switch at a limit was not seen live (README.md:196)
- evidence: read-in-code (engine_router.py:126 comment, engine_notices.py:434); live status claimed-in-docs (README.md:196)
- source: openbot/agent-freeduet/freeduet/engine_router.py:126, openbot/agent-freeduet/freeduet/engine_notices.py:434
- distinctive: a paid API engine joins the chain only if the person switches it on, with a monthly cap; a daily cap is a tenth of it (README.md:18)

### freeduet.local-model-engine — Run a member on a local model
- category: setup
- user: the person with a local model server
- surface: web
- trigger: an Ollama or llama.cpp endpoint added on the Engines page
- steps: 1. add the key-free local entry 2. put it in a member's chain
- result: real member turns ran twice (7 and 8 Dec 2026) per README
- failure cases: off by default
- evidence: claimed-in-docs (README.md:77, :163); code not read beyond the engines route list
- source: README.md:163, README.md:77, docs/ENGINES.md
- distinctive: the local engine is off by default and not the first engine

### freeduet.start-chat-web — Start a chat with Iris or a member in the web app
- category: start
- user: the person
- surface: web
- trigger: `/channel/new` or a member in the roster
- steps: 1. open the roster 2. pick Iris or type `@` to mention a member 3. write the request 4. send
- result: the turn runs in that member's conversation
- failure cases: when a channel gives `permittedIds`, mention options are limited to those agents (openbot/app/src/components/channels/composer/triggers.ts:8-11 header)
- evidence: read-in-code (triggers.ts header; route file names); send path not traced further
- source: openbot/app/src/components/channels/composer/triggers.ts:8-11, openbot/app/src/routes/_authed/_app/channel/new.tsx, openbot/app/src/routes/_authed/_app/channel/$channelId.tsx
- distinctive: the `@` mention is a real trigger; the `/` command list is a placeholder (see freeduet.slash-commands)

### freeduet.slash-commands — Type `/` for commands
- category: other
- user: the person
- surface: web
- trigger: typing `/` in the composer
- steps: 1. type `/` 2. a list is shown
- result: the list is placeholder text, not served commands
- failure cases: nothing runs; the list stands in until the channel serves its own prompts
- evidence: read-in-code (openbot/app/src/components/channels/composer/sources.ts:1-6 header says "Placeholder slash commands ... nothing serves them to the browser yet")
- source: openbot/app/src/components/channels/composer/sources.ts:1-6
- distinctive: a gap between the UI and the server; flagged as such in code

### freeduet.group-chat — Chat with several members in one group
- category: start
- user: the person
- surface: web
- trigger: `/group/new`
- steps: 1. create a group 2. add members 3. post a request; members answer in the group turn
- result: group thread with the members' answers
- failure cases: not explored in depth (group turn and permissions not read)
- evidence: route names only (openbot/server/src/channels/group.ts `GET`, `POST`, `DELETE`); read-in-code limited to routes
- source: openbot/server/src/channels/group.ts, openbot/app/src/routes/_authed/_app/group/new.tsx
- distinctive: "group turn" is mentioned in openbot/agent-freeduet/freeduet/earlier_messages.py:78

### freeduet.chat-slack-teams — Talk to the team from Slack or Microsoft Teams
- category: start
- user: the person
- surface: chat-app
- trigger: `/api/delivery/slack/start` or `/teams/start`, then a Slack or Teams message
- steps: 1. start the link (OpenTag) 2. a Slack/Teams message reaches `POST /api/delivery/opentag/agent` 3. the shared secret is checked, then the sender context, then the person's delivery binding
- result: a bound sender talks to their own Bot in their own thread
- failure cases: an unbound sender is told how to link; nothing runs (openbot/server/src/delivery/opentag-agent.ts:header)
- evidence: read-in-code (openbot/server/src/delivery/routes.ts:139-141, :299; opentag.ts and opentag-agent.ts headers); README says Slack/Teams via OpenTag (README.md:118)
- source: openbot/server/src/delivery/opentag.ts:header, openbot/server/src/delivery/opentag-agent.ts:header
- distinctive: owner is decided by the delivery binding, never by message text
- not verified: no live Slack/Teams run recorded by this analysis

### freeduet.approve-in-chat-app — Approve a write from Slack or Teams
- category: decide
- user: the person
- surface: chat-app
- trigger: the member's write needs a card
- steps: 1. OpenTag sends a `confirm_write` interrupt 2. the person answers in Slack or Teams
- result: the write proceeds or is declined
- failure cases: not explored past the interrupt contract
- evidence: read-in-code (openbot/server/src/delivery/opentag.ts:header, the `__opentag_interrupt_id__` contract)
- source: openbot/server/src/delivery/opentag.ts:header
- distinctive: the approval card is reused across channels through OpenTag's interrupt contract

### freeduet.sms-link-and-chat — Link a phone number and chat by SMS
- category: setup
- user: the person
- surface: chat-app (sms)
- trigger: `POST /api/delivery/sms/start` then `/sms/confirm`
- steps: 1. enter an E.164 phone number 2. Twilio sends a verification 3. confirm the code 4. texts to the Twilio number reach `POST /api/delivery/sms` (signature checked)
- result: the number is bound to the person; replies go out by SMS
- failure cases: "SMS is not configured on this deployment" when Twilio is absent (openbot/server/src/delivery/routes.ts:142-146); invalid Twilio signature returns 401 (routes.ts:333-335); opt-out keywords are handled by Twilio, the app stays quiet (openbot/server/src/delivery/twilio.ts:header)
- evidence: read-in-code
- source: openbot/server/src/delivery/routes.ts:142-160, :333-335, openbot/server/src/delivery/twilio.ts:header
- distinctive: the app records STOP but never sends a second reply

### freeduet.morning-brief — Read the day's brief when you open the app
- category: alerted
- user: the person
- surface: web
- trigger: first open of the day
- steps: 1. the browser sends its local date 2. a brief is committed with a claim 3. it is delivered even if the browser closes
- result: one brief per day
- failure cases: the claim key needs a valid local date (openbot/server/src/channels/morning-brief.ts:header)
- evidence: read-in-code
- source: openbot/server/src/channels/morning-brief.ts:header, openbot/shared/morning-brief.ts:header
- distinctive: a brief is a turn the Bot starts itself, declared once in shared code

### freeduet.check-in-and-suggestions — Background check-ins and suggestions from read-only research
- category: alerted
- user: the person
- surface: web
- trigger: the proactive engine, at most every 15 minutes and at least once a day
- steps: 1. a Bot reads the person's connected apps 2. forms memories and suggestions 3. the person accepts or dismisses a suggestion
- result: suggestions in `/api/proactive/suggestions`; most check-ins record nothing
- failure cases: writes are refused by the read-only boundary enforced where tools are dispatched (openbot/server/src/proactive/restriction.ts:header); sharing private content needs the owner's allow (openbot/server/src/proactive/private-share.ts:header)
- evidence: read-in-code
- source: openbot/server/src/proactive/engine.ts:header, openbot/server/src/proactive/restriction.ts:header, openbot/server/src/proactive/types.ts:header, openbot/server/src/proactive/routes.ts:header
- distinctive: the read-only rule is enforced at tool dispatch, not in the prompt

### freeduet.ask-iris-delegate — Ask Iris; she hands the job to the right member
- category: steer
- user: the person
- surface: web, chat-app
- trigger: a request in a colleague's field (cooking, mail, purchases)
- steps: 1. the person writes to Iris 2. Iris calls `message_bot` with the colleague's id 3. a hop is queued and claimed by any replica 4. the colleague's turn is run through the platform runner and recorded in the conversation 5. the answer comes back to Iris as a relay
- result: one reply in the conversation, with the member named
- failure cases: addressing another Bot needs a `bot` grant (openbot/server/src/freeduet/hub-grants.ts:2-6); a stuck hand-off gets a notice (freeduet.colleague-quiet-notice)
- evidence: read-in-code (openbot/agent-freeduet/freeduet/iron_rule.py:48 `HANDOFF_TOOL = "message_bot"`; openbot/server/src/agents/handoff-delivery.ts:1-12; openbot/server/src/agents/handoff-runner.ts:1-11)
- source: openbot/server/src/agents/handoff-delivery.ts:1-12, openbot/server/src/agents/handoff-runner.ts:1-11, openbot/agent-freeduet/freeduet/iron_rule.py:48
- distinctive: the colleague's run goes through the platform's own runner, so its turn is stored like any other (handoff-delivery.ts:1-12)

### freeduet.iron-rule-hand-off — Iris cannot write a colleague's job herself
- category: review
- user: the person
- surface: web
- trigger: Iris's own long answer to a request that belongs to a colleague's field
- steps: 1. the server drops Iris's first reply 2. asks her once more with a fixed note 3. shows the second turn only
- result: the second turn either hands off (`message_bot`) or the person sees the first reply with one fixed line
- failure cases: the rule does not fire for an approval card, a tool call, a question, a status question, or a person who asks Iris to answer ("rispondi tu") (openbot/agent-freeduet/freeduet/iron_rule.py:8-30)
- evidence: read-in-code (iron_rule.py:8 "THE RULE")
- source: openbot/agent-freeduet/freeduet/iron_rule.py:1-30
- distinctive: a rule in code, not a paragraph in the prompt; it holds whatever engine runs Iris (iron_rule.py:1-6)

### freeduet.colleague-words-reach-you — A colleague's own words reach the person who asked
- category: review
- user: the person
- surface: web
- trigger: a hand-off completes
- steps: 1. the colleague writes its answer 2. the server carries it home to the asker
- result: the person sees the colleague's text, not only the summary
- failure cases: none recorded in the header
- evidence: read-in-code (openbot/server/src/freeduet/handoff-answers.ts:header, D330)
- source: openbot/server/src/freeduet/handoff-answers.ts:header
- distinctive: a relay summary is not the only record of a colleague's answer

### freeduet.hand-off-done-when — Each hand-off states what counts as done
- category: steer
- user: the person and the receiving member
- surface: web
- trigger: a member hands work to another
- steps: 1. the handing member writes one "done when" sentence 2. the receiving member reads it 3. the person sees it under the hand-off
- result: a visible completion test on each job
- failure cases: not explored past the header
- evidence: read-in-code (openbot/shared/handoff-done-when.ts:header, docs/design/handoff-done-when.md)
- source: openbot/shared/handoff-done-when.ts:header
- distinctive: the member who hands the job over writes the completion test, and the receiver reads it

### freeduet.colleague-quiet-notice — A stuck colleague gets one line in the conversation
- category: recover
- user: the person
- surface: web
- trigger: a hand-off shows no sign of life for `STUCK_AFTER_MS`
- steps: 1. the server decides "stuck" in one place 2. a single plain line is written in the conversation that asked
- result: the person knows the colleague has gone quiet
- failure cases: only one line per hand-off (openbot/server/src/freeduet/stuck-notice.ts:header)
- evidence: read-in-code
- source: openbot/server/src/freeduet/stuck-notice.ts:header, openbot/server/src/freeduet/work-status.ts:header
- distinctive: the notice is written by the server, not by a model

### freeduet.who-is-working — See which hand-offs are running, waiting or done
- category: watch
- user: the person
- surface: web
- trigger: `/team-dashboard` or the work-status feed
- steps: 1. open Team dashboard 2. read counts of hand-offs, the running and the waiting
- result: read-only counts drawn from this installation's own rows
- failure cases: the hop queue is swept after a day, so the dashboard keeps its own counts (openbot/server/src/freeduet/team-dashboard.ts:header)
- evidence: read-in-code (header; `GET /` in work-status-routes.ts); route `/team-dashboard` in app/src/routes/_authed/_app/team-dashboard.tsx
- source: openbot/server/src/freeduet/team-dashboard.ts:header, openbot/server/src/freeduet/work-status-routes.ts
- distinctive: counts are read-only and kept apart from the queue

### freeduet.whiteboard-and-notebook — Read a member's plan and its notebook
- category: watch
- user: the person
- surface: web
- trigger: a hand-off starts (whiteboard) or a task finishes (notebook)
- steps: 1. the colleague writes its plan, parts and status on a whiteboard 2. after a task it keeps one note 3. the person reads and may delete notes
- result: visible plan and memory per member, stored in the member's workspace `.ai/`
- failure cases: the person can delete one or all notes (openbot/server/src/freeduet/notebook.ts:header, notebook-routes.ts `DELETE`)
- evidence: read-in-code (headers)
- source: openbot/server/src/freeduet/whiteboard.ts:header, openbot/server/src/freeduet/notebook.ts:header, openbot/server/src/freeduet/notebook-routes.ts
- distinctive: a member reads three notes before the next task (notebook.ts:header, D446)

### freeduet.take-back-control — Stop every member's work in one control
- category: recover
- user: the person
- surface: web
- trigger: "Take back control"
- steps: 1. press the control 2. all members' work for the person pauses at once 3. read `paused` and `pausedAt`
- result: a single stop for all members
- failure cases: the status is read at `GET /api/freeduet/take-back-control`
- evidence: read-in-code (openbot/server/src/freeduet/take-back-control-routes.ts:1-7); how each runner honours the pause not traced (handoff-runner.ts imports `BOT_PAUSED_REASON`)
- source: openbot/server/src/freeduet/take-back-control-routes.ts:1-7
- distinctive: one control for every member, not a per-chat stop

### freeduet.offer-file-download — A member offers a file to download
- category: review
- user: the person
- surface: web
- trigger: a member makes an Excel (Penny), Word (Wren), PDF or other file
- steps: 1. the member calls `offer_file` 2. the file is shown with a Download card
- result: the person downloads the file
- failure cases: only the names in `OFFER_FILE_NAMES` count (openbot/server/src/agents/handoff-delivery.ts:59-62); the file is not sent anywhere
- evidence: read-in-code (handoff-delivery.ts:59; openbot/server/src/freeduet/handoff-files.ts); README says built, not run live (README.md:215)
- source: openbot/server/src/agents/handoff-delivery.ts:59, openbot/server/src/freeduet/handoff-files.ts
- distinctive: the file is offered by name only if the tool is on the server's list (handoff-delivery.ts:59)

### freeduet.approval-card — Approve, allow once, always allow or deny an action
- category: decide
- user: the person
- surface: web, chat-app
- trigger: a write that needs a card
- steps: 1. the card names the action 2. the person picks `allow_once`, `allow_always` or `deny`; the type also has `handled` (openbot/server/src/approvals/types.ts:11-15)
- result: the action runs or stops
- failure cases: not traced past the decision route's signature (approvals/routes.ts:209)
- evidence: read-in-code (openbot/server/src/approvals/types.ts:11-15; routes.ts:209 `POST /:id/decision`; openbot/app/src/components/approvals/approval-card.tsx, inline-approval.tsx)
- source: openbot/server/src/approvals/types.ts:11-15, openbot/server/src/approvals/routes.ts:209, openbot/app/src/components/approvals/approval-card.tsx
- distinctive: an `allow_always` decision becomes a rule (see freeduet.saved-rules)

### freeduet.payments-words-floor — The fixed rule holds payments, credentials and security settings
- category: decide
- user: the person
- surface: web
- trigger: an action whose words match a payment, credential or security setting
- steps: 1. the words are matched in 12 languages 2. the action asks the person 3. a reviewer only judges what the words miss
- result: the person decides every payment, password and security setting
- failure cases: a payment worded in another way can get past (README.md:201; safety-words.ts covers EN/IT in policy.ts and ten other languages, D131)
- evidence: read-in-code (openbot/server/src/approvals/safety-words.ts:1-12; openbot/server/src/approvals/policy.ts:404 `safetyRequirement`); failure case claimed-in-docs (README.md:201)
- source: openbot/server/src/approvals/safety-words.ts:1-12, openbot/server/src/approvals/policy.ts:404
- distinctive: matches words, not intent; the README is explicit that it misses phrasings

### freeduet.reviewer-model-check — A reviewer model checks sends, bookings and deletions
- category: review
- user: the person
- surface: web, chat-app
- trigger: a write that is not a words-floor match and is not in a read-only list
- steps: 1. the reviewer reads the action against what the person typed 2. it asks the person unless it is clearly what they asked
- result: an approval card or a pass
- failure cases: a routine or a remote session keeps the reviewer's step (openbot/server/src/approvals/service.ts:549 comment); a fixed reason exists for text too long to review (policy.ts:327-342); README says switching review off turns it off, except that a computer command is still read once (README.md:18, :62)
- evidence: read-in-code (policy.ts:534 `reviewable`; service.ts:515-549)
- source: openbot/server/src/approvals/policy.ts:327-342, :534; openbot/server/src/approvals/service.ts:515-549
- distinctive: reviewer's reason is written in the person's language (service.ts:271)

### freeduet.always-ask-cases — Four things always ask, whatever the person switched on
- category: decide
- user: the person
- surface: web, chat-app
- trigger: a write by a run nobody watched, or a change to what runs unattended
- steps: 1. a routine, a trigger or a hand-off started by one asks 2. creating or changing a routine or trigger asks even in your own chat 3. the card decides
- result: the person sees a card
- failure cases: the four cases hold even with Full access on (openbot/server/src/freeduet/always-ask.ts:1-14)
- evidence: read-in-code (header)
- source: openbot/server/src/freeduet/always-ask.ts:1-14
- distinctive: the reviewer is not trusted to stand in for a person when no one is watching

### freeduet.saved-rules — Save a rule so the same action is not asked again
- category: setup
- user: the person (per member or team-wide)
- surface: web
- trigger: "Always allow" on a card, or the rules page
- steps: 1. choose a behaviour: allow, pre_approved, ask or hand_off 2. optionally add a team rule 3. edit or delete the rule
- result: the rule applies to that bot and tool
- failure cases: always-ask cases are described as holding "whatever the person switched on" (always-ask.ts:1-14), so a saved rule is not expected to skip them (inferred from that header, not from a rule test); deleting a rule is `DELETE /rules/:id`
- evidence: read-in-code (openbot/server/src/approvals/routes.ts:124 `POST /rules`, :135 `PATCH /rules/:id`, :159 `POST /team/rules`, :235 `DELETE /rules/:id`; types.ts:22-27)
- source: openbot/server/src/approvals/routes.ts:124-240, openbot/server/src/approvals/types.ts:22-27
- distinctive: a team rule can be set by an admin and kept as a cap on personal rules

### freeduet.team-approval-settings — Admin sets team-wide approval rules
- category: setup
- user: administrator
- surface: web
- trigger: `/admin/approvals`
- steps: 1. enforce the automatic reviewer 2. turn custom rules on or off 3. set a cap on host commands
- result: team-wide limits apply to every member
- failure cases: not traced past the route's input schema
- evidence: read-in-code (openbot/server/src/approvals/routes.ts:145-157 `PATCH /team`, field names `enforceAutoReview`, `customRulesEnabled`, `hostCommandsCap`)
- source: openbot/server/src/approvals/routes.ts:145-157
- distinctive: admin-only controls for the reviewer itself

### freeduet.host-commands — Commands on your own computer: ask, allow or never
- category: decide
- user: the person
- surface: web
- trigger: a member runs a shell command on the person's computer
- steps: 1. a read-only command in a fixed list runs without a card (D243) 2. a publish or DNS command always asks (D412) 3. other commands go to the reviewer, then a card
- result: the command runs or asks
- failure cases: anything the parser does not understand is "no", so it goes the normal way (read-only-command.ts:header); a publish script name without "deploy" or "publish" gets past the list (publish-commands.ts:header)
- evidence: read-in-code (routes.ts:25 `hostCommands`; read-only-command.ts:header; publish-commands.ts:header)
- source: openbot/server/src/approvals/routes.ts:25, openbot/server/src/approvals/read-only-command.ts:header, openbot/server/src/freeduet/publish-commands.ts:header
- distinctive: a parser that refuses rather than classifies; the list is explicit about its limits

### freeduet.full-access — Let one member act without cards
- category: setup
- user: the person (per member)
- surface: web
- trigger: Full access switch for one member
- steps: 1. choose "Full access without payments" or "Full access" 2. confirm once 3. the member acts without cards except the always-ask cases
- result: the member sends, signs, books and deletes without asking; a payment asks unless it is "Full access"
- failure cases: routines, check-ins and remote sessions still ask; a password or security setting the words find still asks (docs/FULL_ACCESS.md; full-access.ts:1-10)
- evidence: read-in-code (openbot/server/src/freeduet/full-access.ts:1-10; routes `GET /`, `PUT /` in full-access-routes.ts); behaviour not run live (README.md:229-230)
- source: openbot/server/src/freeduet/full-access.ts:1-10, docs/FULL_ACCESS.md
- distinctive: "Full access" can spend money with no amount limit until v0.4 caps exist

### freeduet.mail-standing-rule — A standing mail rule runs by itself
- category: schedule
- user: the person
- surface: web, chat-app
- trigger: the person says, in their own words, what to do with mail
- steps: 1. the rule is made only through the mailbox gate by a member's tool 2. it runs on each new mail 3. the person sees it on `/mail-rules` and can switch it on, off or delete it
- result: mail is labelled, archived, marked read, or moved to Spam or the Bin
- failure cases: there is no route that creates a rule (openbot/server/src/plugins/route-groups/mail-rules.ts:4); README limits the rule to label, archive, mark read, or move to Spam or the Bin (README.md:18)
- evidence: read-in-code (mail-rules.ts:4, :17, :22); a standing rule ran live on 16 Nov 2026 per README.md:18
- source: openbot/server/src/plugins/route-groups/mail-rules.ts:4-22
- distinctive: a standing rule is the one case in the README where mail acts with no card; the rule is set in the person's own words

### freeduet.settings-in-chat — Ask a member to change a setting, with Undo
- category: setup
- user: the person
- surface: web
- trigger: a request in the person's own chat turn
- steps: 1. the member proposes a change to one of four settings 2. a card asks 3. Undo puts the old value back from the list
- result: the setting changes and appears in the change list
- failure cases: a setting is never changed inside a routine, a trigger, a check-in or a hand-off (settings-in-chat/own-turn.ts:header); the list is code, not what the member says (allow-list.ts:header)
- evidence: read-in-code (openbot/server/src/settings-in-chat/allow-list.ts:27-30 `notifications`, `name`, `tone`, `language`; own-turn.ts:header; routes.ts:header)
- source: openbot/server/src/settings-in-chat/allow-list.ts:27-30, openbot/server/src/settings-in-chat/own-turn.ts:header
- distinctive: an Undo list of changes made from chat (routes.ts)

### freeduet.learn-from-mistakes — Members learn from mistakes, off, proposed, or applied alone
- category: steer
- user: the person
- surface: web
- trigger: a member makes a mistake and notes it, or Iris proposes a lesson
- steps: 1. choose off, proposals only (default) or apply alone 2. a lesson is proposed 3. with proposals the person accepts it in their own message
- result: lessons saved to the team or one member
- failure cases: apply alone is the server's rule and is off unless chosen (apply_alone.py; lessons.py; mistake-lessons.ts:header, D435)
- evidence: read-in-code (openbot/server/src/freeduet/mistake-lessons.ts:header; openbot/agent-freeduet/freeduet/iris_tools.py:1-10; lessons.py)
- source: openbot/server/src/freeduet/mistake-lessons.ts:header, openbot/agent-freeduet/freeduet/iris_tools.py:1-10
- distinctive: "No tool here activates a lesson: the person's own message does" (iris_tools.py:1-10)

### freeduet.learned-skills — Keep a learned skill for a member
- category: setup
- user: the person
- surface: web
- trigger: a skill is learned from a chat
- steps: 1. list skills 2. set the learning setting 3. delete a skill
- result: skills stored and listed for the member
- failure cases: not explored past the routes
- evidence: route names only (openbot/server/src/freeduet/learned-skills/routes.ts `GET /`, `POST /`, `PUT /setting`, `DELETE /:id`)
- source: openbot/server/src/freeduet/learned-skills/routes.ts
- distinctive: none recorded

### freeduet.demonstrate-a-task — Record a browser task and make it a scheduled skill
- category: schedule
- user: the person
- surface: web
- trigger: `/demonstrations` recorder in the computer panel
- steps: 1. start a recording 2. do the task in the member's browser 3. stop (a ten-minute cap) 4. ask for a draft 5. publish and schedule it as a routine
- result: a scheduled skill runs as an ordinary routine
- failure cases: recording stops at ten minutes (demonstrations/recording.ts:header); only trusted computer output can add actions (recording.ts:header; no public action-upload endpoint)
- evidence: read-in-code (demonstrations/routes.ts:33,41,58,66,74,79,92; recording.ts; schedule.ts:header)
- source: openbot/server/src/demonstrations/routes.ts:33-92, openbot/server/src/demonstrations/schedule.ts:header, openbot/app/src/components/computer/demonstration-recorder.tsx
- distinctive: a recorded browser session becomes a routine skill with its own cron check

### freeduet.routine-create-in-chat — Ask Iris or a member to make a routine
- category: schedule
- user: the person
- surface: web, chat-app
- trigger: "Every Monday at 9..." in chat
- steps: 1. the member calls the Routines connector 2. the card asks for creating, changing or deleting the routine (always-ask.ts case 2) 3. the schedule is a five-field cron, checked against a frequency floor (routines/schedule.ts:header)
- result: a routine is saved
- failure cases: a routine's write on an account asks (README.md:18); the card does not yet state the schedule in words (README.md:220)
- evidence: read-in-code (openbot/server/src/freeduet/iris-routines.ts:header; always-ask.ts case 2; routines/schedule.ts:header)
- source: openbot/server/src/freeduet/iris-routines.ts:header, openbot/server/src/routines/schedule.ts:header
- distinctive: the routine floor is in code: "A model can be talked into anything; the floor cannot." (schedule.ts:header)

### freeduet.routines-page — See next runs and the history of routines
- category: watch
- user: the person
- surface: web
- trigger: `/routines`
- steps: 1. Next runs for 14 days 2. History of the last 100 runs 3. the list can turn a routine on or off, run it now, or delete it (README.md:81)
- result: calendar and history are read-only; a missed run is marked "Missed"
- failure cases: missed runs marked "Missed" (README.md:81)
- evidence: read-in-code (openbot/server/src/routines/routes.ts `GET /calendar`, `GET /runs`; openbot/app/src/routes/_authed/_app/routines.tsx); the controls and the "Missed" marker are claimed-in-docs (README.md:81)
- source: openbot/server/src/routines/routes.ts, openbot/app/src/routes/_authed/_app/routines.tsx
- distinctive: the calendar and history are read-only

### freeduet.routine-runs-headless — A routine runs with nobody watching
- category: schedule
- user: the person (no action at run time)
- surface: web, chat-app
- trigger: the schedule fires
- steps: 1. the runner runs one firing without a browser 2. it records activity itself 3. the quiet gate skips the run if nothing new happened (no model call)
- result: the routine's answer is recorded in the history
- failure cases: a write asks a card (always-ask.ts case 1); the quiet gate answers "nothing new" from the server's own tables (openbot/server/src/routines/quiet-gate.ts:header, D393)
- evidence: read-in-code (routines/runner.ts:header; quiet-gate.ts:header)
- source: openbot/server/src/routines/runner.ts:header, openbot/server/src/routines/quiet-gate.ts:header
- distinctive: a quiet run costs no model call

### freeduet.routine-autonomy — Let one routine act without asking on chosen tools
- category: schedule
- user: the person
- surface: web
- trigger: routine settings
- steps: 1. choose a routine 2. pick the tools it may use without a card (README.md:81) 3. save (route names: `GET /`, `GET /tools/...`, `PUT /`)
- result: the routine acts without asking on those tools only
- failure cases: the always-ask cases still ask; built and not yet run live (README.md:81)
- evidence: route names only (openbot/server/src/freeduet/routine-autonomy-routes.ts `GET /`, `GET /tools/`, `PUT /`); behaviour claimed-in-docs
- source: openbot/server/src/freeduet/routine-autonomy-routes.ts, README.md:81
- distinctive: none recorded

### freeduet.event-triggers — A responsibility reacts to email, GitHub or Slack events
- category: schedule
- user: the person (setup), outside systems (trigger)
- surface: api
- trigger: an inbound email via Amazon SES to SNS, a GitHub webhook, or an OpenTag Slack event
- steps: 1. the vendor's signature is checked 2. the trigger's narrow filter runs 3. the event, run and queue entry are written together 4. the selected member runs
- result: a responsibility runs
- failure cases: unsigned or wrong-signature requests are refused (responsibilities/triggers.ts:header; email.ts:header)
- evidence: read-in-code (responsibilities/email.ts:header, slack.ts:header, triggers.ts:header; github.ts exists, not read)
- source: openbot/server/src/responsibilities/email.ts:header, openbot/server/src/responsibilities/triggers.ts:header, openbot/server/src/responsibilities/slack.ts:header
- distinctive: no mailbox credential is needed for inbound mail (email.ts:header)

### freeduet.dax-paper-trading — Dax paper-trades in a simulation
- category: decide
- user: the person
- surface: web, chat-app
- trigger: asking Dax to read a market and record a paper order
- steps: 1. `market_snapshot` (tool name only; its body not read) 2. `paper_order` records a simulated order (README.md:107 "a simulated buy") 3. `paper_portfolio` (tool name only)
- result: a simulated position, never a real order
- failure cases: limits live in code, so a prompt cannot raise them (openbot/server/src/freeduet/dax-paper.ts:header); no tool places a real order (README.md:110)
- evidence: read-in-code (dax-tools.ts:55-57; dax-paper.ts:header)
- source: openbot/server/src/freeduet/dax-paper.ts:header, openbot/server/src/freeduet/dax-tools.ts:55-57
- distinctive: money is simulated; the limits are in code

### freeduet.passwords-sign-in-request — Let the person type a password into the live browser
- category: decide
- user: the person
- surface: web
- trigger: a member's sign-in needs a password or code
- steps: 1. a sign-in request is opened (`POST /api/passwords`) 2. the person submits the secret (`/:id/submit`) or a code (`/:id/code`), or uses a saved one (`/:id/use-saved`) 3. or takes over the browser (`/:id/take-over`) and finishes (`/:id/finish`) or cancels
- result: the secret is typed by the person in the live browser view (README.md:34); the routes take the secret as input
- failure cases: another person's request id answers 404; the error handler never relays a driver's message (openbot/server/src/passwords/routes.ts header and lines 74-171)
- evidence: read-in-code (openbot/server/src/passwords/routes.ts header and :74,94,104,122,134,151,161,171)
- source: openbot/server/src/passwords/routes.ts:74-171
- distinctive: a password is never echoed in an error (routes.ts header)

### freeduet.computer-policy — Set what a member's computer may reach
- category: setup
- user: administrator
- surface: web
- trigger: computer policy page
- steps: 1. view the fleet 2. dry-run a policy 3. save it
- result: the computer's network and file rules change
- failure cases: home-network access is off until switched on; open connections close when it is switched off (README.md:211)
- evidence: route names (openbot/server/src/computer/routes.ts `GET /fleet`, `GET /policy`, `PUT /policy`, `POST /policy-dry-run`); behaviour built, not run live (README.md:211)
- source: openbot/server/src/computer/routes.ts, openbot/server/src/computer/policy.ts
- distinctive: a dry-run before saving

### freeduet.host-access-grants — Grant a member access to the host computer
- category: decide
- user: the person
- surface: web, desktop
- trigger: a grant request for host access
- steps: 1. the person creates a grant (`POST /grants`) 2. the desktop caller reads next work (`GET /desktop/next`) and reports (`POST /desktop/result`) 3. the person stops with `POST /stop` or deletes a grant (`DELETE /grants/:id`)
- result: a limited access on the host
- failure cases: the desktop route requires the desktop caller (host-access/routes.ts:73,80)
- evidence: read-in-code (routes only; purpose not read)
- source: openbot/server/src/host-access/routes.ts:73-163
- distinctive: the desktop app is the other end of a poll loop

### freeduet.programs-on-your-computer — A member updates programs on your computer, with a card for each action
- category: decide
- user: the person
- surface: web, desktop
- trigger: a member asks to install or update a program
- steps: 1. pair a helper (zip and pairing code) 2. the helper polls for signed operations 3. each action asks a card
- result: a program is updated or installed only after the card
- failure cases: a body that does not prove itself returns 401 (openbot/server/src/programs/routes.ts header)
- evidence: read-in-code (programs/routes.ts header); README says list only, nothing run on a real PC (README.md:214)
- source: openbot/server/src/programs/routes.ts:header
- distinctive: the helper is signed per request and used once

### freeduet.team-file-export — Export a member or the team as one file
- category: setup
- user: administrator
- surface: web
- trigger: `GET /api/freeduet/team-file/export`
- steps: 1. export the team or one member 2. download the file (no credentials, no chat history)
- result: a team file
- failure cases: import is not built (README.md:219); export not yet seen in a browser (README.md:219)
- evidence: read-in-code (openbot/server/src/freeduet/team-file-routes.ts header)
- source: openbot/server/src/freeduet/team-file-routes.ts:header
- distinctive: a read-only export that calls no model

### freeduet.team-bots-sharing — Publish a team bot to people in the organisation
- category: setup
- user: administrator and members of the organisation
- surface: web
- trigger: `/team-bots`
- steps: 1. publish a bot 2. share it to the whole organisation or to groups (access rule in SQL) 3. a person may withdraw consent (`DELETE /consents`)
- result: the bot appears for people with access
- failure cases: unpublished bots and bots not shared with the person's groups are not visible (openbot/server/src/team-bots/access.ts:20-21)
- evidence: read-in-code (access.ts:20-21; routes `GET /`, `POST /`, `PUT /`, `DELETE /consents`)
- source: openbot/server/src/team-bots/access.ts:20-21, openbot/server/src/team-bots/routes.ts
- distinctive: access is decided in SQL from the identity provider's groups

### freeduet.connect-app — Connect Gmail, Calendar or another app
- category: setup
- user: the person
- surface: web
- trigger: `/connections` or a button in chat
- steps: 1. connect Gmail or Calendar (OAuth or app password, README.md:118) 2. add a custom MCP server (`POST /servers/custom`) 3. approve a member's access request (`POST /access-requests/...`)
- result: the member gets the app's tools
- failure cases: an update's new tools reach the member holding the mailbox automatically (openbot/server/src/freeduet/automatic-grants.ts:header), but a tool that sends is never granted that way
- evidence: read-in-code (automatic-grants.ts:header; route names in plugins/route-groups/connections.ts, composio-apps.ts, app-access.ts); README.md:118
- source: openbot/server/src/freeduet/automatic-grants.ts:header, openbot/server/src/plugins/route-groups/connections.ts
- distinctive: a grant gives a tool, not an approval

### freeduet.update-with-go-back — Update FreeDuet, and go back if it does not answer
- category: recover
- user: the person (at the command line)
- surface: cli
- trigger: `openbot/scripts/update.sh`
- steps: 1. copy the data first 2. update 3. check the app answers 4. if not, restore the earlier version and data, checking the copy's sha256 first
- result: an updated installation, or a restored one
- failure cases: a copy that fails its check is not used; the printed commands are to be run again from the first one if the restore is not made (openbot/scripts/update.sh:34-40)
- evidence: read-in-code (openbot/scripts/update.sh:3-5, :34-40); live run of update four times on 15 Nov 2026, restore step not among them (README.md:217)
- source: openbot/scripts/update.sh:3-5, openbot/scripts/update.sh:34-40, docs/design/update-and-go-back.md
- distinctive: the restore is designed to be by itself, and the README says that step has not run live

### freeduet.voice-read-aloud — Hear a reply read aloud with a local voice
- category: other
- user: the person
- surface: web
- trigger: a read-aloud button under a reply
- steps: 1. press read aloud 2. the browser posts text and language to `/api/freeduet/voice/speak` 3. a local voice reads it
- result: the reply is spoken
- failure cases: off unless `FREEDUET_VOICE_URL` is set; a URL outside this machine or home network is refused at start (openbot/server/src/freeduet/voice-routes.ts:header); the speech server's address is never sent to the browser
- evidence: read-in-code (voice-routes.ts:header; openbot/server/src/voice/config.ts); built, off by default (README.md:225)
- source: openbot/server/src/freeduet/voice-routes.ts:header
- distinctive: an optional cloud voice (Gemini) is used only for the languages the person lists (`FREEDUET_VOICE_CLOUD_LANGS`)

### freeduet.voice-dictation — Speak a message into the composer
- category: steer
- user: the person
- surface: web
- trigger: microphone button in the composer
- steps: 1. press the mic 2. speech is transcribed by a local Whisper 3. the text goes into the composer (placement inferred from dictation-draft.ts's name; not read)
- result: draft text
- failure cases: off by default (`FREEDUET_DICTATION=local`, server/src/dictation/config.ts:93, :100); a message sent from the microphone always asks with a card (README.md:225)
- evidence: read-in-code (dictation/config.ts:93-100; app composer dictation-controls.tsx); accuracy and speed claimed-in-docs (README.md:190)
- source: openbot/server/src/dictation/config.ts:93-100, openbot/app/src/components/channels/composer/dictation-controls.tsx
- distinctive: the transcription is local; WER measured by evals/dictation

### freeduet.voice-session-live — Talk to a member by voice in a live session
- category: steer
- user: the person
- surface: voice, web
- trigger: `GET /api/voice/config` then a session
- steps: 1. the app reads the voice config (`GET /api/voice/config`) 2. a session route is called (openbot/server/src/voice/session-routes.ts; path not traced) 3. Gemini Live is a member engine whose spoken answer comes back as a written transcript (gemini_live.py header)
- result: spoken exchange with a member
- failure cases: unclear; not run
- evidence: read-in-code (openbot/server/src/voice/routes.ts `GET /config`; voice/session-routes.ts; openbot/agent-freeduet/freeduet/gemini_live.py header). CONTRADICTION: README says calls are not built (README.md:225)
- source: openbot/server/src/voice/session-routes.ts, openbot/agent-freeduet/freeduet/gemini_live.py:header
- distinctive: the code has a voice session path that the README does not list as built

### freeduet.first-day-team-proposal — First day: the team is proposed from your first message
- category: setup
- user: the person (new install)
- surface: web, chat-app
- trigger: the first message or first sign-in
- steps: 1. the first-day card proposes a team and one line 2. the person accepts or declines
- result: a proposed team and a first conversation
- failure cases: Iris's daily review is offered in the first-day line, not made by the server (openbot/server/src/freeduet/iris-routines.ts:header)
- evidence: read-in-code (openbot/server/src/channels/first-day.ts exists; iris-routines.ts:header); behaviour claimed-in-docs (README.md:218)
- source: openbot/server/src/channels/first-day.ts, openbot/server/src/freeduet/iris-routines.ts:header
- distinctive: the server does not create the daily review; the person must accept it

### freeduet.desktop-first-run — Desktop app first run and provider choice
- category: setup
- user: the person
- surface: desktop
- trigger: opening the Tauri desktop app
- steps: INFERRED from component names only (FirstRun, Welcome, ProviderPicker, HarnessPicker, Ask); the flow was not read
- result: the installation is set up from the app
- failure cases: not run; no installer signed (README.md:72)
- evidence: file names only (openbot/desktop/src/FirstRun.tsx, Welcome.tsx, ProviderPicker.tsx, HarnessPicker.tsx, Ask.tsx, DatabaseReset.tsx, OrganizationSignIn.tsx); behaviour not read
- source: openbot/desktop/src/FirstRun.tsx, openbot/desktop/src/Ask.tsx
- distinctive: an organisation sign-in screen exists in the desktop app

### freeduet.mobile-app — Use FreeDuet from a phone
- category: watch
- user: the person
- surface: mobile
- trigger: opening the Expo app
- steps: not read (file names only); README says the phone's browser has a real sign-in (README.md:223)
- result: phone access to the app
- failure cases: not explored
- evidence: file names only (openbot/mobile/src/notifications.ts, routines.ts, auth.ts, api.ts)
- source: openbot/mobile/src/notifications.ts, openbot/mobile/src/routines.ts
- distinctive: "phone is coming" in the README (README.md:127); a pairing notice was seen on a phone 16 Nov 2026 (README.md:223)

### freeduet.components-in-chat — Members draw components in the chat
- category: watch
- user: the person and members
- surface: web
- trigger: a member renders a component
- steps: 1. a member publishes a component 2. the app renders it from the sandboxed route
- result: an interactive component in the chat
- failure cases: granting and publishing are governed by a separate route (components/sandboxed-routes.ts:header)
- evidence: read-in-code (components/sandboxed-routes.ts:header)
- source: openbot/server/src/components/sandboxed-routes.ts:header
- distinctive: a sandboxed route kept apart from the normal component routes

### freeduet.memory-sources — Manage what a member remembers
- category: setup
- user: the person
- surface: web
- trigger: `/memory` or `/capabilities/memory`
- steps: 1. list memory and sources 2. add a source 3. patch or delete
- result: memory records and sources
- failure cases: not explored
- evidence: route names (openbot/server/src/memory/routes.ts `GET /`, `POST /sources`, `PATCH /sources/...`, `DELETE`)
- source: openbot/server/src/memory/routes.ts
- distinctive: none recorded

### freeduet.github-link — Link a GitHub identity to the person
- category: setup
- user: the person
- surface: web
- trigger: connect GitHub
- steps: 1. request a challenge 2. authorise on GitHub 3. callback links the account
- result: the GitHub identity is linked
- failure cases: not explored
- evidence: route names (openbot/server/src/identity/routes.ts `POST /challenges`, `POST /github/connect`, `GET /links`; identity/github-callback.ts)
- source: openbot/server/src/identity/routes.ts, openbot/server/src/identity/github-callback.ts
- distinctive: none recorded

### freeduet.admin-console — Administer people, audit, credentials and identity providers
- category: watch
- user: administrator
- surface: web
- trigger: `/admin`
- steps: 1. view people, status and package 2. search the audit log 3. manage credentials and identity providers
- result: admin views and changes
- failure cases: not explored
- evidence: route names (openbot/app/src/routes/_authed/admin/*.tsx; openbot/server/src/app.ts `GET /api/admin/audit-events`, `GET /api/admin/people`, `GET /api/admin/credentials`, `GET /api/admin/identity-providers`)
- source: openbot/server/src/app.ts, openbot/app/src/routes/_authed/admin/index.tsx
- distinctive: none recorded

### freeduet.team-roster-and-custom-member — Use the ready-made team, or ask Leo to make a new member
- category: setup
- user: the person
- surface: web, chat-app
- trigger: "I need someone who tracks my domain renewals"
- steps: 1. choose a member from the roster 2. ask Leo to design one 3. rename or change a member's tone
- result: a new or renamed member
- failure cases: members added after v0.1 are built and not all run live (README.md:110)
- evidence: claimed-in-docs (README.md:89-110, roster table); definitions in openbot/examples/freeduet/agents.yaml (file exists, not read)
- source: README.md:89-110, openbot/examples/freeduet/agents.yaml
- distinctive: "The team is Iris and 17 specialists" (README.md:110) contradicts "Iris and sixteen members" (README.md:20)

## Inventory coverage
- Start screens: `/`, `/start`, `/channel/new`, `/channel/$channelId`, `/group/new`, `/group/$channelId`, `/bots`, `/bots/$agentId/*`, `/bot` -> freeduet.start-chat-web, freeduet.group-chat, freeduet.ask-iris-delegate
- Approvals and questions: `/approvals`, `/tasks`, `/tasks/questions/$questionId`, `/settings/approvals`, `/admin/approvals` -> freeduet.approval-card, freeduet.saved-rules, freeduet.team-approval-settings, freeduet.always-ask-cases, freeduet.payments-words-floor, freeduet.reviewer-model-check
- Team work: `/team-dashboard`, `/activity`, `/dashboard`, `/inbox` -> freeduet.who-is-working, freeduet.whiteboard-and-notebook, freeduet.colleague-quiet-notice
- Routines: `/routines`, `/bots/$agentId/routines`, server `/api/routines` -> freeduet.routines-page, freeduet.routine-create-in-chat, freeduet.routine-runs-headless, freeduet.routine-autonomy
- Responsibilities: `/responsibilities`, `/bots/$agentId/responsibilities`, `/api/events/*` -> freeduet.event-triggers
- Morning brief, check-ins, suggestions: `/api/proactive/*`, `/suggestions` -> freeduet.morning-brief, freeduet.check-in-and-suggestions
- Settings: `/settings`, `/settings/connect`, `/settings/notifications`, `/settings/memory`, `/settings/passwords`, `/settings/setup`, `/settings/connected-accounts/$key`, `/settings/components-gallery` -> freeduet.connect-claude-plan, freeduet.settings-in-chat, freeduet.connect-app, freeduet.passwords-sign-in-request, freeduet.components-in-chat
- Engines: `/admin/engines`, `/api/freeduet/engines` -> freeduet.engines-page-admin, freeduet.engine-failover, freeduet.local-model-engine
- Skills and learning: `/skills`, `/capabilities/skills`, `/admin/learning`, `/api/freeduet/learning` -> freeduet.learn-from-mistakes, freeduet.learned-skills, freeduet.demonstrate-a-task
- Files and pages: `/files`, `/pages/*`, `/make/*`, `/saved`, `/preview/$botId` -> freeduet.offer-file-download (pages, make, preview: not explored)
- Connections, MCP, apps: `/connections`, `/admin/plugins/*`, `/api/plugins/*` -> freeduet.connect-app (app access requests are in the same journey; routes only)
- Delivery and channels: Slack, Teams, SMS, devices, conversations -> freeduet.chat-slack-teams, freeduet.approve-in-chat-app, freeduet.sms-link-and-chat, freeduet.mobile-app
- Voice and dictation: `/api/freeduet/voice`, `/api/voice/*`, composer mic -> freeduet.voice-read-aloud, freeduet.voice-dictation, freeduet.voice-session-live
- Pairing and sign-in: `/api/pairings`, sign-in allow-list, exact address -> freeduet.pair-phone-or-browser, freeduet.sign-in-exact-address, freeduet.remote-answer-once
- Computers and host: `/api/computers`, `/api/host-access`, `/api/programs`, supervisor -> freeduet.computer-policy, freeduet.host-access-grants, freeduet.programs-on-your-computer
- Team management: `/team-bots`, `/api/freeduet/team-file`, `/api/freeduet/team-file/export` -> freeduet.team-bots-sharing, freeduet.team-file-export
- Admin: `/admin/*` -> freeduet.admin-console
- Dax: `/api/freeduet` dax tools -> freeduet.dax-paper-trading
- Demonstrations: `/api/demonstrations` -> freeduet.demonstrate-a-task
- Updates and setup: `scripts/start.sh`, `scripts/stop.sh`, `scripts/update.sh`, `/api/freeduet/updates/check`, `/api/openduet/setup/check` -> freeduet.start-local-install, freeduet.update-with-go-back
- Identity: `/api/identity/*`, GitHub callback -> freeduet.github-link
- Memory: `/api/memory/*`, `/memory` -> freeduet.memory-sources
- Mobile app: `mobile/src` -> freeduet.mobile-app
- Desktop app: `desktop/src` -> freeduet.desktop-first-run
- Components: `/api/components`, `/api/components/sandboxed` -> freeduet.components-in-chat
- Take back control: `/api/freeduet/take-back-control` -> freeduet.take-back-control
- Team roster: README and openbot/examples/freeduet/agents.yaml -> freeduet.team-roster-and-custom-member
- Cross-member handoff and relay: `message_bot`, hub grants -> freeduet.ask-iris-delegate, freeduet.hand-off-done-when, freeduet.colleague-words-reach-you, freeduet.offer-file-download
- WhatsApp, Telegram, or other chat apps: none found in server, app, agent or shared code (searched with grep for `whatsapp|telegram`); README lists WhatsApp as planned (README.md:118) -> not a journey

## Not explored
- Most of the roughly 1,400 files under `openbot/server/src` and `openbot/agent-freeduet/freeduet`; journeys for these were chosen from route tables and file headers, not from full reads
- Mobile app internals (`openbot/mobile/src/*`): only file names listed
- Desktop app internals (`openbot/desktop/src/*`): only file names listed
- Supervisor and Docker computer lifecycle (`openbot/supervisor/src/*`)
- Voice session end-to-end flow, realtime audio and `gemini_live.py` internals (contradiction with README noted above)
- Group chat turn behaviour (`channels/group.ts` body)
- Admin pages (`openbot/app/src/routes/_authed/admin/*`) and their behaviour
- Learned skills, memory sources, app access requests, GitHub identity, connections (routes listed, bodies not read)
- Computer browser and policy behaviour (`openbot/server/src/computer/*`, `openbot/agent-computer/*`)
- Engine adapters (`engine_breaker.py`, `failure_classifier.py`, `compatible_engine.py`) beyond the one comment cited
- Evals (`evals/team`, `evals/triage`, `evals/reply-chips`), CI workflows, Windows launcher and `scripts/windows/*`
- `site/` marketing site and the 12-language translations, `docs/design/*` (only the cited ones read)
- The evals and results were not re-run; no product was run or built, per the brief

## Five most distinctive features
- Iron rule (freeduet.iron-rule-hand-off): Iris is forced in code to hand a colleague's job off, whatever engine runs her (openbot/agent-freeduet/freeduet/iron_rule.py:1-30).
- Always-ask cases (freeduet.always-ask-cases): four situations always ask, even with Full access on, and the reviewer is not allowed to stand in for a person when nobody is watching (openbot/server/src/freeduet/always-ask.ts:1-14).
- Delegation through the platform runner (freeduet.ask-iris-delegate): a colleague's turn is stored like a person's turn, so the transcript and the next run agree (openbot/server/src/agents/handoff-delivery.ts:1-12).
- Pairing and remote approval limits (freeduet.pair-phone-or-browser, freeduet.remote-answer-once): a phone cannot make a second pairing, and a remote browser may answer only ordinary requests once (openbot/server/src/auth/browser-pairing-routes.ts:1-12; openbot/server/src/approvals/remote-answer.ts:1-11).
- Engines page at the computer (freeduet.engines-page-admin): the Engines page refuses changes unless the request comes from the machine itself, read from the socket, not headers (openbot/server/src/freeduet/at-the-computer.ts:1-12).

## Gaps and contradictions found
- README says live voice calls are not built (README.md:225); `openbot/server/src/voice/session-routes.ts` and `openbot/agent-freeduet/freeduet/gemini_live.py` exist. Status not resolved here.
- Composer `/` commands are placeholders (openbot/app/src/components/channels/composer/sources.ts:1-6).
- README member count: "Iris and sixteen members" (README.md:20) vs "Iris and 17 specialists" (README.md:110).
- The README's "What is tested" section states that CI does not run the real Claude Code command (README.md:189).
