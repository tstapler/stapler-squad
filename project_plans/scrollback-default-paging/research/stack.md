# Scrollback Default Paging — Technology Stack Research

## 1. Go Feature Flag Patterns

### `GetFeatureFlagWithDefault` signature
```go
// config/config.go:2087
func (c *Config) GetFeatureFlagWithDefault(name string, defaultValue bool) bool
```

- Returns `defaultValue` when the key is **absent** (never set), unlike `GetFeatureFlag` which always returns false for absent keys.
- Returns the persisted value when the key exists (even if `false` — explicit opt-out still respected).
- Companion helpers: `SetFeatureFlag` (set + fsync), `ApplyFeatureFlag` (memory-only, inside `UpdateConfig`), `DeleteFeatureFlag` (remove + fsync, restores fallback-to-default behavior).
- Scoped variant: `GetFeatureFlagScoped(name, scope, defaultValue bool)` — scope wins, then global, then default.

### `FeatureAppScrollForwardingClaude` constant
```go
// config/config.go:2046
const FeatureAppScrollForwardingClaude = "terminal:app-scrollback-forwarding:claude"
```
Aliased in the services layer at `server/services/featureflags/feature_flag_names.go:62`:
```go
const TerminalAppScrollForwardingClaudeFlagName = config.FeatureAppScrollForwardingClaude
```

### Pattern for a new on-by-default flag
Existing precedent (e.g. `EscapeEventsDBMigrateFeatureFlag`, `StreamHubFeatureFlag`):
```go
const MyFlagName = "terminal:my-flag"
const MyFlagDefault = true   // or false

func (c *Config) IsMyFlagEnabled() bool {
    return c.GetFeatureFlagWithDefault(MyFlagName, MyFlagDefault)
}
```
Add an entry to the `GetFeatureFlag` doc comment listing in `config.go` and a `FeatureFlagSpec` row in `server/services/feature_flag_specs.go`.

---

## 2. `SessionDefaults` Config Patterns (`config/types.go:518`)

```go
type SessionDefaults struct {
    Program        string                       `json:"program,omitempty"`
    AutoYes        bool                         `json:"auto_yes,omitempty"`
    Tags           []string                     `json:"tags,omitempty"`
    EnvVars        map[string]string            `json:"env_vars,omitempty"`
    CLIFlags       string                       `json:"cli_flags,omitempty"`
    Profiles       map[string]ProfileDefaults   `json:"profiles,omitempty"`
    DirectoryRules []DirectoryRule              `json:"directory_rules,omitempty"`
    Aliases        []AliasConfig                `json:"aliases,omitempty"`
    Programs       []ProgramConfig              `json:"programs,omitempty"`
}
```

- All fields use `omitempty` — zero values are not persisted to JSON.
- Nested: `ProfileDefaults` (per-named-profile), `DirectoryRule` (path-prefix → profile + overrides), `AliasConfig`, `ProgramConfig`.
- A new scroll-default field would be a `bool` or a string enum field, with `omitempty`.
- `SessionDefaults` itself is a field on the top-level `Config` struct (backed by `config.json`).

---

## 3. `GetSessionDefaults` RPC

### Proto definition (`proto/session/v1/session.proto:381`)
```protobuf
rpc GetSessionDefaults(GetSessionDefaultsRequest) returns (GetSessionDefaultsResponse) {}
```
```protobuf
message SessionDefaultsConfig {
  string program = 1;
  bool auto_yes = 2;
  repeated string tags = 3;
  map<string, string> env_vars = 4;
  string cli_flags = 5;
  map<string, ProfileDefaultsProto> profiles = 6;
  repeated DirectoryRuleProto directory_rules = 7;
  string one_off_base_dir = 8;
  string new_project_base_dir = 9;
  int32 max_auto_rework_iterations = 10;
  int32 max_concurrent_backlog_work_items = 11;
  int32 stale_session_threshold_minutes = 12;
  bool stale_session_notify_enabled = 13;
  RetryPolicyConfig retry_policy = 14;
  int32 autonomous_max_turns = 15;
}
message GetSessionDefaultsRequest {}
message GetSessionDefaultsResponse { SessionDefaultsConfig defaults = 1; }
```

A new scroll-default would be added as a new field on `SessionDefaultsConfig` (next field number: 16).

---

## 4. Client-Side Data Reading Pattern

