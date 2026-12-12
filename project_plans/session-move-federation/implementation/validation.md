# Validation Plan: session-move-federation

**Date**: 2026-12-10

## Happy Path Scenario
Given two enrolled, mutually approved hosts (source `host_01JEXAMPLESRC` with an idle Claude session on branch `claudesquad/fix-login` holding 3 dirty files and a transcript containing marker `ssq-marker-41`; target `host_01JEXAMPLETGT` with `claude` authenticated and `origin` reachable) and `session_move` plus `peer_write_channel` enabled in config, when the owner runs "Move to another host..." (or `ssq sessions move-host <id> --to host_01JEXAMPLETGT --wait`) and the preflight is green, then the session is running on the target with the same conversation UUID (a resumed `claude -p` quotes `ssq-marker-41`), the same branch tip including the committed-dirty work, the source is archived with a "Moved to <peer>" tombstone held from retention, exactly one live pane exists at every observed step, and the audit record on both hosts reads `FINALIZED` with `TranscriptMode=resumed`.

## Requirement IDs used in this plan

`requirements.md` has no numbered requirements, so IDs are assigned here: **M1-M7** = Success Metrics 1-7; **S1-S9** = Scope "In Scope" items 1-9; **K1-K7** = Constraints in document order (K1 public repo placeholders; K2 explicit user intent, read-only federation otherwise, `noarchivedrevival`; K3 signed channel covers body and query with replay protection beyond skew; K4 reuse of the token-or-session caller fence; K5 no irreversible step before the commit point; K6 Claude first, other programs fall back or are refused; K7 leaf-package rules); **N1-N3** = Non-functional (N1 performance/bundle cap/resumable transfer; N2 confidential bundle in transit and 0600 at rest; N3 observability: metrics, scrubbed logs, persistent audit record, stuck-move alert). That is 26 requirement IDs. Requirement amendments RA-1..RA-11 in `plan.md` are validated through the tests of the IDs they amend (RA-1/2/3/5 -> M2, M3, K5; RA-4 -> S4; RA-6 -> M5; RA-11 -> M7).

Test IDs prefix the Test Name cell (e.g. `H01`) so the coverage matrix can cite them. Names follow `TestX_should_Y_When_Z` (Go), `describe/it` titles in Jest, and Playwright test titles. Go tests call `t.Parallel()` unless they mutate process-global state; failpoints are injected through the `movestore` failpoint registry (no process-global), fake clocks replace real sleeps (`deterministic-fast-tests`).

## Requirement -> Test Mapping

Type values: Unit, Integration, E2E, Fuzz, Failure-injection, Security, Mutation, Manual-gated (env-var or owner-run). Counts at the end of this file are derived by awk over this table.

### A. Signing v2, nonce cache, response signature, version policy (`session/hostclaim`)

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| K3 | session/hostclaim/peer_request_v2_test.go | H01 TestVerifyRequestV2_should_Accept_When_AllFieldsMatch | Unit | Happy path: golden vector `POST /internal/session-move/chunk` verifies |
| K3 | session/hostclaim/peer_request_v2_test.go | H02 TestVerifyRequestV2_should_FailBodyMismatch_When_BodyChangedByOneByte | Unit | Error path: `hello` -> `hellp` |
| K3 | session/hostclaim/peer_request_v2_test.go | H03 TestVerifyRequestV2_should_FailBadSignature_When_QueryOffsetChanged | Unit | Query covered: `offset=0` -> `offset=1` |
| K3 | session/hostclaim/peer_request_v2_test.go | H04 TestVerifyRequestV2_should_FailAudience_When_SignedForOtherHost | Unit | Audience binding |
| K3 | session/hostclaim/peer_request_v2_test.go | H05 TestCanonicalQuery_should_BeOrderIndependent_When_KeysPermuted | Unit | Sorted keys, percent-encoding, duplicate keys |
| K3 | session/hostclaim/peer_request_v2_test.go | H06 TestRequestV2Golden_should_MatchCommittedVectors_When_Canonicalised | Unit | `testdata/peer_request_v2_golden.json` frozen; a diff fails |
| K3 | session/hostclaim/peer_request_v2_test.go | H07 TestVerifyRequestV2_should_ReportSkewWithHostName_When_Stamped70sAhead | Unit | Reason `skew`, message names host |
| K3 | session/hostclaim/peer_request_v2_test.go | H08 TestVerifyRequestV2_should_RejectPredatingProcessStart_When_RestartGap | Unit | `09:59:50Z` request after `10:00:00Z` start -> `skew` |
| K3 | session/hostclaim/peer_request_v2_test.go | H09 TestVerifyRequestV2_should_UseConstantTimeCompare_When_ComparingMAC | Unit | Static check via test double on `subtle.ConstantTimeCompare` wrapper |
| K3 | session/hostclaim/peer_request_v2_test.go | H10 FuzzCanonicalise_should_NeverCollide_When_FieldsDiffer | Fuzz | v2 canonicalisation: two distinct field tuples never yield equal canonical strings; no panic; length-safe separators |
| K3 | session/hostclaim/peer_request_v2_test.go | H11 FuzzVerifyRequestV2_should_NeverPanic_When_HeadersArbitrary | Fuzz | Arbitrary header/ query/ timestamp strings into stage-1 verifier |
| K3 | session/hostclaim/nonce_cache_test.go | H12 TestNonceCache_should_RejectReplay_When_SameNonceTwice | Unit | `replayed_nonce` at +5 s |
| K3, K2 | session/hostclaim/nonce_cache_test.go | H13 TestNonceCache_should_NotEvictOtherHostsNonces_When_UntrustedKeyFloods | Unit | 10,000 pending-key requests commit nothing; earlier approved nonce still replays-rejected |
| K3 | session/hostclaim/nonce_cache_test.go | H14 TestNonceCache_should_EvictOnlyOwnOldest_When_PerHostQuotaExceeded | Unit | Quota 100, counter `peer_nonce_cache_evictions_total` |
| K3 | session/hostclaim/nonce_cache_test.go | H15 TestNonceCache_should_ExpireEntries_When_FakeClockPasses2xSkew | Unit | TTL with fake clock |
| K3 | session/hostclaim/nonce_cache_test.go | H16 TestNonceCache_should_BeRaceFree_When_ConcurrentPeekCommit | Unit | `-race`, 64 goroutines |
| K3 | session/hostclaim/federation_v2_test.go | H17 TestAuthorizePeerRequestV2_should_PeekBeforeTrustAndCommitAfter_When_Authorizing | Unit | Ordered event log: signature, audience, Peek, trust, Commit |
| M7, K2 | session/hostclaim/federation_v2_test.go | H18 TestAuthorizePeerRequest_should_BeByteForByteUnchanged_When_V1Request | Unit | v1 behaviour frozen against recorded v1 vectors |
| K3 | session/hostclaim/body_verifier_test.go | H19 TestBodyVerifier_should_FailAtEOF_When_StreamedBytesHashDiffer | Unit | Handler must drain; `body_mismatch` at EOF |
| K3 | session/hostclaim/body_verifier_test.go | H20 TestBodyVerifier_should_ConsumeZeroBytes_When_StageOneOnly | Unit | Stage 1 returns verifier without reading body |
| K3 | session/hostclaim/peer_response_sig_test.go | H21 TestVerifyResponse_should_Accept_When_BoundToRequestNonce | Unit | Happy path response signature |
| K3, M6 | session/hostclaim/peer_response_sig_test.go | H22 TestVerifyResponse_should_ReturnErrBadResponseSignature_When_BodySwapped | Unit | `{"phase":"IMPORTED"}` -> `ACTIVE` swapped |
| K3 | session/hostclaim/peer_response_sig_test.go | H23 TestVerifyResponse_should_Fail_When_ReplayedForOtherNonce | Unit | Valid response replayed on a different request |
| K3 | session/hostclaim/peer_client_sign_test.go | H24 TestSignOutgoing_should_SetAllV2HeadersAndHashBodyOnce_When_Called | Unit | Headers present, one pass over body |
| K3, M6 | session/hostclaim/sig_version_policy_test.go | H25 TestSigVersionPolicy_should_Return426Downgrade_When_V1SignedMovePath | Unit | `peer_signature_rejected_total{reason="downgrade"}` fires once |
| M7 | session/hostclaim/sig_version_policy_test.go | H26 TestSigVersionPolicy_should_AllowV1_When_ReadOnlyFederationPath | Unit | `/internal/session-federation/sessions`=1 still works |
| K3 | session/hostclaim/sig_version_policy_test.go | H27 TestSigVersionPolicy_should_FailClosed_When_PathNotInTable | Unit | Unknown path under `/internal/session-move/` defaults to 2 |
| K3 | session/hostclaim/sig_version_policy_test.go | H28 TestSigVersionPolicy_MUTATION_should_FailTest_When_DowngradeRuleRemoved | Mutation | Break rule, see H25 fail, restore (scripted `make mutation-check`) |
| K3 | session/hostclaim/federation_v2_test.go | H29 TestRequestV2_MUTATION_should_FailTest_When_BodyHashOmittedFromCanonicalString | Mutation | Remove body hash from payload, H02 and Z03 must fail |
| K3 | session/hostclaim/nonce_cache_test.go | H30 TestNonceCache_MUTATION_should_FailTest_When_CommitBeforeTrustGate | Mutation | Swap order, H13 must fail |
| S1, K3 | session/hostclaim/advertisement_pin_test.go | H31 TestAdvertisement_should_VerifyOnV1Peer_When_TLSPinFieldPresent | Unit | Deployed v1 parser ignores `tls_pin`, original signature verifies |
| S1 | session/hostclaim/advertisement_pin_test.go | H32 TestAdvertise_should_FlagIdentityChanged_When_TLSPinDiffersFromApproved | Unit | Peer shows `Identity changed`, moves blocked |
| S1 | session/hostclaim/advertisement_pin_test.go | H33 TestAdvertise_should_PreserveApproval_When_AddressListChanges | Unit | `TrustState`, `ApprovedAt` unchanged |
| K3 | session/hostclaim/grant_keys_test.go | H34 TestKeyResolver_should_ReturnPinnedKey_When_ApprovedPeerAndNoKey_When_Unknown | Unit | Port impl for grant verify; error path unknown host |
| K3, M6 | session/hostclaim/federation_v2_integration_test.go | H35 TestPeerAuth_should_RejectEveryNegative_When_ServedOverHttptestTLS | Integration | Real `httptest` TLS server runs the full header pipeline end to end (replay, tamper, audience, v1) |

### B. Peer trust, pairing, operator CLI (`session/peertrust`, `server/auth`, `cmd/commands`)

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| S1, M6 | session/peertrust/store_test.go | P01 TestGate_should_AllowAcceptFrom_When_ApprovedWithDirection | Unit | Happy path both directions |
| S1, M6 | session/peertrust/store_test.go | P02 TestGate_should_DenyUntrusted_When_PendingPeer | Unit | Reason `untrusted` |
| S1 | session/peertrust/store_test.go | P03 TestGate_should_DenyDirection_When_MayAcceptFromPeerFalse | Unit | One-way approval; move-back works once both set |
| S1 | session/peertrust/store_test.go | P04 TestStore_should_RereadFile_When_CLIEditsBetweenChecks | Unit | CLI edits are seen without restart |
| N2, S1 | session/peertrust/store_test.go | P05 TestStore_should_WriteMode0600Atomically_When_Saving | Unit | Mode and atomic replace |
| S1 | session/peertrust/store_test.go | P06 TestStore_should_FailClosed_When_FileCorrupt | Unit | Corrupt trust file means no peer approved |
| S1, M6 | session/peertrust/fingerprint_test.go | P07 TestFingerprint_should_Display16GroupsOf4Hex_When_Key00to1f | Unit | Format shared by CLI and UI |
| S1, M6 | session/peertrust/fingerprint_test.go | P08 TestPeertrust_should_ExposeNoShortCode_When_ReflectedOverPackage | Unit | Reflection forbids `ShortCode`/numeric derivation (B3) |
| S1 | session/peertrust/pairing_test.go | P09 TestPairing_should_ApproveBothSides_When_CodeMatches | Unit | Happy path, both directions set, pin stored |
| S1, M6 | session/peertrust/pairing_test.go | P10 TestPairing_should_FailPairing_When_RelayTampersPinOrKey | Security | Relay substitutes `T_pin` then `T_pub`; `pairing_transcript_mismatch`, nothing approved |
| S1, M6 | session/peertrust/pairing_test.go | P11 TestPairing_should_Reject_When_CodeReusedOrExpired | Unit | 2nd use and 301 s -> `403 pairing_expired_or_used` |
| N2 | session/peertrust/pairing_test.go | P12 TestPairing_should_StoreOnlyHash_When_OfferCreated | Unit | No plaintext code in store, logs or argv |
| S1 | session/peertrust/pairing_test.go | P13 TestPairingProof_should_UseDistinctDirectionTags_When_BothMACsComputed | Unit | Reflection-attack guard |
| S1, M6 | session/peertrust/pairing_test.go | P14 TestPairing_MUTATION_should_FailTest_When_PinOmittedFromTranscript | Mutation | Drop `S_pin` from MAC input, P10 must fail |
| S1 | server/auth/peer_pairing_test.go | P15 TestPeerPairHandler_should_Return404_When_FlagOff | Unit | `peer_write_channel=false` is a 404 |
| S1 | server/auth/peer_pairing_test.go | P16 TestPeerPairHandler_should_Return403_When_OfferExpired | Unit | Error path |
| S1, M5 | cmd/commands/peer_test.go | P17 TestPeerApprove_should_ApproveBothDirections_When_TypedFingerprintMatches | Unit | Happy path with pty fake |
| S1, M6, K4 | cmd/commands/peer_test.go | P18 TestPeerApprove_should_ExitNonZero_When_StdinNotTerminal | Unit | "approval requires an interactive terminal", peer stays pending |
| S1, M6 | cmd/commands/peer_test.go | P19 TestApprove_should_RejectMismatchedFingerprint_When_KeyGroundToCollidingPrefix | Security | 24-hex-digit prefix collision; `fingerprint_mismatch`; counter increments (B3) |
| S1, M6 | cmd/commands/peer_test.go | P20 TestPeerApprove_should_RejectFingerprintFlag_When_ArgvProvided | Unit | No `--fingerprint` accepted |
| S1 | cmd/commands/peer_test.go | P21 TestPeerApprove_should_NotPrintPendingFingerprint_When_BeforeComparison | Unit | Output captured before compare |
| S1 | cmd/commands/peer_test.go | P22 TestPeerApprove_should_NarrowDirection_When_DirectionSendFlag | Unit | `--direction send` |
| S1 | cmd/commands/peer_test.go | P23 TestPeerPair_should_RejectCodeArgv_When_CodeFlagGiven | Unit | `--code <v>` rejected with hint; `--code-stdin` works |
| S1 | cmd/commands/peer_test.go | P24 TestPeerList_should_PrintStateJSON_When_TwoPeers | Unit | `approved` and `pending` |
| S1 | cmd/commands/peer_test.go | P25 TestPeerRevoke_should_BlockSendAndReceive_When_Revoked | Unit | Immediate effect, sessions kept |
| S1 | cmd/commands/peer_add_test.go | P26 TestPeerAdd_should_PairRegistriesPending_When_AdvertisementSent | Integration | In-process registry pair, prints fingerprint |
| S1 | cmd/commands/peer_add_test.go | P27 TestPeerAdd_should_FailClearly_When_AddressUnreachable | Unit | Error path with exit message |
| S1, M5 | server/services/sessionmove/e2e_pairing_test.go | P28 TestPairing_should_TakeExactlyTwoOperatorCommands_When_ViaFakeTunnel | Integration | Metric 5: two commands counted, both approved, reachable |
| S1, M6 | server/services/peerrpc/peer_service_test.go | P29 TestPeerService_should_HaveNoApprovePairTrustMethod_When_DescriptorReflected | Unit | Reflection on descriptor |
| S1 | server/services/peerrpc/peer_service_test.go | P30 TestPeerService_should_SetRevoked_When_RevokePeerCalled | Unit | Happy path |
| K7 | server/services/peerrpc/peer_service_test.go | P31 TestPeerrpc_should_NotImportSessionmove_When_DepsListed | Unit | `go list -deps` assertion |
| K4, S1 | server/services/peerrpc/peer_service_test.go | P32 TestRevokePeer_should_RejectUnauthenticated_When_NoTokenNoSession | Unit | authfence reuse |
| S1, M6 | server/services/peerrpc/peer_service_integration_test.go | P33 TestPeerLifecycle_should_BlockMoves_When_PeerRevokedMidMove | Integration | Revoked peer's later `/chunk` is 403, ent in-memory |
| S1, M6 | cmd/commands/peer_test.go | P34 TestPeerList_should_LabelFingerprintsDisplayOnly_When_Printed | Unit | `display_only:true` in JSON and the footer "compare with the other host's console; this list is not proof" in table output (ADR-001 display rule) |
| S1, M6 | cmd/commands/peer_add_test.go | P35 TestPeerAdd_should_LabelPrintedFingerprintDisplayOnly_When_AdvertisementSent | Unit | Prints what the peer presented under the display-only label |
| S1, M6 | cmd/commands/peer_test.go | P36 TestApprove_should_ComparePendingFingerprintOnlyAgainstTypedValue_When_ListOutputPrintedEarlier | Security | `list` output cannot supply the confirming value: only the typed value is compared, in constant time |

