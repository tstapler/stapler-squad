package githubrpc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"

	"connectrpc.com/connect"
	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/gen/proto/go/session/v1/sessionv1connect"
	githubpkg "github.com/tstapler/stapler-squad/github"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Compile-time check: GitHubUserService must implement the generated handler.
var _ sessionv1connect.GitHubUserServiceHandler = (*GitHubUserService)(nil)

// pendingDeviceAuth stashes the host/clientID for an in-flight device code so
// PollGitHubDeviceAuth can resolve them without the proto needing to carry
// them on every poll request.
type pendingDeviceAuth struct {
	host     string
	clientID string
}

// GitHubUserService implements the ConnectRPC GitHubUserServiceHandler.
type GitHubUserService struct {
	cache           *githubpkg.UserPRCache
	enterpriseHosts []config.GitHubEnterpriseHost

	pendingMu sync.Mutex
	pending   map[string]pendingDeviceAuth // device_code -> host/clientID

	// Nudge ports (see github_user_nudge.go). Set once at wiring time, before
	// the service serves requests; nil ports fall back to cache where it fits.
	nudge nudgeDeps

	// actions backs the session-less PR action RPCs (github_user_actions.go).
	actions prActionDeps

	funnelMu     sync.Mutex
	funnelLast   funnelCounts
	funnelLogged bool
}

// NewGitHubUserService creates a new service backed by the given cache.
func NewGitHubUserService(cache *githubpkg.UserPRCache, enterpriseHosts []config.GitHubEnterpriseHost) *GitHubUserService {
	return &GitHubUserService{
		cache:           cache,
		enterpriseHosts: enterpriseHosts,
		pending:         make(map[string]pendingDeviceAuth),
	}
}

// clientIDForHost looks up the registered OAuth App client_id for an
// enterprise host. Returns "" for github.com (StartDeviceAuth falls back to
// the default/env-var client_id in that case).
func (s *GitHubUserService) clientIDForHost(host string) string {
	if domain.IsGitHubCom(host) {
		return ""
	}
	for _, h := range s.enterpriseHosts {
		if domain.NormalizeHost(h.Host) == host {
			return h.ClientID
		}
	}
	return ""
}

// +api: github-user:list-prs
// ListUserPRs returns the current cached snapshot of open PRs.
func (s *GitHubUserService) ListUserPRs(
	ctx context.Context,
	_ *connect.Request[sessionv1.ListUserPRsRequest],
) (*connect.Response[sessionv1.ListUserPRsResponse], error) {
	authState := s.resolveAuthState(ctx)
	protoPRs := s.userPRsToProto(s.cache.GetAll())
	s.logUpNextFunnel(protoPRs)
	return connect.NewResponse(&sessionv1.ListUserPRsResponse{
		Prs:             protoPRs,
		AuthState:       authState,
		AccountStatuses: accountStatusesToProto(s.cache.AccountStatuses()),
	}), nil
}

// +api: github-user:watch-prs
// WatchUserPRs streams PR snapshot updates.
// Pattern: send initial snapshot → register callback → forward events until disconnect.
func (s *GitHubUserService) WatchUserPRs(
	ctx context.Context,
	_ *connect.Request[sessionv1.WatchUserPRsRequest],
	stream *connect.ServerStream[sessionv1.UserPREvent],
) error {
	authState := s.resolveAuthState(ctx)

	// 1. Send initial snapshot.
	initial := s.userPRsToProto(s.cache.GetAll())
	s.logUpNextFunnel(initial)
	if err := stream.Send(&sessionv1.UserPREvent{
		EventType:       "snapshot",
		Prs:             initial,
		AuthState:       authState,
		AccountStatuses: accountStatusesToProto(s.cache.AccountStatuses()),
	}); err != nil {
		return err
	}

	// 2. Register for updates via a buffered channel bridge.
	subID := fmt.Sprintf("%p-%d", &stream, time.Now().UnixNano())
	updateCh := make(chan []githubpkg.UserPR, 4)
	s.cache.Subscribe(subID, updateCh)
	defer s.cache.Unsubscribe(subID)

	// 3. Forward updates until client disconnects.
	for {
		select {
		case <-ctx.Done():
			return nil
		case prs, ok := <-updateCh:
			if !ok {
				return nil
			}
			if err := stream.Send(&sessionv1.UserPREvent{
				EventType:       "snapshot",
				Prs:             s.userPRsToProto(prs),
				AuthState:       authState,
				AccountStatuses: accountStatusesToProto(s.cache.AccountStatuses()),
			}); err != nil {
				return err
			}
		}
	}
}

