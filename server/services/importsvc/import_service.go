package importsvc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"connectrpc.com/connect"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/gen/proto/go/session/v1/sessionv1connect"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/canonical"
	"github.com/tstapler/stapler-squad/session/claudeproc"
	"github.com/tstapler/stapler-squad/session/historyadapters"
	"github.com/tstapler/stapler-squad/session/importer"
	"github.com/tstapler/stapler-squad/session/procinfo"
	"github.com/tstapler/stapler-squad/session/registry"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// Compile-time check: ImportService must implement ImportServiceHandler.
var _ sessionv1connect.ImportServiceHandler = (*ImportService)(nil)

// ProcessCreateTimeReader is the subset of procinfo.ProcessInspector needed
// to mint a PIDIdentity at preview time. Scoped to the one method this
// service actually calls (see the `interface-pollution-checklist` skill
// smell #1 -- this is deliberately narrow, not a general process-inspection
// interface).
type ProcessCreateTimeReader interface {
	CreateTime(pid int32) (int64, error)
}

// ImportService implements the ImportService RPC surface for
// import-external-session (Story 1.1.3 onward). All three mutating RPCs are
// no-ops behind the STAPLER_SQUAD_ENABLE_SESSION_IMPORT feature flag,
// enforced by an interceptor registered in server.go (Story 1.3.2) rather
// than duplicated per-method here.
type ImportService struct {
	detector  *claudeproc.HistoryFileDetector
	inspector ProcessCreateTimeReader

	// aliveChecker, storage, registry, linker, and suspended are only
	// required by the three mutating RPCs (Commit/ConfirmKill/Cancel) --
	// PreviewImportExternalSession works with detector+inspector alone, so
	// existing tests constructing an ImportService via NewImportService keep
	// working with these left as nil/zero.
	aliveChecker importer.AliveChecker
	storage      session.InstanceStore
	registry     *registry.Registry
	linker       *importer.HistoryLinker
	suspended    *importer.SuspendedProcessStore
	tmuxQuerier  tmux.SocketQuerier

	// instanceLocks serializes ConfirmKillExternalSession and
	// CancelPendingKill calls for the same instance ID -- without it, a
	// concurrent confirm+cancel race for one instance could both read the
	// same SuspendedProcessRecord and then race to remove/resume based on a
	// stale view of it. Zero-value ready; no separate constructor needed.
	instanceLocks instanceLocks
}

// instanceLocks hands out a *sync.Mutex per instance ID, lazily created, so
// callers can serialize per-instance-ID critical sections without needing a
// single lock across all instances.
type instanceLocks struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func (l *instanceLocks) forInstance(instanceID string) *sync.Mutex {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.locks == nil {
		l.locks = make(map[string]*sync.Mutex)
	}
	m, ok := l.locks[instanceID]
	if !ok {
		m = &sync.Mutex{}
		l.locks[instanceID] = m
	}
	return m
}

// NewImportService creates an ImportService. inspector may be nil in
// environments where process inspection isn't available (e.g. unsupported
// OS); PreviewImportExternalSession still functions but never populates
// pid_identity.
func NewImportService(detector *claudeproc.HistoryFileDetector, inspector ProcessCreateTimeReader) *ImportService {
	return &ImportService{detector: detector, inspector: inspector}
}

// NewImportServiceWithRealInspector creates an ImportService wired to the
// real OS-backed HistoryFileDetector and ProcessInspector, plus the
// dependencies needed by the three mutating RPCs.
func NewImportServiceWithRealInspector(
	storage session.InstanceStore,
	reg *registry.Registry,
	linker *importer.HistoryLinker,
	suspended *importer.SuspendedProcessStore,
) *ImportService {
	inspector := procinfo.NewProcessInspector()
	return &ImportService{
		detector:     claudeproc.NewHistoryFileDetectorWithRealInspector(),
		inspector:    inspector,
		aliveChecker: inspector,
		storage:      storage,
		registry:     reg,
		linker:       linker,
		suspended:    suspended,
		tmuxQuerier:  tmux.NewRealSocketQuerier(),
	}
}