### C. Pure leaves: movespec, projection, grant, bundle (`session/domain/movespec`, `session/movebundle`)

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| S3, M3 | session/domain/movespec/transition_test.go | B01 TestTransition_should_AdvanceThroughEverySourcePhase_When_EventsInOrder | Unit | PREPARING..FINALIZED happy chain |
| S3, M3 | session/domain/movespec/transition_test.go | B02 TestTransition_should_ReturnErrIllegalTransition_When_UploadCommittedInQuiescing | Unit | Error path |
| S3, M2 | session/domain/movespec/transition_test.go | B03 TestTransition_should_ReturnErrPostCommitAbort_When_AbortRequestedInFenced | Unit | Only roll-forward, rollback, forced takeover legal |
| S3 | session/domain/movespec/transition_test.go | B04 TestTransition_should_ClassifyEveryPhaseEventPair_When_TableEnumerated | Unit | Exhaustive phase x event table |
| S3 | session/domain/movespec/transition_test.go | B05 TestTransition_property_should_NeverAdvanceOrLeaveTerminal_When_RandomEvents | Unit | Property test, illegal never advances, terminal never leaves |
| S3, M3 | session/domain/movespec/transition_test.go | B06 TestTargetTransition_should_AllowExactlyOneOfActivatingOrAborted_When_Imported | Unit | CAS exclusivity on the pure table |
| S3 | session/domain/movespec/ids_test.go | B07 TestParseMoveID_should_ReturnErrInvalidMoveID_When_NotULID | Unit | `not-a-ulid` |
| S3 | session/domain/movespec/ids_test.go | B08 TestEpoch_should_PersistMonotone_When_Bumped | Unit | Newtype semantics |
| K2, K1 | session/domain/movespec/projection_test.go | B09 TestInstanceProjection_should_ContainNoCommandBearingField_When_Reflected | Security | Reflection forbids `Program`, `LaunchCommand`, `Path`, `ExistingWorktree`, `TmuxPrefix`, `TmuxTitle`, `TymuxSessionID`, `Backend`, `MCPServerURL`, `HistoryFilePath`, `ClonedRepoPath`, `MainRepoPath`, `WorkflowID`, `ProjectID`, `AutoYes`, `AutoApprove`, `AutonomousMode` |
| S2 | session/domain/movespec/projection_test.go | B10 TestFromInstanceData_should_CopyAllowListFields_When_ValidInstance | Unit | Happy path |
| S2, M6 | session/domain/movespec/projection_test.go | B11 TestDecodeProjection_should_RejectUnknownField_When_ExtraKeyPresent | Unit | `unknown field "extra"` |
| S2, M6 | session/domain/movespec/projection_test.go | B12 TestDecodeProjection_should_ReturnErrInvalidTitle_When_TitleHasNewline | Unit | Control chars |
| S2 | session/domain/movespec/projection_test.go | B13 TestDecodeProjection_should_RejectBadBranchAndUUID_When_CheckRefFormatViolated | Unit | `..`, leading `-`, bad uuid |
| S2, K6 | session/domain/movespec/projection_test.go | B14 TestProgramKind_should_RefuseUnsupported_When_OneShotOrUnknown | Unit | Refusal list |
| S2 | session/domain/movespec/projection_test.go | B15 FuzzDecodeProjection_should_NeverPanicOrAcceptUnknown_When_ArbitraryJSON | Fuzz | Strict decode, caps |
| M6, S3 | session/domain/movespec/grant_test.go | B16 TestGrantVerify_should_ReturnToken_When_SignedForThisHost | Unit | Happy path |
| M6 | session/domain/movespec/grant_test.go | B17 TestGrantVerify_should_ReturnErrAudienceMismatch_When_VerifiedOnOtherHost | Unit | `host_01JEXAMPLEOTHER` |
| M6 | session/domain/movespec/grant_test.go | B18 TestGrantVerify_should_ReturnErrGrantExpired_When_AfterExp | Unit | `exp+1s` |
| M6 | session/domain/movespec/grant_test.go | B19 TestGrantVerify_should_ReturnErrBadSignature_When_EpochTampered | Unit | epoch 3 -> 4 |
| M6, M2 | session/domain/movespec/grant_test.go | B20 TestActivate_should_ReturnErrNoToken_When_NilOrZeroToken | Unit | Fake `Starter` zero calls |
| M2 | session/domain/movespec/grant_test.go | B21 TestActivate_MUTATION_should_FailTest_When_NoTokenGuardDeleted | Mutation | Delete guard, B20 fails |
| K7 | session/domain/movespec/grant_test.go | B22 TestMovespec_should_ImportOnlyStdlib_When_DepsListed | Unit | `go list -deps` |
| M6 | session/domain/movespec/grant_test.go | B23 FuzzGrantDecode_should_NeverPanic_When_ArbitraryBytes | Fuzz | Grant parser |
| S2, N2 | session/movebundle/bundle_test.go | X01 TestBundle_should_RoundTripWithHashes_When_BuiltAndExtracted | Unit | instance 2 KB, transcript 20 MiB, summary 4 KB; sha256 equal; transcript mode 0600 |
| S2, N1 | session/movebundle/bundle_test.go | X02 TestExtract_should_ReturnErrDecodedTooLarge_When_ZstdDecodesPastCap | Unit | 2 GiB frame, 1 GiB cap, no file left |
| S2 | session/movebundle/bundle_test.go | X03 TestOpen_should_ReturnErrUnsupportedVersion_When_ManifestVersion9 | Unit | Before any member read |
| S2 | session/movebundle/bundle_test.go | X04 TestBuild_should_StreamWithoutReadFile_When_LargeTranscript | Unit | Heap bounded (test measures `runtime.MemStats` delta < 32 MiB for 256 MiB input) |
| S2, M6 | session/movebundle/bundle_test.go | X05 TestExtract_should_FailHashCheck_When_MemberBytesFlipped | Unit | Manifest hash chain, no rename |
| S2, N2 | session/movebundle/bundle_test.go | X06 TestExtract_should_ForceModes0600And0700_When_ManifestRequestsOther | Unit | Modes forced |
| S2, M6 | session/movebundle/corpus_test.go | X07 TestExtract_should_RejectTraversalDotdot_When_CorpusCase | Security | `traversal_dotdot`, nothing in `..` |
| S2, M6 | session/movebundle/corpus_test.go | X08 TestExtract_should_RejectAbsolutePath_When_CorpusCase | Security | `absolute_path` |
| S2, M6 | session/movebundle/corpus_test.go | X09 TestExtract_should_RejectSymlinkThenWrite_When_CorpusCase | Security | `symlink_then_write` |
| S2, M6 | session/movebundle/corpus_test.go | X10 TestExtract_should_RejectHardlink_When_CorpusCase | Security | `hardlink` |
| S2, M6 | session/movebundle/corpus_test.go | X11 TestExtract_should_RejectDuplicateName_When_CorpusCase | Security | `duplicate_name` |
| S2, M6 | session/movebundle/corpus_test.go | X12 TestExtract_should_RejectOversizeHeader_When_CorpusCase | Security | `oversize_header` |
| S2, M6, N1 | session/movebundle/corpus_test.go | X13 TestExtract_should_RejectZstdBomb_When_CorpusCase | Security | `zstd_bomb` |
| S2, M6 | session/movebundle/corpus_test.go | X14 TestExtract_should_RejectNameCollisionAfterNormalization_When_CorpusCase | Security | `name_collision_after_normalization` |
| S2, M6 | session/movebundle/corpus_test.go | X15 TestExtract_should_RejectBackslashName_When_CorpusCase | Security | `backslash_name` |
| S2, M6 | session/movebundle/corpus_test.go | X16 TestExtract_should_RejectMemberCountExceeded_When_CorpusCase | Security | `member_count_exceeded` |
| S2, M6 | session/movebundle/corpus_test.go | X17 TestExtract_should_RejectUnknownMemberKind_When_CorpusCase | Security | `unknown_member_kind` |
| S2, M6 | session/movebundle/corpus_test.go | X18 TestExtract_should_RejectSidecarNonLocalName_When_FilepathIsLocalFalse | Security | `../x`, `/abs`, `a/../../b`, NUL |
| S2, M6 | session/movebundle/corpus_test.go | X19 TestExtract_should_NotFollowPreexistingSymlinkRoot_When_ONofollowRace | Security | Pre-planted symlink in staging dir; `O_NOFOLLOW` + `os.Root` |
| S2, M6 | session/movebundle/fuzz_test.go | X20 FuzzExtract_should_NeverEscapeRootOrPanic_When_ArbitraryArchive | Fuzz | Seeded from the 11 corpus cases plus mutation; oracle: no file outside root, bounded memory |
| S2 | session/movebundle/fuzz_test.go | X21 FuzzFrameParser_should_NeverPanicOrOverAllocate_When_ArbitraryFrames | Fuzz | Framed container parser: length prefix lies, truncated frames, huge declared lengths |
| S2 | session/movebundle/fuzz_test.go | X22 FuzzManifestDecode_should_NeverPanic_When_ArbitraryBytes | Fuzz | Strict manifest decode, size cap |
| S2, M6 | session/movebundle/corpus_test.go | X23 TestExtract_MUTATION_should_FailTest_When_OneValidatorWeakened | Mutation | Weaken `filepath.IsLocal` check, X18 fails; weaken cap check, X02/X13 fail |
| S2, N1, M3 | session/movebundle/bundle_test.go | X24 TestBuild_should_EnforceCompressedCap_When_Exceeds256MiB | Unit | `transcript_too_large` surfaced as fallback input |
| S2 | session/movebundle/bundle_test.go | X25 TestMemberKind_should_HaveNoScrollbackKind_When_Enumerated | Unit | Scrollback not carried (M6 minor) |

### D. Persistence and fence (`session/movestore`, ent, retention)

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| S3, M2 | session/movestore/store_test.go | D01 TestCommitFence_should_WriteOwnershipTombstoneHoldPhaseInOneTx_When_EpochGreater | Integration | ent in-memory; epoch 2 -> 3 |
| S3, M2 | session/movestore/store_test.go | D02 TestCommitFence_should_ReturnErrEpochNotMonotone_When_EpochNotGreater | Integration | No row changes |
| S4, M2 | session/movestore/store_test.go | D03 TestStore_should_ReturnErrMoveInProgress_When_SecondNonTerminalMoveForUUID | Integration | Store check inside creating tx |
| S3 | session/movestore/store_test.go | D04 TestStore_should_CASPhase_When_ExpectedPhaseMatches_And_Fail_When_Stale | Integration | Happy and error for `(move_id, phase, epoch)` CAS |
| S3, M3 | session/movestore/store_test.go | D05 TestStore_should_SurviveRestart_When_ReopenedFromSameDB | Integration | Persisted state re-read |
| S4, M2 | session/movestore/store_test.go | D06 TestMovestore_should_NeverNameArchivedAtColumn_When_GrepOutsideInstancestore | Unit | Grep test over package files |
| S4, M2, M3 | session/movestore/store_test.go | D07 TestCommitFence_should_NotAllowRevive_When_CrashedAfterTxBeforeInstanceArchive | Failure-injection | Boot loader applies archive before automations; fake `Starter` zero calls (named blocker test) |
| S4, M3 | session/movestore/store_test.go | D08 TestFence_should_CompensateViaUnarchiveForMoveAbort_When_FailpointAfterCASBeforeTx | Failure-injection | `fp_fence_after_cas_before_tx`; ownership unchanged, pane resumed |
| S3 | session/ent_repository_webhook_registration_test.go | D09 TestEntRepository_should_BuildEveryEmbeddedStore_When_ConstructedByAnyPath | Unit | Existing test extended: movestore non-nil and `instancestore.Ports.ArchiveSessionTx` non-nil on every constructor path |
| S3 | session/domain/move_record_test.go | D10 TestGetMove_should_WrapErrNotFound_When_MissingMoveID | Unit | `errors.Is(err, session.ErrNotFound)` |
| S3 | session/movestore/ledger_test.go | D11 TestLedger_should_ReturnStoredResponse_When_SameRequestReplayed | Integration | Idempotent step |
| S3, M6 | session/movestore/ledger_test.go | D12 TestLedger_should_ReturnErrStepConflict409_When_DifferentBodyUnderSeenKey | Integration | hash `aa` vs `bb` |
| S3, M3 | session/movestore/ledger_test.go | D13 TestLedger_should_WriteInSameTxAsEffect_When_CrashBetween | Failure-injection | Effect without ledger row impossible |
| S3 | session/movestore/transitions_test.go | D14 TestMovestore_should_RejectEveryIllegalTransition_When_TableDriven | Unit | Pure table + persistence parity |
| S4, N2 | server/services/sessionretention/session_retention_move_hold_test.go | D15 TestRetention_should_HoldTombstone_When_ArchivedPast30DayWindow | Integration | `moved_tombstone` reason, 400 days |
| K7 | server/services/sessionretention/session_retention_move_hold_test.go | D16 TestSessionretention_should_NotImportMovestore_When_DepguardChecked | Unit | Consumer-side port only |
| S4, K5 | server/services/session_service_lifecycle_move_test.go | D17 TestUnarchiveSession_should_ReturnFailedPrecondition_When_SessionMoved | Unit | "This session was moved to <peer>..." `archived_at` unchanged |
| S4, K5 | server/services/session_service_lifecycle_move_test.go | D18 TestUnarchiveSession_should_Succeed_When_CalledFromMoveRollbackPath | Unit | Sole exception |
| M7 | server/services/session_service_lifecycle_move_test.go | D19 TestUnarchiveSession_should_BehaveAsBefore_When_NoOwnershipRow | Unit | Absent row means not moved |
| S3, K7 | session/ent_repository_webhook_registration_test.go | D20 TestInitStores_should_WireArchiveSessionTxIntoMovestorePorts_When_ConstructedByAnyPath | Integration | `movestore.Ports.ArchiveSessionTx` non-nil on every constructor path (architecture re-review) |
| S4, M2, K5 | session/movestore/store_test.go | D21 TestCommitFence_should_RollBackAllFiveWrites_When_FifthWriteFails | Integration | One tx: ownership, tombstone, hold, `phase=FENCED`, `archived_at`; failpoint on the last write leaves none |
| S4, M2 | server/services/sessionmove/commit_fence_test.go | D22 TestSessionPortFence_should_NotPersistArchivedAt_When_Step1MemoryOnlyCAS | Unit | Distinguishes the pre-tx and post-tx crash windows |
| S4, M2, M3 | server/dependencies_sessionmove_boot_test.go | D23 TestApplyMoveStateAtBoot_should_RunBeforeAutomationsAndBootStartLoop_When_Booting | Failure-injection | Named boot-load site; ordered event log; fenced archive applied and pre-FENCED `MoveHold` re-entered; zero `Start` calls |
| K7, S4 | session/movestore/store_test.go | D24 TestMovestore_should_NotImportInstancestore_When_DepsListed | Unit | `go list -deps`; `ArchiveSessionTx` arrives as a function value from `initStores()` |

