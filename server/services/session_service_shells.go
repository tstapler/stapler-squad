package services

// session_service_shells.go — ConnectRPC handlers for the custom-shell RPCs:
// SpawnShell, StopShell, RestartShell, ListShells, DeleteShell.
//
// All handlers follow the same pattern:
//  1. Validate required fields.
//  2. Resolve the session title (FindLiveInstance accepts a title).
//  3. Look up the live Instance via FindLiveInstance.
//  4. Delegate to the instance's shells component (session/shells).
//  5. Convert Go types to proto types and return the response.

import (
	"context"
	"fmt"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/shells"
)

// deleteShellStopBudget is how long DeleteSession waits for a session's shells to stop. The stop
// goes on in the background past it.
const deleteShellStopBudget = 300 * time.Millisecond

// stopShellsBeforeDelete stops the shells of the session being deleted before its row goes. A
// live session stops its own; one the poller no longer holds (for example after a restart) is
// rebuilt from its stored record so that its persisted shells are found and closed too. The
// session's own tmux kill (killTmuxSessionByTitle) does not reach its sibling shell sessions.
func (s *SessionService) stopShellsBeforeDelete(liveInst *instance.Instance, stored domain.InstanceData) {
	if liveInst != nil {
		liveInst.StopShellsWithin(deleteShellStopBudget)
		return
	}
	if s.concStorage == nil {
		return
	}
	s.stopStoredShells(stored, instance.FromInstanceDataDeferred, s.concStorage.ShellRepository(), deleteShellStopBudget)
}

// stopStoredShells rebuilds a session from its stored record and stops its shells, waiting at
// most budget. The persisted rows are read first and waited for without the budget (DeleteSession
// waits on the database anyway, and a slow read under writer contention is common), because they
// are found through the session's row: a rebuild that outlasts the budget (it stats the worktree
// and probes tmux) finishes the stop in the background, and by then the delete may have removed it.
// The rebuild starts no session (deferred) and its changes stay on the throwaway instance. Its
// probes can outlive the budget, and are not cancelled.
func (s *SessionService) stopStoredShells(stored domain.InstanceData, build func(domain.InstanceData) (*instance.Instance, error), repo shells.ShellRepository, budget time.Duration) {
	if stored.Title == "" {
		return
	}
	rows, listErr := repo.ListShellsForSession(context.Background(), stored.Title, stored.UUID)
	if listErr != nil {
		log.Warn("could not list a stored session's shells before its delete", "session", stored.Title, "err", listErr)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		shadow, err := build(stored)
		if err != nil {
			log.Warn("could not rebuild session to stop its shells", "session", stored.Title, "err", err)
			return
		}
		shadow.Shells().SetShellRepository(repo)
		if listErr == nil {
			shadow.Shells().UseListedForStop(context.Background(), runningShells(rows), shells.FreshGeneration)
		}
		shadow.Shells().StopAll(context.Background())
	}()
	select {
	case <-done:
	case <-time.After(budget):
		log.Warn("timed out stopping a stored session's shells; the stop finishes in the background", "session", stored.Title)
	}
}

func runningShells(rows []domain.ShellData) []domain.ShellData {
	var running []domain.ShellData
	for _, row := range rows {
		if row.Status == string(shells.ShellStatusRunning) {
			running = append(running, row)
		}
	}
	return running
}

// goShellStatusToProto maps the Go-side ShellStatus string constant to the proto enum.
func goShellStatusToProto(s shells.ShellStatus) sessionv1.ShellStatus {
	switch s {
	case shells.ShellStatusRunning:
		return sessionv1.ShellStatus_SHELL_STATUS_RUNNING
	case shells.ShellStatusStopped:
		return sessionv1.ShellStatus_SHELL_STATUS_STOPPED
	case shells.ShellStatusError:
		return sessionv1.ShellStatus_SHELL_STATUS_ERROR
	default:
		return sessionv1.ShellStatus_SHELL_STATUS_UNSPECIFIED
	}
}