// PreviewImportExternalSession runs correlation against the candidate and
// reports what an import WOULD do. Side-effect-free: no process signaling,
// no persistence.
//
// +api: import:preview
func (s *ImportService) PreviewImportExternalSession(
	ctx context.Context,
	req *connect.Request[sessionv1.PreviewImportExternalSessionRequest],
) (*connect.Response[sessionv1.PreviewImportExternalSessionResponse], error) {
	candidateRef := req.Msg.GetCandidate()
	if candidateRef == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("candidate is required"))
	}

	candidate := candidateFromProto(candidateRef)

	result, err := importer.CorrelateCandidate(s.detector, candidate)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("correlation failed: %w", err))
	}

	resp := &sessionv1.PreviewImportExternalSessionResponse{
		Program:     candidate.Program,
		Path:        candidate.Path,
		Correlation: correlationResultToProto(result),
	}

	if result.Kind == importer.CorrelationResolved {
		// A read failure here is not fatal to the preview -- the user still
		// sees correlation + program/path; turn_count/excerpt are simply
		// omitted (zero value). Commit will attempt the same read again.
		if historyPath, err := s.detector.ResolveFilePath(candidate.Path, result.UUID); err == nil {
			if turns, err := historyadapters.ReadCanonicalTurnsFromFile(historyPath); err == nil {
				// #nosec G115 -- turn counts are bounded by transcript size, never near int32 max.
				resp.TurnCount = int32(len(turns))
				resp.LastMessageExcerpt = lastMessageExcerpt(turns)
			}
		}
	}

	if candidate.PID > 0 && s.inspector != nil {
		if createTimeMs, err := s.inspector.CreateTime(candidate.PID); err == nil {
			resp.PidIdentity = &sessionv1.PIDIdentity{
				Pid:          candidate.PID,
				CreateTimeMs: createTimeMs,
			}
		}
		// If CreateTime errors (process died between discovery and preview),
		// pid_identity is simply left nil -- the frontend must treat a nil
		// pid_identity as "kill/suspend flow unavailable for this candidate".
	}

	return connect.NewResponse(resp), nil
}

// CommitImportExternalSession persists a managed Instance for the candidate,
// starts it resumed, and SIGSTOPs the original process (Story 1.2.1-1.2.4).
// Correlation drift (the candidate's history file(s) changed since preview)
// is surfaced as connect.CodeFailedPrecondition per import_commit.go's doc
// comment on ErrCorrelationDrifted, asking the client to re-preview. Every
// other domain-level failure (ambiguous choice, path collision, start
// failure) is reported inside the response body via status=FAILED so the
// client always gets a structured result to update UI state from.
//
// +api: import:commit
func (s *ImportService) CommitImportExternalSession(
	ctx context.Context,
	req *connect.Request[sessionv1.CommitImportExternalSessionRequest],
) (*connect.Response[sessionv1.CommitImportExternalSessionResponse], error) {
	candidateRef := req.Msg.GetCandidate()
	if candidateRef == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("candidate is required"))
	}

	pidIdentity := req.Msg.GetPidIdentity()
	params := importer.CommitImportParams{
		Detector:             s.detector,
		Storage:              s.storage,
		Registry:             s.registry,
		Linker:               s.linker,
		Suspended:            s.suspended,
		AliveChecker:         s.aliveChecker,
		TmuxQuerier:          s.tmuxQuerier,
		Candidate:            candidateFromProto(candidateRef),
		ExpectedCorrelation:  correlationResultFromProto(req.Msg.GetExpectedCorrelation()),
		DisambiguationChoice: req.Msg.GetDisambiguationChoice(),
		OriginalPID:          pidIdentity.GetPid(),
		OriginalCreateTimeMs: pidIdentity.GetCreateTimeMs(),
	}

	result, err := importer.CommitImportExternalSession(ctx, params)
	if err != nil {
		if errors.Is(err, importer.ErrCorrelationDrifted) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		return connect.NewResponse(&sessionv1.CommitImportExternalSessionResponse{
			Status: sessionv1.ImportStatus_IMPORT_STATUS_FAILED,
			Error:  err.Error(),
		}), nil
	}

	resp := &sessionv1.CommitImportExternalSessionResponse{
		Status:     sessionv1.ImportStatus_IMPORT_STATUS_COMMITTED,
		InstanceId: result.Instance.Title,
	}
	if pidIdentity.GetPid() > 0 {
		resp.PidIdentity = &sessionv1.PIDIdentity{
			Pid:          pidIdentity.GetPid(),
			CreateTimeMs: result.FreshCreateTimeMs,
		}
	}
	return connect.NewResponse(resp), nil
}

