# Validation Plan: proxied-ui-auth

**Date**: 2026-11-25

Inputs read in full: `requirements.md`, `implementation/plan.md` (all stories and the effort/constraint sections), `design/ux.md` (UX-01..UX-74). Test design only; no code written. Test names use the Go form `TestSubject_ShouldX_WhenY` and Jest `it("should X when Y")`, written below as `subject_should_X_When_Y`. Glossary terms from plan.md (`SessionMethod`, `AuthMethod`, `SessionInfo`, `SessionStatus`, `SignInCode`, `LocalLogin`, `CookiePolicy`, `ListenerResolver`, `SessionOnlyGate`, `SessionClock`, `ExpiryWarning`, `SignInCommand`, `WorkspaceLabel`, `NextPath`) are used for all type names.

## Happy Path Scenario

Given an incognito visitor opening the UI through a trusted reverse proxy with `require_local_auth` on (today: a Register Passkey dead end, no sign-in indicator), when they copy the `SignInCommand` shown on `/login`, run it on the workspace, open the printed `SignInCode` link in the browser and come back, then the tab navigates to the validated `NextPath`, the header chip reads "Sign-in link" with time remaining, and "Sign out" returns to `/login?reason=signed_out` with the `cs_auth` session revoked server-side (`GET /api/ping` is 401 afterwards). *(Anchor tests: `TestServerAuthChain_ShouldExchangeStatusLogoutAndRejectAfter_WhenTrustedHostAndSignInCode` for the server leg, `auth-token-mode.spec.ts` "signs in by link, shows chip, signs out" for the browser leg.)*

## Requirement Inventory

Requirements are numbered from `requirements.md` (Problem Statement, Success Metrics, Scope, Constraints, NFRs, Rabbit Holes, Observability, Risk Control). REQ-18 is plan-derived (the hardening the plan adds for the Rabbit Holes "Cookie `Secure` flag" and "Logout CSRF" items), listed so it has tests.

| ID | Requirement | Source in requirements.md |
|---|---|---|
| REQ-1 | Auth-mode-aware login page with a copyable command to mint a one-time link, re-check button, no dead end | Problem 1 and 3; In Scope bullet 1; SM-1 |
| REQ-2 | `/auth/status` extended with `method`, expiry and `login_methods`; additive; mode detection does not break passkey mode | Problem 2; In Scope; Rabbit Hole "Mode detection" |
| REQ-3 | Local-session logout: POST-only, server-side revoke, CSRF-safe, idempotent | Problem 2; SM-3; Rabbit Hole "Logout CSRF"; Open Question 3 |
| REQ-4 | Header sign-in indicator (method, time remaining, Sign out) on every page, desktop and phone | SM-2; In Scope |
| REQ-5 | Warned before expiry, clear re-sign-in screen after, drafts kept | SM-4; In Scope |
| REQ-6 | Session model: remaining time immune to clock skew, fixed 12h TTL, expiry representation | Rabbit Hole "Session model"; Open Question 2 |
| REQ-7 | Local-login cookie `Secure` behind a TLS-terminating proxy | Rabbit Hole "Cookie `Secure` flag" |
| REQ-8 | Phase 2: register and use a passkey bound to the proxy origin, flag `passkey_proxy_enabled` default off | SM-5; In Scope Phase 2; Risk Control |
| REQ-9 | `:8444` passkey users do not regress; passkey status/login contract unchanged | Users / Consumers; Risk Control "additive" |
| REQ-10 | Bearer-token agents/CLI unaffected; listener security properties kept | Users; Constraints |
| REQ-11 | Observability: info logs without secrets, counters `auth_login_total`, `auth_logout_total`, `auth_session_expired_total` | Observability Requirements |
| REQ-12 | Performance: status stays one cheap request; refresh no more often than every 30s | NFR Performance SLO |
| REQ-13 | No company hostnames in code/tests/docs; docs accurate (`dispatch-sessions...` doc, new how-to) | Constraints 1 and 2 |
| REQ-14 | Repo rules: e2e conventions, `route-meta.ts`, `@/lib/nav` facade, feature registry, `make gazelle`, parallel tests, no lasting aliases, duplication gates | Constraints 3; Rabbit Hole "Build migration" |
| REQ-15 | Additive data change, reversible rollback, flag/off switches | Risk Control; Feasibility |
| REQ-16 | Verification path through the real proxy origin (automated where possible, owner checklist otherwise) | Scope "Tests at every layer"; Feasibility Risks |
| REQ-17 | Two independent adversarial review rounds; PRs ready for review | Constraints 4 |
| REQ-18 | Hardening: cookie tossing, `next=` validation, `?code=` kept out of span attributes, `Referrer-Policy` | Rabbit Holes (cookie, CSRF); plan Stories 1.1.5, 1.1.7 |

| Success metric | Maps to |
|---|---|
| SM-1: unauthenticated token-mode visitor reaches 0 dead ends | REQ-1, REQ-2 |
| SM-2: signed-in state visible on every page (method + time left) | REQ-4, REQ-2, REQ-6 |
| SM-3: one-click sign out, cookie invalidated server-side | REQ-3 |
| SM-4: warned before expiry, clear re-sign-in screen after | REQ-5, REQ-6 |
| SM-5: passkey on proxy origin in 2 clicks, then one-tap sign-in | REQ-8 |

## Requirement → Test Mapping

Go tests all call `t.Parallel()`, use the injected clock (`WithClock`), `SessionManager` built with an empty path (no disk) unless a migration test, no `t.Setenv` for hosts (`SetTrustedProxyHosts`), and `example.test` hosts only. Jest tests mock `@/lib/nav` spreading `jest.requireActual("@/lib/nav/impl.memory")`, use the shared `makeAuthContextValue(overrides)`, fake timers with pinned system time, and never real sleeps.

### REQ-1: Mode-aware login page with copyable command

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-1 | web-app/src/lib/auth/__tests__/signInCommand.test.ts | signInCommand_should_ContainOriginHeaderPathAndPlaceholder_When_ValidOriginAndNoLabel | Unit | Happy path (no `next`, no token value) |
| REQ-1 | web-app/src/lib/auth/__tests__/signInCommand.test.ts | signInCommand_should_ReturnPlaceholderForm_When_LabelIsHostileOrLeadingDash | Unit | Error path (12 hostile labels incl. `a'b`, `$(id)`, U+2019, U+FF07, `-N`, `--`, 64 chars) |
| REQ-1 | web-app/src/lib/auth/__tests__/signInCommand.test.ts | signInCommand_should_ReturnNull_When_OriginFailsAllowlist | Unit | Error path (`a'b`, `a$(id)`, `a;b` origins) |
| REQ-1 | web-app/src/lib/auth/__tests__/signInCommand.test.ts | workspaceLabelStorage_should_DiscardStoredValue_When_ItFailsAllowlist | Unit | Error path (`localStorage` poisoned) |
| REQ-1 | web-app/src/lib/auth/__tests__/signInCommand.test.ts | parseSignInLink_should_ReturnRebuiltRelativeUrl_When_SameOriginPathAndSafeCode | Unit | Happy path (UX-70) |
| REQ-1 | web-app/src/lib/auth/__tests__/signInCommand.test.ts | parseSignInLink_should_ReturnNull_When_OriginPathCodeOrSchemeIsWrong | Unit | Error path (other origin, other path, no code, `&`/`#`/space/control char, 257 chars, `javascript:`, empty) |
| REQ-1 | web-app/src/app/login/__tests__/page.token-mode.test.tsx | LoginPage_should_AssignLocationOnceAndNeverStorePastedText_When_OpenLinkPressed | Unit | Phone path (UX-70) |
| REQ-1 | web-app/src/lib/auth/__tests__/signInCommand.shell.test.ts (`@jest-environment node`) | shQuote_should_RoundTripThroughSh_When_InputContainsMetacharacters | Unit | `printf %s` round trip for `'`, `$(id)`, backtick, newline, `;`, `"`, U+2019, U+FF07, 10,000 chars |
| REQ-1 | web-app/src/lib/auth/__tests__/signInCommand.shell.test.ts | signInCommand_should_ParseWithShDashN_When_BuilderProducesCommand | Unit | Happy path, shell syntax |
| REQ-1 | web-app/src/lib/auth/__tests__/signInCommand.shell.test.ts | signInCommand_should_SurviveOneMoreShQuote_When_NestedInShDashC | Unit | Nesting rule (ADR-006 decision 2) |
| REQ-1 | web-app/src/lib/auth/__tests__/signInCommand.shell.test.ts | signInCommand_should_FailSafelyWithNoSideEffects_When_PlaceholderUnreplacedInShBashZsh | Unit | Error path; skip with recorded reason if a shell is absent |
| REQ-1 | web-app/src/app/login/__tests__/page.token-mode.test.tsx | LoginPage_should_ShowStepsAndCopyButtonAndNoPasskeyButton_When_LoginMethodsLocalCode | Unit | Happy path (UX-01) |
| REQ-1 | web-app/src/app/login/__tests__/page.token-mode.test.tsx | LoginPage_should_ShowOriginHintInsteadOfCommand_When_OriginFailsAllowlist | Unit | Error path |
| REQ-1 | web-app/src/app/login/__tests__/page.token-mode.test.tsx | SignInSteps_should_ShowCopiedAndAnnounce_When_ClipboardAvailable | Unit | Happy path (copy) |
| REQ-1 | web-app/src/app/login/__tests__/page.token-mode.test.tsx | SignInSteps_should_SelectTextAndShowFallbackMessage_When_ClipboardUndefined | Unit | Error path (copy) |
| REQ-1 | web-app/src/app/login/__tests__/page.token-mode.test.tsx | LoginPage_should_ReplaceOnceWithSafeNextPath_When_FocusFollowsAuthenticatedStatus | Unit | Happy path (re-check on focus) |
| REQ-1 | web-app/src/app/login/__tests__/page.token-mode.test.tsx | LoginPage_should_ShowNotSignedInYet_When_CheckAgainReturnsUnauthenticated | Unit | Error path (re-check button) |
| REQ-1 | web-app/src/app/login/__tests__/page.variants.test.tsx | LoginPage_should_ShowExpiredHeadline_When_ReasonExpired | Unit | Variant (S2) |
| REQ-1 | web-app/src/app/login/__tests__/page.variants.test.tsx | LoginPage_should_ShowSignedOutNotice_When_ReasonSignedOut | Unit | Variant (S2) |
| REQ-1 | web-app/src/app/login/__tests__/page.variants.test.tsx | LoginPage_should_ShowLinkExpiredAlert_When_ErrorInvalidCodeOrRateLimited | Unit | Error path (identical text, no oracle) |
| REQ-1 | web-app/src/app/login/__tests__/page.variants.test.tsx | LoginPage_should_ShowReloadAndRetry_When_StatusReturnsProxyHtml | Unit | Error path |
| REQ-1 | web-app/src/app/login/__tests__/page.variants.test.tsx | LoginPage_should_ShowUnreachablePanelAndNeverNavigate_When_LoadStateError | Unit | Error path |
| REQ-1 | tests/e2e/auth-token-mode.spec.ts | tokenMode_should_ShowCommandAndNoPasskeyButton_When_AnonymousVisitorOpensLogin | Integration | Real browser, real served page (opt-in `requireLocalAuth` server) |
| REQ-1 | tests/e2e/auth-token-mode.spec.ts | tokenMode_should_Return401ForAnonymousPing_When_TestModeServerHasRequireLocalAuth | Integration | Task 1.4.2a gate: if 200, ADR-005 fallback replaces this spec with Jest + Go chain test |