// +api: github-user:get-auth-state
// GetGitHubAuthState returns the current GitHub authentication status.
func (s *GitHubUserService) GetGitHubAuthState(
	ctx context.Context,
	_ *connect.Request[sessionv1.GetGitHubAuthStateRequest],
) (*connect.Response[sessionv1.GetGitHubAuthStateResponse], error) {
	return connect.NewResponse(&sessionv1.GetGitHubAuthStateResponse{
		AuthState: s.resolveAuthState(ctx),
	}), nil
}

// +api: github-user:start-device-auth
// StartGitHubDeviceAuth initiates the GitHub Device Flow OAuth.
func (s *GitHubUserService) StartGitHubDeviceAuth(
	ctx context.Context,
	req *connect.Request[sessionv1.StartGitHubDeviceAuthRequest],
) (*connect.Response[sessionv1.StartGitHubDeviceAuthResponse], error) {
	host := domain.NormalizeHost(req.Msg.Host)
	clientID := s.clientIDForHost(host)
	da, err := githubpkg.StartDeviceAuth(ctx, host, clientID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("start device auth: %w", err))
	}

	s.pendingMu.Lock()
	s.pending[da.DeviceCode] = pendingDeviceAuth{host: host, clientID: clientID}
	s.pendingMu.Unlock()

	return connect.NewResponse(&sessionv1.StartGitHubDeviceAuthResponse{
		DeviceCode:      da.DeviceCode,
		UserCode:        da.UserCode,
		VerificationUri: da.VerificationURI,
		// #nosec G115 -- GitHub OAuth device-flow timing in seconds (typically
		// ~900s), far below int32 range.
		ExpiresIn: int32(da.ExpiresIn),
		// #nosec G115 -- see ExpiresIn above; interval is typically ~5s.
		Interval: int32(da.Interval),
	}), nil
}

// +api: github-user:poll-device-auth
// PollGitHubDeviceAuth polls GitHub's token endpoint once. The frontend calls
// this on an interval until status is COMPLETE or EXPIRED.
func (s *GitHubUserService) PollGitHubDeviceAuth(
	ctx context.Context,
	req *connect.Request[sessionv1.PollGitHubDeviceAuthRequest],
) (*connect.Response[sessionv1.PollGitHubDeviceAuthResponse], error) {
	if req.Msg.DeviceCode == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("device_code is required"))
	}

	s.pendingMu.Lock()
	pend, ok := s.pending[req.Msg.DeviceCode]
	s.pendingMu.Unlock()
	if !ok {
		// Unknown device_code (e.g. server restarted mid-flow) — fall back to github.com.
		pend = pendingDeviceAuth{host: domain.NormalizeHost(""), clientID: ""}
	}

	token, err := githubpkg.PollDeviceAuth(ctx, pend.host, pend.clientID, req.Msg.DeviceCode)
	if err == nil {
		s.pendingMu.Lock()
		delete(s.pending, req.Msg.DeviceCode)
		s.pendingMu.Unlock()

		// Discover the username and store per-account in the keychain.
		if storeErr := githubpkg.StoreTokenForDiscoveredUser(ctx, pend.host, token); storeErr != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("store token in keychain: %w", storeErr))
		}
		s.cache.InvalidateLoginCache()
		_ = s.cache.Refresh(ctx)
		return connect.NewResponse(&sessionv1.PollGitHubDeviceAuthResponse{
			Status:    sessionv1.DeviceAuthStatus_DEVICE_AUTH_STATUS_COMPLETE,
			AuthState: s.resolveAuthState(ctx),
		}), nil
	}

	if errors.Is(err, githubpkg.ErrAuthorizationPending) {
		return connect.NewResponse(&sessionv1.PollGitHubDeviceAuthResponse{
			Status: sessionv1.DeviceAuthStatus_DEVICE_AUTH_STATUS_PENDING,
		}), nil
	}
	if errors.Is(err, githubpkg.ErrDeviceFlowExpired) {
		s.pendingMu.Lock()
		delete(s.pending, req.Msg.DeviceCode)
		s.pendingMu.Unlock()
		return connect.NewResponse(&sessionv1.PollGitHubDeviceAuthResponse{
			Status: sessionv1.DeviceAuthStatus_DEVICE_AUTH_STATUS_EXPIRED,
		}), nil
	}
	return connect.NewResponse(&sessionv1.PollGitHubDeviceAuthResponse{
		Status: sessionv1.DeviceAuthStatus_DEVICE_AUTH_STATUS_ERROR,
		Error:  err.Error(),
	}), nil
}