### E. Git transport (`session/git`, `session/movegit`)

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| S5 | session/git/worktree_move_ref_test.go | G01 TestPushRef_should_CreateRef_When_RefAbsent | Integration | Local bare remote |
| S5 | session/git/worktree_move_ref_test.go | G02 TestPushRef_should_ReturnErrRefExists_When_RefPresentAtOtherTip | Integration | Remote unchanged, create-only |
| S5, N1 | session/git/worktree_move_ref_test.go | G03 TestPushRef_should_HonourContextDeadline_When_RemoteUnreachable | Unit | 5 s context, returns in deadline (fake dialer, no real wait) |
| S5 | session/git/worktree_move_ref_test.go | G04 TestListRemoteRef_should_MatchGitLsRemote_When_ThreeRefs | Integration | CLI oracle parity |
| S5 | session/git/worktree_move_ref_test.go | G05 TestFetchRef_should_MatchCLIOracle_When_FetchedIntoFreshClone | Integration | Oracle compare of tip |
| S5, K5 | session/movegit/movegit_test.go | G06 TestPreflight_should_FailRefuseDefaultBranch_When_OnMain | Unit | Blocking |
| S5 | session/movegit/movegit_test.go | G07 TestPreflight_should_FailSubmoduleUnpushed_When_PlusMarker | Unit | `.gitmodules` |
| S5 | session/movegit/movegit_test.go | G08 TestPreflight_should_WarnListIgnoredNamesCappedAt20_When_NoAllowList | Unit | `.env`, `node_modules/`, `dist/`; names only |
| S5 | session/movegit/movegit_test.go | G09 TestPreflight_should_FailBranchUnpushable_When_ProtectedBranchDryRunRejected | Unit | Dry-run push |
| S5 | session/movegit/movegit_test.go | G10 TestPreflight_should_FlagLFS_When_GitattributesLFS | Unit | LFS detection |
| S5, M3 | session/movegit/movegit_test.go | G11 TestVerifyTip_should_ReturnErrTipMismatchAndRemoveWorktree_When_TipDiffers | Unit | Fail closed |
| S5, M1 | session/movegit/movegit_test.go | G12 TestFetchIntoWorktree_should_ReachManifestTip_When_BranchOnlyOnOrigin | Integration | Clean status per CLI oracle |
| S5 | session/movegit/movegit_test.go | G13 TestFetchIntoWorktree_should_FastForward_When_LocalTipIsAncestor | Integration | Return move |
| S5, M3 | session/movegit/movegit_test.go | G14 TestFetchIntoWorktree_should_RefuseStaleTipDiverged_When_NotAncestor | Unit | Nothing replaced |
| S5 | session/movegit/movegit_test.go | G15 TestCleanupRef_should_DeleteIdempotently_When_EveryTerminalState | Integration | FINALIZED, ABORTED, ROLLED_BACK, FORCED_TAKEOVER |
| S5 | session/movegit/movegit_test.go | G16 TestCleanupRef_should_RetryViaSweeperAndNotBlock_When_DeleteFails | Unit | State change not blocked |
| S5 | session/movegit/bundle_mode_test.go | G17 TestPrepare_should_RefuseBranchUnpushable_When_BundleTransportDisabled | Unit | Conditional on Q2 (skipped with `t.Skip("Q2=no")` until enabled) |
| S5 | session/movegit/bundle_mode_test.go | G18 TestBundleMode_should_FailBaseCommitMissing_When_TargetLacksBase | Unit | Conditional on Q2 |
| S5, M6, N2 | session/movegit/secret_scan_test.go | G19 TestPreflight_should_Block_When_UntrackedFileHoldsSecret | Security | Untracked non-ignored `scratch-creds.txt` -> blocking `secret_in_commit_set`, path only (pre-mortem P-1, named test) |
| S5, N2 | session/movegit/secret_scan_test.go | G20 TestSecretScan_should_ScanTrackedAndUntrackedNonIgnoredOnly_When_CommitSetBuilt | Unit | Exactly the set `CommitDirty` stages; ignored `.env` listed by name only |
| S5, N2, M6 | session/movegit/secret_scan_test.go | G21 TestSecretScan_should_ReportPathOnlyNeverContent_When_SecretFound | Security | Report, logs and audit row contain no matched text |
| S5 | session/movegit/secret_scan_test.go | G22 TestPreflight_should_PassWithoutExtraFindings_When_NoSecretPresent | Unit | Happy path stays green |
| S5, M6 | session/movegit/secret_scan_test.go | G23 TestSecretScan_MUTATION_should_FailTest_When_ScanCallRemovedFromPreflight | Mutation | Remove the scan call, G19 fails |
| S5, K5 | session/movegit/movegit_test.go | G24 TestPreflight_should_ReturnCannotCreateMoveRef_When_OriginRejectsRefCreate | Unit | Fix hint names ref creation, not "push the branch" (ux E5) |

### F. Transcript carry, fallback (`session/movetranscript`, `session/instance`)

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| S6, M1 | session/movetranscript/place_test.go | R01 TestPlace_should_PlaceUnderClaudeProjectDirName_When_TargetWorktree | Unit | Path, mode 0600/0700 |
| S6, M6 | session/movetranscript/place_test.go | R02 TestPlace_should_ReturnErrDestIsSymlink_When_ProjectDirSymlinked | Security | Symlink to `/etc` |
| S6, M6 | session/movetranscript/place_test.go | R03 TestPlace_should_ReturnErrInvalidConversationID_When_UUIDTraversal | Security | `../../x` |
| S6 | session/movetranscript/place_test.go | R04 TestPlace_should_RenameOrigAndPlace_When_ReplaceAndPrefix | Unit | Return move |
| S6, M3 | session/movetranscript/place_test.go | R05 TestPlace_should_ReturnErrTranscriptDiverged_When_StaleNotPrefix | Unit | Nothing replaced |
| S6 | session/movetranscript/place_test.go | R06 TestSnapshot_should_ReturnErrTranscriptNotStable_When_SizeChangesBetweenReads | Unit | Fake clock, 200 ms apart |
| S6, N2 | session/movetranscript/place_test.go | R07 TestPlace_should_UseOEXCL_When_DestinationExists | Unit | No silent overwrite |
| S6 | session/movetranscript/sidecar_test.go | R08 TestSidecar_should_CarryValidatedRelativeNames_When_SubagentsPresent | Unit | Caps and names |
| S6 | session/movetranscript/cliversion_test.go | R09 TestCLIVersion_should_WarnAndSelectCliVersionOlder_When_TargetOlder | Unit | `2.1.341` vs `2.0.9` |
| S6, M4 | session/movetranscript/selftest_test.go | R10 TestSelfTest_should_RecordResumeOkAndCachePerVersion_When_FirstPrepare | Unit | Fake-CLI seam; 30 s deadline; boot never runs it |
| S6, M4 | session/movetranscript/selftest_test.go | R11 TestSelfTest_should_NeverTouchRealSessions_When_Run | Unit | Fixture dir only |
| S6 | session/movetranscript/cwd_test.go | R12 TestCwd_should_PlaceByteEqual_When_SP1SaysTolerated | Unit | sha256 equal |
| S6 | session/movetranscript/cwd_test.go | R13 TestCwd_should_RewriteEveryLineAndKeepOrig_When_SP1SaysRewriteNeeded | Unit | Conditional on SP-1 outcome; line count unchanged |
| S6, M4 | session/movetranscript/summary_gate_test.go | R14 TestSummaryGate_should_ContinueWithoutSummary_When_Generator120sDeadline20s | Unit | `SummaryReady=false`, fake clock |
| S6 | session/movetranscript/summary_gate_test.go | R15 TestSummaryGate_should_SkipGeneration_When_NoConversation | Unit | Skip rule |
| S6, M4 | session/instance/move_start_context_test.go | R16 TestMoveStart_should_FallBackWithReasonResumeNotFound_When_PlacedTranscriptFailsCheck | Unit | `TranscriptMode=summary_fallback`, `session_move_fallback_total{reason="resume_not_found"}` once, silent clear not run |
| S6, M7 | session/instance/move_start_context_test.go | R17 TestInstanceClaude_should_ClearStaleUUIDAsBefore_When_OrdinarySession | Unit | Existing behaviour unchanged |
| S6, M4 | session/movetranscript/place_test.go | R18 TestFallbackReason_should_BeClosedEnum_When_AllValuesEnumerated | Unit | Metric label bound |
| S6, M4 | server/services/sessionmove/fallback_test.go | R19 TestMove_should_CompleteWithVisibleFallback_When_TranscriptTooLarge | Integration | `FallbackReason=transcript_too_large`, move reaches FINALIZED, audit row records it |
| S6, M4 | server/services/sessionmove/fallback_test.go | R20 TestMove_should_CompleteWithVisibleFallback_When_ProgramUnsupportedAider | Integration | Summary restart, warn in preflight |
| S6, M1 | session/movetranscript/real_cli_test.go | R21 TestRealCLI_should_QuotePriorContextMarker_When_ResumeInRenamedProjectDir | Manual-gated | Gated by `SSQ_REAL_CLAUDE=1`; copies the SP-1 fixture transcript to the renamed project dir, runs `claude --resume <uuid> -p "repeat the marker"`, asserts stdout contains `ssq-marker-41`; four variants V1-V4 as in Story 0.1 |
| S6, M4 | session/movetranscript/real_cli_test.go | R22 TestRealCLI_should_FallBackVisibly_When_TranscriptRemoved | Manual-gated | Same env gate; delete transcript, activation reports `resume_not_found`, no silent fresh conversation |
| S6, M4 | session/movetranscript/selftest_test.go | R23 TestSelfTest_should_UseScratchPathOfSameLengthClass_When_TargetWorktreePathIs140Chars | Unit | Long-path CLI behaviour is exercised by the self-test (pre-mortem P-8) |
| S6, M4 | server/services/sessionmove/handler_activate_test.go | R24 TestActivate_should_AbortToSummaryFallbackEarly_When_CLIVersionDiffersFromCachedSelfTest | Unit | Re-read at activation; no trust in a stale cache |