### REQ-2: `/auth/status` contract (method, expiry, `login_methods`)

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-2 | server/auth/status_test.go | TestLocalLoginStatus_ShouldIncludeMethodExpiresAtAndSeconds_WhenCookieSessionLive | Unit | Happy path (`local_code`, 2490s, RFC 3339) |
| REQ-2 | server/auth/status_test.go | TestLocalLoginStatus_ShouldOmitMethodAndExpiry_WhenAnonymous | Unit | Error path; exact key set, no leakage |
| REQ-2 | server/auth/status_test.go | TestLocalLoginStatus_ShouldReportTokenWithoutExpiry_WhenCookieHoldsRawLocalToken | Unit | Raw-token cookie |
| REQ-2 | server/auth/status_test.go | TestLocalLoginStatus_ShouldOmitMethod_WhenBearerOnly | Unit | Bearer-presented session |
| REQ-2 | server/auth/status_test.go | TestStatus_ShouldSetNoStoreAndVaryCookie_WhenAnyResponse | Unit | Cache headers |
| REQ-2 | server/auth/status_test.go | TestStatus_ShouldNeverReturnNegativeSeconds_WhenSessionPastExpiry | Unit | Error path (`ceil`, clamp) |
| REQ-2 | server/auth/status_test.go | TestHandlersStatus_ShouldMatchLocalLoginStatus_WhenSameSessionCookie | Unit | Both-handler agreement (`has_credentials` may differ) |
| REQ-2 | server/auth/status_test.go | TestStatus_ShouldListLocalCodeAndPasskey_WhenPasskeyPlusTokenCombination | Unit | `login_methods` combination; raw-token cookie pinned unauthenticated |
| REQ-2 | server/auth/status_test.go | TestStatus_ShouldListEmptyLoginMethods_WhenLoopbackNoAuthShortcut | Unit | No-auth |
| REQ-2 | server/auth/status_test.go | TestStatus_ShouldEmitHeaderHint_WhenRequireLocalAuthOn | Unit | Hint present for token login (Story 1.1.3) |
| REQ-2 | server/auth/status_test.go | TestStatus_ShouldOmitHeaderHint_WhenPasskeyOnlyMode | Unit | Information minimization: key absent in passkey-only mode even if a path is supplied; `local_auth.go` passes no hint option when `setupLocalAuth` is inactive |
| REQ-2 | server/auth/session_test.go | TestSessionInfo_ShouldReturnMethodCreatedAndExpiry_WhenSessionLive | Unit | Happy path (fixed clock) |
| REQ-2 | server/auth/session_test.go | TestSessionInfo_ShouldReturnFalse_WhenRevokedOrExpired | Unit | Error path |
| REQ-2 | server/auth/session_test.go | TestSessionManager_ShouldLoadLegacyMethod_WhenRowHasNoOrBogusMethod | Unit | Legacy rows load as `unknown` |
| REQ-2 | server/auth/session_test.go | TestMethodTypes_ShouldMatchAdr001Sets_WhenEnumeratingConstants | Unit | `SessionMethod` {`local_code`,`passkey`} vs `AuthMethod` plus `token`,`unknown` |
| REQ-2 | web-app/src/lib/auth/__tests__/passkey.test.ts | getAuthStatus_should_LeaveLoginMethodsUndefined_When_FieldAbsent | Unit | Legacy server |
| REQ-2 | web-app/src/lib/auth/__tests__/passkey.test.ts | getAuthStatus_should_RejectWithAuthStatusError_When_ContentTypeIsHtml | Unit | Error path; asserts `cache: "no-store"` |
| REQ-2 | server/server_auth_chain_test.go | TestServerAuthChain_ShouldServeNewStatusKeys_WhenRealMiddlewareChain | Integration | Status through `HostGuard` + `Auth` |

### REQ-3: Local logout

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-3 | server/auth/localtoken_test.go | TestLocalLoginLogout_ShouldRevokeAndClearCookie_WhenPostWithSession | Unit | Happy path (200, `MaxAge<0`, `Path=/`, `SessionInfo` false) |
| REQ-3 | server/auth/localtoken_test.go | TestLocalLoginLogout_ShouldReturn405_WhenGet | Unit | Error path |
| REQ-3 | server/auth/localtoken_test.go | TestLocalLoginLogout_ShouldReturn200_WhenNoCookie | Unit | Idempotent |
| REQ-3 | server/auth/localtoken_test.go | TestLocalLoginLogout_ShouldReturn403AndKeepSession_WhenForeignOrigin | Unit | CSRF defense in depth (same-origin compare) |
| REQ-3 | server/auth/localtoken_test.go | TestLocalLoginLogout_ShouldClearRawTokenCookieWithoutRevokingBearer_WhenRawTokenCookie | Unit | Bearer token survives; Bearer-presented session not revoked |
| REQ-3 | server/auth/localtoken_test.go | TestRegisterLocalLoginRoutes_ShouldNotPanicAndLetHttpHandlersOwnLogout_WhenWithStatusFalse | Unit | No double registration |
| REQ-3 | server/auth/handlers_characterization_test.go | TestHttpHandlersLogout_ShouldKeepSecureStrictClear_WhenBeforeAndAfterExtraction | Unit | Characterization (refactor-first) |
| REQ-3 | server/auth/handlers_characterization_test.go | TestHttpHandlersStatus_ShouldKeepFourBaseKeysExactly_WhenWaNilAndRequireLocalAuth | Unit | Characterization |
| REQ-3 | server/auth/handlers_characterization_test.go | TestHttpHandlersStatus_ShouldKeepLoopbackShortcut_WhenNoAuth | Unit | Characterization |
| REQ-3 | server/server_auth_chain_test.go | TestServerAuthChain_ShouldExchangeStatusLogoutAndRejectAfter_WhenTrustedHostAndSignInCode | Integration | 302, 200, 200, 200, 401 through the real chain |
| REQ-3 | web-app/src/lib/contexts/__tests__/AuthContext.logout.test.tsx | logout_should_CloseSocketsThenRevokeThenNavigate_When_DoLogoutResolves | Unit | Happy path (order asserted) |
| REQ-3 | web-app/src/lib/contexts/__tests__/AuthContext.logout.test.tsx | logout_should_CloseSocketsAndReturnNotOkWithoutNavigating_When_DoLogoutRejects | Unit | Error path |
| REQ-3 | web-app/src/lib/transport/__tests__/socketRegistry.test.ts | closeAllClientSockets_should_CallEachCloserOnceAndSwallowThrow_When_OneThrows | Unit | Error path |
| REQ-3 | web-app/src/lib/transport/__tests__/socketRegistry.test.ts | registerSocketCloser_should_NotCallUnregisteredCloser_When_UnregisterCalled | Unit | Happy path |
| REQ-3 | web-app/src/lib/transport/__tests__/socketRegistry.test.ts | terminalPoolAndWatchTransport_should_CallOwnClosePathOnce_When_CloseAllClientSockets | Unit | Registrants |