### How `GetSessionDefaults` is consumed
Direct `createClient` call pattern (no hook abstraction for the defaults fetch itself):
```ts
// web-app/src/lib/hooks/useStaleSessionConfig.ts:40
const client = createClient(SessionService, getConnectTransport());
const response = await client.getSessionDefaults({}, { signal });
const defaults = response.defaults;
```
Used in:
- `useStaleSessionConfig` hook — one-shot `useEffect` fetch, falls back to safe default; consumed per-row by `SessionCard`/`SessionRow`.
- Direct `clientRef.current.getSessionDefaults({})` calls in settings form components (`GlobalDefaultsForm`, `ProfilesManager`, `DirectoryRulesManager`) and `OmnibarCreationPanel`.

There is **no shared caching layer** for `getSessionDefaults` today — each consumer fires its own request (noted as a known dedup gap in the hook's comment at line 28).

### Seeding `ScrollSettingsStore` from server data
Currently `ScrollSettingsStore` reads **only from `localStorage`** (via `scrollOverride.ts`). There is no server-seed path today. To add one, the pattern would be:
1. Fetch server default from `getSessionDefaults` (a new field, e.g. `default_scroll_mode`).
2. Call `scrollSettings.setOverride(serverValue)` only when no localStorage value is present (i.e. `readRaw(SCROLL_OVERRIDE_KEY) === null`).
3. This fits naturally into an initialization hook (or a new `seedFromServer` method on `ScrollSettingsStore`) called once at app boot.

---

## 5. `ScrollSettingsStore` and `decideScrollTarget` Patterns

### `ScrollSettingsStore` interface (`web-app/src/lib/terminal/scrollOverride.ts:18`)
```ts
interface ScrollSettingsStore {
  getOverride(): ScrollOverride;      // "auto" | "local" | "tui"
  setOverride(value: ScrollOverride): void;
  getGestureScroll(): boolean;
  setGestureScroll(on: boolean): void;
  subscribe(listener: () => void): () => void;  // returns unsubscribe
}
```
- Backed by `localStorage` with in-memory shadow (`memoryOverride`/`memoryGesture`).
- Storage errors are swallowed; in-memory value continues to apply.
- `scrollSettings` (singleton) is the shared app instance.
- React integration: `useScrollSettings(store)` hook uses `useSyncExternalStore` against `store.subscribe`.

### `decideScrollTarget` logic (`web-app/src/lib/terminal/scrollRouting.ts:52`)
```ts
function decideScrollTarget(
  mode: ScrollMode,
  policy = DEFAULT_ROUTING_POLICY,   // rules: alternate → tui-pgkeys, tracking-on → tui-pgkeys
  tuiPolicy: TuiScrollPolicy = "pgkeys",
  override: ScrollOverride = "auto",
): ScrollTarget
```
- `override === "local"` → always `"xterm-local"` (tmux capture).
- `override === "tui"` → always `"tui-pgkeys"` (app-forwarded PageUp/Down).
- `override === "auto"` → rule-based: alternate screen or mouse tracking active → `"tui-pgkeys"`, else `"xterm-local"`.
- The **current default** (`DEFAULT_SCROLL_OVERRIDE = "auto"`) means Claude Code sessions start in `"xterm-local"` (tmux) when in normal-buffer mode with no mouse tracking — which is the status quo for scrollback.
- Making Claude sessions default to `"tui"` requires either seeding `scrollSettings` with `"tui"` from the server config, or changing `DEFAULT_SCROLL_OVERRIDE` conditionally based on the fetched server preference.

---

## Summary

- The Go flag infrastructure (`GetFeatureFlagWithDefault`, `FeatureAppScrollForwardingClaude`) is fully in place for the existing per-session kill-switch. The new feature needs a **config-level default** in `SessionDefaults` (a new `bool` or enum field, `omitempty`) and a matching proto field on `SessionDefaultsConfig` (field 16).
- `GetSessionDefaults` RPC is already wired end-to-end; adding a scroll-preference field is additive (new proto field + Go mapping). No new RPC is needed.
- The client's `ScrollSettingsStore` is localStorage-only today; seeding it from the server response requires a one-time initialization step (fetch on mount → call `setOverride` only when localStorage has no stored value). The `useStaleSessionConfig` hook is the closest precedent for the fetch pattern.