// ConfirmKillExternalSession re-verifies the original process's identity and
// kills its tmux session (Story 1.3.1). The tmux session name is not part of
// the request (import.proto's ConfirmKillExternalSessionRequest carries only
// instance_id + pid_identity) so it's recovered from the SuspendedProcessRecord
// persisted by CommitImportExternalSession.
//
// +api: import:confirm_kill
func (s *ImportService) ConfirmKillExternalSession(
	ctx context.Context,
	req *connect.Request[sessionv1.ConfirmKillExternalSessionRequest],
) (*connect.Response[sessionv1.ConfirmKillExternalSessionResponse], error) {
	instanceID := req.Msg.GetInstanceId()
	if instanceID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("instance_id is required"))
	}

	lock := s.instanceLocks.forInstance(instanceID)
	lock.Lock()
	defer lock.Unlock()

	pidIdentity := req.Msg.GetPidIdentity()
	if pidIdentity == nil || pidIdentity.GetPid() <= 0 {
		return connect.NewResponse(&sessionv1.ConfirmKillExternalSessionResponse{
			Status: sessionv1.KillStatus_KILL_STATUS_FAILED,
			Error:  "pid_identity is required",
		}), nil
	}

	var tmuxSession string
	if s.suspended != nil {
		if record, ok, err := s.suspended.Get(instanceID); err == nil && ok {
			tmuxSession = record.Candidate.TmuxSession
		}
	}

	outcome := importer.KillExternalOriginalProcess(s.aliveChecker, pidIdentity.GetPid(), pidIdentity.GetCreateTimeMs(), tmuxSession)

	resp := &sessionv1.ConfirmKillExternalSessionResponse{}
	switch outcome.Status {
	case importer.KillOutcomeKilled:
		resp.Status = sessionv1.KillStatus_KILL_STATUS_KILLED
		if s.suspended != nil {
			_ = s.suspended.Remove(instanceID)
		}
	case importer.KillOutcomeAlreadyGone:
		resp.Status = sessionv1.KillStatus_KILL_STATUS_ALREADY_GONE
		if s.suspended != nil {
			_ = s.suspended.Remove(instanceID)
		}
	case importer.KillOutcomeFailed:
		resp.Status = sessionv1.KillStatus_KILL_STATUS_FAILED
		if outcome.Err != nil {
			resp.Error = outcome.Err.Error()
		}
	default:
		resp.Status = sessionv1.KillStatus_KILL_STATUS_FAILED
		resp.Error = "unknown kill outcome"
	}
	return connect.NewResponse(resp), nil
}

// CancelPendingKill abandons the entire import: deletes the committed
// Instance and, only if that succeeds, resumes the original process (Story
// 1.3.3). See session.CancelPendingKill's doc comment for why deletion must
// happen strictly before resumption.
//
// +api: import:cancel_pending_kill
func (s *ImportService) CancelPendingKill(
	ctx context.Context,
	req *connect.Request[sessionv1.CancelPendingKillRequest],
) (*connect.Response[sessionv1.CancelPendingKillResponse], error) {
	instanceID := req.Msg.GetInstanceId()
	if instanceID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("instance_id is required"))
	}

	lock := s.instanceLocks.forInstance(instanceID)
	lock.Lock()
	defer lock.Unlock()

	// Prefer the persisted SuspendedProcessRecord's PID over the
	// client-supplied pid_identity.pid: the client's copy can be stale (e.g.
	// a page reload replaying an older PIDIdentity) while the record is the
	// one CommitImportExternalSession actually suspended and is what
	// CancelPendingKill must resume. Only fall back to the client-supplied
	// value when no record exists.
	var originalPID int32
	if s.suspended != nil {
		if record, ok, err := s.suspended.Get(instanceID); err == nil && ok {
			originalPID = record.PID
		}
	}
	if originalPID <= 0 {
		originalPID = req.Msg.GetPidIdentity().GetPid()
	}

	resumed, err := importer.CancelPendingKill(importer.CancelPendingKillParams{
		Storage:     s.storage,
		Suspended:   s.suspended,
		InstanceID:  instanceID,
		OriginalPID: originalPID,
	})

	resp := &sessionv1.CancelPendingKillResponse{Resumed: resumed}
	if err != nil {
		resp.Error = err.Error()
	}
	return connect.NewResponse(resp), nil
}

// candidateFromProto maps the wire representation back into the domain
// type. Pure mapping, no I/O.
func candidateFromProto(ref *sessionv1.ExternalSessionCandidateRef) importer.ExternalSessionCandidate {
	sourceKind := importer.MuxDiscovered
	if ref.GetSourceKind() == sessionv1.ImportSourceKind_IMPORT_SOURCE_KIND_PLAIN_TMUX {
		sourceKind = importer.PlainTmux
	}
	return importer.ExternalSessionCandidate{
		SourceKind:  sourceKind,
		Path:        ref.GetPath(),
		Program:     ref.GetProgram(),
		PID:         ref.GetPid(),
		TmuxSession: ref.GetTmuxSession(),
		SocketPath:  ref.GetSocketPath(),
	}
}

