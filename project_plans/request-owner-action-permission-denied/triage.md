# Triage: request_owner_action PERMISSION_DENIED / auto-cancel

**Item:** `request_owner_action` always fails with PERMISSION_DENIED "guidance request is not yours"

## Root Cause (confirmed)

`CreateGuidanceRequestInput` (`session/domain/guidance_request_data.go:89`) has no `AskerSessionUUID` field.
The MCP handler `requestOwnerAction` (`server/mcp/tools_owner_action.go:62`) receives `caller string` but never passes it into the input struct, so the DB column is stored empty.
`scheduleAnswerWake` then arms a `GuidanceAnsweredSpec` wake; `authorizeGuidanceRequest` (`server/wakes/sources_pr.go:104`) rejects it on `f.AskerSessionUUID == ""`, and `abort()` cancels the just-created request.

## Fix (three additive lines across three files)

1. `session/domain/guidance_request_data.go` — add `AskerSessionUUID string` to `CreateGuidanceRequestInput`.
2. `session/guidancestore/guidance.go:206` — wire the new field through `upsertGuidanceRequest` (set the DB column).
3. `server/mcp/tools_owner_action.go:62` — pass `caller` as `AskerSessionUUID` when building the input.

No schema migration required (column already exists; it was just never populated from this path).

## Acceptance Criteria

See `acceptance_criteria.json`.