// shellToProto converts an in-memory session.Shell to the proto Shell message.
func shellToProto(sh *shells.Shell) *sessionv1.Shell {
	if sh == nil {
		return nil
	}
	p := &sessionv1.Shell{
		Id:         sh.ID,
		Name:       sh.Name,
		Command:    sh.Command,
		WorkingDir: sh.WorkingDir,
		Status:     goShellStatusToProto(sh.Status),
		ExitCode:   int32(sh.ExitCode),   //#nosec G115 -- POSIX process exit code, always small
		OrderIndex: int32(sh.OrderIndex), //#nosec G115 -- position within a session's shell list, always small
	}
	if !sh.StartedAt.IsZero() {
		p.StartedAt = timestamppb.New(sh.StartedAt)
	}
	return p
}

// resolveSessionTitle resolves a session title from the supplied session_id.
// session_id may be a Title or a UUID; we scan instance data to find the canonical title.
// Returns (title, nil) on success or (_, connect.Error) on failure.
func (s *SessionService) resolveSessionTitle(sessionID string) (string, error) {
	// A session deleted from storage but still polled resolves until the poller
	// drops it; that is acceptable for these shell RPCs.
	// Live instances are authoritative and in memory; skipping the full-table
	// ListInstanceData read keeps polled shell RPCs off the single SQLite writer
	// queue (ListShells p50 was ~750ms from DB contention, not handler work).
	if inst := s.FindLiveInstance(sessionID); inst != nil {
		if snap := inst.Snapshot(); snap.Title == sessionID || snap.UUID == sessionID {
			return snap.Title, nil
		}
	}
	dataSlice, err := s.storage.ListInstanceData()
	if err != nil {
		return "", connect.NewError(connect.CodeInternal, fmt.Errorf("failed to list sessions: %w", err))
	}
	for _, d := range dataSlice {
		if d.Title == sessionID || d.UUID == sessionID {
			return d.Title, nil
		}
	}
	return "", connect.NewError(connect.CodeNotFound, fmt.Errorf("session not found: %s", sessionID))
}

// SpawnShell creates and starts a new custom shell attached to a session.
// +api: SpawnShell
func (s *SessionService) SpawnShell(
	ctx context.Context,
	req *connect.Request[sessionv1.SpawnShellRequest],
) (*connect.Response[sessionv1.SpawnShellResponse], error) {
	if req.Msg.SessionId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("session_id is required"))
	}

	title, err := s.resolveSessionTitle(req.Msg.SessionId)
	if err != nil {
		return nil, err
	}

	inst := s.FindLiveInstance(title)
	if inst == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("session %q is not running", req.Msg.SessionId))
	}

	if _, err := access.AccessForUnary(inst, s.guards).Writer(nil); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("session %q is a background session and is read-only: %w", req.Msg.SessionId, err))
	}

	shell, spawnErr := inst.Shells().SpawnShell(ctx, shells.SpawnShellRequest{
		Name:       req.Msg.Name,
		Command:    req.Msg.Command,
		WorkingDir: req.Msg.WorkingDir,
	})
	if spawnErr != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("SpawnShell failed: %w", spawnErr))
	}

	// Stamp StartedAt if not set (defensive; SpawnShell always sets it).
	if shell.StartedAt.IsZero() {
		shell.StartedAt = time.Now()
	}

	return connect.NewResponse(&sessionv1.SpawnShellResponse{
		Shell: shellToProto(shell),
	}), nil
}

// StopShell stops a running custom shell.
func (s *SessionService) StopShell(
	ctx context.Context,
	req *connect.Request[sessionv1.StopShellRequest],
) (*connect.Response[sessionv1.StopShellResponse], error) {
	if req.Msg.SessionId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("session_id is required"))
	}
	if req.Msg.ShellId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("shell_id is required"))
	}

	title, err := s.resolveSessionTitle(req.Msg.SessionId)
	if err != nil {
		return nil, err
	}

	inst := s.FindLiveInstance(title)
	if inst == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("session %q is not running", req.Msg.SessionId))
	}

	// Capture the shell's tmux session name before stopping so a stale streamer
	// for it can be evicted below; StopShell doesn't return this itself.
	tmuxSessionName, hasTmuxName := inst.Shells().GetShellTmuxSessionName(req.Msg.ShellId)

	if stopErr := inst.Shells().StopShell(ctx, req.Msg.ShellId); stopErr != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("StopShell failed: %w", stopErr))
	}

	// Evict this shell's ExternalTmuxStreamer so a reopened shell with the same ID
	// gets a fresh streamer instead of replaying a degraded/stale one indefinitely.
	if hasTmuxName && s.tmuxStreamerManager != nil {
		s.tmuxStreamerManager.Remove(tmuxSessionName)
	}

	return connect.NewResponse(&sessionv1.StopShellResponse{
		Success: true,
		Message: fmt.Sprintf("Shell %q stopped", req.Msg.ShellId),
	}), nil
}