### REQ-4: Header indicator

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-4 | web-app/src/components/layout/AuthIndicator.test.tsx | AuthIndicator_should_ShowMethodAndCoarseTimeWithAccessibleName_When_LocalCodeSession | Unit | Happy path ("42m", exact accessible name) |
| REQ-4 | web-app/src/components/layout/AuthIndicator.test.tsx | AuthIndicator_should_RenderNothing_When_AuthDisabledOrNotReady | Unit | Error path |
| REQ-4 | web-app/src/components/layout/AuthIndicator.test.tsx | AuthIndicator_should_ShowSignedInWithoutCountdown_When_Over48hOrTokenMethod | Unit | Edge |
| REQ-4 | web-app/src/components/layout/AuthIndicator.test.tsx | AuthIndicator_should_KeepLastKnownTime_When_RefreshFails | Unit | Error path |
| REQ-4 | web-app/src/components/layout/AuthIndicator.test.tsx | AuthIndicator_should_CallLogoutAndReplaceToLogin_When_SignOutChosen | Unit | Sign out wiring |
| REQ-4 | web-app/src/components/layout/AuthIndicator.test.tsx | AuthIndicator_should_ShowInlineAlertAndStayOpen_When_LogoutFails | Unit | Error path |
| REQ-4 | web-app/src/components/layout/Header.test.tsx | Header_should_ShowChipAbove768AndKeepAccountEntry_When_Widths768To900 | Unit | Breakpoints, no width without Account |
| REQ-4 | web-app/src/components/layout/BottomNav.test.tsx | BottomNav_should_ShowAuthRowAndSignOut_When_MoreSheetOpenAuthenticated | Unit | Happy path (phone) |
| REQ-4 | web-app/src/components/layout/BottomNav.test.tsx | BottomNav_should_HideAuthRow_When_AuthDisabledOrUnauthenticated | Unit | Error path |
| REQ-4 | web-app/src/lib/auth/__tests__/authChannel.test.ts | AuthProvider_should_RefetchOnce_When_OtherTabBroadcastsSignOut | Unit | Cross-tab hint |
| REQ-4 | web-app/src/lib/auth/__tests__/authChannel.test.ts | AuthProvider_should_NotThrow_When_BroadcastChannelUndefined | Unit | Error path (jsdom) |
| REQ-4 | tests/e2e/auth-token-mode.spec.ts | tokenMode_should_ShowChipSignOutAndStaySignedOutAfterReload_When_SignedInByLink | Integration | Real browser end-to-end |

### REQ-5: Pre- and post-expiry UX

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-5 | web-app/src/lib/auth/__tests__/expiryWarning.test.ts | expiryWarning_should_ReturnNoneSoonImminentExpired_When_RemainingCrossesThresholds | Unit | Happy path (601, 600, 120, 0) |
| REQ-5 | web-app/src/lib/auth/__tests__/expiryWarning.test.ts | expiryWarning_should_NotReturnExpired_When_ConfirmingRefetchIsAuthenticated | Unit | Error path |
| REQ-5 | web-app/src/components/auth/ExpiryBanner.test.tsx | ExpiryBanner_should_AppearAtTenMinutesAndUpdateAtTwo_When_FakeTimersAdvance | Unit | Happy path (UX-38/39) |
| REQ-5 | web-app/src/components/auth/ExpiryBanner.test.tsx | ExpiryBanner_should_NeverRender_When_TokenMethodOrOver48h | Unit | Edge |
| REQ-5 | web-app/src/components/auth/SessionExpiredOverlay.test.tsx | SessionExpiredOverlay_should_OpenAndKeepDraft_When_401OnInteractivePage | Unit | Happy path |
| REQ-5 | web-app/src/components/auth/SessionExpiredOverlay.test.tsx | SessionExpiredOverlay_should_OpenOnce_When_ConfirmedClockExpiryOnWsOnlyPage | Unit | Happy path |
| REQ-5 | web-app/src/components/auth/SessionExpiredOverlay.test.tsx | SessionExpiredOverlay_should_ShowProxyVariantWithoutCommand_When_StatusReturnsHtml | Unit | Error path |
| REQ-5 | web-app/src/components/auth/SessionExpiredOverlay.test.tsx | SessionExpiredOverlay_should_ReloadOnce_When_CheckReturnsAuthenticated | Unit | Re-auth |
| REQ-5 | web-app/src/components/auth/SessionExpiredOverlay.test.tsx | SessionExpiredOverlay_should_CollapseToBarAndReopen_When_KeepLookingOrEscape | Unit | Collapse bar |
| REQ-5 | web-app/src/lib/__tests__/config.interceptor.test.ts | interceptor_should_AssignLoginWithReasonExpiredAndValidatedNext_When_UnauthenticatedError | Unit | Happy path |
| REQ-5 | web-app/src/lib/__tests__/config.interceptor.test.ts | interceptor_should_NotNavigate_When_401FromAuthPathOrSecondIn401InOneLoad | Unit | Error path (loop guard) |
| REQ-5 | web-app/src/lib/__tests__/config.interceptor.test.ts | interceptor_should_CallOverlayHandlerNotAssignLocation_When_HandlerRegistered | Unit | Overlay vs redirect |
| REQ-5 | web-app/src/lib/nav/__tests__/exports.test.ts | assignLocation_should_BeExportedAndRecordedInMemoryImpl_When_FacadeContractRuns | Unit | Facade contract (`nav-contract.tsx`) |
| REQ-5 | web-app/src/RootShell.test.tsx | RootShell_should_MountBannerAndOverlayOnce_When_SharedAuthMockProvided | Unit | Existing suites still pass |
| REQ-5 | tests/e2e/auth-token-mode.spec.ts | tokenMode_should_ShowOverlayWithCommandAndKeepDraft_When_SessionCookieIsRevokedMidPage | Integration | Real browser: revoke server-side then trigger a call |

### REQ-6: Session model and clock skew

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-6 | web-app/src/lib/auth/__tests__/useSessionClock.test.ts | useSessionClock_should_Report540_When_600SecondsStatusAnd60sAdvance | Unit | Happy path (monotonic anchor) |
| REQ-6 | web-app/src/lib/auth/__tests__/useSessionClock.test.ts | useSessionClock_should_RefetchBeforeReportingExpired_When_VisibilityChangeAfter5MinSuspend | Unit | Error path (suspend) |
| REQ-6 | web-app/src/lib/auth/__tests__/useSessionClock.test.ts | useSessionClock_should_IgnoreSystemClockJump_When_DateNowShiftedButPerformanceNowNot | Unit | Clock skew |
| REQ-6 | web-app/src/lib/contexts/__tests__/AuthContext.test.tsx | AuthProvider_should_SetLoadStateErrorAndKeepAuthEnabled_When_FetchRejects | Unit | Error path (never "auth off") |
| REQ-6 | web-app/src/lib/contexts/__tests__/AuthContext.test.tsx | AuthProvider_should_CallExpiredHandlerOnce_When_ClockExpiryConfirmedUnauthenticated | Unit | Happy path |
| REQ-6 | web-app/src/lib/contexts/__tests__/AuthContext.test.tsx | AuthProvider_should_NotCallExpiredHandler_When_ConfirmingRefetchAuthenticated | Unit | Error path |
| REQ-6 | server/auth/session_test.go | TestSessionManager_ShouldFollowInjectedClock_When_ValidatedAcross12hBoundary | Unit | Happy path |
| REQ-6 | server/auth/session_test.go | TestSessionManager_ShouldUseClockOnlyViaInjection_WhenGrepForTimeNow | Unit | Source-grep guard (`time.Now` only in default-clock assignment) |
| REQ-6 | server/auth/session_test.go | TestSessionManager_ShouldPersistAndReloadSessions_WhenFileBacked | Integration | Data store (temp dir) |

