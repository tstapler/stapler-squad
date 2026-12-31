# Pitfalls and Risks

## Risk 1: AllowedTools has no real enforcement
ADR-001 addendum (2026-07-15) confirmed that `--allowedTools`/`--disallowedTools` provide no
real technical enforcement for Bash under `--permission-mode bypassPermissions`. The capability
matrix must accurately reflect this — do NOT claim AllowedTools is a security boundary.
The document must cite ADR-001 or the existing code comment at `spawn.go:122-128`.

## Risk 2: Duplicating work from related items
- Item 27bc329f covers the capability self-check probe itself; do not change `capabilityCheckMarkerValue`,
  `capabilityCheckTimeout`, or `Ensure`'s probe logic here.
- PR #1546 covers diff truncation; do not add per-file stat with on-demand reads here.

## Risk 3: ReviewGateRunner vs TriggerReReview divergence
`TriggerReReview` has the dir-missing guard but `ReviewGateRunner` may not. Before writing code,
grep both call sites. If `ReviewGateRunner` does have the guard, task B is a no-op; check boxes,
document only.

## Risk 4: Metric label cardinality
Adding a Prometheus label for `end_reason` with arbitrary string values (like `error_detail`)
would cause unbounded cardinality. Use only the pre-classified bucket strings from
`classifyHeadlessCallError` as label values — those are already bounded to ~8 strings.

## Risk 5: Capability matrix going stale
A static doc will drift as the code evolves. Mitigation: include file+line citations in the
doc; `make ci` doesn't verify doc/code sync. The team has accepted similar risk for other reference
docs (e.g. `docs/reference/state-isolation.md`) — same approach here.

## Risk 6: parse_error raw output may contain secrets
`captureHeadlessFailure` calls `secretscan.RedactErrorDetail` on the error; the raw output goes
to the capture dir but is not redacted. The capture file path in the new log line must not expose
the raw content, only the path. This is already the shape in existing code (log the path, not
the contents).

## Risk 7: Triage `WorkDir` is the artifact dir, not the repo
Triage's `WorkDir` in `triageCallOptions` is `triageWorkDir` (the artifact output directory),
not the codebase. The triage agent reads the item description from its prompt, not from disk.
The capability matrix must make this clear — it's not a bug, it's by design.