// RestartShell stops a shell (if running) and relaunches it with the same command.
func (s *SessionService) RestartShell(
	ctx context.Context,
	req *connect.Request[sessionv1.RestartShellRequest],
) (*connect.Response[sessionv1.RestartShellResponse], error) {
	if req.Msg.SessionId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("session_id is required"))
	}
	if req.Msg.ShellId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("shell_id is required"))
	}

	title, err := s.resolveSessionTitle(req.Msg.SessionId)
	if err != nil {
		return nil, err
	}

	inst := s.FindLiveInstance(title)
	if inst == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("session %q is not running", req.Msg.SessionId))
	}

	if _, err := access.AccessForUnary(inst, s.guards).Writer(nil); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("session %q is a background session and is read-only: %w", req.Msg.SessionId, err))
	}

	// shellTmuxSessionName is deterministic per shell ID, so RestartShell reuses the
	// same tmux session name — evict any existing streamer first so the new session
	// gets a fresh one rather than a streamer still caching content from before the restart.
	tmuxSessionName, hasTmuxName := inst.Shells().GetShellTmuxSessionName(req.Msg.ShellId)
	if hasTmuxName && s.tmuxStreamerManager != nil {
		s.tmuxStreamerManager.Remove(tmuxSessionName)
	}

	if restartErr := inst.Shells().RestartShell(ctx, req.Msg.ShellId); restartErr != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("RestartShell failed: %w", restartErr))
	}

	return connect.NewResponse(&sessionv1.RestartShellResponse{
		Success: true,
		Message: fmt.Sprintf("Shell %q restarted", req.Msg.ShellId),
	}), nil
}

// ListShells returns all custom shells for a session, sorted by order_index.
func (s *SessionService) ListShells(
	ctx context.Context,
	req *connect.Request[sessionv1.ListShellsRequest],
) (*connect.Response[sessionv1.ListShellsResponse], error) {
	if req.Msg.SessionId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("session_id is required"))
	}

	title, err := s.resolveSessionTitle(req.Msg.SessionId)
	if err != nil {
		return nil, err
	}

	inst := s.FindLiveInstance(title)
	if inst == nil {
		// Session exists in storage but has no live instance — return empty list rather than
		// an error, because the frontend polls this on load before the session is fully running.
		return connect.NewResponse(&sessionv1.ListShellsResponse{
			Shells: []*sessionv1.Shell{},
		}), nil
	}

	goShells := inst.Shells().ListShellsInMemory()
	protoShells := make([]*sessionv1.Shell, 0, len(goShells))
	for _, sh := range goShells {
		protoShells = append(protoShells, shellToProto(sh))
	}

	return connect.NewResponse(&sessionv1.ListShellsResponse{
		Shells: protoShells,
	}), nil
}

// DeleteShell stops a shell and removes it from storage.
func (s *SessionService) DeleteShell(
	ctx context.Context,
	req *connect.Request[sessionv1.DeleteShellRequest],
) (*connect.Response[sessionv1.DeleteShellResponse], error) {
	if req.Msg.SessionId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("session_id is required"))
	}
	if req.Msg.ShellId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("shell_id is required"))
	}

	title, err := s.resolveSessionTitle(req.Msg.SessionId)
	if err != nil {
		return nil, err
	}

	inst := s.FindLiveInstance(title)
	if inst == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("session %q is not running", req.Msg.SessionId))
	}

	tmuxSessionName, hasTmuxName := inst.Shells().GetShellTmuxSessionName(req.Msg.ShellId)

	if delErr := inst.Shells().DeleteShell(ctx, req.Msg.ShellId); delErr != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("DeleteShell failed: %w", delErr))
	}

	if hasTmuxName && s.tmuxStreamerManager != nil {
		s.tmuxStreamerManager.Remove(tmuxSessionName)
	}

	return connect.NewResponse(&sessionv1.DeleteShellResponse{
		Success: true,
		Message: fmt.Sprintf("Shell %q deleted", req.Msg.ShellId),
	}), nil
}
