# Cross-artifact consistency: session-move-federation

Date: 2026-12-10. Inputs read in full or by targeted section: `requirements.md`, `implementation/plan.md` (repaired), `design/ux.md`, `decisions/ADR-001` to `ADR-007`. Method: `skills/sdd/skills/4-validate/cross-artifact-consistency-prompt.md` (coverage, scope drift, UX-plan, terminology, contradictions) plus the extra checks listed under "Checks that passed".

**Totals: 2 BLOCKER, 10 CONCERN, 4 NITPICK.**

## BLOCKER

### B1. `requirements.md` still states the pre-amendment wording that the plan and ADR-003 contradict
- Artifacts: `requirements.md` vs `plan.md` (RA-1 to RA-11) and `ADR-003`.
- Unedited sentences that conflict with the design:
  - Success Metric 3 ("still running on X (move not yet confirmed) or running on Y", requirements.md:33). ADR-003 says this cannot hold literally: the pane is quiesced and the source is archived before the target confirms.
  - Success Metric 2 ("at most one host with the session active", :32). RA-2 adds the forced-takeover exception.
  - Constraint "Source must remain intact until target confirms; no destructive step before confirm" (:55). RA-3 replaces it with the commit-point rule.
  - Scope 4 ("source archived with a tombstone is the fence", :72) and Risk Control Rollback (:128). RA-4 and RA-5.
  - Success Metric 5 and Scope 1 ("one confirmation on the owner's instance", :35, :69). RA-6 replaces it with `pair-offer` plus `peer pair` and says the browser cannot approve.
  - Assumption A-3 (:135). RA-7.