### G. `sessionmove` service: handlers, quiesce, hold, import, commit, activate, recovery

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| M6, K3 | server/services/sessionmove/pipeline_test.go | F01 TestPipeline_should_Return403AndConsumeZeroBodyBytes_When_PendingPeerSignsValidly | Security | No nonce committed, `peer_approval_denied_total{reason="untrusted"}` |
| K3 | server/services/sessionmove/pipeline_test.go | F02 TestPipeline_should_ReturnBodyMismatchAndRollBack_When_BodyHashDiffers | Unit | No row, no staged byte |
| M6 | server/services/sessionmove/pipeline_test.go | F03 TestPipeline_should_RunInDocumentedOrder_When_RequestProcessed | Unit | Order log: flag, signature, audience, Peek, trust, Commit, body |
| S3, K2 | server/services/sessionmove/pipeline_test.go | F04 TestPipeline_should_Return404ForEveryPeer_When_FlagOff | Unit | No oracle; 403 vs 404 order |
| S3 | server/services/sessionmove/handler_prepare_test.go | F05 TestPrepare_should_ReturnReportWithAllChecks_When_TargetHealthy | Unit | Happy path |
| S3, M3 | server/services/sessionmove/handler_prepare_test.go | F06 TestPrepare_should_FailClaudeAuthenticatedBlocking_When_Unauthenticated | Unit | FixHint "run claude login on <peer>"; dry-run creates no row |
| S3 | server/services/sessionmove/handler_prepare_test.go | F07 TestPrepare_should_ReturnTitleConflict_When_NonArchivedSameTitle | Unit | Names conflicting session |
| S3 | server/services/sessionmove/handler_prepare_test.go | F08 TestPrepare_should_Return409StaleEpoch_When_EpochNextNotAboveRecorded | Unit | no row |
| S3 | server/services/sessionmove/handler_prepare_test.go | F09 TestPrepare_should_StoreExpectedEpoch_When_EpochNextAboveRecorded | Unit | In signed response |
| S3, K2 | server/services/sessionmove/handler_prepare_test.go | F10 TestPrepare_should_WarnProjectConfigPresent_When_ClaudeSettingsOrMcpJsonInBranch | Unit | File names only, never blocks |
| S3 | server/services/sessionmove/handler_prepare_test.go | F11 TestPrepare_should_DeleteReservationAfterTTL_When_NoChunk600s | Unit | Fake clock; orphan counter only if staged data existed |
| S3, N1 | server/services/sessionmove/handler_prepare_test.go | F12 TestPrepare_should_FailDiskCheck_When_BundleLargerThanFreeSpace | Unit | Early failure before destructive step (K5) |
| K5, S3 | server/services/sessionmove/handler_prepare_test.go | F13 TestDryRun_should_ChangeNoStateOnEitherSide_When_Run | Integration | Two hosts; row counts and ownership identical before/after |
| N1, S3 | server/services/sessionmove/handler_chunk_test.go | F14 TestChunk_should_NotAppend_When_OffsetAlreadyReceived | Unit | 200 with current size |
| N1, S3 | server/services/sessionmove/handler_chunk_test.go | F15 TestChunk_should_Return409WithSize_When_OffsetBeyondCurrent | Unit | `offset=9437184` |
| N1, M6 | server/services/sessionmove/handler_chunk_test.go | F16 TestChunk_should_Return400ChunkHashMismatchAndKeepStagingUnchanged_When_BytesTampered | Unit | Temp file deleted |
| N1 | server/services/sessionmove/handler_chunk_test.go | F17 TestChunk_should_RejectOversize_When_ExceedsMaxBytesReader | Unit | Size cap |
| N1, S3 | server/services/sessionmove/handler_chunk_test.go | F18 TestUpload_should_ResumeFromReportedOffset_When_LinkDroppedMidTransfer | Integration | Two hosts, fake link drop at offset 8 MiB, resumes, final hash equal |
| N2, K7 | server/services/sessionmove/handler_chunk_test.go | F19 TestStaging_should_Use0700Dir0600File_When_Created | Unit | Modes |
| S3, M6 | server/services/sessionmove/handler_commit_test.go | F20 TestCommit_should_ReturnErrBundleHashMismatchAndDeleteStaging_When_Declared256Differs | Unit | |
| N1 | server/services/sessionmove/handler_chunk_test.go | F21 TestStagingSweeper_should_DeleteByTTL_When_StartupAndPeriodic | Unit | Fake clock |
| S3, M3 | server/services/sessionmove/quiesce_test.go | F22 TestStartMove_should_FailSessionBusyListingApprovals_When_PendingApprovalAndNoInterrupt | Unit | `ap-17` |
| S3 | server/services/sessionmove/quiesce_test.go | F23 TestStartMove_should_CancelApprovalAndInterrupt_When_InterruptFlag | Unit | |
| S3, K5, M3 | session/instance/instance_move_test.go | F24 TestQuiesceForMove_should_CommitStopPaneConfirmDeadAndRetainWorktreeAndUUID_When_Idle | Integration | Commit `[claudesquad] update (moving)`, `PaneAlive` false, worktree exists, UUID unchanged, `PaneDeadVerified=true` |
| S3, K5 | session/instance/instance_move_test.go | F25 TestQuiesceForMove_should_ReturnError_When_PaneAliveAfter3s | Unit | Fake clock |
| S3, M3, K2 | session/instance/instance_move_test.go | F26 TestResumeAfterMoveAbort_should_RestartWithResumeInWorktree_When_NotArchived | Integration | `archived_at` stays nil |
| K2, M3 | session/instance/instance_move_test.go | F27 TestResumeAfterMoveAbort_should_NotStart_When_UserArchivedDuringQuiescing | Unit | `IsArchived()` first |
| M2, K5 | session/instance/move_hold_test.go | F28 TestEnterMoveHold_should_PublishSnapshotBeforeQuiesce_When_StartMove | Unit | And second StartMove returns `ErrMoveInProgress` |
| M2 | session/autonomous/health_move_hold_test.go | F29 TestMoveHold_should_BlockHealthCheckerRevive_When_QuiescedPaneDead | Failure-injection | Tick health checker between quiesce and commit: zero starts, transcript sha256 unchanged (named blocker B4) |
| M2 | session/driver/move_hold_test.go | F30 TestMoveHold_should_BlockSessionDriverStart_When_Held | Unit | `session_move_hold_skip_total{caller}` |
| M2 | session/review_queue_poller_move_hold_test.go | F31 TestMoveHold_should_BlockReviewQueuePollerStart_When_Held | Unit | |
| M2 | server/dependencies_instances_move_hold_test.go | F32 TestMoveHold_should_BlockBootStartLoop_When_HeldRowPersisted | Unit | |
| M2 | session/instance/hot_restore_move_hold_test.go | F33 TestMoveHold_should_BlockHotRestore_When_Held | Unit | |
| M2 | server/wakes/revive_move_hold_test.go | F34 TestMoveHold_should_BlockWakeRevive_When_Held | Unit | |
| M2, K5 | server/services/session_service_lifecycle_move_test.go | F35 TestMutatingRPCs_should_ReturnFailedPreconditionMoveInProgress_When_Held | Unit | Table over attach, send-input, archive, delete, restart, pause, unarchive, rename, edit-tags; record unchanged |
| M3 | server/services/sessionmove/quiesce_test.go | F36 TestMoveHold_should_ReleaseOnlyAfterRestart_When_AbortedTerminal | Unit | Never before restart |
| S4, M2 | server/services/sessionmove/prefence_test.go | F37 TestPreFenceRecheck_should_Abort_When_TranscriptGrewAfterSnapshot | Failure-injection | `ErrSourceChanged{transcript}`, `ResumeAfterMoveAbort`, target aborted (named blocker) |
| S4, M2 | server/services/sessionmove/prefence_test.go | F38 TestPreFenceRecheck_should_Abort_When_BranchTipChangedOrPaneAlive | Unit | Table of three conditions |
| S4, M2 | server/services/sessionmove/prefence_test.go | F39 TestFence_should_NotSendGrant_When_PaneStillAlive | Failure-injection | 3 attempts then the `needs_attention` sub-state flag on `FENCED`, no grant |
| S4, M2 | server/services/sessionmove/prefence_test.go | F40 TestFence_should_LogPaneDeadBeforeGrantSent_When_ReaperFiresLast | Unit | Ordered event log with fake clock; reaper not load-bearing |
| S3, M3 | server/services/sessionmove/drive_test.go | F41 TestDrive_should_ResumeUploadFromTargetOffset_When_CrashAfterTransferringRowWritten | Failure-injection | Recoverer re-reads `TRANSFERRING` |
| S3 | server/services/sessionmove/drive_test.go | F42 TestDrive_should_TimeoutPerStepWithSubstate_When_DeadlineExceeded | Unit | Per-step deadlines from config, fake clock |
| S3, K2 | server/services/sessionmove/import_test.go | F43 TestImport_should_BuildInertArchivedImportPendingRecord_When_ProgramKindClaude | Unit | Program from target config, path under target state dir, `auto_yes=false`, `auto_approve=false`, `session_move_total{outcome="imported"}` |
| K2, M6 | server/services/sessionmove/import_test.go | F44 TestImport_should_NotPreseedTrust_When_RepoUntrusted | Security | `awaiting_trust` dialog, UI note (named test) |
| S7 | server/services/sessionmove/import_test.go | F45 TestImport_should_PreseedTrust_When_RepoIdentityAlreadyTrusted | Unit | Happy path for Q17 |
| S6 | server/services/sessionmove/import_test.go | F46 TestImport_should_PlaceTranscriptAndSelfCheck_When_WorktreeCreated | Integration | `resume_ok` in IMPORTED response |
| M3, K5 | server/services/sessionmove/import_test.go | F47 TestImport_should_CleanUpWorktreeRecordAndTranscript_When_TipMismatch | Unit | Abort import |
| S3 | server/services/sessionmove/import_tombstone_test.go | F48 TestImport_should_ReviveTombstoneInPlace_When_AncestorTipAndPrefixTranscript | Integration | `moved -> import_pending`, no duplicate row, no title error, `.orig` kept |
| S3, M3 | server/services/sessionmove/import_tombstone_test.go | F49 TestImport_should_RefuseBeforeFence_When_StaleTipDivergedOrTranscriptNotPrefix | Unit | Source not fenced |
| M6 | server/services/sessionmove/import_tombstone_test.go | F50 TestImport_should_Return409StaleEpoch_When_FirstBundleReplayedAfterReturn | Security | `epoch_next=1` |
| S4, M2, K5 | server/services/sessionmove/commit_fence_test.go | F51 TestFence_should_ArchiveLiveThenCommitTx_When_IMPORTEDAndRechecked | Integration | Order: CAS then tx; commit point is the tx |
| S4, M3 | server/services/sessionmove/commit_fence_test.go | F52 TestFence_should_ResendActivateWithReSignedGrant_When_KilledAfterTxBeforeGrant | Failure-injection | Boot load archives, release, re-send |
| S4, M3 | server/services/sessionmove/commit_fence_test.go | F53 TestFence_should_AbortPreCommit_When_KilledBeforeTx | Failure-injection | Epoch still 2 |
| S4, M2 | server/services/sessionmove/handler_activate_test.go | F54 TestActivate_should_ReturnStoredStartedAndNotStartTwice_When_CalledTwice | Unit | Idempotent |
| S4, M2, M6 | server/services/sessionmove/handler_activate_test.go | F55 TestActivate_should_Return409StaleEpoch_When_GrantEpoch2 | Security | |
| S4, M2, M6 | server/services/sessionmove/handler_activate_test.go | F56 TestActivate_should_Return409EpochMismatch_When_GrantEpochDiffersFromExpected | Security | |
| S4, M2 | server/services/sessionmove/handler_activate_test.go | F57 TestActivate_should_Return403Aborted_When_AbortTombstoneExists | Unit | |
| S4, M2 | server/services/sessionmove/handler_activate_test.go | F58 TestActivate_should_RefuseExpiredGrant_When_AfterExp | Unit | |
| S4, M2 | server/services/sessionmove/handler_activate_test.go | F59 TestActivate_should_Return409StaleEpoch_When_SourceReportsHigherEpoch | Unit | Signed status re-check |
| S7, S6 | server/services/sessionmove/activate_wiring_test.go | F60 TestActivate_should_CallWirePostStartOnceAndUseTargetMCP_When_Starting | Unit | Target mints its own MCP URL, hooks (T-14) |
| S4, M2 | server/services/sessionmove/activate_race_test.go | F61 TestActivateAbortRace_should_NeverSignAttestationWhileStarting | Failure-injection | 100 barrier-randomised interleavings; named blocker B1 |
| S4, M2 | server/services/sessionmove/activate_race_test.go | F62 TestActivate_should_Return409AlreadyActivatingAndRefuseRollback_When_FailpointAfterCASBeforeStart | Failure-injection | `fp_activate_after_cas_before_start`; row becomes ACTIVE |
| S4, M3 | server/services/sessionmove/activate_race_test.go | F63 TestBoot_should_AdoptLivePane_When_RowActivating | Failure-injection | `activation_adopted` |
| S4, M2 | server/services/sessionmove/activate_race_test.go | F64 TestBoot_should_NotStartFromStoredGrant_When_RowActivatingNoPane | Failure-injection | `activating_no_pane`; only fresh signed `/activate` starts |
| M3 | server/services/sessionmove/recover_test.go | F65 TestRecover_should_ResendActivateAndNotStartLocal_When_FencedAndUnacked | Failure-injection | |
| M3 | server/services/sessionmove/rollback_test.go | F66 TestRollback_should_UnarchiveAtEpoch4_When_AttestationFromAbortedRow | Integration | Late `/activate` epoch 3 returns `403 aborted` |
| M2, M3 | server/services/sessionmove/rollback_test.go | F67 TestForcedTakeover_should_Refuse_When_TargetAnswersProbe | Failure-injection | `target_reachable` |
| M3 | server/services/sessionmove/rollback_test.go | F68 TestForcedTakeover_should_WriteFenceEpochPlus1OwnerSource_When_ProbeFails | Failure-injection | Dial error, timeout, refused variants |
| M2 | server/services/sessionmove/selffence_test.go | F69 TestSelfFence_should_StopArchiveTombstone_When_VerifiedOwnerClaimHigherEpoch | Integration | `session_move_fence_conflict_total` |
| M2, M6 | server/services/sessionmove/selffence_test.go | F70 TestSelfFence_should_NotAct_When_SnapshotUnsignedOrPeerUnapproved | Security | Cases (a) pending/revoked `owner_epoch=999`, (b) bad response sig, (c) replayed older response, (d) claim owner != signer, (e) epoch <= recorded, (f) unreachable, (g) approved peer with no `MoveRelationship` (named blocker B2; case g also F110) |
| M2 | server/services/sessionmove/selffence_test.go | F71 TestSelfFence_should_BreakTieToSmallerHostID_When_EqualEpochs | Unit | Deterministic |
| M2 | server/services/sessionmove/epoch_reconciler_test.go | F72 TestReconciler_should_NotifyAndProbeAtMostOncePer60s_When_HintReceived | Unit | Rate limit per (peer, uuid); session untouched |
| M7 | server/services/sessionmove/epoch_reconciler_test.go | F73 TestReconciler_should_IgnoreOlderPeer_When_OwnerEpochOmitted | Unit | Back-compat |
| M3 | server/services/sessionmove/recover_test.go | F74 TestThreeHostChain_should_ActivateWithGrantEpochAboveRecorded_When_XYZX | Integration | `ExpectedEpoch=3`; epoch-1 replay `409 stale_epoch` |
| M3 | server/services/sessionmove/orphan_sweeper_test.go | F75 TestOrphanSweeper_should_DeleteImportWorktreeTranscriptStaging_When_ImportedPastTimeoutNoGrantAndSourceProbeNotFenced | Unit | After the CAS abort; `session_move_orphan_total` (never while the source reports `FENCED`, F107)
| K5, S4 | server/services/sessionmove/source_cleanup_test.go | F76 TestDeleteMovedSourceCopy_should_RemoveArtifactsKeepTombstone_When_Finalized | Unit | Explicit operator action |
| K5 | server/services/sessionmove/source_cleanup_test.go | F77 TestDeleteMovedSourceCopy_should_ReturnNotFinalized_When_AnyOtherPhase | Unit | |
| K5 | server/services/sessionmove/source_cleanup_test.go | F78 TestRetention_should_KeepSourceArtifacts_When_400DaysAfterFinalized | Unit | Never automatic |
| K2, K4, M6 | server/services/sessionmove/rpc_service_test.go | F79 TestStartMove_should_ReturnUnauthenticated_When_NoTokenNoSession | Unit | authfence |
| K4 | server/services/sessionmove/rpc_service_test.go | F80 TestStartMove_should_ReturnResourceExhaustedOnFourthIn10s_When_BearerToken | Unit | `caller_kind=bearer` recorded on accepted rows |
| M6, K4 | server/services/sessionmove/rpc_service_test.go | F81 TestStartMove_should_ReturnPeerNotApproved_When_PendingPeerEvenWithValidToken | Security | No row created |
| S8 | server/services/sessionmove/rpc_service_test.go | F82 TestStartMove_should_BeIdempotentOnMoveID_When_RetriedAfterTimeout | Unit | |
| S8 | server/services/sessionmove/rpc_service_test.go | F83 TestCancelMove_should_ResumeSource_When_BeforeFenced | Unit | |
| S8 | server/services/sessionmove/rpc_service_test.go | F84 TestResumeMove_should_ReSignGrantSameMoveIDAndEpoch_When_FencedUnconfirmed | Unit | |
| S8, M3 | server/services/sessionmove/rpc_service_test.go | F85 TestListMoves_should_ReturnAuditRowsBothRoles_When_SourceAndTarget | Unit | |
| S7 | server/services/sessionmove/import_flags_test.go | F86 TestImport_should_TurnOffAutoApprove_When_SourceHadItAndReportInDetails | Unit | "auto-approve was turned off" |
| S7 | server/services/sessionmove/backlog_link_test.go | F87 TestMove_should_StoreMovedFromDeepLinkAndCreateNoItemSession_When_BacklogLinked | Unit | Q4 default |
| S7 | server/services/sessionmove/pr_rebuild_test.go | F88 TestMove_should_RebuildPRPollingAndCarryTombstones_When_PRTracked | Unit | Detached PR not re-attached |
| S7, M2 | server/wakes/revive_move_test.go | F89 TestWakeTrigger_should_NoOp_When_SourceArchivedAfterMove | Unit | |
| K6, S6 | server/services/sessionmove/eligibility_test.go | F90 TestEligibility_should_BlockWithFixHint_When_OneShotWorkflowOwnedOrRemoteSession | Unit | Three blocking reasons |
| K6 | server/services/sessionmove/eligibility_test.go | F91 TestEligibility_should_WarnSummaryRestart_When_AiderSession | Unit | Q12 default |
| S7 | server/services/sessionmove/activate_wiring_test.go | F92 TestActivateWiring_should_ReuseWirePostStartNotRefreshInstanceHookProof_When_Importing | Unit | Decision AC of Story 5.1 |
| K2 | server/services/sessionmove/pipeline_test.go | F93 TestSessionmove_should_RegisterNoRouteExceptDocumentedMovePaths_When_RouterWalked | Unit | Route inventory: exactly the 8 move endpoints plus pair |
| S5, M6, K5 | server/services/sessionmove/quiesce_test.go | F94 TestQuiesce_should_RescanCommitSetAndAbortBeforeCommit_When_SecretAppearsAfterPreflight | Security | Nothing committed or published; session resumes via `ResumeAfterMoveAbort` |
| S8, M6 | server/services/sessionmove/rpc_service_test.go | F95 TestStartMove_should_RefuseSecretBlockerWithoutOverrideAndAuditOverride_When_AllowSecretsFlagSet | Security | Override recorded with `caller_kind` |
| M2, K5 | server/services/sessionmove/pane_alive_test.go | F96 TestPaneAlive_should_ReportAliveThenDead_When_EachRegisteredBackend | Integration | tmux, tymux, native (pre-mortem P-2) |
| M2, S4 | server/services/sessionmove/prefence_test.go | F97 TestFence_should_NotSendGrant_When_PaneStillAliveOnEachBackend | Failure-injection | Parameterised over backends (named test, P-2) |
| M2, K5 | server/services/sessionmove/handler_prepare_test.go | F98 TestPrepare_should_BlockBackendUnsupported_When_BackendHasNoLivenessTest | Unit | Refused before anything destructive |
| M2 | server/services/sessionmove/pane_alive_test.go | F99 TestPaneAlive_MUTATION_should_FailTest_When_ReplacedByConstantFalse | Mutation | F97 must fail |
| M2, K7 | server/services/sessionmove/pane_alive_test.go | F100 TestSessionmove_should_NotContainLiteralTmuxHasSession_When_Grepped | Unit | Only the tmux backend adapter may name it |
| M2, K5 | session/instance/instance_move_test.go | F101 TestQuiesceForMove_should_ConfirmDeadViaPaneAlive_When_TymuxAndNativeBackends | Integration | Kill-confirm is backend-neutral |
| M2, S4 | server/services/sessionmove/handler_activate_test.go | F102 TestActivate_should_UsePaneAliveForNoLivePaneCheck_When_Target | Unit | No literal tmux check at activation |
| M2, M3 | server/services/sessionmove/recover_test.go | F103 TestBoot_should_ReenterMoveHoldAndStartNothing_When_KilledDuringQuiescing | Failure-injection | Zero `Start` calls; recoverer then resumes or aborts (re-review N1, named test) |
| M2 | server/dependencies_sessionmove_boot_test.go | F104 TestBoot_should_ReenterHoldBeforeAutomationsRegister_When_Booting | Unit | Ordering event log |
| M2 | server/dependencies_sessionmove_boot_test.go | F105 TestMoveHoldBoot_MUTATION_should_FailTest_When_ReentrySkipped | Mutation | F103 must fail |
| M3 | server/services/sessionmove/orphan_sweeper_test.go | F106 TestOrphanSweeper_should_CASAbortKeepTombstoneThenDelete_When_SourceNotFencedAndTimeoutPassed | Unit | Late `/activate` gets `403 aborted`; attestation exists (pre-mortem finding 3) |
| M2, M3 | server/services/sessionmove/orphan_sweeper_test.go | F107 TestOrphanSweeper_should_DeleteNothingAndNotify_When_SourceProbeReportsFenced | Failure-injection | Stuck-move notification instead |
| M3 | server/services/sessionmove/orphan_sweeper_test.go | F108 TestOrphanSweeper_should_RejectTimeoutBelowGrantTTLPlusStuckDeadline_When_ConfigRead | Unit | Falls back to the default with a logged config error |
| M3 | server/services/sessionmove/orphan_sweeper_test.go | F109 TestOrphanSweeper_should_LeaveImportIntactUntilHardTTL_When_SourceAsleepAndUnreachable | Failure-injection | Laptop sleeps between fence and activate; wake resumes the move |
| M2, M6 | server/services/sessionmove/selffence_test.go | F110 TestSelfFence_should_NotAct_When_SignerHasNoMoveRelationshipToUUID | Security | Approved peer, valid signed higher-epoch claim, no relationship (re-review N2, named test) |
| M2 | server/services/sessionmove/selffence_test.go | F111 TestSelfFence_should_Act_When_SignerIsMoveCounterpartyOrOriginChain | Unit | Counterparty row or `moved_to`/`moved_from` host |
| S4, M3 | server/services/sessionmove/activate_race_test.go | F112 TestActivate_should_ReDriveToActive_When_RowActivatingNoPaneAndFreshGrantSameMoveID | Failure-injection | Crash at `fp_activate_after_cas_before_start`, `ResumeMove`, one process (re-review N3, named test) |
| M3 | cmd/commands/move_release_activating_test.go | F113 TestReleaseActivating_should_CASBackToImported_When_PaneDeadAndEpochMatches | Unit | Then abort-with-attestation or re-drive paths apply |
| M2 | cmd/commands/move_release_activating_test.go | F114 TestReleaseActivating_should_RefuseAndChangeNothing_When_PaneAliveOrEpochChanged | Security | No state change |
| M6, K4 | cmd/commands/move_release_activating_test.go | F115 TestReleaseActivating_should_ExistOnlyAsLocalCLI_When_RoutesAndDescriptorsWalked | Security | No RPC, no HTTP route |
| S3 | session/domain/movespec/transition_test.go | F116 TestMovePhase_should_KeepClosedPhaseSetAndMapSubStates_When_NeedsAttentionTimedOutActivatingNoPaneEnumerated | Unit | Glossary `SubState` flags are not phases |
| S3 | server/services/sessionmove/handler_prepare_test.go | F117 TestPrepare_should_BlockBranchInUse_When_NonArchivedSessionHasSameBranch | Unit | ux E12; distinct from `title_conflict` and the tombstone case |
| S4, M3 | server/services/sessionmove/commit_fence_test.go | F118 TestGrant_should_ReSignSameMoveIDAndEpochAndNeverSendStale_When_SourceMonotonicAgeExceeds15Min | Unit | Fake monotonic clock; ADR-002 item 4a |
| S4, M2 | server/services/sessionmove/handler_activate_test.go | F119 TestActivate_should_TolerateSkewOnExpAndNeverUseTargetWallClockAsSafetyInput_When_TargetClockWrong | Unit | Spurious `grant_expired` cleared by `ResumeMove`; no start on a bad grant |

