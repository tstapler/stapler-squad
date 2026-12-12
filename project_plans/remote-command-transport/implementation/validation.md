# Validation Plan: remote-command-transport

**Date**: 2026-12-09

Inputs: `implementation/plan.md` (R1-R20, Domain Glossary), `requirements.md`, `design/ux.md` (UX-01..UX-42, save-first semantics), `decisions/ADR-001..006`. Placeholders only (`<wrapper>`, `<workspace>`, `example.com`). All new Go tests call `t.Parallel()`, use fake clocks, helper-process wrappers and an in-process `x/crypto/ssh` server, and never use `t.Setenv` or real sleeps (plan, Validation Matrix footer; `deterministic-fast-tests`).

## Happy Path Scenario

Given a local instance with only direct SSH remotes (requirements.md Baseline) and `ssh_command_remotes` enabled in the config file, when a signed-in owner adds a Command remote (`<wrapper> ssh {target} --`, workspace `<workspace>`, base path `/home/<user>/code`) and clicks "Test and save" (the remote is saved first, then tested) then creates a session on it, then the remote shows Connected and the session has a worktree, a tmux session, a live terminal stream and an approval that round-trips, with no host, user, key or fingerprint entered by hand (for `stdio` paths there is one Trust click). *(Hermetic form: `TestRemoteCommandSession_should_CreateWorktreeTmuxAndApproval_When_RemoteIsHelperWrapperFrontingTestSshd`; real form: Story 7.1.3 owner run.)*

## Requirement -> Test Mapping