// +api: github-user:revoke-token
// RevokeGitHubToken removes a per-account keychain token (or the legacy slot) and resets auth state.
func (s *GitHubUserService) RevokeGitHubToken(
	ctx context.Context,
	req *connect.Request[sessionv1.RevokeGitHubTokenRequest],
) (*connect.Response[sessionv1.RevokeGitHubTokenResponse], error) {
	if req.Msg.Username != "" {
		_ = githubpkg.DeleteKeychainTokenForAccount(req.Msg.Host, req.Msg.Username)
	} else {
		_ = githubpkg.DeleteKeychainToken()
	}
	s.cache.InvalidateLoginCache()
	_ = s.cache.Refresh(ctx)
	return connect.NewResponse(&sessionv1.RevokeGitHubTokenResponse{}), nil
}

// +api: github-user:list-accounts
// ListGitHubAccounts returns all connected GitHub accounts.
func (s *GitHubUserService) ListGitHubAccounts(
	_ context.Context,
	_ *connect.Request[sessionv1.ListGitHubAccountsRequest],
) (*connect.Response[sessionv1.ListGitHubAccountsResponse], error) {
	accounts := s.buildAccountList()

	// EnterpriseHosts drives the omnibar's GHE URL detector, so it must reflect
	// every host the user has ever linked — not just hosts with a statically
	// configured OAuth App (s.enterpriseHosts), which omits hosts added via
	// AddGitHubAccountWithToken/AddGitHubAccountFromCLI (e.g. gh CLI import)
	// since those never touch s.enterpriseHosts. It's sourced from the
	// persisted keychain account index (ListKeychainAccounts), NOT from
	// s.cache.GetCachedAccounts()/buildAccountList(): that cache is gated on a
	// live, network-dependent revalidation of every token (see
	// UserPRCache.resolveAllLogins) that silently drops an account on any
	// transient failure to reach its host — very plausible for a
	// VPN/corp-network-gated GHES host — which would otherwise make the
	// omnibar detector flicker in and out for an account that is, from the
	// user's perspective, still linked.
	keychainAccounts := githubpkg.ListKeychainAccounts()
	seen := make(map[string]bool, len(s.enterpriseHosts)+len(keychainAccounts))
	hosts := make([]string, 0, len(s.enterpriseHosts)+len(keychainAccounts))
	addHost := func(host string) {
		host = domain.NormalizeHost(host)
		if host == "" || domain.IsGitHubCom(host) || seen[host] {
			return
		}
		seen[host] = true
		hosts = append(hosts, host)
	}
	for _, h := range s.enterpriseHosts {
		addHost(h.Host)
	}
	for _, a := range keychainAccounts {
		addHost(a.Host)
	}
	return connect.NewResponse(&sessionv1.ListGitHubAccountsResponse{
		Accounts:        accounts,
		EnterpriseHosts: hosts,
	}), nil
}