### H. Analyzer, lint, architecture guards, re-registration refactors

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| K2 | tools/lint/noarchivedrevival/analyzer_test.go | L01 TestAnalyzer_should_PassClean_When_ActivateGoHasSingleAnnotatedStart | Unit | Fixture dir `testdata/src/sessionmove` |
| K2 | tools/lint/noarchivedrevival/analyzer_test.go | L02 TestAnalyzer_should_Report_When_RecoverGoStartsWithoutIsArchivedGuard | Unit | |
| K2 | tools/lint/noarchivedrevival/analyzer_test.go | L03 TestAnalyzer_should_Report_When_RollbackGoUnarchivesWithoutGuard | Unit | |
| K2 | tools/lint/noarchivedrevival/analyzer_test.go | L04 TestAnalyzer_should_Report_When_ImportGoStartsWithoutGuard | Unit | |
| K2 | tools/lint/noarchivedrevival/analyzer_test.go | L05 TestAnalyzer_should_Report_When_AdapterSessionGoStartsWithoutGuard | Unit | |
| K2 | tools/lint/noarchivedrevival/analyzer_test.go | L06 TestAnalyzer_should_Report_When_InstanceMoveGoUnarchivesWithoutGuard | Unit | |
| K2 | tools/lint/noarchivedrevival/analyzer_test.go | L07 TestAnalyzer_should_ReportBareNolint_When_NoReasonOnActivationStart | Unit | Bare nolint is itself reported |
| K2 | tools/lint/noarchivedrevival/analyzer_test.go | L08 TestAnalyzer_MUTATION_should_FailTest_When_AnnotationRemovedPerFile | Mutation | One mutation per file in the set (six): remove annotation or guard, matching L01-L06 fixture must fail |
| K2, M7 | tools/lint/noarchivedrevival/analyzer_test.go | L09 TestAnalyzer_should_StillReportPreMoveFiles_When_RunOnExistingSet | Unit | Regression: existing six-file set unchanged |
| K2, K7 | tools/ci/guardpaths/guardpaths_test.go | L10 TestGuardpaths_should_Pass_When_FederationDialMovedToPeerhttp | Unit | Entry re-keyed in Story 5.2 |
| K7 | tools/ci/guardpaths/guardpaths_test.go | L11 TestGuardpaths_should_ListNewSessionmoveFiles_When_AnalyzerSetRead | Unit | Rule doc and analyzer set agree |
| K7 | tools/bzl/scoping/budget_test.go | L12 TestScopingBudget_should_PrintNothing_When_RunAgainstOriginMain | Integration | `go run ./tools/bzl/scoping budget --base origin/main` empty or commit carries `scoping-budget-raise:` |
| K7 | server/services/peerhttp/peerhttp_test.go | L13 TestGuardPeerDial_should_Reject127001And169254169254_When_AfterExtraction | Unit | Same as before extraction |
| K3 | server/services/peerhttp/peerhttp_test.go | L14 TestPinnedClient_should_FailBeforeFirstByte_When_ServerPresentsOtherCert | Security | `VerifyPeerCertificate` |
| K3 | server/services/peerhttp/peerhttp_test.go | L15 TestPinnedClient_should_RefuseRedirect_When_PostGets302 | Security | `CheckRedirect` |
| M7 | server/services/federation/federation_suite_test.go | L16 TestFederationSuite_should_PassUnmodified_When_PeerhttpExtracted | Integration | Existing suite, no test edited |
| K7, M7 | server/services/sessioncreate/post_start_test.go | L17 TestWirePostStart_should_BeOnlyStartPathCallerOfInjectHookConfig_When_Grepped | Unit | Inventory test lists both callers |
| M7 | server/services/sessioncreate/post_start_test.go | L18 TestPipeline_should_BehaveUnchanged_When_WirePostStartExtracted | Integration | Existing pipeline tests unmodified |
| K7 | server/services/sessioncreate/post_start_test.go | L19 TestWirePostStart_MUTATION_should_FailTest_When_StepRemoved | Mutation | |
| K4 | server/services/authfence/fence_test.go | L20 TestAuthfence_should_ReturnUnauthenticated_When_NeitherTokenNorSession | Unit | `require_local_auth=false` |
| K4 | server/services/authfence/fence_test.go | L21 TestAuthfence_should_Pass_When_BearerToken | Unit | Stated residual |
| M7 | server/services/remote/remote_suite_test.go | L22 TestRemoteSuite_should_PassUnmodified_When_AuthfenceExtracted | Integration | Existing remote suite |
| K7 | tools/lint/leafpackages/leaf_rows_test.go | L23 TestLeafRows_should_ExistForEveryNewPackage_When_DepguardBoundariesBudgetScandataChecked | Integration | `golangci-lint --enable-only=depguard`, `scandata -fix .` no diff, `make gazelle` no diff, `bazel build --nobuild //...` |
| K7 | tools/lint/leafpackages/leaf_rows_test.go | L24 TestLeafImports_should_ForbidSessionAndServerImport_When_NewLeafBuilt | Unit | `go list -deps` per leaf |
| K1 | tools/ci/no-company-names_test.go | L25 TestRepoText_should_ContainOnlyPlaceholders_When_ScannedForHostnamesAndWorkspaceNames | Unit | Denylist grep over fixtures, docs, code in the diff (placeholders `<peer>`, `host_01JEXAMPLE*`) |
| K7, M6 | tools/lint/leafpackages/leaf_rows_test.go | L26 TestDepguard_should_ListSecretscanAdapterIsolateRow_When_AdapterAdded | Integration | `golangci-lint --enable-only=depguard` |
| K7 | tools/lint/leafpackages/leaf_rows_test.go | L27 TestVerifyGates_should_RunDuplJscpdWholePackageGocognitAndFileLength_When_Story161Done | Integration | `make ready-complexity-gate`, `make ready-duplication-gate-web`, whole-package gocognit/gocyclo, revive file-length (pre-mortem finding 5) |
| K7 | tools/ci/overlap-check_test.sh | L28 overlap_check_should_RerunAtStartOfEachOverlapGatedStory_When_Invoked | Unit | `git diff --name-only main...sdd/remote-command-transport` intersected with the story file list (pre-mortem finding 6) |

### I. Proto, RPC, `ssq`, flags, wiring

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| S8 | proto/session/v1/protobreaking_test.sh | Q01 protobreaking_should_Pass_When_SessionMoveAndPeerProtosAdditive | Unit | `make proto-gen` + `protobreaking` |
| S8 | server/services/sessionmove/rpc_convert_test.go | Q02 TestSessionMoveService_should_HaveOnlyUnaryRPCs_When_DescriptorReflected | Unit | `ssq` builds a command for each |
| S8 | server/services/sessionmove/rpc_convert_test.go | Q03 TestRpcConvert_should_RoundTripMoveStatus_When_AllPhases | Unit | Phase mapping to 7 UI steps |
| S8 | internal/ssqcli/session_move_wait_test.go | Q04 TestMoveHostWait_should_ExitZero_When_Finalized | Unit | UX-31 |
| S8 | internal/ssqcli/session_move_wait_test.go | Q05 TestMoveHostWait_should_ExitOne_When_FailedSourceIntact | Unit | |
| S8, M3 | internal/ssqcli/session_move_wait_test.go | Q06 TestMoveHostWait_should_ExitThree_When_FencedUnconfirmed | Unit | |
| S8 | internal/ssqcli/session_move_wait_test.go | Q07 TestMoveHostWait_should_PrintJSONOnlyOnStdoutAndPhasesOnStderr_When_Waiting | Unit | |
| S8 | internal/ssqcli/session_move_wait_test.go | Q08 TestMoveHostDryRun_should_PrintPreflightReportAndChangeNothing_When_DryRunFlag | Unit | |
| S8 | docs/registry/features/session-move_test.go | Q09 TestRegistry_should_MarkTestedTrueWithTestIds_When_SessionMoveRPCsAdded | Unit | Registry CI gate ("Check new RPCs have tests") |
| K2, K3 | server/services/flagsvc/feature_flag_specs_move_test.go | Q10 TestUpdateFeatureFlag_should_ReturnPermissionDenied_When_SessionMoveOrPeerWriteChannel | Security | `GetFeatureFlag` still false |
| K2 | server/services/flagsvc/feature_flag_specs_move_test.go | Q11 TestFlags_should_DefaultOffAndBeConfigOnly_When_SpecsRead | Unit | |
| K2 | server/dependencies_sessionmove_test.go | Q12 TestWiring_should_Return404_When_PeerWriteChannelOffForApprovedPeer | Integration | |
| K2, M6 | server/dependencies_sessionmove_test.go | Q13 TestWiring_should_Return403_When_PeerWriteChannelOnAndPeerPending | Integration | Ordering test names the documented order |
| S3, M7 | server/federation_snapshot_owner_epoch_test.go | Q14 TestSnapshot_should_CarryOwnerEpochAndOldPeerIgnoreIt_When_V1Peer | Unit | Additive field |
| K3 | server/services/federation/session_federation_terminal_v2_test.go | Q15 TestTerminalGet_should_SignQuery_When_PeerV2Capable | Unit | `session=<id>` covered |
| M7 | server/services/federation/session_federation_terminal_v2_test.go | Q16 TestTerminalGet_should_SendV1_When_OlderPeer | Unit | Downgrade-tolerant, still works |
| M5, S1 | server/services/sessionmove/capability_report_test.go | Q17 TestStatus_should_ReturnSignedCapabilityReport_When_PeerStatusCalled | Unit | flags, CLI version, self-test, clock offset, backends; `404` when `peer_write_channel` off |
| M5, S3 | server/services/sessionmove/capability_report_test.go | Q18 TestPrepare_should_WarnThenBlockClockOffset_When_18sThen27s | Unit | Skew window is 30 s |
| M5 | cmd/commands/peer_status_test.go | Q19 TestPeerStatusCLI_should_PrintSameCapabilityReport_When_Run | Unit | Operator view |
| M6, K4 | server/services/peerrpc/peer_service_test.go | Q20 TestPeerService_should_ExposeExactlyListCheckRevokeRemove_When_DescriptorReflected | Security | No `Approve*`, `Pair*`, `Trust*` |
| S8 | server/services/peerrpc/peer_service_test.go | Q21 TestCheckPeer_should_ReturnReachabilityFromSignedProbe_When_Called | Unit | `reachable`, `latency_ms` or `last_seen` |
| S8, M6 | server/services/peerrpc/peer_service_test.go | Q22 TestRemovePeer_should_RemoveOnlyPendingOrRevoked_When_Called | Unit | `approved` returns `FailedPrecondition` |
| S8 | server/services/sessionmove/rpc_service_test.go | Q23 TestGetMoveStatus_should_RefreshFromPeerRateLimitedTo5s_When_RefreshPeerSet | Unit | UX Check now |
| S8 | server/services/sessionmove/rpc_service_test.go | Q24 TestStartMove_should_CreateNewMoveIDWithOldOptions_When_RetryOfSet | Unit | UX Retry; old row stays as audit |
| S8 | server/services/sessionmove/rpc_convert_test.go | Q25 TestSessionMoveService_should_ListExactlyEightOperatorRPCs_When_DescriptorReflected | Unit | `StartMove, DryRunMove, GetMoveStatus, ListMoves, CancelMove, RollbackMove, ResumeMove, DeleteMovedSourceCopy` |
| S8, K5 | internal/ssqcli/session_move_cleanup_test.go | Q26 TestSsqMoveCleanup_should_CallDeleteMovedSourceCopyAndExit0Or1_When_Run | Unit | `not_finalized` exits 1 |
| K2, S9 | config/config_move_test.go | Q27 TestConfig_should_ReadFlagAndMoveSettingsAsSeparateKeys_When_BothInConfigJSON | Unit | `session_move` bool and `move_settings` object coexist (review C8) |