### REQ-7: `Secure` cookie behind a TLS proxy

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-7 | server/auth/cookie_test.go | TestSessionCookieAttrs_ShouldBeSecureLax_When_TrustedHostWithForwardedHttpsAndNoTls | Unit | Happy path |
| REQ-7 | server/auth/cookie_test.go | TestSessionCookieAttrs_ShouldNotBeSecure_When_LoopbackHostWithForwardedProto | Unit | Error path (spoofed header) |
| REQ-7 | server/auth/cookie_test.go | TestSessionCookieAttrs_ShouldBeSecure_When_RequestHasTls | Unit | Direct TLS |
| REQ-7 | server/auth/cookie_test.go | TestSessionCookieAttrs_ShouldKeepSecureStrict_When_ListenerStampedRemote | Unit | `:8444` unchanged |
| REQ-7 | server/auth/cookie_test.go | TestSessionCookieAttrs_ShouldFollowRequestDerivedRule_When_UnstampedLoopbackLogout | Unit | Clear accepted on plain HTTP |
| REQ-7 | server/server_auth_chain_test.go | TestServerAuthChain_ShouldSetSecureCookie_When_ForwardedHttpsOnTrustedHost | Integration | Real chain |
| REQ-7 | server/trusted_proxy_hosts_test.go | TestIsTrustedProxyHost_ShouldLowercaseAndStripPortAndStayLazy_When_ListSetAfterClosure | Unit | Accessor |
| REQ-7 | server/trusted_proxy_hosts_test.go | TestIsTrustedProxyHost_ShouldReturnFalse_When_HostNotListed | Unit | Error path |
| REQ-7 | server/trusted_proxy_hosts_test.go | TestMiddlewareCookieName_ShouldEqualAuthAuthCookieName_WhenComparedFromServerPackage | Unit | Literal drift guard |

### REQ-8: Phase 2 passkeys on the proxy origin (flag default off)

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-8 | server/auth/webauthn_proxy_origin_test.go | TestWebauthnProxyOrigin_ShouldVerifyRegistrationAndLogin_WhenPortlessHttpsOriginRegistered | Unit | Happy path (software authenticator) |
| REQ-8 | server/auth/webauthn_proxy_origin_test.go | TestWebauthnProxyOrigin_ShouldFailOriginMismatch_WhenSeededWithPort8444 | Unit | Error path (documents existing failure) |
| REQ-8 | server/auth/webauthn_test.go | TestRegisterOrigin_ShouldBuildPerHostInstanceWithPortlessOrigin_WhenTrustedHostRegistered | Unit | Happy path |
| REQ-8 | server/auth/webauthn_test.go | TestWebauthnForHost_ShouldFailNoValidRpId_When_HostUnlistedOrSubdomainOrLookalike | Unit | Error path (exact match, no suffix) |
| REQ-8 | server/auth/webauthn_test.go | TestFinishRegistration_ShouldMintNothingAndKeepSession_When_AuthorisedSessionPresent | Unit | Mint-or-reuse |
| REQ-8 | server/auth/webauthn_test.go | TestFinishLogin_ShouldMint12hPasskeySessionWithLaxCookie_When_ProxyRpId | Unit | TTL and policy |
| REQ-8 | server/auth/webauthn_test.go | TestFinishLogin_ShouldKeep30dTtl_When_LanRpId | Unit | No regression |
| REQ-8 | server/auth/webauthn_test.go | TestBeginLogin_ShouldListOnlyServingRpIdCredentials_When_MixedStore | Unit | Filter |
| REQ-8 | server/auth/webauthn_test.go | TestFinishLogin_ShouldFailRpIdHashCheck_When_LanCredentialPresentedOnProxyOrigin | Unit | Error path (hiding is not the only defense) |
| REQ-8 | server/auth/handlers_test.go | TestSessionOnlyGate_ShouldReturn401_When_LocalStampedWithSetupTokenAndNoCookie | Unit | Bootstrap takeover blocked |
| REQ-8 | server/auth/handlers_test.go | TestSessionOnlyGate_ShouldAllow_When_RemoteStampedWithSetupToken | Unit | `:8444` bootstrap unchanged |
| REQ-8 | server/auth/handlers_test.go | TestSessionOnlyGate_ShouldTreatUnstampedAsLocalAndFailClosed_When_NoStamp | Unit | Fail closed |
| REQ-8 | server/auth/handlers_test.go | TestSessionOnlyGate_ShouldNeverConsumeSetupToken_When_LocalStampedWithSession | Unit | Zero `Consume` calls, `IsValid` still true |
| REQ-8 | server/auth/handlers_test.go | TestSessionOnlyGate_ShouldAcceptLiveSession_When_StaleCookieFirst | Unit | All-cookies read |
| REQ-8 | server/auth/handlers_test.go | TestBeginRegistration_ShouldReturn403_When_OriginIsNotTrustedHost | Unit | Origin check |
| REQ-8 | server/auth/handlers_test.go | TestBeginRegistration_ShouldNeverRunHandler_When_FlagOffAndRemoteOff | Unit | Handler-entry counter is 0 |
| REQ-8 | local_auth_test.go | TestSetupProxyPasskeys_ShouldBuildStackOnceWithInertSetup_When_TokenOnlyTopologyAndFlagOn | Unit | T1 construction |
| REQ-8 | local_auth_test.go | TestSetupLocalAuth_ShouldLetHttpHandlersOwnStatusAndLogout_When_TokenOnlyFlagOn | Unit | Route ownership, `login_methods` both |
| REQ-8 | local_auth_test.go | TestSetupLocalAuth_ShouldKeepLocalLoginRoutes_When_FlagOff | Unit | Flag off equals Phase 1 |
| REQ-8 | local_auth_test.go | TestComposition_ShouldRegisterBeginRegistrationExactlyOnceAndNotPanic_When_BothTopologiesOnServeMux | Integration | Both topologies, flag on and off |
| REQ-8 | local_auth_test.go | TestComposition_ShouldRegisterNoProxyRpIdsAndNoPasskeysFile_When_FlagAbsent | Integration | Flag default off; `passkeys.json` not created |
| REQ-8 | local_auth_test.go | TestStartRemoteAccess_ShouldCallRegisterOriginOncePerTrustedHost_When_FlagOnAndRemoteOn | Unit | Remote-on reuse |
| REQ-8 | server/auth/store_test.go | TestCredentialStore_ShouldPersistRpIdAndLoadLegacyEmpty_When_SaveAndReload | Integration | Data store |
| REQ-8 | web-app/src/app/account/__tests__/AddProxyPasskey.test.tsx | AddProxyPasskey_should_ShowButtonAndOriginDialog_When_SignedInAndPasskeyOffered | Unit | Happy path |
| REQ-8 | web-app/src/app/account/__tests__/AddProxyPasskey.test.tsx | AddProxyPasskey_should_MapNotAllowedSecurityAndOriginErrors_When_BrowserOrServerFails | Unit | Error path |
| REQ-8 | web-app/src/app/login/__tests__/page.passkey-dual.test.tsx | LoginPage_should_ShowBothMethods_When_LoginMethodsLocalCodeAndPasskey | Unit | Happy path |
| REQ-8 | web-app/src/app/login/__tests__/page.passkey-dual.test.tsx | LoginPage_should_FallBackToCommand_When_LoginWithPasskeyRejectsNotAllowed | Unit | Error path |
| REQ-8 | web-app/src/app/login/__tests__/page.passkey-dual.test.tsx | LoginPage_should_HidePasskeyButton_When_InsecureContextOrNoPublicKeyCredential | Unit | Error path |
| REQ-8 | web-app/src/app/account/__tests__/page.test.tsx | AccountPage_should_LabelRowsByOriginAndKeepOthers_When_OneRevoked | Unit | Per-origin list |
| REQ-8 | web-app/src/app/account/__tests__/page.test.tsx | AccountPage_should_WarnAllSessionsEnd_When_LastPasskeyRevoked | Unit | Error path |
| REQ-8 | tests/e2e/auth-passkey-proxy.spec.ts | passkeyProxy_should_RegisterAndSignInWithVirtualAuthenticator_When_FlagOnServer | Integration | CDP `WebAuthn.addVirtualAuthenticator`; fallback is the Task 2.1.1a unit test plus Jest, recorded in the PR if no secure origin |

### REQ-9: `:8444` users and passkey contract do not regress

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-9 | server/auth/status_test.go | TestStatus_ShouldKeepFourBaseKeysAndListPasskey_WhenPasskeyOnlyMode | Unit | Happy path |
| REQ-9 | server/auth/status_test.go | TestStatus_ShouldKeepHasCredentialsAndSetupActivePerHandler_WhenLocalLoginVsHttpHandlers | Unit | Keys stay per-handler |
| REQ-9 | local_auth_test.go | TestRemoteRouteOptions_ShouldReturnWithListenerOption_WhenBuildingSharedMux | Unit | Fails if call-site change missed |
| REQ-9 | local_auth_test.go | TestRemoteRouteOptions_ShouldKeepSetupTokenBootstrap_WhenUnstampedRemoteShapedBeginRegistration | Integration | Real mux built through the helper |
| REQ-9 | web-app/src/app/login/__tests__/page.passkey-legacy.test.tsx | LoginPage_should_RenderExistingPasskeyUi_When_LoginMethodsAbsentAndHasCredentials | Unit | Happy path (UX-19 snapshot-equal text) |
| REQ-9 | web-app/src/app/login/__tests__/page.passkey-legacy.test.tsx | LoginPage_should_RenderSetupBranch_When_LoginMethodsAbsentAndNoCredentials | Unit | Error path |

