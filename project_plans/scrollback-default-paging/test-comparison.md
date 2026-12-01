# Test comparison: branch vs origin/main (56f62b675), 2026-11-28

Branch: `backlog/stapler-squad-scrollback-default-paging` (a9fb9a1f6).

| Run | Result |
|---|---|
| `make test` on branch (log `/tmp/ss-branch-test.log`) | 22505 tests, 16 failures in 8 packages (run under machine load) |
| `make quick-check` on branch | exit 2; 3 failures (claudesettings, uploads, ptydiscovery) |
| `go test` of the 8 failing packages on clean origin/main | 4 packages fail: claudesettings, completionreview, uploads, ptydiscovery |
| `go test` of the other 4 packages on branch, run alone | all `ok` |

## Failures by name

Fail on both branch and main (pre-existing, unrelated to scroll work):
- `server/services/claudesettings` TestClaudeSettings_ShouldMatchTheRecordedGolden_WhenTheScenariosAreReplayed
- `server/services/completionreview` TestMaybeLogStatus_should_LogEveryHundredthAttempt_WithinThePeriod
- `server/services/uploads` TestUploadsGolden (golden got status=500, want 200)
- `session/ptydiscovery` TestBatchProcessStates_LiveAndMissingPID

Failed only in the loaded full branch run; pass on the branch when the package is run alone, and pass on main (load/timing flakes, not branch regressions):
- `config/clihelp` x5 (TestDeriveLoginPath_*, TestNewProber_*, TestProbe_*)
- `server/services` TestAdminRPCGolden, TestInstallHooks_should_ExportRulesFromStorage_When_AntigravityHookInstalls
- `server/services/access` TestDecisions_*, TestSendInputToTmuxWithRetry_* x2
- `server/services/approvals` TestBuildLocalHookCommand_ShouldAddProofHeaderFromFileAndNeverPutItInArgv

Failing only on branch and reproducible: none.