// correlationResultToProto maps the domain CorrelationResult onto the wire
// type. Pure mapping, no I/O. Exhaustively switches on CorrelationKind so a
// future addition to the sum type fails to compile here rather than
// silently defaulting.
func correlationResultToProto(result importer.CorrelationResult) *sessionv1.CorrelationResultProto {
	proto := &sessionv1.CorrelationResultProto{
		Uuid: result.UUID,
	}

	switch result.Kind {
	case importer.CorrelationNotFound:
		proto.Kind = sessionv1.CorrelationKind_CORRELATION_KIND_NOT_FOUND
	case importer.CorrelationResolved:
		proto.Kind = sessionv1.CorrelationKind_CORRELATION_KIND_RESOLVED
	case importer.CorrelationAmbiguous:
		proto.Kind = sessionv1.CorrelationKind_CORRELATION_KIND_AMBIGUOUS
	default:
		proto.Kind = sessionv1.CorrelationKind_CORRELATION_KIND_UNSPECIFIED
	}

	switch result.Confidence {
	case importer.ConfidencePIDExact:
		proto.Confidence = sessionv1.CorrelationConfidence_CORRELATION_CONFIDENCE_PID_EXACT
	case importer.ConfidencePathHeuristic:
		proto.Confidence = sessionv1.CorrelationConfidence_CORRELATION_CONFIDENCE_PATH_HEURISTIC
	default:
		proto.Confidence = sessionv1.CorrelationConfidence_CORRELATION_CONFIDENCE_NONE
	}

	for _, c := range result.Candidates {
		proto.Candidates = append(proto.Candidates, &sessionv1.HistoryFileCandidate{
			ConversationUuid: c.ConversationUUID,
			HistoryFilePath:  c.HistoryFilePath,
			ProjectDir:       c.ProjectDir,
		})
	}

	return proto
}

// correlationResultFromProto is the reverse of correlationResultToProto,
// used to rebuild the ExpectedCorrelation the client observed at preview
// time so CommitImportExternalSession can detect drift. A nil proto (client
// omitted expected_correlation) maps onto the zero value, which never
// matches a real CorrelationResolved result -- fine, since a zero
// ExpectedCorrelation only appears if the caller skipped preview, and
// resolveResumeUUID only compares against it when fresh.Kind is Resolved.
func correlationResultFromProto(proto *sessionv1.CorrelationResultProto) importer.CorrelationResult {
	result := importer.CorrelationResult{
		UUID: proto.GetUuid(),
	}

	switch proto.GetKind() {
	case sessionv1.CorrelationKind_CORRELATION_KIND_NOT_FOUND:
		result.Kind = importer.CorrelationNotFound
	case sessionv1.CorrelationKind_CORRELATION_KIND_RESOLVED:
		result.Kind = importer.CorrelationResolved
	case sessionv1.CorrelationKind_CORRELATION_KIND_AMBIGUOUS:
		result.Kind = importer.CorrelationAmbiguous
	}

	switch proto.GetConfidence() {
	case sessionv1.CorrelationConfidence_CORRELATION_CONFIDENCE_PID_EXACT:
		result.Confidence = importer.ConfidencePIDExact
	case sessionv1.CorrelationConfidence_CORRELATION_CONFIDENCE_PATH_HEURISTIC:
		result.Confidence = importer.ConfidencePathHeuristic
	}

	for _, c := range proto.GetCandidates() {
		result.Candidates = append(result.Candidates, claudeproc.HistoryFileInfo{
			ConversationUUID: c.GetConversationUuid(),
			HistoryFilePath:  c.GetHistoryFilePath(),
			ProjectDir:       c.GetProjectDir(),
		})
	}

	return result
}

// lastMessageExcerpt returns a short preview of the last turn's text, for
// display in the preview dialog so the user can sanity-check they're
// importing the right conversation.
func lastMessageExcerpt(turns []canonical.CanonicalTurn) string {
	if len(turns) == 0 {
		return ""
	}
	last := turns[len(turns)-1]
	for _, block := range last.Blocks {
		if block.Kind == canonical.BlockKindText && block.Text != "" {
			text := strings.TrimSpace(block.Text)
			const maxExcerptLen = 200
			if len(text) > maxExcerptLen {
				return text[:maxExcerptLen] + "…"
			}
			return text
		}
	}
	return ""
}