### REQ-10: Bearer callers and security properties

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-10 | server/server_auth_chain_test.go | TestServerAuthChain_ShouldReturn200ForBearer_When_AnotherSessionLogsOut | Integration | Happy path |
| REQ-10 | server/server_auth_chain_test.go | TestServerAuthChain_ShouldReturn401ForAnonymousApi_When_RequireLocalAuth | Integration | Listener unauthenticated unless flag on |
| REQ-10 | server/auth/localtoken_test.go | TestLocalLogin_ShouldMintCodeOnlyWithBearer_When_PostCode | Unit | No unauthenticated mint endpoint added |
| REQ-10 | server/middleware/auth_test.go | TestAuthMiddleware_ShouldReturn401Json_When_ApiRequestHasNoCookie | Unit | Error path |

### REQ-11: Observability

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-11 | server/auth/metrics_test.go | TestAuthMetrics_ShouldCountOkAndFailLogin_When_ValidAndInvalidCodeExchanged | Unit | Happy path (manual-reader meter) |
| REQ-11 | server/auth/metrics_test.go | TestAuthMetrics_ShouldCountLogoutWithListenerLabel_When_LogoutServed | Unit | Happy path |
| REQ-11 | server/auth/metrics_test.go | TestAuthMetrics_ShouldCountExpiryOnceAtRemoval_When_ValidatedTwiceAfterExpiry | Unit | Counted once |
| REQ-11 | server/server_auth_chain_test.go | TestServerAuthChain_ShouldLabelLogoutLocalAndRemoteAndNeverUnknown_When_RealStartAndStartRemoteChains | Integration | Pre-mortem #4: manual-reader meter; one `local` and one `remote` data point, none `unknown` |
| REQ-11 | server/auth/metrics_test.go | TestAuthMetrics_ShouldKeepLabelsBounded_When_AnyPointRecorded | Unit | Error path (no code/token/free text; unstamped is `unknown`) |
| REQ-11 | server/auth/metrics_test.go | TestAuthLogs_ShouldNeverContainCodeCookieOrToken_When_ExchangeLogoutExpiryRun | Unit | Captured `slog` buffer scanned for secrets |
| REQ-11 | server/auth/metrics_test.go | TestAuthMetrics_ShouldCountPasskeyLogin_When_FinishLoginSucceeds | Integration | Passkey path through `webauthn` test authenticator |
| REQ-11 | (lint gate) make lint | gochecknoglobals_should_ReportNothing_When_ServerAuthLinted | Unit | No package-level instruments |

### REQ-12: Performance

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-12 | web-app/src/lib/contexts/__tests__/AuthContext.test.tsx | AuthProvider_should_FetchStatusOncePerLoad_When_Mounted | Unit | Happy path (one request) |
| REQ-12 | web-app/src/lib/contexts/__tests__/AuthContext.test.tsx | AuthProvider_should_NotRefreshMoreOftenThan30s_When_FocusEventsBurst | Unit | Error path (rate floor) |
| REQ-12 | web-app/src/lib/contexts/__tests__/AuthContext.test.tsx | AuthProvider_should_NotPoll_When_NoFocusOrVisibilityEvent | Unit | No background polling |
| REQ-12 | web-app/src/lib/auth/__tests__/useSessionClock.test.ts | useSessionClock_should_RecomputeLocallyWithoutNetwork_When_TimerTicks | Unit | Countdown costs zero requests |

### REQ-13: No company hostnames; docs accurate

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-13 | docs-lint (new check in `make ready`, or the pre-push guard dry run) | docs_should_ContainNoCompanyHostnames_When_GuardPatternsGrepped | Unit | `grep -ri` of guard patterns over diff, new how-to and all test files is empty |
| REQ-13 | docs-lint | howTo_should_StateCommandSingleUse60sLinkAndSignOutScope_When_Read | Unit | Checklist assertion over `sign-in-through-a-trusted-proxy.md` (command, 60s, 12h, scope, proxy log retains burned code) |
| REQ-13 | docs-lint | dispatchDoc_should_LinkNewHowToAndKeepSecurityStatements_When_Updated | Unit | Doc keeps "unauthenticated unless `require_local_auth`" and "Bearer unaffected" |
| REQ-13 | docs-lint | howTo_should_ListPasskeyFlagPrerequisitesAndRollback_When_Phase2Section | Unit | Phase 2 section present |
| REQ-13 | docs-lint | dispatchDoc_should_RemainAccurate_When_ReadAgainstShippedBehavior | Integration | Manual cross-read against the chain test results (reviewer checklist, not automated) |

### REQ-14: Repo rules

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-14 | web-app/src/app/route-meta.test.ts | routeMeta_should_MatchLoginTitle_When_LoginPageChanged | Unit | Existing drift test, no new page |
| REQ-14 | web-app/src/lib/nav/__tests__/exports.test.ts | navFacade_should_ExportAssignLocation_When_ContractTestRuns | Unit | Facade |
| REQ-14 | web-app (eslint) | eslint_should_ReportNoRestrictedNavImports_When_NewAuthComponentsLinted | Unit | `next/*` imports and `pushState` banned |
| REQ-14 | tests/e2e (jest guard) | e2eGuard_should_AllowTestServerUrlOnlyInLocalSignInFiles_When_Scanned | Unit | Two-file exception, no other `TEST_SERVER_URL`/`BASE_URL` |
| REQ-14 | tests/e2e (CI conventions) | e2eConventions_should_PassFeatureHeaderNoWaitForTimeoutAndAriaLocators_When_SpecsScanned | Unit | Applies to both new specs |
| REQ-14 | server/auth (depguard + scoping) | boundaries_should_FailBuild_When_ServerAuthImportsServerOrMiddlewareImportsAuth | Unit | `make lint` plus scoping check |
| REQ-14 | server/auth/status_test.go | TestServerAuth_ShouldHaveNoRCookieCallers_WhenGrepOwnSources | Unit | Source-grep guard |
| REQ-14 | make gazelle / registry-generate | generatedFiles_should_ProduceNoDiff_When_GazelleAndRegistryRerun | Integration | `git status` clean |
| REQ-14 | make ready-duplication-gate-web | duplicationGate_should_Pass_When_NewMockHeavySuitesAdded | Integration | `jscpd` threshold, or documented raise |
| REQ-14 | web-app jest (full) | fullJestSuite_should_Pass_When_NineAuthContextSuitesMigratedToSharedMock | Integration | `cd web-app && bunx jest --no-coverage` |

### REQ-15: Additive change, rollback, migration

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-15 | server/auth/session_test.go | migration_should_be_reversible (sessions) | Migration | Write file with `method`, load, decode into pre-change struct shape (token intact), re-save (field dropped), reload: sessions still valid |
| REQ-15 | server/auth/store_test.go | migration_should_be_reversible (passkeys) | Migration | `rp_id` written, old shape decodes, downgrade save drops it, credentials still usable on `:8444` |
| REQ-15 | server/auth/session_test.go | TestSessionManager_ShouldLoadLegacyRowAsValidUntilExpiry_When_NoMethodField | Unit | Zero-downtime legacy rows |
| REQ-15 | local_auth_test.go | TestComposition_ShouldRestorePhase1Behavior_When_FlagTurnedOff | Unit | Flag rollback |
| REQ-15 | local_auth_test.go | TestSetupLocalAuth_ShouldBehaveAsBefore_When_RequireLocalAuthOffAndHostsCleared | Unit | Rollback via config |

### REQ-16: Real-origin verification

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-16 | server/server_auth_chain_test.go | TestServerAuthChain_ShouldRecoverStatusAndPing_When_StaleCookieBeforeLive | Integration | Trusted `Host` + `Origin` through `HostGuard` |
| REQ-16 | server/server_auth_chain_test.go | TestServerAuthChain_ShouldReturn403_When_ForeignOriginPostsLogout | Integration | `HostGuard` Origin rule on the trusted host |
| REQ-16 | tests/e2e/auth-token-mode.spec.ts | tokenMode_should_RunFullJourneyOnIsolatedServer_When_OptInRequireLocalAuth | Integration | Task 1.4.2b |
| REQ-16 | manual: owner checklist (Task 2.4.2a) | proxyOrigin_should_PreserveHostAndAllowCredentialsCreate_When_OwnerOpensThroughRealProxy | Integration | MANUAL: agents cannot pass the proxy sign-in; pass/fail recorded in ADR-004 |
| REQ-16 | manual: Phase 1 owner checklist (Task 1.4.3c, eight checks) | proxyOrigin_should_SignInAndOutAndShowSecureCookie_When_OwnerUsesRealProxy | Integration | MANUAL: checks 1 to 5 sign in by command, chip, sign out, cookie `Secure`, expiry; check 6 screen-reader pass; check 7 phone paste-link sign-in and 320px/200% zoom; check 8 ADR-005 fallback criteria (N/A when the Playwright specs ran) |