// +api: github-user:add-account-with-token
// AddGitHubAccountWithToken validates a personal access token against the
// host's /user endpoint and stores it in the keychain on success. Use this
// for hosts that don't support OAuth Device Flow (e.g. some GHES instances).
func (s *GitHubUserService) AddGitHubAccountWithToken(
	ctx context.Context,
	req *connect.Request[sessionv1.AddGitHubAccountWithTokenRequest],
) (*connect.Response[sessionv1.AddGitHubAccountWithTokenResponse], error) {
	token := strings.TrimSpace(req.Msg.Token)
	if token == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("token is required"))
	}
	host := domain.NormalizeHost(req.Msg.Host)

	// User-initiated: must not be shed by the background-headroom gate.
	login, err := githubpkg.GetCurrentUserLoginWithToken(githubpkg.WithGitHubCallOrigin(ctx, githubpkg.OriginInteractive), host, token)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("validate token: %w", err))
	}
	if login == "" {
		// CodePermissionDenied, not CodeUnauthenticated: the latter triggers the
		// frontend's global session-expired redirect to /login (createAuthInterceptor
		// in web-app/src/lib/config.ts), which would yank the user off this form
		// instead of showing the inline "token rejected" error.
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("token was rejected — check the token and host"))
	}
	if err := githubpkg.SetKeychainTokenForAccount(host, login, token); err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("store token: %w", err))
	}

	s.cache.InvalidateLoginCache()
	_ = s.cache.Refresh(ctx)
	return connect.NewResponse(&sessionv1.AddGitHubAccountWithTokenResponse{
		AuthState: s.resolveAuthState(ctx),
	}), nil
}

// +api: github-user:list-cli-hosts
// ListGitHubCLIHosts discovers hosts the local gh CLI is already
// authenticated to, so the UI can offer one-click imports.
func (s *GitHubUserService) ListGitHubCLIHosts(
	_ context.Context,
	_ *connect.Request[sessionv1.ListGitHubCLIHostsRequest],
) (*connect.Response[sessionv1.ListGitHubCLIHostsResponse], error) {
	cliHosts, err := githubpkg.ListCLIHosts()
	if err != nil {
		return connect.NewResponse(&sessionv1.ListGitHubCLIHostsResponse{
			GhAvailable: false,
		}), nil
	}

	connected := make(map[string]bool)
	for _, a := range s.cache.GetCachedAccounts() {
		connected[domain.NormalizeHost(a.Host)+"|"+a.Login] = true
	}

	hosts := make([]*sessionv1.GitHubCLIHost, 0, len(cliHosts))
	for _, h := range cliHosts {
		hosts = append(hosts, &sessionv1.GitHubCLIHost{
			Host:         h.Host,
			Username:     h.Username,
			AlreadyAdded: connected[h.Host+"|"+h.Username],
		})
	}
	return connect.NewResponse(&sessionv1.ListGitHubCLIHostsResponse{
		Hosts:       hosts,
		GhAvailable: true,
	}), nil
}

// minPlausibleTokenLen is below every real GitHub token format (ghp_/gho_/github_pat_ and 40-hex legacy).
const minPlausibleTokenLen = 20

