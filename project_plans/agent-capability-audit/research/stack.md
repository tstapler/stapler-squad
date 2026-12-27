# Stack Research: Agent Capability Audit

## Relevant code paths

### Session roles
Defined in `session/instance/backlog.go`:
- `SessionRoleTriage` = `"triage"` — headless LLM subprocess via `triageCallOptions`
- `SessionRoleReview` = `domain.SessionRoleReview` — headless LLM subprocess via `BuildReviewCallOptions`
- `SessionRoleDiagnose` = `domain.SessionRoleDiagnose` — tmux-backed Claude session via `SpawnDiagnosticSession`
- `SessionRoleWork` = `domain.SessionRoleWork` — tmux-backed Claude session via `CreateDirectorySession`

Only the tmux-backed roles (`work`, `review` as spawned session, `diagnose`) satisfy
`IsTmuxBackedSessionRole`. Triage and headless review run as one-shot subprocesses.

### Headless capability surface (`session/headless/`)
- `CallOptions.WorkDir` — sets subprocess cwd; determines if one-shot subprocess is used
- `CallOptions.AllowedTools` — passed as `--allowedTools` flag; `Caps.ToolRestriction` required
- `CallOptions.PermissionMode` — passed as `--permission-mode`; `Caps.ToolRestriction` required
- `ClaudeCaps` = `{Resume: true, SystemPrompt: true, ToolRestriction: true, WorkDir: true}`
- `GeminiCaps` = `{WorkDir: true}` — no ToolRestriction, so cannot serve AllowedTools calls
- `CLIBackend.Capabilities()` = `{WorkDir: true}` — also no ToolRestriction

### Capability self-check (`session/headless/capability_check.go`)
- `CodebaseReadCapabilitySelfCheck.Ensure()` — lazy, process-lifetime cache
- Failure cache: 20 minutes; success cache: process lifetime
- Only covers the codebase-read path (`reviewPath == "codebase-read"`)
- Singleton: `DefaultCapabilitySelfCheck` shared between `ReviewGateRunner` and `TriggerReReview`

### Review paths (`session/backlog/pipeline/review.go` → `BuildReviewCallOptions`)
- `diff != ""` → `path="diff"`, no WorkDir, no tools, quick
- `diff == ""` → `path="codebase-read"`, WorkDir=codebaseWorkDir, AllowedTools=`CodebaseReadAllowedTools`,
  PermissionMode=`bypassPermissions`, longer timeout

### Existing degraded-verdict labels
- `"codebase-read-degraded"` — capability check failed or timeout
- `"codebase-read-dir-missing"` — codebaseWorkDir not on disk (added by prior fix in `headless_run.go:340`)
- `"diff"` — normal path
- `"codebase-read-verified"` / `"codebase-read-unverified"` — post `DegradeIfUnverified`

### Parse error and pool saturated
- `"parse_error"` written to `item_session.end_reason` in `trigger_triage.go:665`
- `"pool_saturated"` returned by `classifyHeadlessCallError` and written to `item_session.end_reason`
- Both bucket into named labels in `classifyHeadlessCallError` (`headless_run.go`)
- `endItemSessionForCallError` persists reason; `captureHeadlessFailure` saves raw output to disk
- Current gap: `parse_error` logs a 200-byte preview; actual raw output goes to capture dir but
  only logged at WARN level, not easily queryable

## Technology choices
- No new dependencies needed
- Changes are purely in `server/services/backlogsvc/triage/` and `docs/reference/`
- Capability matrix doc: Markdown, `docs/reference/`
- Tests: Go table-driven tests in `headless_run_test.go` (existing pattern), `capability_check_test.go`