Test names use `Method_should_Expected_When_Condition`. "Path" notes which gate outcome executes the test (ADR-001): A = stdio SSH (A, A', A-D), B = exec transport (B, B-D), All = every path. Every requirement has a Unit happy, a Unit error and an Integration row. Non-code items (owner run, review) are flagged Manual and always paired with an automated row.

### R1: Session on a `<wrapper>` workspace works end to end

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R1 | `server/services/remote/factory_stdio_test.go` | `StdioFactoryRun_should_ReturnGitVersionAndExit128_When_HelperWrapperFrontsTestSshd` | Unit | Happy path (Path A) |
| R1 | `server/services/remote/factory_stdio_test.go` | `StdioFactoryBuild_should_ReturnErrUnknownHostKey_When_NoKnownHostsEntry` | Unit | Error path (Path A) |
| R1 | `server/services/remote/factory_command_test.go` | `CommandFactoryRun_should_ReturnStdoutAndRealRc_When_HelperWrapperIsLossy` | Unit | Happy path (Path B) |
| R1 | `server/services/remote/factory_command_test.go` | `CommandFactoryBuild_should_ReturnErrKindDisabled_When_FlagOff` | Unit | Error path (Path B) |
| R1 | `server/services/remote/factory_stdio_test.go` | `StdioFactoryIdentity_should_UseNoneThenAgent_When_SpikeG2IsNone` | Unit | Identity per spike (Story 4.1.2) |
| R1 | `server/services/remote/identity_agent_test.go` | `AgentAuth_should_AuthenticateThroughAgent_When_SshAuthSockSetInServerEnv` and `IdentityFile_should_FailAtSaveNamingPathOnly_When_UnreadableOrGroupReadable` | Unit | Task 4.1.2b: agent from the server's `SSH_AUTH_SOCK`, optional identity file; unset socket skips the method with a named cause |
| R1 | `server/services/sessioncreate/remote_command_integration_test.go` | `TestRemoteCommandSession_should_CreateWorktreeTmuxAndApproval_When_RemoteIsHelperWrapperFrontingTestSshd` | Integration | Worktree + tmux + approval via `tests/e2e/sshd/main.go` behind helper wrapper; path chosen by gate |
| R1 | `session/sshtransport/*_characterization_test.go`, `session/sshremote/*_characterization_test.go`, `server/services/sessioncreate/remote_direct_characterization_test.go` | see R4 | Integration | Story 2.1.0 pins the direct-remote baseline that Story 7.1.2 extends for the wrapper path |
| R1 | owner-run-checklist.md (Story 7.1.3) | `owner_should_CreateSessionOnRealWorkspace_When_FlagOn` | Manual | Real `<wrapper>` workspace; wall time recorded in how-to |

### R2: One field set and one Test click

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R2 | `session/domain/remotespec/capabilities_test.go` | `Capabilities_should_ListOnlyCommandBaseAndTarget_When_KindIsCommand` | Unit | Happy path: field shape per kind |
| R2 | `config/types_remote_kind_test.go` | `RemoteConfigValidate_should_RejectHost_When_KindCommand` | Unit | Error path: `host is not used by kind command` |
| R2 | `server/services/remote/probe_rpc_test.go` | `TestRemoteConnection_should_ReturnOrderedProbeReport_When_SavedCommandRemoteIsHealthy` | Unit | Happy path: ordered `ProbeStep`s |
| R2 | `server/services/remote/probe_rpc_test.go` | `TestRemoteConnection_should_ReturnInvalidArgument_When_DraftIsCommandBearing` | Unit | Error path: "command remotes are tested after saving" |
| R2 | `server/services/remote/remote_service_stdio_flow_test.go` | `StdioFlow_should_PassSecondTest_When_SaveTestTrustTestRuns` | Integration | save (no pre-save gate, "needs trust") -> test (fingerprint) -> `TrustRemoteHostKey` by name -> test passes (Story 4.1.1) |
| R2 | `session/cmdtransport/probe_stdio_test.go` | `StdioProbe_should_ReportBannerAuthHostKeyCommandExitRoundtripThenSharedSteps_When_HelperWrapperFrontsTestSshd` | Unit | Path A probe steps in order: `wrapper_found`, `ssh_banner` (`SSH-2.0-` prefix), `ssh_auth` (method per Story 4.1.2), `host_key`, `command_ran` + `exit_roundtrip` (exec `exit 7`, real status over SSH, no sentinel), then shared `base_path`, `tmux_git`, `approvals` (Story 4.1.1b) |
| R2 | `session/cmdtransport/probe_stdio_test.go` | `StdioProbe_should_NameWrapperDidNotRespond_When_LiveProcessIsSilent` | Unit | Error path: silent live process fails `ssh_banner`; unknown key yields `host_key` with fingerprint, changed key yields the "changed" variant |
| R2 | `server/services/remote/remote_service_flow_test.go` | `CreateThenTest_should_LeaveRemoteSavedNotYetVerified_When_TestFailsOrIsCancelled` | Integration | Save-first (ADR-002 item 5, Story 5.1.3): failed or cancelled test deletes nothing |
| R2 | `tests/e2e/remote-command.spec.ts` | `command_remote_should_ShowConnected_When_TestAndSaveClicked` | Integration | Playwright against fake wrapper (see UX-02) |

### R3: ssh_config alias works by name, host key still enforced (stage 2)

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R3 | `session/sshconfig/resolve_test.go` | `Parse_should_ReturnHostPortUserProxyJump_When_SshGOutputIsCanned` | Unit | Happy path (Story 6.1.1) |
| R3 | `session/sshconfig/resolve_test.go` | `Parse_should_ListCertificatefileAndStrictNo_When_UnsupportedDirectivesPresent` | Unit | Error path: `Unsupported == [certificatefile, stricthostkeychecking=no]` |
| R3 | `session/sshconfig/resolve_test.go` | `Resolve_should_ReturnTimedOut_When_FakeRunnerBlocksPast5s` | Unit | Error path: `ssh -G timed out` |
| R3 | `session/sshconfig/resolve_test.go` | `Fallback_should_RefuseConfig_When_MatchOrPercentTokenInIncludedFile` | Unit | Error path: fallback refusal |
| R3 | `session/sshconfig/resolve_test.go` | `Resolve_should_BlockWithoutSpawn_When_MatchExecInConfigOrIncludedFile` | Unit | Error path: pre-scan (Include followed) names `Match exec`; fake runner asserts `ssh -G` never spawned; `Match host x` without `exec` resolves (Story 6.1.1) |
| R3 | `session/sshconfig/resolve_test.go` | `Resolve_should_BlockNamingCanonicalizeHostname_When_SshGOutputHasCanonicalizeYes` | Unit | Error path: blocking, not a warning; `certificatefile` and `stricthostkeychecking no` stay warnings |
| R3 | `session/sshconfig/resolve_test.go` | `ConfigPath_should_ComeOnlyFromGlobalSettingOrEnv_When_SshGSpawned` | Unit | `ssh_config_path` (`config.json` top-level key or `STAPLER_SQUAD_SSH_CONFIG`): default spawns no `-F`; argv is exactly `ssh -G -- <alias>` (ADR-005 item 2) |
| R3 | `server/services/remote/factory_sshconfig_test.go` | `SshconfigFactoryRun_should_DialTcpWithResolvedPortUserKey_When_AliasIsDirect` | Integration | Alias -> `localhost:<test port>` against test sshd |
| R3 | `server/services/remote/factory_sshconfig_test.go` | `SshconfigFactoryBuild_should_SpawnSshW_When_AliasHasProxyJump` | Integration | argv exactly `ssh -W <hostname>:<port> -- <alias>`, no shell |
| R3 | `session/sshconfig/resolve_test.go` | `ConfigSshFixture_should_BuildSshWArgv_When_WildcardProxyCommandBlockResolves` | Integration | Fixture only; labeled "unobserved against a real generated block" (Story 6.1.6) |

### R4: Direct remotes unchanged (no regression)

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R4 | `session/sshtransport/ssh_pool_characterization_test.go` | `Pool_should_ReplaceStaleClientAndRedialOnceWithReconnectsFiringOnce_When_TargetFingerprintChangesOrClientKilled` | Integration | Story 2.1.0a: green on unmodified code before any 2.1.x change; also remote deleted closes the client |
| R4 | `session/sshremote/approval_relay_characterization_test.go` | `Relay_should_WakePollLoopOnce_When_OneReconnectEmitted` | Integration | Story 2.1.0a: pins relay wake-up before the `UnixDialer` port |
| R4 | `server/services/sessioncreate/remote_direct_characterization_test.go` | `TestRemoteDirectSession_should_CreateWorktreeTmuxAndApprovalRoundTrip_When_RemoteIsTestSshd` | Integration | Story 2.1.0b: unmodified code, `tests/e2e/sshd/main.go` as a direct remote; extended by Story 7.1.2 |
| R4 | `direct-remote-smoke.md` (Story 2.1.5) | `owner_should_CreateSessionAnswerApprovalOpenTerminalAndSeeNewConfigApplied_When_DirectRemoteOnIsolatedInstance` | Manual | Exit gate of Epic 2.1; isolated manual instance (own port, instance, tmux socket); Phase 3 and Epic 4.x do not start until recorded; paired with the characterization rows |
| R4 | `server/services/remote/registry_test.go` | `RegistryTransport_should_ReturnSshTransportEquivalentToToday_When_KindEmptyOrSsh` | Unit | Happy path |
| R4 | `server/services/remote/registry_test.go` | `RegistryTransport_should_ReturnErrUnknownKind_When_KindBogus` | Unit | Error path |
| R4 | `session/proccontract/execution_target_test.go` | `RemoteExecutionTarget_should_UseInjectedRunnerAndPtyFactory_When_BuiltWithFakes` | Unit | Seam (Story 2.1.2): `pane.GetPTYSession` never type-asserts `*SSHRunner` |
| R4 | `session/proccontract/deps_test.go` | `ProccontractDeps_should_NotImportSshtransport_When_GoListDepsRun` | Unit | Layering check |
| R4 | `session/tmux/remote_command_test.go` | `BuildRemoteCommand_should_MatchGolden_When_MovedFromSshtransport` | Unit | Byte-identical quoting after move (Story 2.1.1, Path B/A') |
| R4 | `session/sshremote/approval_relay_test.go` + `health_prober_test.go` | existing suites, assertions unchanged | Integration | Run with SSH adapters; only constructor call sites edited (Task 2.1.3c) |
| R4 | `session/sshtransport/ssh_pool_test.go` | `GetOrDial_should_UseTcpAndPassUnchangedTests_When_DialIsNil` | Integration | Default `SSHTarget.Dial` nil = TCP |
| R4 | `tools/ci/guardpaths` | `go test ./tools/ci/guardpaths` | Integration | Path-keyed guards still match; kind-switch grep returns nothing (Story 2.1.4) |

### R5: Run / RunStdout / Start / PTY / probe

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R5 | `session/cmdtransport/runner_test.go` | `Start_should_RoundTrip1MiBAndReturnNilOnWait_When_CatRunsOverHelperWrapper` | Unit | Happy path (Path B) |
| R5 | `session/cmdtransport/runner_test.go` | `Run_should_ReturnExitErrorCode7_When_RemoteExits7AndWrapperReturns1` | Unit | Error path: in-band code (Path B) |
| R5 | `session/cmdtransport/pty_test.go` | `StartPty_should_ObserveResize24x80Then40x120_When_HelperRecordsWindowSize` | Unit | PTY happy path |
| R5 | `session/cmdtransport/pty_test.go` | `PtyClose_should_ExitProcessGroupWithoutGoroutineLeak_When_Closed` | Unit | PTY error/cleanup path |
| R5 | `session/cmdtransport/probe_test.go` | `Probe_should_ReportStdoutCleanFail_When_WrapperPrintsBanner` | Unit | Probe error path |
| R5 | `session/cmdtransport/probe_common_test.go` | `SharedSteps_should_FailTmuxGitNamingGit_When_FakeRunnerLacksGit` | Unit | Story 4.0.2, any runner: also `base_path` fails on a missing path; `shell_tools` fails (blocking) without `sh`, warns naming `base64` or `mktemp`; `approvals` warns without `socat` or `timeout` |
| R5 | `session/cmdtransport/probe_common_test.go` | `SharedSteps_should_KillProcessGroupAndRunNoLaterStep_When_CtxCancelledMidProbe` | Unit | Cancellation (`goleak`); step timeout 30 s and whole-probe 90 s on a fake clock |
| R5 | `server/services/remote/factory_command_test.go` | `CommandFactoryTransport_should_HaveRunnerPtyApprovalLivenessProbe_When_FlagOn` | Integration | All five ports populated (Story 4.2.6) |
| R5 | `server/services/remote/factory_stdio_test.go` | `StdioFactoryTransport_should_ServeRunStartPtyAndLiveness_When_HelperWrapperFrontsTestSshd` | Integration | Path A parity with direct remote |

### R6: Approval relay decision (works or degrades visibly)

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R6 | `session/sshremote/approval_relay_test.go` | `Relay_should_WakeOncePerReconnect_When_FakeUnixDialerEmitsOneReconnect` | Unit | Happy path: `UnixDialer` port (Story 2.1.3) |
| R6 | `session/cmdtransport/bridge_test.go` | `BridgeDialUnix_should_RoundTripBytesAndKillGroupOnClose_When_FakeRemoteShellListens` | Unit | Happy path (Path B / A') |
| R6 | `session/cmdtransport/bridge_test.go` | `BridgeStart_should_DegradeWithWarn_When_SocatOrTimeoutAbsent` | Unit | Error path (A-D / B-D): probe step `approvals` = warn |
| R6 | `session/cmdtransport/streamconn_test.go` | `StreamConn_should_RoundTripAndCloseStdin_When_FakeStartTriple` | Unit | Adapter happy path |
| R6 | `session/cmdtransport/bridge_test.go` | `WarmSpare_should_ConnectInsideHookWindow_When_PathBApprovalDials` | Unit | Latency budget from `hook_injector.go` attempts/timeout |
| R6 | `session/sshremote/approval_relay_stdio_test.go` | `Relay_should_RoundTripApproval_When_StreamlocalAcceptedOverStdioClient` | Integration | Path A, existing relay test reused (Task 4.1.3a) |
| R6 | `session/sshremote/approval_relay_stdio_test.go` | `Relay_should_RoundTripApprovalOverBridge_When_StreamlocalRefused` | Integration | Path A' on a new exec channel of the pooled client |
| R6 | `server/services/approvals/hook_injector_test.go` | `SetupRemoteApprovalHooks_should_StartSessionAndLogWarn_When_BridgeUnavailable` | Integration | Degrade branch keeps session active; UI text "approvals unavailable on this remote" |

### R7: Bounded concurrency

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R7 | `session/cmdtransport/limiter_test.go` | `Acquire_should_BlockFourthShortSlotUntilRelease_When_Limit4WithApprovalReserve` | Unit | Happy path; approval acquire still succeeds; `limiter_waits` increments |
| R7 | `session/cmdtransport/limiter_test.go` | `Acquire_should_ReturnCtxErrorAndCountTimeout_When_DeadlineElapsesOnFakeClock` | Unit | Error path |
| R7 | `session/cmdtransport/shell_test.go` | `ShellPool_should_StartAtMostThreeWrappers_When_20RunCallsIssued` | Unit | Latency/bounding (Path B; Story 4.2.2, written only if the Story 4.2.7 checkpoint measured session create over 60 s) |
| R7 | `server/services/remote/registry_test.go` | `RegistryTransport_should_ShareOneLimiter_When_TwoLookupsForSameRemote` | Integration | Cached Transport shares limiter, shells, `Reconnects()` source |
| R7 | `server/services/remote/registry_test.go` | `RegistryEvict_should_DrainInFlightRunAndCloseIdleShellsAndSpare_When_UpdateRemoteChangesConfig` | Integration | Drain (Task 2.1.4e); old+new limiters bounded to 2x for the drain window |
| R7 | `server/services/remote/probe_rpc_test.go` | `TestRemoteConnection_should_ReturnResourceExhausted_When_SecondCallInsideCooldown` | Integration | 10 s injectable-clock cooldown; prober needs-trust spawns 0 wrappers over 10 ticks (R12 cross-check) |
| R7 | `session/sshremote/health_prober_cost_test.go` | `Prober_should_SpaceProbesAtLeast60sApart_When_KindSpawnsProcess` | Unit | Story 4.0.3a: kinds `stdio` and `command` (table `SpawnsProcess`) on a fake clock; kind `ssh` keeps its 15 s interval (assert unchanged) |
| R7 | `session/sshremote/health_prober_cost_test.go` | `Prober_should_DoubleIntervalToFifteenMinCapAndResetOnSuccess_When_ConsecutiveFailures` | Unit | Exponential backoff with cap and reset |
| R7 | `session/sshremote/health_prober_cost_test.go` | `Prober_should_StartNoSecondProbeAndCancelAt30s_When_ProbeStillRunningAtNextTick` | Unit | No overlap; per-probe 30 s timeout |
| R7 | `session/sshremote/health_prober_cost_test.go` | `Prober_should_StartWrapperAtMost20TimesPerHourAndReportDisconnectedWithCause_When_WrapperAlwaysFailsAcross3Hours` | Integration | Story 4.0.3b: counting helper wrapper, fake clock advanced 3 hours, no real sleep; explicit Test and `remote trust` are exempt; process-start counter equals the helper's count |
| R7 | `session/cmdtransport/limiter_test.go` | `Acquire_should_ReturnSameLimiter_When_TwoRegistryLookups` | Unit | Story 4.0.1 (Path B and A' only) |

### R8: Trust explicit; prefix operator-supplied only

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R8 | `server/services/remote/auth_fence_test.go` | `RequireAuthenticatedCaller_should_Pass_When_ValidBearerOrCookie` | Unit | Happy path |
| R8 | `server/services/remote/auth_fence_test.go` | `RequireAuthenticatedCaller_should_ReturnUnauthenticated_When_NoCredentialOrNoIdentityInContext` | Unit | Error path, fails closed; also with `acknowledge_trust=true` |
| R8 | `server/services/remote/auth_fence_test.go` | `TestAuthFence_should_AcceptBearerToken_When_CallerHoldsLocalToken_AcceptedResidual` | Unit | Named accepted residual (ADR-002 item 6): a token-holding agent session passes; the test comment says it can already edit `config.json`; the fence stops callers with no credential, not that agent |
| R8 | `server/services/remote/remote_service_fence_test.go` | `ResolveSSHAlias_should_ReturnUnauthenticated_When_NoCredentialEvenWithFlagOn` | Integration | Alias RPC fenced (ADR-005 item 2, Story 6.1.4a); Match exec can run commands |
| R8 | `server/services/remote/remote_service_fence_test.go` | `CreateUpdateRemote_should_ReturnInvalidArgument_When_AcknowledgeTrustFalseForStdioCommandOrSshconfig` | Integration | `true` required for all three kinds yet never authorization (Story 3.1.1) |
| R8 | `server/services/remote/remote_service_fence_test.go` | `UpdateRemote_should_ReturnInvalidArgumentAndLeaveRemoteUnchanged_When_KindChanged` | Integration | "kind cannot be changed; delete the remote and add it again"; an unauthenticated caller still gets `Unauthenticated` (fence runs first) |
| R8 | `server/services/remote/provenance_test.go` | `ProtoDescriptors_should_HaveSshConfigPathOnNoMessage_When_WalkingAllMessages` | Unit | `ssh_config_path` is a global config/env setting, on no proto message; `alias` and `command` only on saved-remote messages |
| R8 | `config/types_remote_kind_test.go` | `Config_should_ReadSshConfigPathFromTopLevelKeyOrEnvOnly_When_Loaded` | Unit | Not a `RemoteConfig` field |
| R8 | `server/services/remote/auth_fence_test.go` | `UpdateRemote_should_ReturnUnauthenticated_When_SavedRemoteIsCommandAndRequestOmitsKind` | Unit | Fence key is the saved or requested kind, whichever is command-bearing; driven through `middleware.Auth(stubValidator)` (Task 1.2.3a) |
| R8 | `config/types_remote_kind_test.go` | `Validate_should_RejectName_When_CommandBearingNameHasWildcardSpaceOrExceeds64` | Unit | Name charset `^[A-Za-z0-9._-]{1,64}$` for command-bearing kinds (Story 3.1.1) |
| R14 | `session/sshremote/health_prober_trust_test.go` | `Prober_should_ReturnToNeedsTrust_When_TargetOrCommandEdited` | Unit | Unconditional re-trust, identity `[stdio.<name>.invalid]:22` (Story 4.0.4) |
| R4 | `server/services/remote/registry_test.go` | `CliAndServer_should_BuildRegistryThroughSameExportedConstructors_When_Wired` | Unit | `NewRegistry` and `RegisterBuiltinFactories` exported, built once (Task 2.1.4b) |
| R8 | `cmd/commands/remote_trust_test.go` | `RemoteTrust_should_ExitNonZeroAndSpawnNothing_When_FlagOffUnknownNameOrKindHasNoRequiresHostKeyTrust` | Integration | CLI refuses what the fence refuses (Story 4.0.4); the terminal is the trusted channel |
| R8 | `server/services/remote/provenance_test.go` | `ProtoDescriptors_should_HaveNoCommandAliasConfigPathIdentityEnvField_When_WalkingForbiddenMessages` | Unit | Reflection over `CreateSessionRequest`, `RemoteTarget`, federation, webhook, backlog, `DraftRemoteTarget`, `RemoteConfigProto` scoping |
| R8 | `server/services/remote/provenance_test.go` | `McpToolRegistry_should_HaveNoRemoteCreationTool_When_Listed` | Unit | Error path: no MCP route |
| R8 | `session/domain/remotespec/capabilities_test.go` | `Validate_should_RejectEnvPassthroughValue_When_NameFailsGrammar` | Unit | Names only; values never stored |
| R8 | `server/services/flagsvc/feature_flag_specs_test.go` | `UpdateFeatureFlag_should_ReturnPermissionDenied_When_TargetIsCommandOrConfigFlag` | Integration | Flags config-file only |
| R8 | `server/services/remote/remote_service_fence_test.go` | `CreateUpdateTestTrust_should_ReturnUnauthenticated_When_DefaultConfigAndNoCredential` | Integration | All four RPCs on kinds `command`/`stdio`/`sshconfig`, even with `acknowledge_trust=true` |
| R8 | `server/services/remote/remote_convert_test.go` | `ListRemotes_should_RedactCommandAndSetCommandRedacted_When_CallerUnauthenticated` | Integration | Redaction (ADR-002 item 8) |

### R9: No company hostnames or workspace names

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R9 | `tools/ci/contentgate/contentgate_test.go` | `Scan_should_AllowPlaceholders_When_FileUsesWrapperAndWorkspaceTokens` | Unit | Happy path |
| R9 | `tools/ci/contentgate/contentgate_test.go` | `Scan_should_FailWithFileAndLine_When_ForbiddenNameInFixture` | Unit | Error path (the forbidden-term list lives in the gate, not in this doc) |
| R9 | `tools/ci/contentgate/contentgate_test.go` | `ScanRepoPaths_should_PassOnPlanDirNewGoFilesAndDocs_When_RunInCI` | Integration | Runs over `project_plans/remote-command-transport/`, new Go files, `docs/how-to/add-a-command-remote.md`, web fixtures (Task 7.1.1b) |
| R9 | `session/cmdtransport/spike_harness_test.go` | `HarnessOutput_should_ContainNoFingerprintOrWorkspaceName_When_RunAgainstFakeStdioServer` | Unit | Harness output hygiene (Story 0.1.1) |

### R10: Wrapper behavior measured, not assumed

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R10 | `session/cmdtransport/conn_test.go` | `ProcessConnHandshake_should_ReportExit7_When_InProcessSshServerRelayedByHelper` | Unit | Verifies the harness handshake/exit-status logic (the harness is `//go:build ignore`) |
| R10 | `session/cmdtransport/helper_process_test.go` | `HelperWrapper_should_EmulateLossyExitStderrNoiseOrphanAndBanner_When_ModeSelected` | Unit | Fake wrapper fidelity (Task 1.1.2c) |
| R10 | `session/cmdtransport/spike_harness_test.go` | `Gates_should_BeTriState_When_HarnessJsonParsed` | Unit | Error path: `unmeasured` is not `fail` |
| R10 | `decisions/ADR-001` gate table check | `GateTable_should_SelectExactlyOnePath_When_EachDocumentedOutcomeApplied` | Integration | Table-driven over the nine documented outcomes, including G4a `unmeasured` -> ask owner |
| R10 | `session/cmdtransport/spike_harness_test.go` | `HarnessJson_should_ReportG6SocatTimeoutShBase64Mktemp_When_FakeStdioServerAnswersCommandV` | Unit | G6 tools tri-state: `g6_socat`, `g6_timeout`, `g6_sh`, `g6_base64`, `g6_mktemp`; absent or `unmeasured` socat selects the D variant |
| R10 | `session/cmdtransport/probe_common_test.go` | `ShellToolsStep_should_FailWithoutShAndWarnForBase64OrMktemp_When_RunnerLacksThem` | Unit | The same five tools at runtime (`shell_tools`, `approvals`) so the report matches the spike |
| R10 | spike `README-run.txt` (Task 0.1.2a) | `owner_should_RecordG1toG6OrphanAndLatency_When_WorkspaceRunning` | Manual | Owner-run measurement; recorded in ADR-001 |

### R11: stdout clean, stderr separate

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R11 | `session/cmdtransport/runner_test.go` | `RunStdout_should_ReturnBytes610062AndStderrErr_When_RemotePrintsNulAndStderr` | Unit | Happy path (`-z`-safe) |
| R11 | `session/cmdtransport/probe_test.go` | `Probe_should_FailStdoutCleanWithHexDump_When_BannerOnStdout` | Unit | Error path |
| R11 | `session/cmdtransport/stderrring_test.go` | `StderrRing_should_KeepLast8192Bytes_When_Child_Writes200KiBThenExits1` | Unit | Bounded stderr, no block |
| R11 | `server/services/remote/probe_rpc_test.go` | `ProbeReport_should_NeverContainStdout_When_WrapperEmitsSecretsOnStdout` | Integration | Report and captured logs contain no secret substring |

### R12: Exit codes, cancellation, orphans

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R12 | `session/cmdtransport/process_test.go` | `Start_should_KillGroupAndReturnFromWait_When_CtxCancelledWithGrandchildHoldingStdout` | Unit | Happy path; `goleak` clean |
| R12 | `session/cmdtransport/runner_test.go` | `Run_should_ClassifyTransportAmbiguousOrExit_When_NoSentinelBeforeAfterOrWithSentinel` | Unit | Error path: `ErrTransport` / `ErrAmbiguous` / exit 128 never retried |
| R12 | `session/cmdtransport/runner_test.go` | `Run_should_HonorOnlyFinalNonceLine_When_OutputForgesSentinelText` | Unit | Nonce not forgeable |
| R12 | `session/cmdtransport/process_test.go` | `Start_should_LeaveZeroZombies_When_CtxCancelledWithoutCallerWait` | Unit | Single reaper |
| R12 | `server/services/remote/probe_rpc_test.go` | `TestRemoteConnection_should_KillWrapperGroupAndLeaveRemoteSaved_When_ClientAbortsRpc` | Integration | Story 4.0.2 and UX-17: server cancels the probe ctx; `goleak` clean |
| R12 | `session/cmdtransport/shell_test.go` | `ShellPool_should_FailOnlyCancelledCallAndCleanRemoteDir_When_OneOfThreeCtxCancelled` | Integration | Neighbour isolation; replacement shell cleanup frame |
| R12 | `session/cmdtransport/shell_test.go` | `ShellPool_should_RestartAndIncrementCounter_When_ShellKilledMidRun` | Integration | `persistent_shell_restarts` |
| R12 | `server/services/remote/registry_test.go` | `RegistryCloseAll_should_DrainWithin5sAndLeaveNoGoroutines_When_ServerShutsDown` | Integration | `goleak` |
| R12 | spike `README-run.txt` | `owner_should_RecordOrphanSurvivesOrDies_When_SigtermTestRun` | Manual | Remote orphan after SIGTERM (`ps -eo args`, not `pgrep -f`) |

### R13: Connection reuse and latency

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R13 | `session/sshtransport/ssh_pool_test.go` | `GetOrDial_should_ReuseClient_When_DialReturnsInProcessPipeToTestSshd` | Unit | Happy path (Story 3.2.1) |
| R13 | `session/sshtransport/dial_over_conn_test.go` | `DialOverConn_should_ReturnHandshakeTimeoutAndKillChild_When_HelperNeverSpeaks` | Unit | Error path (fake clock 100 ms) |
| R13 | `session/cmdtransport/conn_test.go` | `ProcessConnRead_should_ReturnTimeoutNetError_When_ReadDeadlinePassesOnFakeClock` | Unit | Deadlines via timers |
| R13 | `session/cmdtransport/shell_test.go` | `ShellPool_should_ServeEveryCallItsOwnRcAndBytes_When_20CallsShare3Shells` | Integration | Amortized tunnels |
| R13 | `session/sshtransport/ssh_pool_test.go` | `ApprovalBridge_should_UseNewExecChannelOfPooledClient_When_PathAPrime` | Integration | No new wrapper process per approval |
| R13 | `path-b-checkpoint.md` (Story 4.2.7) | `owner_should_RecordExit7RoundTripStdoutCleanShellToolsAndSessionCreateWallTime_When_SliceBuilt` | Manual | Path B: session create at or under **60 s** (INFERRED, owner may tune) marks Story 4.2.2 not executed; over 60 s schedules the pool with the new number as its target; failing exit codes or stdout stop the agent and ask the owner. Paired with the automated Path B rows (R5, R11, R12) |
| R13 | `owner-run-checklist.md` (Story 7.1.3) | `owner_should_RecordPathASessionCreateAtMost2xDirectRemote_When_SameHost` | Manual | Path A: session-create wall time at most **2x** a direct remote on the same host (INFERRED, owner tunes at the checkpoint); recorded in the how-to |

### R14: Final-hop pinning

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R14 | `session/sshtransport/dial_over_conn_test.go` | `DialOverConn_should_PassIdentityStringAsNewClientConnAddress_When_Dialing` | Unit | Callback receives exactly `[stdio.<name>.invalid]:22` / `HostKeyAlias` / `[hostname]:port` |
| R14 | `session/sshtransport/dial_over_conn_test.go` | `DialOverConn_should_ReturnErrUnknownHostKeyAndWriteNothing_When_KeyNotInStore` | Unit | Error path |
| R14 | `session/sshremote/known_hosts_test.go` | `KnownHosts_should_KeyEntryByHostKeyAliasElseBracketHostPort_When_ProxiedAlias` | Unit | Key format (Task 3.2.2b) |
| R14 | `server/services/remote/remote_service_stdio_flow_test.go` | `ResolveRemoteTarget_should_AskRegistryDialTargetAndNeverReadHostPort_When_KindStdio` | Integration | `Registry.DialTargetFor`; `ssh` kind TCP target unchanged |
| R14 | `server/services/remote/factory_sshconfig_test.go` | `ProxiedAlias_should_PromptFinalHopAndNotJump_When_FirstConnectAndJumpKeyChanges` | Integration | Jump-host key change never prompts |
| R14 | `cmd/commands/remote_trust_test.go` | `RemoteTrust_should_WriteEntryOnlyAfterYes_When_TtyPromptAnswered` | Integration | Also `no`/EOF writes nothing; `--fingerprint` match trusts, mismatch exits non-zero with nothing written |
| R14 | `session/sshremote/health_prober_test.go` | `Prober_should_StartWrapperZeroTimesAndReportNeedsTrust_When_StdioHasNoKnownHostsEntry` | Integration | 10 fake-clock ticks; then one dial after an entry appears (store re-read per tick) |

### R15: Placeholder and alias injection

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R15 | `session/domain/remotespec/argv_test.go` | `Expand_should_ReturnWholeElements_When_TargetPlaceholderInArgv` | Unit | Happy path |
| R15 | `session/domain/remotespec/argv_test.go` | `NewTargetName_should_RejectLeadingDashSpaceNewlineNulAndDotDotSegment_When_Invalid` | Unit | Error path; `owner/ws` accepted |
| R15 | `session/domain/remotespec/argv_test.go` | `Validate_should_RejectUnknownPlaceholderUnbalancedBraceAndMissingDoubleDash_When_KindCommandSaved` | Unit | Error path: `unknown placeholder {foo}`, `unbalanced brace`, `missing "--" before remote command` for kind `command` only |
| R15 | `session/domain/remotespec/argv_test.go` | `Validate_should_AcceptStdioArgvWithAndWithoutDoubleDash_When_KindStdio` | Unit | Kind-aware rule: `<wrapper> ssh --stdio {target}` passes, an argv that also contains `--` passes |
| R15 | `session/domain/remotespec/alias_test.go` | `NewSSHConfigAlias_should_RejectLeadingDashAndEquals_When_OptionShaped` | Unit | `-oProxyCommand=x` |
| R15 | `session/sshconfig/resolve_test.go` | `ResolveAlias_should_SpawnExactArgvSshGDashDashAlias_And_RejectHostlessAliasBeforeSpawn_When_Resolving` | Integration | Membership check, `--` before alias, no request `-F` |
| R15 | `session/tmux/remote_command_test.go` | `BuildRemoteCommand_should_QuoteHostileArgsByteIdentically_When_Framed` | Integration | Base64 frames equal the direct form (Story 4.2.2) |

### R16: Observability

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R16 | `session/cmdtransport/metrics_test.go` | `ProcessStarts_should_IncrementByKindRemoteResult_When_WrapperStartedOrFails` | Unit | Happy path; also `limiter_in_use`, `limiter_waits`, `limiter_timeouts` |
| R16 | `session/cmdtransport/metrics_test.go` | `Logs_should_ExcludeStdoutArgvValuesAndEnv_When_ProbeFailsWithSecretsOnStdout` | Unit | Error path |
| R16 | `server/services/remote/startup_warn_test.go` | `StartupWarn_should_ListNameAndResolvedPathOnly_When_CommandRemotesConfigured` | Unit | WARN line |
| R16 | `server/services/remote/probe_rpc_test.go` | `ProbeCounter_should_IncrementStepStdoutCleanFail_When_BannerWrapperProbed` | Integration | `remote.probe{step,result}`; cooldown counter |
| R16 | `session/sshconfig/resolve_test.go` | `ResolveDuration_should_RecordSpawnsOver100ms_When_SlowFakeRunner` | Integration | `sshconfig.resolve_duration` |

### R17: Feature flag and rollback

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R17 | `server/services/flagsvc/feature_flag_specs_test.go` | `FeatureFlags_should_DefaultBothSshCommandAndSshConfigFalse_When_FreshConfig` | Unit | Happy path (golden updated) |
| R17 | `server/services/remote/registry_test.go` | `RegistryTransport_should_ReturnErrKindDisabled_When_SavedCommandOrSshconfigRemoteAndFlagOff` | Unit | Error path; `ListRemotes` still lists it |
| R17 | `session/sshremote/health_prober_test.go` | `Prober_should_ReportDisconnectedWithReason_When_ErrKindDisabled` | Unit | Prober state |
| R17 | `server/services/remote/remote_service_flag_test.go` | `FlagRollback_should_KeepRemotesListedAndRefuseConnect_When_FlagTurnedOffThenOn` | Integration | Saved remotes survive round trip; no config rewrite |
| R17 | `config/config_compat_test.go` | `Config_should_LoadOldJsonWithoutKind_When_ReadByNewBinaryAndOldBinaryDropsNewKeys` | Integration | Migration reversibility; `kind` empty = `ssh` |

### R18: PTY semantics

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R18 | `session/pane/io_test.go` | `GetPTYSession_should_UsePtyFactory_When_TargetHoldsFakeFactory` | Unit | Happy path |
| R18 | `session/cmdtransport/pty_test.go` | `StartPty_should_AddTFlagOnlyForPty_And_SetTermOnlyForThatSpawn_When_Starting` | Unit | `-t` never on exec; `TERM` only for PTY |
| R18 | `session/cmdtransport/pty_test.go` | `PtyClose_should_SendSighupViaMasterClose_When_Closed` | Unit | Error/cleanup path; spawn uses `creack/pty` (`Setsid`, no `Setpgid`) |
| R18 | `session/cmdtransport/pty_test.go` | `ProbeNoTty_should_WarnAndStillPass_When_WrapperAllocatesNoTty` | Integration | Warning, save permitted (UX-24) |

### R19: Stage order visible

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R19 | `session/cmdtransport/gate_table_test.go` | `PathMatrix_should_BuildStdioFactoryBeforeSshconfigFactory_When_RegistrationsListed` | Unit | Stage 1 factories register before the stage 2 factory |
| R19 | `server/services/remote/registry_test.go` | `RegistryKinds_should_BeSubsetOfRemotespecTable_When_AnyPath` | Unit | Error path: a kind outside the table fails; `sshconfig` row is `PathConditional` |
| R19 | `server/services/remote/factory_sshconfig_test.go` | `SshconfigFactory_should_ReuseStdioDialAdapter_When_ProxiedAliasBuilt` | Integration | Stage 2 reuses the Epic 3.2 adapter under Path A |
| R19 | plan.md "Stage ordering" + ADR-001 status | `reviewer_should_ConfirmStageOrderAndAcceptedPath_When_Task013aSigned` | Manual | Review item (plan matrix marks R19 as review) |

### R20: Settings UI and docs

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R20 | `web-app/src/components/settings/ArgvEditor.test.tsx` | `ArgvEditor_should_ShowFourRowsAndDelimitedPreview_When_PastedCommandSplit` | Unit | Happy path |
| R20 | `web-app/src/components/settings/ArgvEditor.test.tsx` | `ArgvEditor_should_SetAriaInvalidAndOfferSplit_When_ArgumentHasSpace` | Unit | Error path |
| R20 | `web-app/src/components/settings/AddRemoteForm.test.tsx` | existing tests, no edits | Unit | Direct default untouched (Task 5.1.1a) |
| R20 | `web-app/src/app/settings/remotes/page.test.tsx` | `RemotesPage_should_ShowDisabledWithReason_When_FlagOffAndSavedCommandRemote` | Unit | List state |
| R20 | `web-app/src/components/settings/AddRemoteForm.kind.test.tsx` | `AddRemoteForm_should_DisableCommandRadioWithSignInReasonOrConfigJsonReason_When_AuthStatusSaysUnauthenticatedOrAuthDisabled` | Unit | Auth state read from `GET /auth/status` (`auth_enabled`, `authenticated`), no proto field; the server fence stays authoritative |
| R20 | `web-app/src/app/settings/remotes/page.test.tsx` | `RemotesPage_should_ShowNeedsTrustAndHideEditTest_When_StdioNoKnownHostsOrCommandRedacted` | Unit | Needs trust row with Trust button or CLI line; redacted row "Command hidden. Sign in to view it." (or the turn-on-authentication text when `auth_enabled=false`) |
| R20 | `tests/e2e/remote-command.spec.ts` | `command_remote_should_AddAgainstFakeWrapperAndPassAxe_When_SignedIn` | Integration | e2e + Axe AA (Story 5.1.4) |
| R20 | `docs/how-to/add-a-command-remote.md` (docs-coverage) | `make docs-coverage` | Integration | Registry help sidecar present; how-to covers cached binary, `--`, `-t`, trust, auth prerequisite, troubleshooting table |

### Requirements.md traceability (items not already an R-ID row)

| requirements.md item | Mapped to |
|---|---|
| Success metric 1 (session end to end, no hand-entered host/key/fingerprint) | R1, UX-01, UX-02 |
| Success metric 2 (one field set, one Test and save click, authenticated caller; default config uses `config.json` + `remote trust`, accepted deviation) | R2, R8, R20, UX-02, UX-41 |
| Success metric 3a (session-create wall time measured: Path A <= 2x direct; Path B <= 60 s at the Story 4.2.7 checkpoint; both INFERRED) | R13 Manual rows (Story 4.2.7, Story 7.1.3); Story 4.2.2 built only if over 60 s |
| Success metric 4 (`~/.ssh/config` alias works by name, host key enforced) | R3, R14 |
| Success metric 5 (no regression) | R4 (Story 2.1.0 characterization, Story 2.1.5 smoke gate) |
| Performance SLO (burst bounded) | R7 |
| Security classification (trust delegated explicitly; prefix operator-supplied) | R8, UX-12 |
| Constraint: authenticated-caller fence incl. accepted bearer-token residual, config-only flags, `acknowledge_trust` UX only | R8, R17, UX-42 |
| Derived scope: prober cost control (60 s, backoff, 20 starts/hour) | R7, R12, R16 |
| Observability Requirements | R16 |
| Risk Control (additive, default off, rollback) | R17, R4 |
| Constraint: fixed stage order | R19 |
| Constraint: public repo free of company names | R9, UX-40 |
| Constraint: wrapper behavior measured | R10 |
| Rabbit holes: approval, PTY, stdout cleanliness, exit/cancel, reuse, host key, injection | R6, R18, R11, R12, R13, R14, R15 |
| Open questions 1-5 | R10 (Q1), R6 (Q2), R15 (Q3), R3 (Q4), R8/Capabilities table (Q5) |

## Migration Test

Plan Migration Plan is additive (new omitempty fields, proto fields at the next free numbers, no ent schema change, no backfill). There is no data migration to run down, so the template's schema migration test is N/A; the equivalent reversibility check is:

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| R17 | `config/config_compat_test.go` | `migration_should_be_reversible` | Migration | Load a config.json with `kind`/`command`/`target`/`alias`/`env_passthrough`, remove the fields, reload: behavior is direct-SSH as before; reload an old file without them: `kind==""` resolves to `ssh`; unknown keys dropped by an older decoder. Also asserts `ConfigVersion` unchanged and that a top-level `ssh_config_path` key is dropped cleanly by an older decoder. |

## UX Acceptance Tests

Tool column: Jest = web-app unit/component test (React Testing Library, existing jest setup); Playwright = `tests/e2e/remote-command.spec.ts` (`// @feature remote:create-command`, `data-testid`/ARIA locators, no `waitForTimeout`, isolated server seeded with `require_local_auth` on and the flag on in its config file, signed in through the existing helper); Manual = checklist run during the Story 7.1.3 owner run. Selectors in the Steps column are ARIA roles or labels, not CSS classes.

| UX Criterion | Test File | Test Name | Tool | Steps |
|---|---|---|---|---|
| UX-01: add Command remote in <= 9 interactions, no host/user/key/fingerprint | `tests/e2e/remote-command.spec.ts` | `ux01_should_AddCommandRemoteInNineInteractionsOrFewer_When_UsingPasteSplit` | Playwright | Count actions: select Command, open Paste, paste `<wrapper> ssh {target} --`, Split, workspace, base path, Name, Test and save; assert no Host/User/key/fingerprint field rendered |
| UX-02: one field set, one Test and save click (saved first, then tested); no further prompt for `command`, one Trust click for `stdio`; failed, cancelled or untrusted leaves it saved | `tests/e2e/remote-command.spec.ts` | `ux02_should_SaveWithNoExtraPrompt_When_KindCommandPasses` and `ux02_should_NeedExactlyOneTrustClick_When_KindStdio` | Playwright | Fake wrapper (command): dialog closes after Test and save. Fake stdio server: remote saved, fingerprint dialog, one Trust, auto re-test, closes; Escape on the dialog leaves "Saved, not yet trusted" in the list |
| UX-03: Direct SSH default, existing test unchanged | `web-app/src/components/settings/AddRemoteForm.test.tsx` | existing suite, no edits | Jest | Open dialog; Direct SSH radio checked, original fields and assertions pass |
| UX-04: no Command radio when flag off; no selector when both off | `web-app/src/components/settings/AddRemoteForm.kind.test.tsx` | `ux04_should_HideCommandRadioAndSelector_When_FlagsOff` | Jest | Mock flag list: command off, config on -> only Direct and alias; both off -> no `<legend>` selector |
| UX-05: paste + Split -> four rows, preview with four delimited args, announces "Split into 4 arguments." (kind `command` with `--`, kind `stdio` with `--stdio`) | `web-app/src/components/settings/ArgvEditor.test.tsx` | `ux05_should_YieldFourRowsPreviewAndAnnounce_When_PastedAndSplit` | Jest | Table over both kinds: paste `<wrapper> ssh {target} --` (command) and `<wrapper> ssh --stdio {target}` (stdio), click Split, assert 4 inputs, 4 outlined `<code>` units, status text; kind `command` shows the "End with `--`" hint and rejects a missing `--`, kind `stdio` has no `--` rule |
| UX-06: argument with space -> message + Split, `aria-invalid` | `ArgvEditor.test.tsx` | `ux06_should_ShowWholeCommandLineMessageAndSplitButton_When_ArgHasSpace` | Jest | Type `a b` in row 2, blur; assert message, button, `aria-invalid="true"` |
| UX-07: unknown placeholder blocks save | `ArgvEditor.test.tsx` | `ux07_should_BlockSaveWithAvailablePlaceholdersMessage_When_FooPlaceholder` | Jest | Enter `{foo}`; assert exact message and disabled save buttons |
| UX-08: workspace starting with `-` rejected before any request | `web-app/src/components/settings/RemoteKindFields.test.tsx` | `ux08_should_NameLeadingDashRuleAndSendNoRequest_When_WorkspaceStartsWithDash` | Jest | Type `-oX`; assert message and zero RPC calls |
| UX-09: shell metacharacters give non-blocking note | `ArgvEditor.test.tsx` | `ux09_should_ShowNonBlockingNote_When_ArgContainsPipe` | Jest | Type `a|b`; note shown, save still enabled |
| UX-10: Add focuses new row; Remove focuses previous/Add and announces count | `ArgvEditor.test.tsx` | `ux10_should_MoveFocusAndAnnounceRemaining_When_AddAndRemoveArguments` | Jest | Add -> new input focused; Remove row 3 -> row 2 focused, "Removed argument 3. 3 arguments remain."; remove all -> Add focused |
| UX-11: preview outlined units, "no shell", Copy announced (and fallback) | `web-app/src/components/settings/CommandPreview.test.tsx` | `ux11_should_RenderUnitsNoShellTextAndAnnounceCopy_When_CopyClicked` | Jest | Click Copy; "Command copied"; with clipboard unavailable, text pre-selected and "Select and copy the command." |
| UX-12: `command` trust note inline, info icon + "Note", no modal/checkbox/tooltip, owner wording | `web-app/src/components/settings/TrustNote.test.tsx` | `ux12_should_RenderInlineNoteWithoutModalCheckboxTooltip_When_KindCommand` | Jest | Assert `Note` text, icon, no `role=dialog`, no checkbox, no `title`; wording equals the owner-chosen constant (test pinned after the owner decides) |
| UX-13: `stdio` fingerprint dialog focus on Cancel; Escape/backdrop cancel leaves the remote saved; Trust re-tests | `tests/e2e/remote-command.spec.ts` | `ux13_should_FocusCancelAndRetestOnTrust_When_StdioHostKeyUnknown` | Playwright | Dialog opens, focused element is Cancel; Escape closes with "Saved, not yet trusted. Trust it from the list row or run `stapler-squad remote trust <name>`." and the remote stays in the list; reopen via Trust, re-test result announced |
| UX-14: changed key shows both fingerprints, rebuild sentence, default focus Cancel | `web-app/src/components/settings/HostKeyTrustDialog.test.tsx` | `ux14_should_ShowBothFingerprintsAndRebuildSentence_When_KeyChanged` | Jest | Props old/new fingerprints; sentence text exact; Cancel focused; "Replace trusted key" requires explicit click |
| UX-15: list shows "command" badge and one-sentence note in detail | `web-app/src/app/settings/remotes/page.test.tsx` | `ux15_should_ShowKindBadgeAndTrustSentence_When_CommandRemoteExpanded` | Jest | Render list; text badge; expand row; short note present |
| UX-16: per-step icon+text progress, elapsed after 5 s, one terminal announcement | `web-app/src/components/settings/ProbeResult.test.tsx` | `ux16_should_RenderStepIconsTextElapsedAndSingleAnnouncement_When_ProbeProgresses` | Jest | Fake timers: steps Done/Running; at 5 s elapsed shown; exactly one `role=status` terminal message |
| UX-17: Cancel test stops run, unlocks, leaves the already-saved remote as "Saved, not yet verified" | `tests/e2e/remote-command.spec.ts` | `ux17_should_UnlockFieldsAndKeepRemoteSavedNotYetVerified_When_CancelTestClicked` | Playwright | Slow fake wrapper; click Cancel test; "Test cancelled. The remote is saved but not yet verified."; fields editable; list shows the remote unverified; server-side wrapper process gone (`goleak`-style check in `tests/e2e` helper; server half is R12 `TestRemoteConnection_should_KillWrapperGroupAndLeaveRemoteSaved_When_ClientAbortsRpc`) |
| UX-18: wrapper not found message, service PATH in Details, focus argument 1 | `ProbeResult.test.tsx` | `ux18_should_ShowNotFoundMessagePathAndFocusArg1_When_WrapperFoundStepFails` | Jest | Report with `wrapper_found=fail`; message, Details PATH, focus |
| UX-19: workspace stopped message with Test again and Save without testing | `ProbeResult.test.tsx` | `ux19_should_OfferTestAgainAndSaveWithoutTesting_When_WorkspaceStopped` | Jest | Report maps to stopped; info styling; both buttons |
| UX-20: polluted stdout names problem, hex first bytes, never shows text | `ProbeResult.test.tsx` | `ux20_should_ShowHexNotStdoutText_When_StdoutCleanFails` | Jest | `stdout_clean=fail` with hex; assert hex in Details, banner text absent; Save without testing hidden |
| UX-21: stdout never rendered or logged; stderr tail capped 20 lines, text only | `ProbeResult.test.tsx` + `server/services/remote/probe_rpc_test.go` | `ux21_should_CapStderrTo20LinesAndRenderAsText_When_TailContainsHtml` and `ProbeReport_should_NeverContainStdout_When_WrapperEmitsSecretsOnStdout` | Jest | HTML-looking stderr rendered escaped; 30 lines -> 20 shown; server test from R11 |
| UX-22: failed or cancelled test for a command-bearing kind leaves the remote saved (save-first); nothing deleted; Edit and Delete offered | `tests/e2e/remote-command.spec.ts` | `ux22_should_KeepRemoteSavedWithEditAndDelete_When_TestFailsOrCancelsForCommandBearingKind` | Playwright | Failed test (banner wrapper) and cancelled test each: row present as "Saved, not yet verified" with the failure, Edit and Delete shown, nothing removed; kind `ssh` (direct) keeps the pre-save gate and persists nothing on failure; server half is R2 `CreateThenTest_should_LeaveRemoteSavedNotYetVerified_When_TestFailsOrIsCancelled` |
| UX-23: Save without testing -> "Not yet verified" then updates on first probe | `tests/e2e/remote-command.spec.ts` | `ux23_should_ShowNotYetVerifiedThenConnected_When_SavedWithoutTesting` | Playwright | Click secondary save; row status; after a prober tick on a short-interval seed (60 s floor applies to `SpawnsProcess` kinds, so seed through the injectable clock), status changes (only if the owner approves the button) |
| UX-24: exit-code, tty, approvals findings render as warnings that permit saving | `ProbeResult.test.tsx` | `ux24_should_RenderWarningsAndAllowSave_When_TtyOrApprovalsStepWarns` | Jest | `approvals=warn`, no tty: icon+text, Save enabled; blocking exit-code failure disables it |
| UX-25: combobox offers `dev-box` for `de`, ARIA 1.2, count announced | `web-app/src/components/settings/SshAliasFields.test.tsx` | `ux25_should_OfferDevBoxAndAnnounceCount_When_TypingDe` | Jest | Type `de`; option listed; `role=combobox`, `aria-activedescendant`; status "1 alias" |
| UX-26: Resolved block on selection; free-typed alias spawns no `ssh -G` | `SshAliasFields.test.tsx` + `server/services/remote/sshconfig_rpc_test.go` | `ux26_should_ShowResolvedBlockAndSpawnNothing_When_AliasFreeTypedNotSelected` | Jest | Select -> Resolved fields incl. "Reached via" and warnings; type unselected -> zero `ResolveSSHAlias` calls; server test asserts no spawn |
| UX-27: proxied alias dialog names final host:port and the "Reached through" line | `HostKeyTrustDialog.test.tsx` | `ux27_should_NameFinalHostAndJumpLine_When_AliasIsProxied` | Jest | Exact line text with `<jump-host>` and `example.com:2222` |
| UX-28: an alias never shows an argv preview or the "trust is the command's" note (`ProxyCommand` and `ProxyJump` alike); `Match exec` or `CanonicalizeHostname` shows a blocking error naming the directive | `SshAliasFields.test.tsx` | `ux28_should_ShowNoPreviewNoNote_And_NameBlockingDirective_When_ProxyAliasOrMatchExecOrCanonicalize` | Jest | Fixtures: ProxyCommand alias and ProxyJump alias (neither renders `<code>` argv units or the trust note); `Match exec` fixture shows "Can't use this alias: it requires `Match exec`." and `canonicalizehostname yes` shows the same shape naming `CanonicalizeHostname`; save disabled; server half is R3 |
| UX-29: no keypair hint or authorized_keys block for non-direct kinds | `web-app/src/components/settings/RemoteKindFields.test.tsx` | `ux29_should_RenderNoKeypairHintOrAuthorizedKeys_When_KindNotDirect` | Jest | Iterate kinds; those elements absent |
| UX-30: list rows show kind text, command summary, Disabled with reason, config retained | `page.test.tsx` | `ux30_should_ShowKindSummaryAndDisabledReason_When_FlagOff` | Jest | Rows per ux.md Surface 9; no delete of config on render |
| UX-31: kind read-only in Edit with guidance; server rejection maps to the same text | `AddRemoteForm.kind.test.tsx` | `ux31_should_DisableKindAndShowGuidance_When_EditingSavedRemote` | Jest | Radios disabled; text "To change how this remote connects, delete it and add it again."; mocked `InvalidArgument` from `UpdateRemote` (kind change) renders that same text; server half is R8 `UpdateRemote_should_ReturnInvalidArgumentAndLeaveRemoteUnchanged_When_KindChanged` |
| UX-32: every error state has a named exit; Escape/Cancel work even during a test | `tests/e2e/remote-command.spec.ts` | `ux32_should_OfferExitActionAndHonorEscape_When_EachErrorStateShown` | Playwright | Table-driven over Surface 1-9 error rows reachable with fake wrapper modes; Escape during running test cancels |
| UX-33: dirty close asks confirmation; no partial state persisted | `AddRemoteForm.kind.test.tsx` | `ux33_should_ConfirmDiscardAndPersistNothing_When_DirtyDialogClosed` | Jest | Edit field, Escape -> "Discard this remote?"; Keep editing retains; Discard makes zero RPCs |
| UX-34: keyboard-only operation, visible focus, not hidden under sticky bar | `tests/e2e/remote-command.spec.ts` | `ux34_should_CompleteFlowByKeyboardWithVisibleFocus_When_NoMouse` | Playwright | Tab/Shift-Tab/Enter/arrow through kind radios, argv editor, Copy, combobox, both dialogs; assert focused element in viewport and not obscured |
| UX-35: labels, `aria-required`, `aria-invalid`+`aria-describedby`, "Remove argument N" | `ArgvEditor.test.tsx` + `RemoteKindFields.test.tsx` | `ux35_should_LabelAllInputsAndNameRemoveButtons_When_FormRendered` | Jest | `getByLabelText` for every field; remove button names |
| UX-36: status never color-only | `ProbeResult.test.tsx` + `TrustNote.test.tsx` | `ux36_should_PairEveryStatusWithIconAndText_When_RenderedInAllStates` | Jest | Each state has an icon element and a text label |
| UX-37: contrast >= 4.5:1, targets >= 24 px, Axe AA clean | `tests/e2e/remote-command.spec.ts` | `ux37_should_HaveNoAxeAaViolations_When_AddDialogAndListRendered` | Playwright | Axe on dialog (each kind), results, list; target-size assertion |
| UX-38: stderr `<pre>` keyboard scrollable; spinners honor reduced motion | `ProbeResult.test.tsx` + e2e | `ux38_should_ExposePreTabindexAndLabel_And_StopSpinner_When_ReducedMotion` | Jest | `tabindex="0"`, `aria-label="Output from <wrapper>"`; emulate `prefers-reduced-motion` and assert no animation class |
| UX-39: 320 px reflow, preview scrolls in its own region | `tests/e2e/remote-command.spec.ts` | `ux39_should_ReflowWithoutHorizontalPageScroll_When_Viewport320` | Playwright | Viewport 320; `scrollWidth <= clientWidth` of page; preview region `overflow-x` auto |
| UX-40: no company hostname/workspace name in any UI string, example, fixture or doc | `tools/ci/contentgate/contentgate_test.go` | `ScanRepoPaths_should_PassOnPlanDirNewGoFilesAndDocs_When_RunInCI` | Go test (gate) | Shared gate scans `web-app/src/components/settings/`, `tests/e2e/remote-command.spec.ts`, docs; fails on any hit |
| UX-41: `stdio` remote with no known-hosts entry shows "Needs trust" (icon plus text) with a Trust button or the CLI line; prober starts no wrapper | `web-app/src/app/settings/remotes/page.test.tsx` + `session/sshremote/health_prober_test.go` | `ux41_should_ShowNeedsTrustWithTrustButtonOrCliLine_And_SpawnNoWrapper_When_StdioHasNoKnownHostsEntry` | Jest | Authenticated state shows **Trust** (opens the Surface 4b dialog by saved name); unauthenticated or auth-off shows `stapler-squad remote trust <name>`; icon and text both present; server half is R14 `Prober_should_StartWrapperZeroTimesAndReportNeedsTrust_When_StdioHasNoKnownHostsEntry` (10 fake-clock ticks) |
| UX-42: unauthenticated viewer sees "Command hidden. Sign in to view it." with Edit and Test hidden, Delete kept | `web-app/src/app/settings/remotes/page.test.tsx` + `server/services/remote/remote_convert_test.go` | `ux42_should_ShowCommandHiddenAndHideEditAndTest_When_CommandRedactedTrue` | Jest | `command_redacted=true` row: text exact, no argv rendered anywhere (including Details), Edit and Test absent, Delete present; server half is R8 `ListRemotes_should_RedactCommandAndSetCommandRedacted_When_CallerUnauthenticated` |
| No dead ends (Section 14): every flow has Cancel/Escape/Dismiss/recovery | manual | `manual_should_FindNoFlowWithoutExit_When_WalkingSurfaces1to9` | Manual | Walk kind switch, paste split, test, both trust dialogs, alias resolve, save, list actions; each has a named exit |
| Keyboard navigable (template) | manual | `manual_should_FollowLogicalTabOrder_When_TabbingThroughDialog` | Manual | Tab order: Name, kind radios, kind fields, preview Copy, actions; Shift-Tab reverse; dialogs trap and restore focus |
| Real-wrapper UX smoke | owner-run-checklist.md | `manual_should_MatchUxMessages_When_RealWrapperFailureInduced` | Manual | Induce stopped workspace and wrong name; compare to UX-18/19 wording (Story 7.1.3) |

## Test Stack
- **Unit**: Go `testing` + `testify`, `goleak` (`session/cmdtransport/testmain_test.go`), helper-process fake wrapper (`os.Args[0]` re-exec, explicit `cmd.Env`), fake clocks; Jest + React Testing Library for `web-app`.
- **Integration**: in-process `x/crypto/ssh` server and `tests/e2e/sshd/main.go` behind the helper wrapper; fake `UnixDialer`/`LivenessTransport`; real `tmux` only in `sessioncreate` integration. Existing `sshtransport` and `sshremote` suites are the R4 regression gate.
- **E2E / UX**: Playwright (`tests/e2e/remote-command.spec.ts`, Axe) following `e2e-test-conventions`; manual checklist in `owner-run-checklist.md` for the real workspace.
- **Static gates run as tests**: `go test ./tools/ci/guardpaths`, descriptor reflection (`provenance_test.go`), kind-switch grep, `make docs-coverage`, `golangci-lint` depguard/budget (Story 1.1.4).

## Coverage Targets and How to Measure

| Stack | Coverage command | Target |
|---|---|---|
| Go | `go test ./session/cmdtransport/... ./session/domain/remotespec/... ./session/sshconfig/... ./session/sshtransport/... ./session/sshremote/... ./server/services/remote/... -coverprofile=coverage.out && go tool cover -func=coverage.out` | >=80% line per new package; 100% of `remotespec` validation branches |
| TypeScript/Jest | `cd web-app && bunx jest --coverage --collectCoverageFrom='src/components/settings/**' --coverageThreshold='{"global":{"lines":80}}'` | >=80% line on the settings components touched |
| E2E | `cd tests/e2e && bun run test remote-command.spec.ts` | All UX Playwright rows green |

- All public service methods: happy path + error paths covered (rows above).
- All external integrations (`ssh -G`, wrapper process, in-process sshd): unit with fakes plus at least one integration test (R3, R1, R6).
- UX acceptance criteria: each of UX-01..UX-42 has a row; three generic template criteria are covered by manual rows.
- Mutation check per `leaf-packages.md`: for the nonce, final-hop identity, fence and flag branches, break the branch, confirm a named test fails, restore (record in the PR).
- `go test -run` patterns that match nothing pass: verify RUN/PASS counts with `-v` per package.

## Coverage Summary (counts taken with `grep -c` on this file)

- Requirements covered: 20 of 20 (R1-R20), each with >=1 Unit happy, >=1 Unit error and >=1 Integration row; R1, R4, R10, R12, R13 and R19 also carry Manual rows (owner real run, Story 2.1.5 smoke gate, spike measurement, Story 4.2.7 checkpoint, Path A wall-time comparison, stage-order review), each paired with automated rows.
- Requirement -> Test Mapping rows: 154 (`grep -c '^| R[0-9]* |'`), of which 7 Manual.
- Requirements with no test: none.
- UX criteria covered: 42 of 42 (UX-01..UX-42; `grep -c '^| UX-[0-9][0-9]:'` returns 42, none missing) plus 3 manual template rows.
- New stories covered: 2.1.0 (R4, R1 rows), 2.1.5 (R4 Manual), 4.0.2 (R5, R10, R12), 4.0.3 (R7), 4.0.4 (R8, R14), 4.1.2b (R1, R8), 4.2.7 (R13 Manual), Path A probe steps (R2), G6 tools (R10), kind-aware `--` (R15, UX-05), global `ssh_config_path` (R3, R8, Migration), Match exec/CanonicalizeHostname blocked (R3, UX-28), kind change rejected (R8, UX-31), auth state from `/auth/status` (R20), fence tests incl. bearer residual (R8), save-first (R2, UX-02, UX-13, UX-17, UX-22), UX-41 and UX-42 (R20, R8, R14).
- Success-metric thresholds: Path A <= 2x direct (R13 Manual, Story 7.1.3) and Path B 60 s session create (R13 Manual, Story 4.2.7); both INFERRED, owner tunes at the checkpoint; no automated assertion of wall time (it depends on the real wrapper).
- Migration test: N/A for schema (additive); `migration_should_be_reversible` is included.

## Open Validation Issues

1. **UX-22 vs plan: RESOLVED.** ux.md UX-22 is now save-first, matching ux.md Surface 5, ADR-002 item 5 and Story 5.1.3: a failed or cancelled test leaves the remote saved with Edit and Delete. UX-02, UX-13 (Escape leaves "Saved, not yet trusted"), UX-17 and UX-22 rows were rewritten to match; the direct kind keeps its pre-save gate.
2. **UX-12 wording** is pinned only after the owner picks the long or short note (open owner item 1; blocks Story 5.1.2).
3. **UX-23** exists only if the owner approves "Save without testing" (open owner item 2; blocks Task 5.1.3a).
4. Tests that depend on the gate outcome (Path A vs B rows) are not written until ADR-001 is Accepted; the Path note in each scenario is the selector. Every R has at least one All-path row (R4, R8, R9, R15, R17 and R19 are All). Pool rows (R7, R12, R13 shell tests) are written only if the Story 4.2.7 checkpoint is over 60 s.
5. **Thresholds are INFERRED** (Path A <= 2x direct, Path B 60 s) and verified only by owner runs; if the owner tunes them at the checkpoint, the R13 Manual rows and the traceability table change with them.
6. **Prober floor vs UX-23 test**: the 60 s minimum interval for `SpawnsProcess` kinds means UX-23's "status updates after the first probe" must use the injectable clock, not a short real interval; confirm the e2e server exposes that seam (Story 5.1.4a) or demote the e2e step to a Jest test.
7. **Story 4.2.7 stop condition** (real wrapper fails exit codes or stdout cleanliness) is a human decision, not a test; no automated row can cover it.