### REQ-17: Review gates

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-17 | PR checklist (Story 3.1.1/3.1.2) | reviewRound1_should_ListEveryBlockerCriticalAsFixedOrEscalated_When_PrAAndPrBRead | Integration | MANUAL gate: findings file per PR |
| REQ-17 | PR checklist | reviewRound2_should_ReportZeroOpenBlockers_When_RunOnDelta | Integration | MANUAL gate |
| REQ-17 | CI | makeReady_should_ExitZeroAndPrOpenedReadyForReview_When_Merging | Integration | `make ready` + jest + e2e attached; no `--draft` in this repo |
| REQ-17 | PR checklist | phase2Review_should_RecordVerdictForEachOfFiveAttackLines_When_RoundsComplete | Integration | MANUAL gate (bootstrap, Host spoof, RP ID, TTL, cross-origin POST) |

### REQ-18: Hardening (cookie tossing, `next=`, `?code=`)

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-18 | server/auth/safenext_test.go | TestSafeNextPath_ShouldReturnRoot_When_VectorIsLoopInjectionOrOverlong | Unit | Error path (18-value table in AC) |
| REQ-18 | server/auth/safenext_test.go | TestSafeNextPath_ShouldPreservePath_When_SessionsAbcWithQuery | Unit | Happy path |
| REQ-18 | web-app/src/lib/auth/__tests__/safeNextPath.test.ts | safeNextPath_should_MirrorServerVectors_When_SameTableRun | Unit | Twin table, comment points at Go twin |
| REQ-18 | server/middleware/auth_test.go | TestAuthMiddleware_ShouldRedirectWithEncodedNext_When_NavigationHasNoCookie | Unit | Happy path |
| REQ-18 | server/middleware/auth_test.go | TestAuthMiddleware_ShouldAcceptRequest_When_SecondCsAuthCookieIsLive | Unit | Cookie tossing |
| REQ-18 | server/middleware/auth_test.go | TestAuthMiddleware_ShouldRedirectOnce_When_TwoUnknownCookies | Unit | No loop |
| REQ-18 | server/auth/localtoken_test.go | TestExchange_ShouldRedirectToLoginInvalidCodeWithNext_When_CodeExpiredUsedOrUnknown | Unit | Identical responses (no oracle) |
| REQ-18 | server/auth/localtoken_test.go | TestExchange_ShouldSetNoReferrerAndRevokePresentedSessions_When_ValidExchange | Unit | Session hygiene |
| REQ-18 | server/auth/localtoken_test.go | TestLogout_ShouldRevokeEveryPresentedCsAuth_When_TwoLiveCookies | Unit | Revoke all |
| REQ-18 | server/auth/status_test.go | TestStatus_ShouldAuthenticate_When_StaleThenLiveOrLiveThenStaleCookie | Unit | Both orders |
| REQ-18 | server/auth/handlers_test.go | TestGetAuthToken_ShouldAuthoriseCredentialsAndRegistration_When_StaleThenLiveCookie | Unit | Each first-cookie reader converted |
| REQ-18 | server/telemetry_redact_test.go | TestTelemetryRedact_ShouldKeepCodeOutOfEverySpanAttribute_When_ExchangeServedThroughRealOtelhttp | Integration | In-memory span recorder through the real wrapper |
| REQ-18 | server/server_auth_chain_test.go | TestServerAuthChain_ShouldRecover_When_StaleCookieSentBeforeLive | Integration | Chain |

## UX Acceptance Tests

Tool key: **Jest** = Jest + React Testing Library (+ `jest-axe`, fake timers, `@/lib/nav` memory mock) in `web-app`; **PW** = Playwright against the isolated token-mode server (`auth-token-mode.spec.ts`, or `auth-token-mode-a11y.spec.ts` for viewport, axe and CLS checks); **Manual** = human run with the stated reason. Plan amendment needed: Task 1.4.2b specifies one spec; the PW rows marked a11y need a second spec file sharing the same opt-in server helper (`@feature auth:token-mode`, ARIA/`data-testid` locators only, no `waitForTimeout`).