// +api: github-user:add-account-from-cli
// AddGitHubAccountFromCLI fetches the token gh CLI already holds for a host
// (discovered via ListGitHubCLIHosts), validates it, and stores it in the
// keychain — same outcome as AddGitHubAccountWithToken without manual paste.
func (s *GitHubUserService) AddGitHubAccountFromCLI(
	ctx context.Context,
	req *connect.Request[sessionv1.AddGitHubAccountFromCLIRequest],
) (*connect.Response[sessionv1.AddGitHubAccountWithTokenResponse], error) {
	host := domain.NormalizeHost(req.Msg.Host)

	token, err := githubpkg.GetCLIToken(ctx, host)
	if err != nil || token == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("gh CLI has no token for %s: %w", host, err))
	}

	// User-initiated: must not be shed by the background-headroom gate.
	// A managed gh build can hand out a short placeholder instead of a real
	// credential; sending it just earns a gateway 403, so fail with the real reason.
	if len(token) < minPlausibleTokenLen {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("gh CLI returned a placeholder, not a usable token, for %s — paste a personal access token instead", host))
	}

	login, err := githubpkg.GetCurrentUserLoginWithToken(githubpkg.WithGitHubCallOrigin(ctx, githubpkg.OriginInteractive), host, token)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("validate token: %w", err))
	}
	if login == "" {
		// CodePermissionDenied, not CodeUnauthenticated: see AddGitHubAccountWithToken.
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("gh CLI token was rejected by the host"))
	}
	if err := githubpkg.SetKeychainTokenForAccount(host, login, token); err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("store token: %w", err))
	}

	s.cache.InvalidateLoginCache()
	_ = s.cache.Refresh(ctx)
	return connect.NewResponse(&sessionv1.AddGitHubAccountWithTokenResponse{
		AuthState: s.resolveAuthState(ctx),
	}), nil
}

// resolveAuthState returns the current GitHub auth state from the cache.
// No network call is made; it reads the logins stored by the background fetch.
func (s *GitHubUserService) resolveAuthState(_ context.Context) *sessionv1.GitHubAuthState {
	logins := s.cache.GetCachedLogins()
	if len(logins) == 0 {
		return &sessionv1.GitHubAuthState{
			Available:    false,
			ErrorMessage: "GitHub authentication not yet resolved",
		}
	}
	return &sessionv1.GitHubAuthState{
		Available: true,
		Username:  logins[0],
		Accounts:  s.buildAccountList(),
	}
}

func (s *GitHubUserService) buildAccountList() []*sessionv1.GitHubAccount {
	cached := s.cache.GetCachedAccounts()
	accounts := make([]*sessionv1.GitHubAccount, 0, len(cached))
	for _, a := range cached {
		isEnv := a.Login == "env:GITHUB_TOKEN" || a.Login == "env:GH_TOKEN"
		accounts = append(accounts, &sessionv1.GitHubAccount{
			Username:   a.Login,
			IsEnvToken: isEnv,
			Host:       a.Host,
		})
	}
	return accounts
}

// userPRsToProto converts a slice of UserPR to proto messages.
func userPRsToProto(prs []githubpkg.UserPR) []*sessionv1.UserPR {
	if len(prs) == 0 {
		return nil
	}
	out := make([]*sessionv1.UserPR, len(prs))
	for i, pr := range prs {
		p := &sessionv1.UserPR{
			Owner: pr.Owner,
			Repo:  pr.Repo,
			// #nosec G115 -- pr.Number is a GitHub PR number, far below int32 range.
			Number:          int32(pr.Number),
			Title:           pr.Title,
			HtmlUrl:         pr.URL,
			State:           pr.State,
			HeadRef:         pr.HeadRef,
			BaseRef:         pr.BaseRef,
			IsDraft:         pr.IsDraft,
			CheckConclusion: pr.CheckConclusion,
			// #nosec G115 -- review counts for a single PR, bounded by realistic
			// reviewer counts, far below int32 range.
			ApprovedCount: int32(pr.ApprovedCount),
			// #nosec G115 -- see ApprovedCount above.
			ChangesReqCount:   int32(pr.ChangesReqCount),
			SessionIds:        pr.SessionIDs,
			LocalWorktreePath: pr.LocalWorktreePath,

			FailingChecks:              failingChecksToProto(pr.FailingChecks),
			HasMergeConflict:           pr.HasMergeConflict,
			DetailsLoaded:              pr.DetailsLoaded,
			Host:                       defaultHostIfEmpty(pr.Host),
			AccountLogin:               pr.AccountLogin,
			UnresolvedThreadsTruncated: pr.UnresolvedThreadsTruncated,

			NodeId:                  pr.NodeID,
			Body:                    pr.Body,
			Labels:                  pr.Labels,
			Additions:               int32(pr.Additions),    // #nosec G115 -- GitHub line counts, far below int32 range.
			Deletions:               int32(pr.Deletions),    // #nosec G115 -- see Additions.
			ChangedFiles:            int32(pr.ChangedFiles), // #nosec G115 -- GitHub caps a PR at 3000 files.
			RequestedReviewerLogins: pr.RequestedReviewerLogins,
		}
		p.LinkedSessions = linkedSessionsToProto(pr.LinkedSessions)
		if pr.UnresolvedThreadCount != nil {
			// #nosec G115 -- capped at 50 by the poll query.
			n := int32(*pr.UnresolvedThreadCount)
			p.UnresolvedThreadCount = &n
		}
		if !pr.UpdatedAt.IsZero() {
			p.UpdatedAt = timestamppb.New(pr.UpdatedAt)
		}
		if !pr.ClosedAt.IsZero() {
			p.ClosedAt = timestamppb.New(pr.ClosedAt)
		}
		if !pr.MergedAt.IsZero() {
			p.MergedAt = timestamppb.New(pr.MergedAt)
		}
		out[i] = p
	}
	return out
}