### J. Workspace provisioning, tunnel, bootstrap

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| M5, S1 | server/services/peerhttp/tunnel_dialer_test.go | W01 TestTunnelDialer_should_StoreLocalOnlyAddressAndOmitFromGossip_When_PeerAddVia | Unit | `PeerAddress{Kind:tunnel}`; SSRF guard bypassed only for this kind |
| S1, M7 | server/services/peerhttp/tunnel_dialer_test.go | W02 TestHostRegistry_should_LoadOldBinaryGolden_When_LocalOnlyAnnotationPresent | Unit | Golden file from old schema |
| S1 | cmd/commands/peer_bridge_test.go | W03 TestPeerBridge_should_CopyStdioToLoopbackPort_When_Connected | Unit | Happy path |
| S1 | cmd/commands/peer_bridge_test.go | W04 TestPeerBridge_should_ExitWithin5s_When_StdinEOF | Unit | No orphan (fake clock, process count) |
| S1, N2 | server/services/peerhttp/tunnel_dialer_test.go | W05 TestTunnel_should_VerifyTLSPinEndToEnd_When_OverFakeStartProcessConn | Integration | TLS inside the tunnel |
| M5 | scripts/test/bootstrap_workspace_peer_test.sh | W06 bootstrap_should_VerifyChecksumInstallStartAndPrintCodeAndFingerprint_When_FreshHome | Integration | Fake `$HOME`, fake release server, `--dry-run` path |
| M5 | scripts/test/bootstrap_workspace_peer_test.sh | W07 bootstrap_should_ChangeNothing_When_RunTwice | Integration | Idempotent |
| M5, N2 | scripts/test/bootstrap_workspace_peer_test.sh | W08 bootstrap_should_NotReadClaudeCredentialsOrGitKeys_When_Run | Security | `strace`-free: fake `$HOME` with canary files, assert atime untouched / no open via wrapper |
| M5 | scripts/test/bootstrap_workspace_peer_test.sh | W09 bootstrap_should_ExitTwoWithMessage_When_ClaudeNotSignedIn | Unit | |
| M5 | scripts/test/bootstrap_workspace_peer_test.sh | W10 bootstrap_should_ExitNonZeroAndInstallNothing_When_ChecksumMismatch | Security | |
| M5 | scripts/test/bootstrap_workspace_peer_test.sh | W11 bootstrap_should_PrintIntegrityOnlyWording_When_NoSignatureOrVerifyAndPrintSignatureVerified_When_Pinned | Unit | Honest wording |
| M5 | Makefile (target `shellcheck`) | W12 make_shellcheck_should_PassOnBootstrapScript_When_Run | Unit | `make ready` |
| M5 | docs/how-to/onboard-a-workspace-as-a-peer.md (doc-test) | W13 TestOnboardDoc_should_ContainTwoCommandsAndTheOneTimeEnableMovesStep_When_Parsed | Unit | Metric 5 documented with the one-time `peer enable-moves` prerequisite, placeholders only |
| M5, K2 | scripts/test/bootstrap_workspace_peer_test.sh | W14 bootstrap_should_MergeBothFlagsIntoWorkspaceConfigAndRestart_When_FreshHome | Integration | Config-file only; flags read after restart (cross-artifact B2) |
| M5 | scripts/test/bootstrap_workspace_peer_test.sh | W15 bootstrap_should_NotRewriteConfigOrRestart_When_FlagsAlreadyTrue | Integration | Idempotent |
| M5 | scripts/test/bootstrap_workspace_peer_test.sh | W16 bootstrap_should_PreserveOtherConfigKeys_When_Merging | Unit | Other keys byte-preserved |
| M5 | scripts/test/bootstrap_workspace_peer_test.sh | W17 bootstrap_should_WarnAndExitTwo_When_ClockNotSynchronised | Unit | Pre-mortem finding 7 |
| M5 | scripts/test/bootstrap_workspace_peer_test.sh | W18 bootstrap_should_ReportCLIVersionAndWarnOnLongWorktreePath_When_Run | Unit | CLI version and path-length class |
| M5, K2 | cmd/commands/peer_enable_moves_test.go | W19 TestEnableMoves_should_SetBothFlagsAtomicallyAndPrintRestart_When_Run | Unit | `--check` exit codes |
| K2, M6 | cmd/commands/peer_enable_moves_test.go | W20 TestEnableMoves_should_BeLocalOnly_When_RoutesAndDescriptorsWalked | Security | No handler can write either flag |
| M5 | cmd/commands/peer_enable_moves_test.go | W21 TestEnableMoves_should_BeIdempotentAndPreserveKeys_When_RunTwice | Unit | Second run writes nothing |
| M5, K2 | server/services/sessionmove/e2e_pairing_test.go | W22 TestOnboarding_should_Return404ThenPair_When_FlagsOffThenEnabledByScriptAndEnableMoves | Integration | 404 on every move path and pairing with flags off; two onboarding commands plus the one-time prerequisite |

### K. Observability and audit

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| N3 | server/services/sessionmove/metrics_test.go | O01 TestMetrics_should_EmitEveryListedInstrumentWithBoundedLabels_When_MoveRuns | Unit | `session_move_total`, `_duration_seconds`, `_step_duration_seconds`, `_bundle_bytes`, `_fallback_total`, `_fence_conflict_total`, `_orphan_total`, `peer_approval_denied_total`, `peer_signature_rejected_total`, `peer_nonce_cache_evictions_total`, `session_move_fence_probe_total`, `session_move_activation_race_total`, `session_move_hold_skip_total` |
| N3, M6 | server/services/sessionmove/metrics_test.go | O02 TestMetrics_should_KeepReasonLabelWithinEnum_When_10000BogusNonces | Unit | Cardinality bound |
| N3 | server/services/sessionmove/log_hygiene_test.go | O03 TestLogs_should_ContainNoSecretSignatureNonceGrantOrTranscript_When_FullMoveRuns | Security | Capturing slog handler, `SECRET-TOKEN-xyz` |
| N3 | server/services/sessionmove/log_hygiene_test.go | O04 TestLogs_should_HaveOneStructuredLinePerTransitionWithMoveIDAndUUID_When_MoveRuns | Unit | `move_id`, `session_uuid`, `peer_host_id`, `phase`, `error_class`; no title |
| N3 | server/services/sessionmove/audit_test.go | O05 TestAudit_should_PersistOutcomeFallbackReasonAndCallerKindOnBothHosts_When_MoveFinishes | Integration | Two hosts |
| N3 | server/services/sessionmove/stuck_notifier_test.go | O06 TestStuckNotifier_should_CreateOnePersistentNotification_When_ActivatingPastDeadline | Unit | Not duplicated on second run |
| N3 | server/services/sessionmove/stuck_notifier_test.go | O07 TestStuckNotifier_should_RaiseFinishMoveActions_When_FencedPastActivationDeadline | Unit | `Finish move` / `Take it back here` |
| N3 | docs/dashboards/ssq-session-move_test.go | O08 TestDashboard_should_LintAndReferenceOnlyExistingMetrics_When_JSONRead | Unit | `observability-grafana-dashboards` lint |
| N1 | server/services/sessionmove/perf_test.go | O09 TestPerPhaseTimeouts_should_ComeFromConfigAndSurfaceProgress_When_Slow | Unit | Fake clock, no numeric SLO |
| N1 | server/services/sessionmove/bench_test.go | O10 BenchmarkMove50MiB_should_CompleteWithinCI_Bound_When_LoopbackLink | Integration | Informational benchmark (run with `&`); asserts bounded memory and monotone progress, no p99 target (none specified) |

### L. Failure injection matrix (`server/services/sessionmove`, two in-process hosts, `internal/movetest`)

Every cell asserts the **dual-run invariant**: at most one live pane for the uuid (`movetest.LivePanes(uuid) <= 1`, except cells explicitly marked forced-takeover), no session lost, and exactly one of {active on source, fenced awaiting activation, active on target}; both recoverers are restarted after every cell. Cells are generated by a table of `(phase boundary, victim in {source, target, link})` from `movespec` transition edges and `movestore` persisted writes.

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| M2, M3 | server/services/sessionmove/failure_matrix_test.go | I01 TestFailureMatrix_should_HoldGuaranteeR_When_SourceKilledAtEveryPhaseBoundary | Failure-injection | Source crash after each write: PREPARING, QUIESCING, TRANSFERRING, IMPORT_REQUESTED, IMPORTED, FENCED, ACTIVATING, FINALIZED (8 cells) |
| M2, M3 | server/services/sessionmove/failure_matrix_test.go | I02 TestFailureMatrix_should_HoldGuaranteeR_When_TargetKilledAtEveryTargetPhase | Failure-injection | PREPARED, RECEIVING, RECEIVED, IMPORTED, ACTIVATING, ACTIVE (6 cells) |
| M2, M3 | server/services/sessionmove/failure_matrix_test.go | I03 TestFailureMatrix_should_HoldGuaranteeR_When_LinkDroppedAtEveryRequestStep | Failure-injection | prepare, chunk, commit, import, activate, abort, status (7 cells) |
| M2, M3 | server/services/sessionmove/failure_matrix_test.go | I04 TestFailureMatrix_should_HoldGuaranteeR_When_CrashAfterEveryPersistedWrite | Failure-injection | Enumerated from the failpoint registry (every `movestore` write: move row, ownership, ledger, hold, tombstone, archived_at) |
| M2, M3 | server/services/sessionmove/failure_matrix_test.go | I05 TestFailureMatrix_should_HoldGuaranteeR_When_BothHostsKilledSimultaneously | Failure-injection | Source and target at each of the three commit-adjacent boundaries |
| M3 | server/services/sessionmove/failure_matrix_test.go | I06 TestFailureMatrix_should_BeResumableOrRollbackableByOneAction_When_EveryNonTerminalCell | Failure-injection | After each cell exactly one of `ResumeMove`, `RollbackMove` or automatic recovery reaches a terminal state |
| M2, M3 | server/services/sessionmove/failure_matrix_test.go | I07 TestFailureMatrix_should_NeverStartArchivedSession_When_RecoverersRestart | Failure-injection | Fake `Starter` zero calls across the matrix for a fenced uuid |
| M2, M3 | server/services/sessionmove/partition_test.go | I08 TestPartition_should_RefuseRollbackWithoutAttestation_When_LinkDropsAfterFence | Failure-injection | |
| M2, M3 | server/services/sessionmove/partition_test.go | I09 TestPartition_should_SucceedForcedTakeoverAtFenceEpochPlus1_When_ProbeFailsThenHealSelfFencesViaVerifiedProbeOnly | Failure-injection | Dual-run allowed here only; heal converges to one pane |
| M2 | server/services/sessionmove/partition_test.go | I10 TestPartition_should_ConvergeToOnePane_When_EqualEpochForcedTakeoversRace | Failure-injection | Lexicographic tie-break |
| M2, M3 | server/services/sessionmove/partition_test.go | I11 TestPartition_should_NotDuplicate_When_ActivateSentTwiceDuringHeal | Failure-injection | Ledger idempotence |
| M3, M2 | server/services/sessionmove/pingpong_test.go | I12 TestPingPong_should_ConvergeAndEnforceCooldown_When_RepeatedMovesWithFaultsOnEach | Failure-injection | 120 s cooldown (fake clock), fault at random phase per iteration with fixed seed |
| M2, M3 | server/services/sessionmove/blocker_regression_test.go | I13 TestBlockerRegression_should_FailUnderEachMutation_When_GuardsRemoved | Mutation | Mutation harness for the named blocker tests (B1: F61; B2: F70; B3: P10, P19; B4: F29, F37, F39; architecture blocker: D07; Phase 4: P-1 G19 via G23; P-2 F97 via F99; N1 F103 via F105; N2 F110; N3 F112) |
| M2, M3 | server/services/sessionmove/failure_matrix_test.go | I14 TestFailureMatrix_should_HoldInvariantsI1ToI6_When_SoakSeeded500Iterations | Failure-injection | CI soak with seeded random fault schedule; seed printed on failure (nightly target `make test-move-soak`, not part of `make ci`) |
| M2, M3 | server/services/sessionmove/failure_matrix_test.go | I15 TestFailureMatrix_should_HoldGuaranteeR_When_PaneSurvivesFenceOnTymuxAndNative | Failure-injection | Cells for non-tmux backends (P-2) |

### M. Security negative suite (T-1..T-16)

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| M6 | server/services/sessionmove/security_negative_test.go | Z01 TestEnrolledUnapprovedKey_should_Get403OnEachOfEightMoveEndpoints_When_Called | Security | prepare, chunk, commit, import, activate, abort, status, pair; nothing written |
| M6, K3 | server/services/sessionmove/security_negative_test.go | Z02 TestReplay_should_BeRejectedReplayedNonce_When_ValidRequestResent | Security | |
| M6, K3 | server/services/sessionmove/security_negative_test.go | Z03 TestBodyTamper_should_BeRejectedBodyMismatch_When_OneBitFlipped | Security | |
| M6, K3 | server/services/sessionmove/security_negative_test.go | Z04 TestQueryTamper_should_BeRejected_When_ChunkOffsetChanged | Security | |
| M6, K3 | server/services/sessionmove/security_negative_test.go | Z05 TestAudience_should_BeRejected_When_SignedForAnotherHost | Security | |
| M6, K3 | server/services/sessionmove/security_negative_test.go | Z06 TestDowngrade_should_Return426_When_V1SignatureOnMovePath | Security | |
| M6 | server/services/sessionmove/security_negative_test.go | Z07 TestBundleTitleNewline_should_BeRejected_When_ImportDecodes | Security | `"a\nb"` |
| M6 | server/services/sessionmove/security_negative_test.go | Z08 TestApprovedButOneWayPeer_should_Get403Direction_When_SendingMoveToUs | Security | |
| M6 | server/services/sessionmove/security_negative_test.go | Z09 TestRevokedPeer_should_Get403_When_AnyMoveEndpoint | Security | |
| M6 | server/services/sessionmove/security_negative_test.go | Z10 TestIdentityChangedPeer_should_BeBlocked_When_TLSPinDiffers | Security | |
| M6, K4 | server/services/sessionmove/security_negative_test.go | Z11 TestTokenHoldingAgent_should_NotBeAbleToApproveOrPair_When_AllHTTPSurfacesProbed | Security | Probe every HTTP route and RPC with the bearer token: none approves, pairs, enables a flag, or targets a never-approved peer (stated limits of ADR-001 item 5) |
| K4 | server/services/sessionmove/security_negative_test.go | Z12 TestTokenHoldingAgent_should_BeAbleOnlyToMoveToApprovedPeerAndIsAuditedAndRateLimited_When_StartMoveCalled | Security | Documents the stated residual so it cannot silently widen; `caller_kind=bearer` |
| M6 | server/services/sessionmove/security_negative_test.go | Z13 TestNoAgentMoveTool_should_Exist_When_MCPToolsEnumerated | Security | A-6: no MCP tool named `*move*` |
| M6 | server/services/sessionmove/security_negative_test.go | Z14 TestPeerCannotReadTranscript_should_Get403_When_UnapprovedOrWrongDirection | Security | No transcript-bearing GET reachable |
| M6, K2 | server/services/sessionmove/security_negative_test.go | Z15 TestUnsignedSnapshotHint_should_NeverStopSession_When_OwnerEpoch999FromPendingPeer | Security | Cross-check with F70 |
| M6 | server/services/sessionmove/security_negative_test.go | Z16 TestProjectionHasNoCommandField_should_FailBuild_When_FieldAdded | Security | Reflection (same assertion as B09 invoked from the suite) |
| M6 | server/services/sessionmove/security_negative_test.go | Z17 TestSSRF_should_RefuseLoopbackAndLinkLocalPeerAddress_When_PeerAddForbiddenTarget | Security | Non-tunnel kinds |
| M6 | server/services/sessionmove/security_negative_test.go | Z18 TestMITMRelay_should_FailAtTLSPin_When_ServerCertDiffers | Security | Move traffic only |
| M6 | server/services/sessionmove/security_negative_test.go | Z19 TestRejectedRequests_should_WriteNothingAndCommitNoNonce_When_AnyNegativeCase | Security | Row-count and nonce-count snapshot around each of Z02-Z10 |
| M6 | server/services/sessionmove/security_negative_test.go | Z20 TestSecurityNegatives_MUTATION_should_FailTest_When_EachGuardRemoved | Mutation | Table: remove trust gate, body hash, version policy, audience check, one at a time |