| UX Criterion | Test File | Test Name | Tool | Steps |
|---|---|---|---|---|
| UX-01 token-mode login shows h1, 3-item list, command; no passkey text | login/__tests__/page.token-mode.test.tsx | ux01_should_ShowHeadingListAndCommandAndNoPasskey_When_TokenMode | Jest | Render with `login_methods:["local_code"]`; assert roles, testid, absence of setup-URL text |
| UX-02 command `<pre tabIndex=0>`, reflows at 320px, no secret | page.token-mode.test.tsx + auth-token-mode-a11y.spec.ts | ux02_should_BeFocusableWrapAt320AndContainNoSecret_When_Rendered | Jest + PW | Jest: tabIndex, no `Bearer`/32+ hex; PW: 320px viewport has no horizontal scroll |
| UX-03 placeholder visible until name filled; value persisted | page.token-mode.test.tsx | ux03_should_HidePlaceholderAndStoreLabel_When_WorkspaceNameTyped | Jest | Type `ws1`; command and `localStorage` updated |
| UX-04 Copy shows "Copied" and status | page.token-mode.test.tsx | ux04_should_ShowCopiedAndKeepFocus_When_ClipboardAvailable | Jest | Click Copy; label, `role=status`, focus |
| UX-05 no-clipboard fallback | page.token-mode.test.tsx | ux05_should_SelectTextAndPromptCtrlCmdC_When_ClipboardUndefined | Jest | Delete `navigator.clipboard`; click; no unhandled rejection |
| UX-06 Check again announces and keeps focus | page.token-mode.test.tsx | ux06_should_AnnounceNotSignedInYetAndSetAriaBusyOnlyDuringRequest_When_CheckAgain | Jest | Deferred fetch; assert busy window |
| UX-07 focus re-check navigates once | page.token-mode.test.tsx | ux07_should_ReplaceOnceWithValidatedNext_When_FocusAfterStatusFlip | Jest | Dispatch `focus` twice; one `router.replace` |
| UX-08 flow in at most 3 explicit actions | auth-token-mode.spec.ts | ux08_should_CompleteInThreeActions_When_AutoCheckOnReturn | PW | Count clicks: Copy, (terminal outside page), return; no Check-again click |
| UX-09 h1 focused on load; first Tab is input or Copy | page.token-mode.test.tsx | ux09_should_FocusH1AndTabToInputOrCopy_When_Loaded | Jest | `document.activeElement`, `userEvent.tab()` |
| UX-10 phone line and 44px buttons under 600px | auth-token-mode-a11y.spec.ts | ux10_should_ShowPhoneLineAndMin44Buttons_When_Viewport375 | PW | Viewport 375; bounding boxes |
| UX-11 signed-out notice | page.variants.test.tsx | ux11_should_ShowSignedOutStatusNoticeAndSteps_When_ReasonSignedOut | Jest | `?reason=signed_out` |
| UX-12 expired headline, no redirect | page.variants.test.tsx | ux12_should_ShowExpiredH1AndNotRedirect_When_ReasonExpired | Jest | `router.replace` not called |
| UX-13 invalid code alert, identical for unknown | page.variants.test.tsx + localtoken_test.go | ux13_should_ShowSameAlertText_When_InvalidExpiredOrUnknownCode | Jest + Go | Jest: text equality; Go: identical 302 |
| UX-14 rate_limited renders invalid-code copy | page.variants.test.tsx | ux14_should_RenderInvalidCodeCopy_When_RateLimitedParam | Jest | `?error=rate_limited&retry_after=30` |
| UX-15 error state: heading, Retry, no navigate, no steps | page.variants.test.tsx | ux15_should_ShowCantReachServerWithRetry_When_LoadStateError | Jest | Assert absence of steps and passkey buttons |
| UX-16 HTML status response | page.variants.test.tsx | ux16_should_ShowWorkspaceSignInMayHaveExpired_When_HtmlContentType | Jest | Reload page and Retry buttons |
| UX-17 Retry success and failure re-announce | page.variants.test.tsx | ux17_should_ReplacePanelOnSuccessAndReannounceOnFailure_When_RetryPressed | Jest | Two outcomes; alert text changes |
| UX-18 `next` preserved in every variant; unsafe falls back | page.variants.test.tsx | ux18_should_PreserveValidatedNextInEveryVariant_When_NextProvided | Jest | `//evil...`, `/login`, `/auth/local-login?code=x` become `/` |
| UX-19 legacy passkey UI unchanged | page.passkey-legacy.test.tsx | ux19_should_RenderLegacyPasskeyTextOnly_When_LoginMethodsAbsent | Jest | Text snapshot equal to pre-change fixture |
| UX-20 dual layout and NotAllowed note | page.passkey-dual.test.tsx | ux20_should_ShowBothMethodsAndQuietNote_When_NotAllowedError | Jest | No `role=alert` |
| UX-21 insecure context hides passkey | page.passkey-dual.test.tsx | ux21_should_ExplainHttpsRequirement_When_InsecureContext | Jest | `isSecureContext=false` |
| UX-22 loading status and 8s message | page.variants.test.tsx | ux22_should_ChangeTextAfter8sWithoutNavigating_When_StatusPending | Jest | Fake timers 8000ms |
| UX-23 one `router.replace`, no loop with interceptor | page.variants.test.tsx + config.interceptor.test.ts | ux23_should_ReplaceExactlyOnce_When_NotEnabledOrAuthenticated | Jest | Interceptor and page together |
| UX-24 no auth UI when disabled; no layout shift | AuthIndicator.test.tsx + auth-token-mode-a11y.spec.ts | ux24_should_RenderNoAuthUiAndReserveChipSlot_When_AuthDisabledOrLoading | Jest + PW | Jest: absence; PW: CLS below 0.01 via `PerformanceObserver` |
| UX-25 chip name, `aria-expanded`/`aria-controls`, no `aria-haspopup`, "42m" | AuthIndicator.test.tsx | ux25_should_ExposeExactNameAndDisclosureAttrs_When_LocalCode2520s | Jest | `getByRole("button",{name})`; `aria-haspopup` absent |
| UX-26 "Signed in" without countdown | AuthIndicator.test.tsx | ux26_should_ShowSignedInOnly_When_Over48hOrToken | Jest | Both inputs |
| UX-27 disclosure popover keyboard model | AuthIndicator.test.tsx | ux27_should_ToggleWithEnterSpaceTabInDomOrderAndRestoreFocusOnEscape_When_Keyboard | Jest | Enter/Space toggle, Tab to Account then Sign out, Escape, focus-out and outside click close; no `role=menu` |
| UX-28 popover content, local time format | AuthIndicator.test.tsx | ux28_should_ShowMethodExpiryAccountSignOutInSessionGroup_When_PopoverOpen | Jest | `getByRole("group",{name:"Session"})`; stubbed `Intl` locale and TZ |
| UX-29 warning state not color-only | AuthIndicator.test.tsx | ux29_should_ShowNineMinutesIconAndExpiresSoonLabel_When_540s | Jest | Icon, text, token class; label always present with the chip (no 600px rule) |
| UX-30 chip not in live region; minute updates only | AuthIndicator.test.tsx | ux30_should_NotMutateWithin59sAndHaveNoAriaLiveAncestor_When_FakeTimers | Jest | Mutation observer over 59s |
| UX-31 breakpoints, no width without Account | Header.test.tsx + auth-token-mode-a11y.spec.ts | ux31_should_ShowChipAbove768AndAlwaysHaveAccountEntry_When_ResizedAcrossWidths | Jest + PW | Widths 768, 769, 899, 900 |
| UX-32 refresh failure keeps chip | AuthIndicator.test.tsx | ux32_should_KeepChipSignedIn_When_PeriodicRefreshFails | Jest | Reject second fetch; offline text in UX-73 |
| UX-33 focus ring 3:1, chip 32px | auth-token-mode-a11y.spec.ts + Manual | ux33_should_ShowFocusVisibleRingAndHeight32_When_TabbedOntoChip | PW + Manual | PW: computed outline and box height; Manual: 3:1 ratio measured in both themes (contrast not computable from jsdom; ux.md open point 4) |
| UX-34 More-sheet row and sign-out testids | BottomNav.test.tsx | ux34_should_ShowAuthRowAndSignOut_When_375pxMoreSheetOpen | Jest | `more-auth-row`, `more-signout` |
| UX-35 44px, Escape, closes after sign out | BottomNav.test.tsx + auth-token-mode-a11y.spec.ts | ux35_should_Have44pxTargetCloseOnEscapeAndAfterSignOut_When_MoreSheet | Jest + PW | Jest: behavior; PW: real layout height |
| UX-36 warning styling in More row | BottomNav.test.tsx | ux36_should_ShowExpiresSoon9m_When_Within10Minutes | Jest | 540s |
| UX-37 row hidden when unauthenticated | BottomNav.test.tsx | ux37_should_HideRowAndKeepAccountLink_When_AuthDisabledOrUnauthenticated | Jest | Both states |
| UX-38 banner at 700s after 100s, no focus move | ExpiryBanner.test.tsx | ux38_should_ShowBannerWithButtonsAndNotMoveFocus_When_700sAnd100sAdvance | Jest | `expiry-banner` |
| UX-39 announcer changes exactly twice | ExpiryBanner.test.tsx | ux39_should_ChangeAnnouncerTwiceOnly_When_MinutesTick | Jest | Record text mutations |
| UX-40 dismiss 10 does not suppress 2 | ExpiryBanner.test.tsx | ux40_should_ReshowAtTwoMinutes_When_TenMinuteDismissed | Jest | Chip stays warning |
| UX-41 command in banner equals builder output | ExpiryBanner.test.tsx | ux41_should_ExpandCommandEqualToSignInCommand_When_ShowCommandPressed | Jest | `aria-expanded`, string equality |
| UX-42 suspend refetch, "Session extended until" | ExpiryBanner.test.tsx | ux42_should_RefetchBeforeDecidingAndAnnounceExtendedOnce_When_VisibilityAfterSuspend | Jest | Two outcomes |
| UX-43 no banner for token/over 48h; scroll-padding; reduced motion | ExpiryBanner.test.tsx | ux43_should_NotRenderOrAnimate_When_TokenOver48hOrReducedMotion | Jest | `matchMedia` mocked; computed `scroll-padding` asserted in PW a11y spec |
| UX-44 401 opens alertdialog with all controls | SessionExpiredOverlay.test.tsx | ux44_should_OpenNamedAlertDialogWithFocusOnHeading_When_401OnSessionsAbc | Jest | `window.location` unchanged |
| UX-45 draft survives overlay and collapse | SessionExpiredOverlay.test.tsx + auth-token-mode.spec.ts | ux45_should_KeepOmnibarDraftInDom_When_OverlayOpensAndCollapses | Jest + PW | Draft "fix login bug" |
| UX-46 focus cycle, Escape, restore | SessionExpiredOverlay.test.tsx | ux46_should_TrapTabEscapeToBarReopenAndRestoreFocus_When_Interacting | Jest | `userEvent.tab()` loops |
| UX-47 reload once on authenticated | SessionExpiredOverlay.test.tsx | ux47_should_ReloadExactlyOnce_When_CheckAgainOrFocusFindsAuthenticated | Jest | Stub `location.reload` |
| UX-48 proxy variant | SessionExpiredOverlay.test.tsx | ux48_should_ShowWorkspaceSignInExpiredWithoutCommand_When_NonJsonStatus | Jest | Warning on discard |
| UX-49 three 401s, one overlay, one announcement | SessionExpiredOverlay.test.tsx | ux49_should_OpenOneOverlayAndAnnounceOnce_When_Three401sArrive | Jest | Counts |
| UX-50 Go to sign-in page URL | SessionExpiredOverlay.test.tsx | ux50_should_AssignLoginWithReasonExpiredAndNext_When_GoToSignInPressed | Jest | `assignLocation` spy |
| UX-51 320px scroll and 200% zoom | auth-token-mode-a11y.spec.ts + Manual | ux51_should_ScrollInternallyAt320_When_OverlayOpen | PW + Manual | PW: 320px viewport, content reachable; Manual: 200% browser text zoom with a screen reader (real zoom and AT not reproducible in Playwright) |
| UX-52 sign out flow and login h1 focus | AuthIndicator.test.tsx + page.variants.test.tsx | ux52_should_CallDoLogoutOnceCloseSocketsReplaceAndFocusH1_When_SignOut | Jest | Order asserted; login page h1 focus and notice |
| UX-53 "Signing out..." and double-activation guard | AuthIndicator.test.tsx | ux53_should_DisableItemAndSendOneRequest_When_DoubleActivated | Jest | `aria-disabled`, one call |
| UX-54 logout failure alert; second-failure sentence | AuthIndicator.test.tsx + BottomNav.test.tsx | ux54_should_ShowAlertKeepOpenAndAddFallbackOnSecondFailure_When_LogoutFails | Jest | Two failures |
| UX-55 stale tab sign out | auth-token-mode.spec.ts | ux55_should_LandOnLoginWithSameNoticeNoError_When_AlreadySignedOut | PW | Revoke in another context, then Sign out |
| UX-56 at most 2 clicks desktop, 2 taps phone | auth-token-mode.spec.ts + auth-token-mode-a11y.spec.ts | ux56_should_ReachSignOutInTwoActions_When_DesktopAndPhone | PW | Count actions at 1280 and 375 |
| UX-57 passkey button absent flag off | AddProxyPasskey.test.tsx | ux57_should_HideAddPasskeyEverywhere_When_LoginMethodsLackPasskey | Jest | `/account` and `/login` |
| UX-58 add dialog copy | AddProxyPasskey.test.tsx | ux58_should_StateHostLifetimeAndRemovalInDialog_When_FlagOnTokenSession | Jest | Hostname from `window.location` |
| UX-59 error mapping, no DOMException text | AddProxyPasskey.test.tsx | ux59_should_MapErrorsAndNeverShowRawDomException_When_BrowserFails | Jest | Three errors |
| UX-60 dialog keyboard and success focus | AddProxyPasskey.test.tsx | ux60_should_RestoreFocusOnEscapeAndFocusNewRowOnSuccess_When_Dialog | Jest | `role=status` text |
| UX-61 per-origin list and last-passkey warning | account/__tests__/page.test.tsx | ux61_should_LabelByOriginAndWarnOnLast_When_Revoking | Jest | "Older passkey (address not recorded)" label; session not ended |
| UX-62 only from Account; unsupported browser text | AddProxyPasskey.test.tsx | ux62_should_NeverAutoPopupAndShowHttpsMessage_When_UnsupportedBrowser | Jest | No button |
| UX-63 one builder across S1, S7, S8 | signInCommand.test.ts + signInCommand.shell.test.ts | ux63_should_ProduceIdenticalCommandInThreeSurfacesAndRejectHostileLabels_When_Built | Jest | String equality across surfaces; hostile table; `sh -n` |
| UX-64 axe zero AA violations, light and dark | a11y.test.tsx (jest-axe) + auth-token-mode-a11y.spec.ts | ux64_should_ReportZeroAxeViolations_When_LoginVariantsChipMenuMoreSheetBannerOverlayInBothThemes | Jest + PW | Jest per surface and theme; PW axe on real `/login`; real contrast of tokens verified by Manual look in dark theme (jsdom has no layout/computed colors, ux.md open point 4) |
| UX-65 focus-visible, 24px/44px targets | auth-token-mode-a11y.spec.ts | ux65_should_DefineFocusVisibleAndMinTargets_When_AuthControlsTabbed | PW | Computed styles and sizes for every new control |
| UX-66 no opacity dimming; 4.5:1 in busy states | auth-token-mode-a11y.spec.ts | ux66_should_KeepFullContrastText_When_CheckingAndSigningOut | PW | Computed `opacity` is 1 and color ratio >= 4.5 on both states |
| UX-67 live-region inventory; fewer than three announcements | live-regions.test.tsx + **Manual** | ux67_should_HaveOnlyListedLiveRegionsAndNoTickingText_When_12MinutePass | Jest + Manual | Jest (Task 1.3.4c): region inventory, no countdown inside. **Manual** (owner checklist check 6, Task 1.4.3c): screen-reader pass through the warning window counting announcements; AT behavior is not scriptable |
| UX-68 reduced motion | auth-token-mode-a11y.spec.ts | ux68_should_NotAnimatePositionOrSize_When_PrefersReducedMotionReduce | PW | `emulateMedia({reducedMotion:"reduce"})`, computed transition/animation |
| UX-69 no dead end for S2, S7, S8, S9 states | dead-end.test.tsx | ux69_should_ExposeEnabledActionThatChangesStateOrNavigates_When_EachStateRendered | Jest | Table-driven over every state in the four surfaces (Task 1.3.4c) |
| UX-70 paste the printed link (phone path) | page.token-mode.test.tsx + signInCommand.test.ts | ux70_should_AssignLocationWithRebuiltUrlAndRejectBadLinks_When_OpenLinkPressed | Jest | Valid link navigates once with the rebuilt URL; 8 rejected inputs navigate nowhere and show the neutral hint |
| UX-71 zero passkeys state | account/__tests__/page.test.tsx | ux71_should_ShowNoPasskeysYetAndNoEmptyList_When_FlagOnAndNoCredentials | Jest | Text, no `<ul>` |
| UX-72 removal in flight | account/__tests__/page.test.tsx | ux72_should_ShowRemovingKeepRowAndSendOnce_When_RemoveDoubleActivated | Jest | Success removes the row; failure keeps it with `role=alert` |
| UX-73 offline text | AuthIndicator.test.tsx + BottomNav.test.tsx | ux73_should_ExposeOfflineTextInNameAndPopoverAndMoreRow_When_RefreshFails | Jest | Hidden name text, popover line, More-row second line; none in a live region; cleared on success |
| UX-74 token contrast guard | web-app/src/styles/__tests__/authContrastTokens.test.ts | ux74_should_MeetAaTextAndNonTextRatios_When_LightAndDarkThemeTokensComposited | Jest (node) | Reads `theme.css.ts` literals like `overlayContrastTokens.test.ts`; verified numbers recorded in `design/ux.md` |