func linkedSessionsToProto(ls []githubpkg.LinkedSession) []*sessionv1.LinkedSession {
	if len(ls) == 0 {
		return nil
	}
	out := make([]*sessionv1.LinkedSession, len(ls))
	for i, l := range ls {
		p := &sessionv1.LinkedSession{SessionId: l.SessionID, Status: linkedSessionStatusToProto(l.Status)}
		if !l.LastActiveAt.IsZero() {
			p.LastActiveAt = timestamppb.New(l.LastActiveAt)
		}
		out[i] = p
	}
	return out
}

func linkedSessionStatusToProto(s githubpkg.LinkedSessionStatus) sessionv1.LinkedSessionStatus {
	switch s {
	case githubpkg.LinkedSessionRunning:
		return sessionv1.LinkedSessionStatus_LINKED_SESSION_STATUS_RUNNING
	case githubpkg.LinkedSessionPaused:
		return sessionv1.LinkedSessionStatus_LINKED_SESSION_STATUS_PAUSED
	case githubpkg.LinkedSessionStopped:
		return sessionv1.LinkedSessionStatus_LINKED_SESSION_STATUS_STOPPED
	default:
		return sessionv1.LinkedSessionStatus_LINKED_SESSION_STATUS_UNSPECIFIED
	}
}

func defaultHostIfEmpty(host string) string {
	if host == "" {
		return "github.com"
	}
	return host
}

func failingChecksToProto(checks []githubpkg.FailingCheck) []*sessionv1.FailingCheck {
	if len(checks) == 0 {
		return nil
	}
	out := make([]*sessionv1.FailingCheck, len(checks))
	for i, c := range checks {
		out[i] = &sessionv1.FailingCheck{Name: c.Name, Url: c.URL, Conclusion: c.Conclusion}
	}
	return out
}

func accountStatusesToProto(statuses []githubpkg.AccountPollStatus) []*sessionv1.AccountPollStatus {
	if len(statuses) == 0 {
		return nil
	}
	out := make([]*sessionv1.AccountPollStatus, len(statuses))
	for i, st := range statuses {
		var state sessionv1.AccountPollState
		switch st.State {
		case githubpkg.AccountPollOK:
			state = sessionv1.AccountPollState_ACCOUNT_POLL_STATE_OK
		case githubpkg.AccountPollUnauthorized:
			state = sessionv1.AccountPollState_ACCOUNT_POLL_STATE_UNAUTHORIZED
		case githubpkg.AccountPollRateLimited:
			state = sessionv1.AccountPollState_ACCOUNT_POLL_STATE_RATE_LIMITED
		case githubpkg.AccountPollError:
			state = sessionv1.AccountPollState_ACCOUNT_POLL_STATE_ERROR
		}
		out[i] = &sessionv1.AccountPollStatus{
			Host:         defaultHostIfEmpty(st.Host),
			AccountLogin: st.AccountLogin,
			State:        state,
			Detail:       st.Detail,
		}
	}
	return out
}