- The plan header says "Ready for implementation" while its amendments table says "proposed; `requirements.md` is NOT edited here". Phase 4 validation maps tests to `requirements.md`, so a reader gets acceptance criteria (metrics 2 and 3) that the failure-injection suite (Story 15.1) deliberately does not test.
- Resolution: apply RA-1 to RA-11 to `requirements.md` (or record the owner's confirmation next to the table) before `validation.md` maps tests to metrics.

### B2. No story or script step enables the two config-only flags, so onboarding cannot reach "one command on the workspace"
- Artifacts: `plan.md` Stories 11.1, 13.3, 13.4; `ADR-001` item 6; `ADR-007` item 4; `ux.md` S1; RA-6.
- `session_move` and `peer_write_channel` are `ConfigOnly`, default off, and no RPC can set them (Story 11.1). With `peer_write_channel` off, `/internal/peer-pair` and every `/internal/session-move/*` path return `404` (Story 11.2). The bootstrap script (Story 13.3, ADR-007 item 4) starts the binary with `--enable-federation --remote-port 8444` and runs `peer pair-offer`. It never writes either flag to the workspace's `config.json`. The owner's own instance also needs both flags and a restart, and nothing tells the owner so.
- Story 13.4 passes because its in-process instances are built with the flags on, which hides the gap. UX S1's "Add a workspace" steps and the "exactly two operator commands" assertion omit the config edit.
- Resolution: have `bootstrap-workspace-peer.sh` set both flags and restart (idempotent, with an AC), add the owner-side flag step to Story 13.4, `docs/how-to/onboard-a-workspace-as-a-peer.md` and ux S1, and state in RA-6 that the owner-side flag edit is a one-time prerequisite outside the "two commands".

## CONCERN

### C1. Scrollback: requirements say optional, the design says never carried
`requirements.md` Scope 2 lists "scrollback optional" in the bundle. `ADR-004` item 1, the plan glossary (`MemberKind`: "scrollback is not carried and has no kind"), review item M6 and `ux.md` S3 ("Does not move: ... terminal scrollback") all drop it. No RA row amends it. Resolution: add an RA row (scrollback not carried in v1) and edit Scope 2.

### C2. Branch transport wording, and a UX fix hint that cannot work
- `requirements.md` Scope 5 and A-8 say "push branch to a remote ... origin is the branch transport". `ADR-005` pushes only a dedicated create-only ref `refs/ssq/moves/<move_id>`, never the session branch. No RA row records this.
- `ux.md` S3 row E5 tells the owner "Push the branch yourself, then Re-run". Pushing the branch does not satisfy the preflight, which checks permission to create the move ref and a fetch of that ref (Story 6.2a). Resolution: reword the E5 copy to the real failure (cannot create the move ref on `origin`; fix permissions) and add the RA row.

### C3. UX actions with no RPC or story
- S1 has per-row **Test** and **Remove**. `PeerService` is `ListPeers` and `RevokePeer` only (Story 10.3), and Story 12.1 lists neither action.
- S6 **Check now** and S4 E2/E5/E7 **Retry** are not in the Story 8.9 RPC list (`StartMove`, `DryRunMove`, `GetMoveStatus`, `ListMoves`, `CancelMove`, `RollbackMove`, `ResumeMove`) or Story 10.1.
- `DeleteMovedSourceCopy` (Story 8.11) is not in the Story 8.9 list either.
- Resolution: add `TestPeer`/`RemovePeer` (with the no-approve reflection test still passing) or drop the buttons; define Check now as a `GetMoveStatus` refresh flag and Retry as a new `StartMove` on the same session; list all RPCs once in Story 8.9 or 10.1.

### C4. Phase-like terms outside the closed `MovePhase` set
`NEEDS_ATTENTION` (ADR-003 failure matrix, Story 8.14), the `*_TIMED_OUT` sub-state (Task 8.5a) and the target status `activating_no_pane` (Story 8.15) appear as states but are not in the glossary's `MovePhase`/`TargetPhase`. `ux.md` S8 shows an outcome "Needs attention" and S10 exit code `3` ("fenced but unconfirmed"), which is a different condition from ADR-003's `NEEDS_ATTENTION` (pane still alive after fence, no grant sent). Resolution: add each to the glossary as a flag or sub-state of a named phase, and map S8/S10 wording to exactly one of them.

### C5. Scope drift: stories with no requirement
- Story 8.11 `DeleteMovedSourceCopy` and `ssq sessions move-cleanup`. Requirements say the source is never deleted by the move (RA-3), and no requirement asks for an explicit cleanup command. `ux.md` S8 shows the UI button but S10 omits the CLI command.
- Story 14.4 dashboard JSON and Story 13.2b (optional direct-tcpip adapter) have no requirement. Both are low risk.
- Stories 5.1, 5.2, 5.3, 16.0 are enabling refactors (justified by Tech Debt Disposition), and Story 10.4 and the `owner_epoch` hint are covered by RA-11.
- Resolution: record 8.11 and 14.4 in requirements Scope (or an RA row) so validation has a requirement to map them to.

### C6. Two numbering schemes for open questions
- Requirements Open Questions 1 to 9 and plan Unresolved Questions Q1 to Q18 share numbers only for 1 to 5. ADR-006 cites "Open Question 8" (requirements: `ClaudeProjectDirName` tolerance), but plan Q8 is title collision. ADR-001 mixes "Open Question 1" and "(Q1)" for the same thing.
- RA-9 marks requirements questions 6, 7 and 9 as resolved by research, but the tunnel half of question 6 is still open as plan Q6 (spike SP-4). Requirements question 8 has no RA-9 entry (it maps to SP-1).
- The plan's wall-clock blockers say "Owner decisions Q1-Q13" although Q14 to Q18 are also owner-confirmed.
- Resolution: cite plan Q-numbers everywhere (or "requirements OQ n" explicitly), extend RA-9 to OQ6 (partial) and OQ8, and fix "Q1-Q13" to "Q1-Q18".

### C7. Forced-takeover epoch named inconsistently
Story 15.1 says a forced takeover "succeeds at `epoch+1`". ADR-003 and Story 8.8 define it as `e+2` (fence at `e+1`, takeover at `e+2`; the example is fence `epoch=3`, takeover `epoch=4`). Resolution: write "epoch 4 (fence epoch + 1)" in 15.1.

### C8. Flag name and config namespace collide
The boolean flag is `session_move` (Stories 11.1, 12.8) and the config keys are `session_move.*` (`session_move.allow_bundle_transport`, caps, deadlines, grant TTL; Migration Plan, Story 6.3). Both live in `config.json`, and a key cannot be both a boolean and an object if the flag is read as a top-level key. Story 0.7 item 2 checks how `ConfigOnly` flags are sourced, but no story records the answer. Resolution: have SP-7 item 2 settle it, or rename the namespace (for example `session_move_config.*`).

### C9. Grant TTL lives only in plan Q9
Q9 sets grant TTL to 15 min (superseding 24 h, review C5b), and Story 3.5's example (`exp 10:15Z`) is consistent. No ADR mentions grant lifetime, and ADR-002 item 4 / ADR-003 say correctness never depends on wall clocks while `Verify` returns `ErrGrantExpired` from the target's clock. The expiry only tightens safety, but the ADRs should say so. Resolution: add one sentence to ADR-003 (15 min default, re-signed by `ResumeMove`, wall-clock expiry is defence in depth, not a safety input).

### C10. Fingerprint printed on the owner's console, against the ADR-001 rationale
`ADR-001` item 3 and Story 2.4 withhold the pending fingerprint from `peer approve` so nothing on the owner's host can supply the confirming value. Story 2.4 `peer list` "shows ... fingerprint" and Story 2.5 `peer add` "prints the peer fingerprint to compare", so the value is one copy-paste away from the approve prompt. If an attacker has a key in the pending slot, that printed value is the attacker's. Resolution: state in ADR-001 that `list`/`add` output is display only and not a trust root, or drop the fingerprint from those two outputs and show only the host id and state.

## NITPICK

### N1. ux.md "Plan deltas" read as open but are resolved
`ux.md` section 4 items 1 to 9 describe plan gaps (7 steps, point-of-no-return text, take-it-back story, flag-off state, e2e specs). The plan's review resolution log maps all of them to Stories 12.2, 12.3, 12.7, 12.8 and 15.4, and the plan now matches. Resolution: mark them resolved with the story numbers.

### N2. Preflight check naming: ux E12 vs plan
`ux.md` E12 blocks on "a session with this branch already exists" with **Open it**. Story 8.2 blocks on `title_conflict` (title), same-uuid non-archived, path already managed, and tmux name clash. Branch collision surfaces only as `stale_tip_diverged` in Story 8.13. Resolution: add a `branch_in_use` check or reword E12 to "a session with this title".

### N3. Step mapping: where the ref is pushed
`ux.md` S4 shows step 2 "Saved work and paused here" (QUIESCING) and step 3 "Pushed branch" (TRANSFERRING). Task 8.4a puts "commit, publish ref" in the quiesce step. Resolution: either move the publish into the transferring step in 8.4a or label step 2 "Saved work and published branch".

### N4. ADR-002 item 2 rejection order
It lists "audience mismatch, replayed nonce, skew, unapproved" while Story 1.1 and ADR-001 item 2 verify skew inside stage 1, before the nonce `Peek` and the trust gate. Resolution: list skew first.

## Checks that passed (verified by command or reading)

- **Coverage of requirements In Scope 1 to 9**: 1 -> Epics 2, 13; 2 -> Epic 3; 3 -> Epics 1, 8; 4 -> Stories 8.7, 8.8, 8.15, 8.12; 5 -> Epic 6; 6 -> Epic 7; 7 -> Epic 9; 8 -> Epics 10, 12; 9 -> Epics 11, 14, 15. Every Observability metric, the stuck-move notification, dry-run, audit record and the two flags have a story. Success metrics 1 to 7 map to Stories 15.3/15.5, 15.1, 15.1, 7.4/15.5, 13.4, 15.2, 15.6.
- **Counts**: plan header "17 epics, 87 stories, 161 tasks" matches `grep -c` on headings (17, 87, 161). Effort table has 87 rows and sums to 12,655k raw and 11,693k CU, matching the stated totals; 1.5x to 2x gives 17.5M to 23.4M. Glossary has 58 term rows. `ux.md` has 35 UX-n criteria and 11 surfaces (8 full, 3 condensed).
- **ADR references**: ADR-001 to ADR-007 exist with the filenames the plan header lists. External ADR references exist (`remote-command-transport` ADR-001, -002, -006; `context-compression` ADR-001).
- **Grant TTL**: 15 min in Q9 and in Story 3.5's example; the only "24 h" in the plan is the superseded-default note in Q9. No other artifact states a grant TTL.
- **Flag names**: `session_move` and `peer_write_channel` are used identically in requirements, plan, ADR-001 and ux (apart from C8).
- **Phase names**: `PREPARING, QUIESCING, TRANSFERRING, IMPORT_REQUESTED, IMPORTED, FENCED, ACTIVATING, FINALIZED` and terminals, and target phases `PREPARED ... ABORTED`, are identical in the glossary, ADR-003 and Stories 8.x. `ux.md` S4's 7-step mapping agrees (step 6 = `FENCED`, Cancel disabled from there). `FENCED`/`ACTIVATING` ownership state `fenced_awaiting_activation` is used consistently. `MoveHold` is defined in glossary, ADR-003 and Story 8.12 consistently.
- **UX approval path**: no UI approval anywhere. `ux.md` S1/S2/UX-18/UX-19, ADR-001 item 3, Stories 10.3 and 12.1 all agree: Review shows the fingerprint for comparison only, no Copy button, no `--fingerprint`, no `Approve*`/`Pair*`/`Trust*` RPC.
- **UX surface coverage**: S1/S2 -> 12.1; S3 -> 12.2; S4 -> 12.3; S5 -> 12.4, 12.8; S6 -> 12.5; S7 -> 12.7; S8 -> 12.5, 8.11; S9 -> 14.3; S10 -> 2.4, 10.2; S11 -> 12.8. Test ids named in ux section 4 item 10 appear in Stories 12.1 to 12.4.
- **Estimates and cut lines**: no human-time estimate in any of the three artifact classes (the day counts that appear are session-age fixtures in ACs); the Effort section uses CU and agent waves and says "Do not read this section as a cut line". The overrun checkpoint is explicitly informational.
- **Amendments table**: it has RA-1 to RA-11 (the brief said RA-1 to RA-10; RA-11 is the read-only-federation touches accepted in review C13). Requirements amendments are cited consistently by ADR-001, ADR-003 and ADR-007.

## Resolution (Phase 4 gate repair)

All findings above were fixed in the artifacts; the "Counts" bullet in "Checks that passed" reflects the pre-repair state and is superseded by the figures at the end of this section.

| Finding | Fixed in |
|---|---|
| B1 | `../requirements.md`: Phase 3 amendments intro, "(amended in Phase 3, see plan RA-n; owner may override)" markers on Success Metrics 2/3/5, the source-intact constraint, Scope 1/2/4/5/8/9, Risk Control rollback, A-3, A-8, A-9; owner goal verbatim; plan Status line and RA-6, RA-9, RA-10 rewritten, RA-12 to RA-14 added |
| B2 | plan Stories 13.5 (`peer enable-moves`, Tasks 13.5a-b), 13.3 (bootstrap merges both flags), 13.4 (flags-off 404 first, then enabled), Risk Control flags bullet; ADR-007 items 4 and 5; `design/ux.md` S1 step 0 and UX-39; RA-6; tests W14-W22, E14, UX39 |
| C1 | RA-12 (scrollback not carried); `requirements.md` scrollback wording; ADR-004 note |
| C2 | RA-13; plan Story 6.2 `cannot_create_move_ref`, Task 8.5 publishes the ref at the start of TRANSFERRING; `ux.md` E5 reworded; test G24 |
| C3 | Stories 8.9 (eight operator RPCs, `retry_of`, `refresh_peer`), 10.3 (CheckPeer, RemovePeer), 10.2 (`move-cleanup`), 12.1, 12.3, 12.5; tests Q20-Q26, UX37, UX38 |
| C4 | Glossary `SubState` (`needs_attention`, `timed_out`, `activating_no_pane`), ADR-003; test F116 |
| C5 | RA-14, plan Q19 (8.11 cleanup), Q20 (dashboard 14.4), Q21 (direct-tcpip 13.2b) as owner-decision questions |
| C6 | `requirements.md` OQ1-9 to plan Q mapping table; OQ6/7/9 answered by research, OQ8 open until SP-1; "Q1-Q21" wording fixed in the plan |
| C7 | ADR-002 item 2, plan glossary and Story 8.10: forced takeover at fence epoch + 1 (e+2); tests F68, I09 renamed |
| C8 | Config namespace renamed `move_settings.*` (glossary `MoveSettings`, Story 11.1, ADR-005); test Q27 |
| C9 | ADR-002 item 4a and ADR-003: 15 min grant TTL on the source's monotonic clock, re-signed by `ResumeMove`; tests F118, F119 |
| C10 | ADR-001 display rule, glossary `Fingerprint`, Stories 2.4 and 2.5; tests P34-P36 |
| N1 | `ux.md` section 4 marked resolved with story numbers |
| N2 | Story 8.2 `branch_in_use`; test F117 |
| N3 | Task 8.5 and `ux.md` S4 step mapping |
| N4 | ADR-002 item 2 lists skew first |

Pre-mortem P1s (secret scan, backend-neutral `PaneAlive`) and the re-review items (persisted `MoveHold`, `OwnerClaim` bound to a move relationship, ACTIVATING re-drive, `ArchiveSessionTx` wiring) are resolved in plan Stories 6.4, 8.16, 8.12d, 8.10, 8.15 and 4.2; the mapping is in the plan's "Phase 4 gate repair (second pass), per-finding map".

Recounted after repair (by `grep` and `awk`): 17 epics, 91 stories, 176 tasks; Effort table 91 rows, 13,450k raw, 12,432k CU; glossary 65 terms; 39 UX criteria; 474 requirement-mapped tests (265 Unit, 73 Integration, 14 E2E, 7 Fuzz, 36 Failure-injection, 60 Security, 13 Mutation, 6 Manual-gated).