### N. Integration (two in-process hosts over `httptest` TLS, ent in-memory)

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| M1, S3 | server/services/sessionmove/integration_test.go | V01 TestMove_should_ReachFinalizedWithSameConversationBranchTipAndTombstone_When_HappyPath | Integration | Same UUID, tip equal, marker `ssq-marker-41` in placed transcript, source archived with `moved_to` |
| M1, S5 | server/services/sessionmove/integration_test.go | V02 TestMove_should_CarryUncommittedWork_When_ThreeDirtyFiles | Integration | Committed-dirty present on target |
| M2 | server/services/sessionmove/integration_test.go | V03 TestMove_should_ShowAtMostOneLivePaneAtEveryStep_When_PolledEveryTransition | Integration | Ordered event log from fake automations |
| S7 | server/services/sessionmove/integration_test.go | V04 TestMove_should_ReRegisterApprovalsMCPHooksListeners_When_TargetActivates | Integration | Target-side approval from first turn works via fake hook receiver |
| M3 | server/services/sessionmove/integration_test.go | V05 TestCancel_should_ResumeSourceWithResumeFlag_When_CancelledAtTransferring | Integration | |
| M4 | server/services/sessionmove/integration_test.go | V06 TestMove_should_StartFromSummaryAndSayVisibly_When_ResumeMisses | Integration | Fallback banner flag persisted |
| M3, S3 | server/services/sessionmove/pingpong_test.go | V07 TestPingPong_should_ReviveTombstoneAtEpochPlus1WithOrigBackupsAndRejectFirstBundleReplay_When_ThreeCommitsAndFiveLinesOnPeer | Integration | Story 15.3 |
| M3 | server/services/sessionmove/three_host_test.go | V08 TestThreeHost_should_ActivateWithEpochAboveRecordedAndHaveOneLivePane_When_XYZX | Integration | |
| N1 | server/services/sessionmove/integration_test.go | V09 TestMove_should_CompleteAnd256MiBBundleStayBounded_When_LargeTranscript | Integration | Chunks 4 MiB; cap behaviour |
| K1 | server/services/sessionmove/integration_test.go | V10 TestFixtures_should_UsePlaceholdersOnly_When_IntegrationFixturesScanned | Integration | Companion to L25 |
| M1, N2 | server/services/sessionmove/integration_test.go | V11 TestTransit_should_BeConfidentialAndPinned_When_CapturedOnWire | Integration | Transcript marker absent in plaintext on the captured wire bytes |
| S9 | server/services/sessionmove/integration_test.go | V12 TestFlagOffRestart_should_LeaveInFlightMoveSafeAndTombstonesReadable_When_SessionMoveTurnedOff | Integration | Rollback procedure steps 1-4 |
| S9 | server/services/sessionmove/integration_test.go | V13 TestReEnable_should_AbortPreCommitRows_When_FlagTurnedBackOn | Integration | |
| M6, S5 | server/services/sessionmove/integration_test.go | V14 TestMove_should_RefuseAndPublishNothing_When_UntrackedSecretInCommitSet | Integration | No commit, no ref, session resumed |

### O. Playwright E2E (`tests/e2e`, `// @feature session:move`, `E2E_WORKERS=2`, ARIA/`data-testid` locators only, no `waitForTimeout`)

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| M1, S8 | tests/e2e/session-move.spec.ts | E01 moves a session to an approved peer and shows Running on peer | E2E | Happy path: dialog, green preflight, Start, progress to `Running on <peer>`, source card "Moved to <peer>" |
| M3, S8 | tests/e2e/session-move-cancel.spec.ts | E02 cancel at step 3 resumes the session here | E2E | "Resumed here" visible, card active |
| M3, S8 | tests/e2e/session-move-cancel.spec.ts | E03 cancel is disabled at step 6 and no safe-to-close text before step 7 | E2E | Exact copy, `aria-disabled` |
| M3, S8 | tests/e2e/session-move-unconfirmed.spec.ts | E04 unconfirmed move shows three buttons and take-it-back dialog | E2E | Failure-injection hook holds `FENCED` |
| M6, S1 | tests/e2e/session-move-peers.spec.ts | E05 pending peer has Review, no Approve button, dialog has no fingerprint copy button | E2E | |
| M5, S1 | tests/e2e/session-move-peers.spec.ts | E06 approved peer after CLI hook becomes selectable in the picker | E2E | Test CLI hook approves, page reflects |
| K2 | tests/e2e/session-move-peers.spec.ts | E07 flag off renders no move entry but renders badges and banners | E2E | UX-29 |
| M4, S8 | tests/e2e/session-move.spec.ts | E08 fallback banner appears when conversation was not carried | E2E | Fake CLI misses resume |
| M7 | tests/e2e/session-move.spec.ts | E09 mirrored peer card hides Archive Restart Delete Pause | E2E | |
| S8 | tests/e2e/session-move.spec.ts | E10 reload mid-move shows the same step and chip persists across navigation | E2E | UX-15, UX-17 |
| S8 | tests/e2e/session-move-a11y.spec.ts | E11 axe scan of Peers page, Move dialog and banners has zero serious or critical violations | E2E | UX-34/35 |
| S8 | tests/e2e/session-move-a11y.spec.ts | E12 keyboard-only operation completes a move | E2E | UX-34 |
| M6, S8 | tests/e2e/session-move.spec.ts | E13 secret in commit set blocks Start until the explicit confirm is checked | E2E | UX-36 |
| M5, S8 | tests/e2e/session-move-peers.spec.ts | E14 add-a-workspace lists the one-time enable-moves step and flag-off message names it | E2E | UX-39 |

### P. Regression gate (read-only federation, existing pause/restart/archive, v1 interop)

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| M7 | tools/ci/regression-guard-session-move.sh | Y01 regression_guard_should_ListNoEditedExistingTest_When_DiffAgainstMain | Unit | `git diff` guard lists touched existing test files; any edit needs justification |
| M7 | server/services/federation/v1_interop_test.go | Y02 TestV1Interop_should_GossipAndFetchSnapshotsBothWays_When_PreviousReleasePeer | Integration | Previous-release binary build as v1-only peer (CI artifact) |
| M7 | server/services/federation/v1_interop_test.go | Y03 TestV1Interop_should_AcceptExtraOwnerEpochAndTLSPin_When_V1PeerReceivesSnapshot | Integration | |
| M7, M6 | server/services/federation/v1_interop_test.go | Y04 TestV1Interop_should_Return426Or404_When_V1SignedRequestToMovePath | Integration | 404 when flag off |
| M7, K2 | server/services/federation/read_only_test.go | Y05 TestFederation_should_RegisterNoWriteHandlerForNonMoveTraffic_When_RouterWalked | Unit | Create, restart, send-input still absent |
| M7 | server/services/session_service_pause_test.go | Y06 TestPauseRestartArchive_should_PassUnmodified_When_SuiteRun | Integration | Existing suites |
| M7, K2 | tools/lint/noarchivedrevival/analyzer_test.go | Y07 TestAnalyzer_should_ReportNothingOnMain_When_RunWholeTree | Integration | `make lint-custom` |
| M7 | web-app/src/components/sessions/SessionActionsOverflow.test.tsx | Y08 SessionActionsOverflow_should_BehaveAsBefore_When_LocalNonMovedSession | Unit | Jest; existing items unchanged |
| M7 | server/services/federation/v1_interop_test.go | Y09 TestV1Interop_should_PassAtStoryGateOfStories22And104_When_RunAfterEach | Integration | Done criterion of Stories 2.2 and 10.4, not only Story 15.6 (pre-mortem finding 9) |

### Q. Owner device runs (cannot run in CI)

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| M1, M4, M5 | project_plans/session-move-federation/implementation/real-run-runbook.md | L01R Runbook_should_ShowSameConversationUUIDAndPriorContextQuoted_When_OneRealMoveToRealWorkspace | Manual-gated | Owner run: pair, dry-run, one real move; `claude --resume -p` on target quotes `ssq-marker-41` |
| M2, M3 | project_plans/session-move-federation/implementation/real-run-runbook.md | L02R Runbook_should_ReportZeroTwoLivePaneEvents_When_20PingPongMoves | Manual-gated | Soak window; per-move outcome, `TranscriptMode`, phase durations |
| S1 | spikes/sp4-tunnel.md | L03R Spike_should_RecordPeerBridgeVsDirectTcpip_When_RealWorkspace | Manual-gated | SP-4 |
| M5 | docs/how-to/onboard-a-workspace-as-a-peer.md | L04R Owner_should_CompleteOnboardingInTwoCommands_When_FollowingTheHowTo | Manual-gated | Metric 5 measured on a real workspace |

## UX Acceptance Tests

Jest/RTL tests live beside the components; Playwright tests are the E2E rows above plus the specs listed here. "Manual" means a human-verifiable checklist item recorded in `real-run-runbook.md` because it depends on real clipboard or screen-reader behaviour.

| UX Criterion | Test File | Test Name | Tool | Steps |
|---|---|---|---|---|
| UX-1 Overflow menu has "Move to another host..." and reaches the dialog in <=2 clicks; board column still reads "Move to" | web-app/src/components/sessions/MoveToHostDialog.test.tsx; tests/e2e/session-move.spec.ts | UX1 overflow menu opens move dialog in two clicks | Jest + Playwright | Open overflow, click menuitem, assert dialog |
| UX-2 Mirrored session: no Archive/Restart/Delete/Pause/Move, shows `mirrored-owner-note` | web-app/src/components/sessions/MovedBadge.test.tsx | UX2 mirrored session hides mutating actions and shows owner note | Jest | Render with `hostId`, assert absence and note text |
| UX-3 Banned words | web-app/src/components/sessions/moveCopy.test.ts | UX3 move components render no banned design words | Jest | Grep string literals for `fence|lease|epoch|tombstone|ownership|CAS|grant|attestation|quiesce`; mutation: add `fence` to a literal, test fails |
| UX-4 Dialog `aria-modal`, focus Cancel, Escape returns focus to trigger | web-app/src/components/sessions/MoveToHostDialog.test.tsx | UX4 dialog is modal with Cancel focus and Escape restores focus | Jest | |
| UX-5 Host picker: approved enabled, pending disabled with link | web-app/src/components/sessions/MoveToHostDialog.test.tsx | UX5 picker disables pending peer with approval hint and link | Jest | |
| UX-6 Failing blocker disables Start; Re-run enables | web-app/src/components/sessions/MoveToHostDialog.test.tsx | UX6 start disabled until blocker clears after rerun | Jest | |
| UX-7 Busy session names approval, Interrupt and move | web-app/src/components/sessions/MoveToHostDialog.test.tsx | UX7 busy item names pending approval and offers interrupt | Jest | |
| UX-8 Dialog copy truthful; no "Nothing changes here" | web-app/src/components/sessions/MoveToHostDialog.test.tsx | UX8 dialog states what moves, what stays, and cancel limit | Jest | Positive and negative text assertions |
| UX-9 No approved peer: "No approved hosts" and Start disabled | web-app/src/components/sessions/MoveToHostDialog.test.tsx | UX9 no approved hosts shows link and disables start | Jest | |
| UX-10 Failed preflight call shows alert with Re-run | web-app/src/components/sessions/MoveToHostDialog.test.tsx | UX10 preflight failure shows alert with rerun and stays closable | Jest | |
| UX-11 Seven steps `move-step-1..7`, progressbar step 4 "18 of 42 MB" | web-app/src/components/sessions/MoveProgressPanel.test.tsx | UX11 progress panel lists seven steps with byte progress | Jest | |
| UX-12 One polite announcement per phase, none per tick; failure assertive | web-app/src/components/sessions/MoveProgressPanel.test.tsx | UX12 announcements fire once per phase and failures are assertive | Jest | Fake timers; 50 ticks, 1 announcement |
| UX-13 Cancel through step 5 ends "Resumed here" | tests/e2e/session-move-cancel.spec.ts | UX13 cancel at step 3 resumes session | Playwright | = E02 |
| UX-14 Step 6 Cancel disabled, no safe-to-close text until step 7 | tests/e2e/session-move-cancel.spec.ts | UX14 point of no return copy and gating | Playwright | = E03 |
| UX-15 `move-chip` links back, not auto-dismissed on failure | tests/e2e/session-move.spec.ts | UX15 chip persists and links to panel | Playwright | = E10 (chip part) |
| UX-16 Archive/Restart/Delete/Pause disabled "Move in progress" | web-app/src/components/sessions/SessionActionsOverflow.test.tsx | UX16 mutating actions disabled during move | Jest | |
| UX-17 Reload or other host shows same step | tests/e2e/session-move.spec.ts | UX17 reload shows same step | Playwright | = E10 (reload part) |
| UX-18 Peers page states and no Approve button | web-app/src/app/settings/peers/page.test.tsx; tests/e2e/session-move-peers.spec.ts | UX18 peers page shows five states and no approve button | Jest + Playwright | = E05 |
| UX-19 Review dialog: no fingerprint Copy, command without `--fingerprint`, Escape keeps Pending | web-app/src/components/settings/PendingPeerDialog.test.tsx | UX19 review dialog supplies no confirming value | Jest + Playwright | Mutation: add a Copy button, test fails |
| UX-20 Copy command: "Command copied"; clipboard denied selects text | web-app/src/components/settings/PendingPeerDialog.test.tsx | UX20 copy command announces or falls back to selection | Jest | Mock clipboard resolve/reject |
| UX-21 Identity-changed peer: both fingerprints, not selectable, Revoke and Cancel only | web-app/src/components/settings/PendingPeerDialog.test.tsx | UX21 identity changed variant shows both fingerprints | Jest | |
| UX-22 Revoke confirm, row Revoked, picker drops it | web-app/src/app/settings/peers/page.test.tsx | UX22 revoke requires confirm and updates picker | Jest | |
| UX-23 Add-a-workspace shows two commands and "This page cannot approve a peer" | web-app/src/app/settings/peers/page.test.tsx | UX23 add workspace instructions | Jest | |
| UX-24 route-meta row for `/settings/peers` | web-app/src/app/route-meta.test.ts | UX24 route meta includes settings peers with matching title | Jest | Existing drift test fails if missing |
| UX-25 Moved badge, Open on peer, no Unarchive/Restart, Move back here | web-app/src/components/sessions/MovedBadge.test.tsx | UX25 moved source treatment on card row detail | Jest | Card, row, detail; stale peer disables Open with reason |
| UX-26 Fallback banner region, Show summary/Move back/Dismiss, persists, announced once | web-app/src/components/sessions/MoveBanners.test.tsx | UX26 conversation note banner | Jest + Playwright | = E08 |
| UX-27 Unconfirmed banner and take-it-back dialog, Cancel leaves banner | web-app/src/components/sessions/TakeItBackDialog.test.tsx; tests/e2e/session-move-unconfirmed.spec.ts | UX27 unconfirmed banner and risk dialog | Jest + Playwright | = E04; plus probe-answers variant and failure alert |
| UX-28 Move details on source and target | web-app/src/components/sessions/MoveBanners.test.tsx | UX28 move details lists peer outcome and conversation status | Jest | Includes Delete-the-copy confirm naming what is removed |
| UX-29 Flag off hides entries, keeps badges, details, in-flight banner | web-app/src/components/sessions/MoveFlagOffState.test.tsx; tests/e2e/session-move-peers.spec.ts | UX29 flag off behaviour | Jest + Playwright | = E07 |
| UX-30 One persistent stuck-move notification, no duplicates | server/services/sessionmove/stuck_notifier_test.go; tests/e2e/session-move-unconfirmed.spec.ts | UX30 stuck move notification | Go + Playwright | = O06; reload persistence in Playwright |
| UX-31 `ssq ... --wait` stdout JSON, stderr phases, exit codes | internal/ssqcli/session_move_wait_test.go | UX31 cli wait output and exit codes | Go | = Q04-Q07 |
| UX-32 `peer approve` non-TTY and mismatch behaviour | cmd/commands/peer_test.go | UX32 approve requires terminal and exact fingerprint | Go | = P18 and P19 |
| UX-33 Every error state has a visible action; no spinner without Cancel or Retry | web-app/src/components/sessions/MoveProgressPanel.test.tsx | UX33 every error state offers an exit | Jest | Table over E1-E18 error states from `design/ux.md` section 2; each asserts a button or link besides close |
| UX-34 Keyboard-only and axe zero serious/critical on Peers page, dialog, banners | tests/e2e/session-move-a11y.spec.ts | UX34 keyboard operability and axe scan | Playwright | = E11 and E12; plus manual screen-reader pass of the announcement order (runbook checklist) |
| UX-35 Contrast 4.5:1 text, 3:1 focus ring, no colour-only state | tests/e2e/session-move-a11y.spec.ts | UX35 contrast and non-colour states | Playwright | axe `color-contrast` rule; icon plus text asserted in UX18/UX25 |
| UX-36 Secret blocker shows path only; Start stays disabled until the confirm is checked; choice sent as `allow_secrets_in_commit` | web-app/src/components/sessions/MoveToHostDialog.test.tsx; tests/e2e/session-move.spec.ts | UX36 secret blocker needs explicit confirm | Jest + Playwright | = E13, F95; asserts no matched content in the DOM |
| UX-37 Peers page Test reports reachability politely; Remove only on Pending and Revoked rows, after confirm | web-app/src/app/settings/peers/page.test.tsx | UX37 test and remove peer actions | Jest | = Q21, Q22 |
| UX-38 Retry starts a new move; Check now refreshes and reports politely; `needs_attention` variant copy | web-app/src/components/sessions/MoveBanners.test.tsx | UX38 retry, check now and needs-attention copy | Jest | = Q23, Q24, F116 |
| UX-39 Add a workspace lists the one-time `enable-moves` step first; flag-off text names it; no control enables moves | web-app/src/app/settings/peers/page.test.tsx; tests/e2e/session-move-peers.spec.ts | UX39 enable-moves step and flag-off message | Jest + Playwright | = E14, W22 |