## Test Stack
- **Unit (Go)**: `go test` with `testing`, `httptest`, `testify` where already used in `server/auth`; injected clock (`WithClock`), injected `ListenerResolver`, manual-reader OTel meter, in-memory span recorder; every test `t.Parallel()`.
- **Unit (web)**: Jest + React Testing Library, `jest-axe`, fake timers with pinned system time, shared `makeAuthContextValue`, `@/lib/nav` mocked with `impl.memory` spread; one `@jest-environment node` file for the shell round trips.
- **Integration (Go)**: `server/server_auth_chain_test.go` (real `HostGuard` + `Auth` chain, trusted host via `SetTrustedProxyHosts`), `local_auth_test.go` composition tests on `http.NewServeMux()` for both topologies, file-backed `SessionManager`/`CredentialStore` in `t.TempDir()`.
- **E2E / UX**: Playwright + Allure in `tests/e2e/` on an isolated opt-in `requireLocalAuth` test server (ADR-005; falls back to Jest + Go chain test if `--test-mode` ignores `require_local_auth`); Phase 2 spec with CDP virtual authenticator or recorded fallback; Manual checklist for the real proxy.

## Coverage Targets and How to Measure

| Stack | Coverage command | Target |
|---|---|---|
| Go | `go test ./server/auth/... ./server/middleware/... . -coverprofile=coverage.out && go tool cover -func=coverage.out` (run through `make test`) | >=80% line on `server/auth`, new code 100% of branches in `status.go`, `cookie.go`, `safenext.go` |
| TypeScript/Jest | `cd web-app && bunx jest --coverage --coverageThreshold='{"global":{"lines":80}}' --testPathPatterns="auth|login|AuthIndicator|ExpiryBanner|SessionExpired|BottomNav|Header|account"` | >=80% line on the new files |
| E2E | `cd tests/e2e && bun run test auth-token-mode.spec.ts` (isolated server auto-managed) | All specs green; conventions check passes |

- All public service methods: happy path + error paths covered (REQ tables above).
- All external integrations (disk stores, OTel, WebAuthn library, real middleware chain): unit with doubles plus at least one integration test (rows typed Integration).
- UX acceptance criteria: each of UX-01..UX-74 has a test row or a Manual row with a reason.
- Gates that rerun with every change: `make lint` (depguard, `gochecknoglobals`, custom lints), `make gazelle` and `make registry-generate` produce no diff, `make ready-duplication-gate-web`, the full `bunx jest --no-coverage`.

## Coverage Summary and Gaps

- Requirements covered: 18/18 (REQ-1..REQ-18); success metrics covered: 5/5.
- UX criteria covered: 74/74 (Manual components only for the real-eye dark-theme focus ring, 200% zoom with AT, the screen-reader announcement count and the phone pass: UX-33, UX-51, UX-64, UX-67; all four sit in owner checklist checks 6 and 7, plan Task 1.4.3c. Numeric token contrast is now automated by UX-74).
- Manual-only items (cannot be automated): the real-proxy checks (`Host` preserved, `Secure` cookie in devtools, `navigator.credentials.create` on the proxy origin), the screen-reader and phone/320px passes (owner checklist checks 6 and 7), and the review rounds; they are in the REQ-16/REQ-17 rows and the UX rows above.
- Plan amendments this validation requires: (1) a second Playwright spec file for viewport, axe, CLS and computed-style criteria (UX-02, 10, 24, 31, 33, 35, 51, 56, 64-66, 68); (2) a docs-lint check (or reviewer checklist) for REQ-13, since no test harness for docs exists in the plan; (3) the REQ-12 rate-floor test depends on `AuthContext` exposing the refresh interval for fake timers (Task 1.2.2b).
- Risk to coverage: if Task 1.4.2a shows `--test-mode` ignores `require_local_auth`, every PW row above degrades to Jest plus the Go chain test, and UX-08, 55, 56 and the layout-only checks (UX-10, 24, 51) become Manual with that reason.