## Migration Test

| Requirement | Test File | Test Name | Type | Scenario |
|-------------|-----------|-----------|------|----------|
| S3, S9 | session/movestore/migration_test.go | MG1 migration_should_be_reversible | Integration | Plan has additive tables created by `client.Schema.Create` (no migration file). Up: open an ent in-memory DB seeded with the previous schema (no `session_move`, `session_ownership`, `session_move_step`), run `Schema.Create`, assert the three tables and no altered column on `Session`; Down: drop only the three tables (the documented rollback leaves them inert), reopen with the previous binary's schema, assert existing session rows unchanged and `UnarchiveSession`/retention treat the absent ownership row as "not moved" (D19). Counts as 1 Integration test. |

## Coverage matrix: every requirement to tests

| REQ | Statement (short) | Tests |
|---|---|---|
| M1 | Move works end to end, same conversation, branch, uncommitted work | V01, V02, V11, G12, R01, R21, E01, L01R, UX1, F24 |
| M2 | Never two live copies in any failure/retry interleaving | V03, I01-I15, F96-F105, F110-F115, D20-D23, F28-F40, F61-F64, F67-F71, F118-F119, D01-D08, E04, L02R |
| M3 | Crash-safe, resumable or rollbackable by one action | F103-F109, F112-F113, F118, I01-I07, I06, F41, F52, F53, F65-F68, F74, F75, V05, V07, V08, D07, D08, E02, MG1 |
| M4 | Visible graceful fallback when transcript cannot carry | R16, R18-R20, R22, V06, E08, UX26, X24 |
| M5 | Workspace onboarding scripted, one command each side | P28, W01-W22, Q17-Q19, P17, E06, L04R, L01R |
| M6 | Security: unapproved peer cannot send/start/read; replay/tamper rejected | H02-H04, H13, H22, H25, H35, P01-P02, P10, P19, X07-X23, F01, F44, F55-F56, F70, F81, Z01-Z20, L14-L15, Q10, Q13, G19-G23, F94-F95, F110, F115, W20, Q20, P36 |
| M7 | No regression of read-only federation, pause/restart/archive, noarchivedrevival | Y01-Y09, H18, H26, L09, L16, L18, L22, R17, Q14-Q16, D19, F73 |
| S1 | Peer provisioning and enrolment, approval step, trust ADR | P01-P36, H31-H33, W01-W13, E05-E06, UX18-UX23, UX37, UX39 |
| S2 | Move bundle: pure export/import, integrity, caps, secret handling | B09-B15, X01-X25, F43 |
| S3 | Move protocol: signed channel, state machine, persisted both sides | F116-F117, B01-B08, D01-D14, F01-F21, F41-F42, F48, F51, I01-I14, V01 |
| S4 | Ownership fence: tombstone, dual-activation refusal, rollback | D20-D24, F112, F118-F119, D01-D08, D15-D18, F37-F40, F51-F59, F61-F71, F76 |
| S5 | Branch transport: commit, push, fetch, behaviour when push impossible | G01-G24, V14, F94, V02, F12 |
| S6 | Transcript carry, `--resume` verify, summary fallback | R01-R24, F46, F60, F90, V06 |
| S7 | Target re-registration: approvals, MCP URL, hooks, backend, PR, backlog | F43-F45, F60, F86-F89, F92, V04, L17 |
| S8 | Operator surfaces: RPC, UI dialog/progress, CLI | F79-F85, Q01-Q09, Q04-Q08, E01-E14, Q23-Q26, UX1-UX39 |
| S9 | Observability, flag, rollback, failure-injection tests | O01-O10, Q27, Q10-Q13, V12, V13, I01-I14, MG1 |
| K1 | Public repo, placeholders only | L25, V10, W13 |
| K2 | Explicit intent; read-only otherwise; `noarchivedrevival` | W14, W19, W22, L01-L09, F26-F27, F93, Y05, Y07, Q10-Q12, B09, F79, E07 |
| K3 | Signed channel covers body and query; replay beyond skew | H01-H35, L14-L15, Z02-Z06, Q15 |
| K4 | Reuse caller fence with stated limits | L20-L21, F79-F81, P32, Z11-Z12, Z13 |
| K5 | No irreversible step before commit point; source intact | F12, F13, F24-F27, F36, F76-F78, D17-D18, G06-G11, I06 |
| K6 | Claude first; others fall back or refused | B14, F90-F91, R20 |
| K7 | Leaf-package rules | L26-L28, D24, F100, L10-L13, L17, L23-L24, P31, D16, B22, F19 |
| N1 | Performance bounded, size cap, resumable transfer | X02, X04, X13, X24, F14-F21, F12, G03, O09, O10, V09 |
| N2 | Confidential in transit, 0600 at rest | X01, X06, R01, R07, P05, P12, F19, V11, W05, W08 |
| N3 | Metrics, scrubbed logs, audit, stuck alert | O01-O08, UX30 |

Requirements covered: **26 of 26** (7 success metrics, 9 scope items, 7 constraints, 3 non-functional). The ranges in the matrix are inclusive over the IDs defined in the tables above; the "Counts" section below is recomputed from the tables by `awk`, not typed by hand.

## Named blocker tests (must exist by exact name and fail under mutation, Story 15.1d)

| Review finding | Test | Mutation that must break it |
|---|---|---|
| B1 | F61 `TestActivateAbortRace_should_NeverSignAttestationWhileStarting` | Replace the single CAS with check-then-act |
| B2 | F70 `TestSelfFence_should_NotAct_When_SnapshotUnsignedOrPeerUnapproved` | Let `SelfFence` run from the unsigned hint |
| B3 | P10 `TestPairing_should_FailPairing_When_RelayTampersPinOrKey`; P19 `TestApprove_should_RejectMismatchedFingerprint_When_KeyGroundToCollidingPrefix` | Drop pin from MAC; compare only a prefix |
| B4 | F29 `TestMoveHold_should_BlockHealthCheckerRevive_When_QuiescedPaneDead`; F39 `TestFence_should_NotSendGrant_When_PaneStillAlive`; F37 `TestPreFenceRecheck_should_Abort_When_TranscriptGrewAfterSnapshot` | Remove the hold check; skip kill-confirm; skip the recheck |
| Architecture blocker | D07 `TestCommitFence_should_NotAllowRevive_When_CrashedAfterTxBeforeInstanceArchive` | Reorder tx before live CAS or skip boot-time archive application |
| Pre-mortem P-1 (resolved, plan Story 6.4) | G19 `TestPreflight_should_Block_When_UntrackedFileHoldsSecret` | G23: remove the scan call from preflight |
| Pre-mortem P-2 (resolved, plan Story 8.16) | F97 `TestFence_should_NotSendGrant_When_PaneStillAliveOnEachBackend` | F99: replace `PaneAlive` with constant false |
| Re-review N1 (resolved, plan Task 8.12d) | F103 `TestBoot_should_ReenterMoveHoldAndStartNothing_When_KilledDuringQuiescing` | F105: skip hold re-entry at boot |
| Re-review N2 (resolved, plan Story 8.10 case g) | F110 `TestSelfFence_should_NotAct_When_SignerHasNoMoveRelationshipToUUID` | Drop the relationship check |
| Re-review N3 (resolved, plan Story 8.15) | F112 `TestActivate_should_ReDriveToActive_When_RowActivatingNoPaneAndFreshGrantSameMoveID` | Remove the re-drive branch |

The mutation harness (I13, H28-H30, B21, L08, L19, P14, X23, Z20) is a Go test driver that applies a patch from `testdata/mutations/*.patch` to a temp copy of the package, runs the named test and requires a failure; it never edits the working tree.

## Test Stack
- **Unit**: Go `testing` with `testify` (`require`/`assert`), table-driven subtests, `t.Parallel()` on every test that does not mutate process-global state, fake clocks (no real sleeps), fakes for `SessionPort`, `GitPort`, `TranscriptPort`, `PeerClient`, `Starter`, `FlagReader`. Jest + React Testing Library for `web-app` (Bun: `cd web-app && bunx jest --no-coverage`), `jest-axe` where present, mock `@/lib/nav` with `jest.requireActual("@/lib/nav/impl.memory")`. Naming `TestX_should_Y_When_Z` (Go), plain sentence titles (Jest).
- **Integration**: two in-process hosts (`server/services/sessionmove/internal/movetest`) over `httptest` TLS with the pin enforced, `ent` in-memory SQLite via `NewTestEntRepository`, local bare git remotes with the git CLI used only as an oracle, fake Claude CLI binary for `--resume` behaviour, fake tmux/pane liveness, failpoint registry in `session/movestore/failpoint.go` (per-instance, not process-global), fake link with drop/delay hooks. Shell tests for the bootstrap script with a fake `$HOME`.
- **Failure-injection**: kill-at-transition matrix generated from the `movespec` transition table and the persisted-write list; each cell asserts the dual-run invariant and guarantee R; seeded soak target for CI nightly.
- **Fuzz**: Go native fuzzing (`go test -fuzz`) for v2 canonicalisation (H10, H11), bundle extractor (X20), framed container parser (X21), manifest decode (X22), projection decode (B15), grant decode (B23); seed corpora committed (`testdata/fuzz/`), each fuzz target runs its seed corpus in `make test` and 60 s per target in the nightly job.
- **Security**: table-driven negative suite (Z01-Z20) plus per-leaf negatives; independent `code:review` security pass and owner sign-off before the flag is enabled outside tests.
- **E2E / UX**: Playwright per `e2e-test-conventions` (`// @feature session:move` header, `data-testid` or ARIA locators only, no `waitForTimeout`, page objects in `tests/e2e/pages/`), isolated servers per slot via `global-setup.ts`, `baseUrl()`/`slotTmp()` helpers, `E2E_WORKERS=2`; axe for accessibility; manual checklist for real screen-reader order and real-clipboard behaviour in the runbook.
- **Real-CLI transcript carry**: R21 and R22 gated by `SSQ_REAL_CLAUDE=1` (skipped, with a printed reason, when unset; never runs in default `make test`); re-run on each CLI upgrade and by the lazy self-test at runtime.
- **Mutation checks**: scripted patch-apply harness; one mutation per new branch listed above (guard removed, test must fail, restore).

## Coverage Targets and How to Measure

| Stack | Coverage command | Target |
|---|---|---|
| Go (new leaves: `movespec`, `movebundle`, `movestore`, `peertrust`, `movegit`, `movetranscript`, `peerhttp`, `authfence`, `sessionmove`, `peerrpc`, `hostclaim` additions) | `go test ./session/domain/movespec/... ./session/movebundle/... ./session/movestore/... ./session/peertrust/... ./session/movegit/... ./session/movetranscript/... ./server/services/sessionmove/... ./server/services/peerhttp/... ./server/services/authfence/... ./server/services/peerrpc/... ./session/hostclaim/... -coverprofile=coverage.out && go tool cover -func=coverage.out` | >=85% line overall; 100% of transition-table edges, of `movebundle` validators and of `hostclaim` v2 verifier branches; >=80% elsewhere |
| TypeScript/Jest | `cd web-app && bunx jest --coverage --coverageThreshold='{"global":{"lines":80}}' --testPathPatterns="sessions/Move|settings/Peers|settings/peers|moveCopy"` | >=80% line on the new components |
| Fuzz | `go test -run=Fuzz ./session/hostclaim ./session/movebundle ./session/domain/movespec` (seed corpus) and `-fuzz=<Target> -fuzztime=60s` nightly | seed corpus passes in CI; no new crasher in nightly; corpus committed |
| Failure-injection | `go test ./server/services/sessionmove -run 'FailureMatrix|Partition|PingPong' -count=1` | every edge of the transition table and every persisted write covered (matrix generator asserts its cell count equals `len(edges)+len(writes)`, so a new edge without a cell fails) |
| Mutation | `make mutation-check` (new target running the patch harness) | every listed mutation turns its test red |
| Lint/guard | `make lint-custom`, `go test ./tools/ci/guardpaths ./tools/lint/noarchivedrevival`, `go run ./tools/bzl/scoping budget --base origin/main`, `make gazelle` (no diff) | clean |
| E2E | `cd tests/e2e && E2E_WORKERS=2 bun run test session-move` | all pass, zero axe serious/critical |

- All public service methods: happy path + error paths covered (each handler has at least one Unit happy and one Unit or Security error row above).
- All external integrations (peer HTTP, git remote, Claude CLI, tmux, ent): unit with fakes plus at least one integration (V01, G01-G05, R21, D01).
- UX acceptance criteria: UX-1..UX-39 each have a row in the UX table; two (screen-reader order, clipboard behaviour) have an additional manual checklist step.
- Deterministic and fast: no `time.Sleep` in new tests (a lint grep gate `make test-no-sleep` over the new packages); the matrix runs on fake clocks and in-process links.

## Counts

Derived from the tables above by:
`awk -F'|' '/^\| (M|S|K|N)[0-9]/ {gsub(/ /,"",$5); c[$5]++} END {for (t in c) print t, c[t]}' implementation/validation.md` (rows whose first cell starts with a requirement ID; the Migration Test table is included, UX rows are counted separately).

| Type | Count |
|---|---|
| Unit | 265 |
| Integration (includes the migration test MG1) | 73 |
| E2E (Playwright) | 14 |
| Fuzz | 7 |
| Failure-injection | 36 |
| Security (negative / abuse cases) | 60 |
| Mutation checks | 13 |
| Manual-gated (env-var real-CLI and owner device runs) | 6 |
| **Requirement-mapped total** | **474** |
| UX acceptance tests (UX-1..UX-39, separate table; most reuse Jest/Playwright/Go rows above) | 39 |

Notes: Failure-injection rows are cells or scenarios, not matrix cells: I01-I04 and I14 each expand at run time into the generated cells (about 8 + 6 + 7 + one per persisted write, plus the soak), so executed cases exceed the row count. The dual-run invariant (`movetest.LivePanes(uuid) <= 1`, no session lost, exactly one of the three guarantee-R states) is asserted in every Failure-injection and Integration move scenario (I01-I14, F29, F37, F39, F52, F53, F61-F68, V03, V07, V08), and the forced-takeover cells (F68, I09, I10) assert convergence to one pane after heal instead. 'Security' rows are Go tests in the same packages as the code they protect. Mutation rows are the harness drivers; additional single-branch mutations are listed inline in their scenario cells and in 'Named blocker tests'.

Migration test: yes (MG1 `migration_should_be_reversible`, adapted: additive tables, no migration file; the rollback is dropping three inert tables).
Requirement coverage: 26 of 26 (every ID is the first-listed requirement of at least one test row; computed by awk over column 1).
Uncovered requirements: none. Conditional rows: G17/G18 (git-bundle fallback, active only if Q2=yes), R13 (cwd rewrite, active only if SP-1 says rewrite is needed) and the L03R spike are skipped by design until their gating decision, and are counted above.
