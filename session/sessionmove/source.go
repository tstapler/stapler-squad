package sessionmove

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/movebundle"
	"github.com/tstapler/stapler-squad/session/movestore"
)

// Ledger step names on the source.
const (
	stepQuiesce = "quiesce"
	stepBundle  = "bundle"
	// stepRefCleaned marks a move whose ref is deleted from the remote; it is what the
	// reconciler checks before retrying a cleanup.
	stepRefCleaned = "ref_cleaned"
	// stepAbortNotified marks an aborted move whose abort notice the target answered; the
	// reconciler re-sends the notice of every aborted move without it.
	stepAbortNotified = "abort_notified"
	// stepAbortAbandoned marks an aborted move whose notice the reconciler gave up on.
	stepAbortAbandoned = "abort_notice_abandoned"
)

// StartOptions are the operator's choices for one move.
type StartOptions struct {
	Interrupt bool // cancel pending approvals and interrupt a busy session
	// CodeTransport names how the code travels: origin, peer-bundle, rsync or auto. Empty uses
	// the service default.
	CodeTransport string
}

type quiesceRecord struct {
	TipSHA         string `json:"tip_sha"`
	TranscriptPath string `json:"transcript_path,omitempty"`
	// FallbackReason is set when the quiesce found no transcript to carry for a program that has one.
	FallbackReason movespec.FallbackReason `json:"fallback_reason,omitempty"`
}

type bundleRecord struct {
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// Source-side check ids: they need nothing from the target, so a refusal never reaches it.
const (
	CheckBranchPresent       = "branch_present"
	CheckRepoIdentityPresent = "repo_identity_unavailable"
	// CheckTranscriptLinked warns that the session's conversation id is not recorded yet.
	CheckTranscriptLinked = string(movespec.FallbackTranscriptNotLinked)
)

// sourceChecks refuses sessions a move cannot describe: a directory session has no branch, and a
// repository without a GitHub owner and name cannot be found again on the target.
func sourceChecks(info SessionInfo) []Check {
	branch := Check{ID: CheckBranchPresent, Status: CheckPass, Blocking: true}
	if info.Projection.Branch == "" || info.Projection.SessionType == string(domain.SessionTypeDirectory) {
		branch.Status = CheckFail
		branch.FixHint = "this is a directory session with no branch; only worktree sessions can move"
	}
	repo := Check{ID: CheckRepoIdentityPresent, Status: CheckPass, Blocking: true}
	if info.RepoOwner == "" || info.RepoName == "" {
		repo.Status = CheckFail
		repo.FixHint = "the session's repository has no GitHub owner and name, so the target cannot find the same repository"
	}
	checks := []Check{branch, repo}
	if info.Projection.ProgramKind.CarriesClaudeTranscript() {
		linked := Check{ID: CheckTranscriptLinked, Status: CheckPass}
		if info.Projection.ClaudeConversationID == "" {
			linked.Status = CheckWarn
			linked.FixHint = "no Claude conversation is linked to this session yet, so the target restarts from the handoff summary; send the session a message and check again to carry the full conversation"
		}
		checks = append(checks, linked)
	}
	return checks
}

// DryRun runs the target's preflight without creating any state on either side.
func (s *Service) DryRun(ctx context.Context, uuid movespec.SessionUUID, to movespec.HostID, opts ...StartOptions) (PrepareResponse, error) {
	if !s.Enabled() {
		return PrepareResponse{}, ErrMovesDisabled
	}
	var requested string
	if len(opts) > 0 {
		requested = opts[0].CodeTransport
	}
	names, err := s.candidates(requested)
	if err != nil {
		return PrepareResponse{}, err
	}
	info, err := s.Session.Snapshot(ctx, uuid)
	if err != nil {
		return PrepareResponse{}, err
	}
	local := PrepareResponse{Checks: sourceChecks(info)}
	if local.Blocking() {
		return local, nil
	}
	epoch, err := s.nextEpoch(ctx, uuid)
	if err != nil {
		return PrepareResponse{}, err
	}
	resp, err := s.Peers.Prepare(ctx, to, prepareRequestFor(movespec.MoveID(""), info, epoch, true, names...))
	if err != nil {
		return resp, err
	}
	if _, perr := s.planTransports(ctx, names, resp.Offers); perr != nil && !hasCheck(resp.Checks, CheckCodeTransport) {
		resp.Checks = append(resp.Checks, Check{ID: CheckCodeTransport, Status: CheckFail, Blocking: true, FixHint: perr.Error()})
		resp.OK = false
	}
	resp.Checks = append(local.Checks, resp.Checks...)
	return resp, nil
}

func prepareRequestFor(id movespec.MoveID, info SessionInfo, epoch movespec.Epoch, dry bool, transports ...string) PrepareRequest {
	return PrepareRequest{
		MoveID: id, SessionUUID: info.Projection.SessionUUID, Title: info.Projection.Title,
		Branch: info.Projection.Branch, RepoOwner: info.RepoOwner, RepoName: info.RepoName,
		EpochNext: epoch, DryRun: dry, Transports: requestedTransports(transports),
	}
}

// nextEpoch returns the epoch a move of uuid would fence at, seeding first-seen ownership.
func (s *Service) nextEpoch(ctx context.Context, uuid movespec.SessionUUID) (movespec.Epoch, error) {
	own, err := s.Store.GetOwnership(ctx, string(uuid))
	switch {
	case errors.Is(err, domain.ErrNotFound):
		own = movespec.OwnershipRecord{SessionUUID: uuid, OwnerHostID: s.Self, Epoch: 0, State: movespec.OwnershipOwned, UpdatedAt: s.now()}
		if err := s.Store.PutOwnership(ctx, own); err != nil {
			return 0, err
		}
	case err != nil:
		return 0, err
	}
	if own.OwnerHostID != s.Self || own.State != movespec.OwnershipOwned {
		return 0, fmt.Errorf("%w: owner %s state %s", ErrNotOwner, own.OwnerHostID, own.State)
	}
	return own.Epoch + 1, nil
}

// StartMove creates the move and drives it as far as it goes. It returns the move id even
// when driving fails, so the caller can show status or resume.
func (s *Service) StartMove(ctx context.Context, uuid movespec.SessionUUID, to movespec.HostID, opts StartOptions) (movespec.MoveID, error) {
	if !s.Enabled() {
		return "", ErrMovesDisabled
	}
	info, err := s.Session.Snapshot(ctx, uuid)
	if err != nil {
		return "", err
	}
	if info.Archived {
		return "", fmt.Errorf("%w: session is archived", ErrNotOwner)
	}
	if local := (PrepareResponse{Checks: sourceChecks(info)}); local.Blocking() {
		return "", fmt.Errorf("%w: %s", ErrNotMovable, blockingIDs(local.Checks))
	}
	if (info.Busy || len(info.PendingApprovals) > 0) && !opts.Interrupt {
		return "", fmt.Errorf("%w: pending approvals %v", ErrSessionBusy, info.PendingApprovals)
	}
	names, err := s.candidates(opts.CodeTransport)
	if err != nil {
		return "", err
	}
	epoch, err := s.nextEpoch(ctx, uuid)
	if err != nil {
		return "", err
	}
	id, err := movespec.MintMoveID(s.now(), s.entropy())
	if err != nil {
		return "", err
	}
	if err := s.Store.CreateMove(ctx, movespec.MoveRecord{
		ID: id, SessionUUID: uuid, Role: movespec.RoleSource, PeerHostID: to,
		Phase: string(movespec.PhasePreparing), Epoch: epoch, IntentAt: s.now(),
	}); err != nil {
		return "", err
	}
	if err := s.recordTransportRequest(ctx, id, names); err != nil {
		return id, err
	}
	// Drive on a context the caller cannot cancel: a client that times out must not strand a
	// quiesced session in a non-terminal move that nothing resumes.
	return id, s.Drive(context.WithoutCancel(ctx), id, opts)
}

// Drive advances a source move until it is terminal or a step fails. A failure before the
// commit point aborts the move and resumes the session; a failure after it leaves the
// move where it is, so Drive (or Recover) can be called again.
func (s *Service) Drive(ctx context.Context, id movespec.MoveID, opts StartOptions) error {
	for {
		rec, err := s.Store.GetMove(ctx, id)
		if err != nil {
			return err
		}
		if rec.Role != movespec.RoleSource {
			return fmt.Errorf("sessionmove: move %s is not a source move", id)
		}
		if rec.Terminal {
			return nil
		}
		stepErr := s.step(ctx, rec, opts)
		if stepErr == nil {
			continue
		}
		s.failStep(ctx, rec, stepErr)
		if rec.SourcePhase().IsPreCommit() {
			s.abortPreCommit(ctx, rec)
		}
		return stepErr
	}
}

func (s *Service) step(ctx context.Context, rec movespec.MoveRecord, opts StartOptions) error {
	switch rec.SourcePhase() {
	case movespec.PhasePreparing:
		return s.stepPrepare(ctx, rec)
	case movespec.PhaseQuiescing:
		return s.stepQuiesce(ctx, rec, opts)
	case movespec.PhaseTransferring:
		return s.stepTransfer(ctx, rec)
	case movespec.PhaseImportRequested:
		return s.stepImport(ctx, rec)
	case movespec.PhaseImported:
		return s.stepFence(ctx, rec)
	case movespec.PhaseFenced:
		return s.stepActivate(ctx, rec)
	case movespec.PhaseActivating:
		return s.stepConfirm(ctx, rec)
	case movespec.PhaseFinalized, movespec.PhaseAborted, movespec.PhaseRolledBack, movespec.PhaseForcedTakeover:
		return nil
	}
	return fmt.Errorf("sessionmove: unknown phase %q", rec.Phase)
}

func (s *Service) stepPrepare(ctx context.Context, rec movespec.MoveRecord) error {
	info, err := s.Session.Snapshot(ctx, rec.SessionUUID)
	if err != nil {
		return err
	}
	names, err := s.requestedNames(ctx, rec.ID)
	if err != nil {
		return err
	}
	req := prepareRequestFor(rec.ID, info, rec.Epoch, false, names...)
	resp, err := s.Peers.Prepare(ctx, rec.PeerHostID, req)
	// Claims go out only once a plain Prepare was refused as blocked: an older target rejects the
	// unknown field outright, so sending them always would block every move after any abort.
	if isCode(err, CodeWrongPhase) {
		if claims := s.supersedeClaims(ctx, rec); len(claims) > 0 {
			req.Supersedes = claims
			resp, err = s.Peers.Prepare(ctx, rec.PeerHostID, req)
		}
	}
	if err != nil {
		return err
	}
	if resp.Blocking() {
		return fmt.Errorf("%w: %s", ErrPreflightFailed, blockingIDs(resp.Checks))
	}
	if resp.ExpectedEpoch != rec.Epoch {
		return newErr(409, CodeEpochMismatch, "target expects epoch %d, source fences at %d", resp.ExpectedEpoch, rec.Epoch)
	}
	if _, err := s.recordOnce(ctx, rec.ID, stepTransportPlan, func() ([]byte, error) {
		plan, err := s.planTransports(ctx, names, resp.Offers)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: %v", ErrPreflightFailed, CheckCodeTransport, err)
		}
		return json.Marshal(plan)
	}); err != nil {
		return err
	}
	_, err = s.advanceSource(ctx, rec, movespec.EventQuiesceRequested)
	return err
}

func blockingIDs(checks []Check) string {
	var ids []string
	for _, c := range checks {
		if c.Blocking && c.Status == CheckFail {
			ids = append(ids, c.ID)
		}
	}
	return strings.Join(ids, ",")
}

func (s *Service) stepQuiesce(ctx context.Context, rec movespec.MoveRecord, opts StartOptions) error {
	if _, err := s.recordOnce(ctx, rec.ID, stepQuiesce, func() ([]byte, error) {
		res, err := s.Session.Quiesce(ctx, rec.SessionUUID, opts.Interrupt)
		if err != nil {
			return nil, err
		}
		if !res.PaneDeadVerified {
			return nil, ErrPaneAlive
		}
		q := quiesceRecord{TipSHA: res.TipSHA, TranscriptPath: res.TranscriptPath}
		if res.TranscriptNotLinked {
			q.FallbackReason = movespec.FallbackTranscriptNotLinked
		}
		return json.Marshal(q)
	}); err != nil {
		return err
	}
	q, err := s.loadQuiesce(ctx, rec.ID)
	if err != nil {
		return err
	}
	if err := s.surfaceFallback(ctx, rec.ID, q); err != nil {
		return err
	}
	_, err = s.advanceSource(ctx, rec, movespec.EventQuiesced)
	return err
}

// surfaceFallback records and reports a transcript fallback decided at quiesce; it is repeatable.
func (s *Service) surfaceFallback(ctx context.Context, id movespec.MoveID, q quiesceRecord) error {
	if q.FallbackReason == "" {
		return nil
	}
	if err := s.Store.RecordMoveFallback(ctx, id, q.FallbackReason); err != nil {
		return err
	}
	if s.OnWarning != nil {
		s.OnWarning(MoveWarning{MoveID: id, Code: string(q.FallbackReason), Detail: "no conversation transcript to carry; the target restarts from the handoff summary"})
	}
	return nil
}

func (s *Service) loadQuiesce(ctx context.Context, id movespec.MoveID) (quiesceRecord, error) {
	step, found, err := s.Store.GetStep(ctx, id, stepQuiesce)
	if err != nil {
		return quiesceRecord{}, err
	}
	if !found {
		return quiesceRecord{}, fmt.Errorf("sessionmove: move %s has no recorded quiesce", id)
	}
	var q quiesceRecord
	return q, json.Unmarshal(step.Body, &q)
}

func (s *Service) bundlePath(id movespec.MoveID) string {
	return filepath.Join(s.StagingDir, string(id)+".bundle")
}

func (s *Service) packPath(id movespec.MoveID) string {
	return filepath.Join(s.StagingDir, string(id)+".pack")
}

func (s *Service) stepTransfer(ctx context.Context, rec movespec.MoveRecord) error {
	q, err := s.loadQuiesce(ctx, rec.ID)
	if err != nil {
		return err
	}
	if _, err := s.ensureStaged(ctx, rec, q); err != nil {
		return err
	}
	br, err := s.ensureBundle(ctx, rec, q)
	if err != nil {
		return err
	}
	f, err := os.Open(s.bundlePath(rec.ID))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBundleChanged, err)
	}
	defer func() { _ = f.Close() }()
	if err := s.Peers.Upload(ctx, rec.PeerHostID, rec.ID, f, br.Bytes); err != nil {
		return fmt.Errorf("upload bundle: %w", err)
	}
	_, err = s.advanceSource(ctx, rec, movespec.EventUploadCommitted)
	return err
}

// ensureBundle builds the bundle once and pins its hash in the ledger; a re-drive reuses the
// staged file and refuses it if it no longer matches (the move then aborts and resumes the session).
func (s *Service) ensureBundle(ctx context.Context, rec movespec.MoveRecord, q quiesceRecord) (bundleRecord, error) {
	body, err := s.recordOnce(ctx, rec.ID, stepBundle, func() ([]byte, error) {
		br, err := s.buildBundle(ctx, rec, q)
		if err != nil {
			return nil, err
		}
		return json.Marshal(br)
	})
	if err != nil {
		return bundleRecord{}, err
	}
	var br bundleRecord
	if err := json.Unmarshal(body, &br); err != nil {
		return bundleRecord{}, err
	}
	sum, size, err := fileSHA256(s.bundlePath(rec.ID))
	if err != nil || sum != br.SHA256 || size != br.Bytes {
		return bundleRecord{}, ErrBundleChanged
	}
	return br, nil
}

func (s *Service) buildBundle(ctx context.Context, rec movespec.MoveRecord, q quiesceRecord) (bundleRecord, error) {
	info, err := s.Session.Snapshot(ctx, rec.SessionUUID)
	if err != nil {
		return bundleRecord{}, err
	}
	instJSON, err := json.Marshal(info.Projection)
	if err != nil {
		return bundleRecord{}, err
	}
	sources := []movebundle.Source{{
		Kind: movebundle.KindInstance,
		Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(instJSON)), nil },
	}}
	if q.TranscriptPath != "" {
		path := q.TranscriptPath
		sources = append(sources, movebundle.Source{
			Kind: movebundle.KindTranscript,
			Open: func() (io.ReadCloser, error) { return os.Open(path) },
		})
	}
	if ct := s.loadChosen(ctx, rec.ID); ct.PackInBundle {
		pack := s.packPath(rec.ID)
		sources = append(sources, movebundle.Source{
			Kind: movebundle.KindGitPack,
			Open: func() (io.ReadCloser, error) { return os.Open(pack) },
		})
	}
	out, err := os.OpenFile(s.bundlePath(rec.ID), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return bundleRecord{}, err
	}
	res, buildErr := movebundle.Build(out, movebundle.Header{
		MoveID: string(rec.ID), SessionUUID: string(rec.SessionUUID),
		SourceHost: string(s.Self), TargetHost: string(rec.PeerHostID),
		EpochNext: uint64(rec.Epoch), TipSHA: q.TipSHA,
	}, sources, s.limits())
	if closeErr := out.Close(); buildErr == nil {
		buildErr = closeErr
	}
	if buildErr != nil {
		_ = os.Remove(s.bundlePath(rec.ID))
		return bundleRecord{}, fmt.Errorf("build bundle: %w", buildErr)
	}
	return bundleRecord{SHA256: res.BundleSHA256, Bytes: res.Bytes}, nil
}

func fileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func (s *Service) stepImport(ctx context.Context, rec movespec.MoveRecord) error {
	q, err := s.loadQuiesce(ctx, rec.ID)
	if err != nil {
		return err
	}
	br, err := s.ensureBundle(ctx, rec, q)
	if err != nil {
		return err
	}
	req := ImportRequest{MoveID: rec.ID, BundleSHA256: br.SHA256, TipSHA: q.TipSHA}
	if ct := s.loadChosen(ctx, rec.ID); ct.Name != TransportOrigin {
		req.CodeTransport = ct.Name
	}
	if _, err := s.Peers.Import(ctx, rec.PeerHostID, req); err != nil {
		return fmt.Errorf("import on target: %w", err)
	}
	_, err = s.advanceSource(ctx, rec, movespec.EventImportConfirmed)
	return err
}

// stepFence is the commit point: kill-confirm the pane, archive the live session, then the one
// durable transaction. Anything before the transaction commits is compensated.
func (s *Service) stepFence(ctx context.Context, rec movespec.MoveRecord) error {
	alive, err := s.Session.PaneAlive(ctx, rec.SessionUUID)
	if err != nil {
		return err
	}
	if alive {
		return ErrPaneAlive
	}
	at := s.now()
	if err := s.Session.FenceLocal(ctx, rec.SessionUUID, at); err != nil {
		return fmt.Errorf("fence local session: %w", err)
	}
	if _, err := s.Store.CommitFence(ctx, movestore.FenceInput{
		MoveID: rec.ID, SessionUUID: rec.SessionUUID, NewEpoch: rec.Epoch, TargetHostID: rec.PeerHostID, At: at,
	}); err != nil {
		if uerr := s.Session.UnfenceLocal(ctx, rec.SessionUUID); uerr != nil {
			return errors.Join(err, fmt.Errorf("compensate fence: %w", uerr))
		}
		return fmt.Errorf("commit fence: %w", err)
	}
	return nil
}

// stepActivate signs a fresh grant and sends it; the commit point is already durable, so a
// failure here is retried, never aborted.
func (s *Service) stepActivate(ctx context.Context, rec movespec.MoveRecord) error {
	q, err := s.loadQuiesce(ctx, rec.ID)
	if err != nil {
		return err
	}
	br, err := s.ensureBundle(ctx, rec, q)
	if err != nil {
		return err
	}
	now := s.now()
	grant := movespec.SignGrant(movespec.ActivationGrant{
		MoveID: rec.ID, SessionUUID: rec.SessionUUID, From: s.Self, To: rec.PeerHostID,
		Epoch: rec.Epoch, BundleSHA256: br.SHA256, NotBefore: now, Expires: now.Add(s.grantTTL()),
	}, s.Identity.PrivateKey)
	if _, err := s.Peers.Activate(ctx, rec.PeerHostID, ActivateRequest{MoveID: rec.ID, Grant: grant}); err != nil {
		return fmt.Errorf("activate on target: %w", err)
	}
	_, err = s.advanceSource(ctx, rec, movespec.EventGrantSent)
	return err
}

func (s *Service) stepConfirm(ctx context.Context, rec movespec.MoveRecord) error {
	st, err := s.Peers.Status(ctx, rec.PeerHostID, rec.ID)
	if err != nil {
		return err
	}
	if !st.Known || st.Phase != movespec.TargetActive {
		return fmt.Errorf("sessionmove: target is not active yet (phase %q)", st.Phase)
	}
	if _, err := s.advanceSource(ctx, rec, movespec.EventTargetActive); err != nil {
		return err
	}
	s.cleanup(ctx, rec.ID)
	return nil
}

// cleanup removes the move ref and the staged bundle; failures never block a state change. A
// failed ref delete is reported and left for the reconciler to retry.
func (s *Service) cleanup(ctx context.Context, id movespec.MoveID) {
	if err := s.cleanupRef(ctx, id); err != nil && s.OnStepError != nil {
		s.OnStepError(StepFailure{MoveID: id, Side: "source", Step: stepRefCleaned, Err: err})
	}
	_ = os.Remove(s.bundlePath(id))
	_ = os.Remove(s.packPath(id))
}

// refCleanupTimeout bounds one remote ref delete so a stalled remote cannot hang a move or the reconciler.
const refCleanupTimeout = 30 * time.Second

// cleanupRef deletes the move ref once and records that it did. It runs on a context that
// outlives the caller's: an aborted move's context is often the one that was cancelled.
func (s *Service) cleanupRef(ctx context.Context, id movespec.MoveID) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refCleanupTimeout)
	defer cancel()
	if _, found, err := s.Store.GetStep(ctx, id, stepRefCleaned); err != nil || found {
		return err
	}
	// The ref is published only after quiesce; a move that never quiesced has nothing to delete.
	if _, quiesced, err := s.Store.GetStep(ctx, id, stepQuiesce); err != nil {
		return err
	} else if quiesced {
		if err := s.unstage(ctx, id); err != nil {
			return fmt.Errorf("delete move ref: %w", err)
		}
	}
	return s.recordRefCleaned(ctx, id)
}

func (s *Service) recordRefCleaned(ctx context.Context, id movespec.MoveID) error {
	_, _, err := s.Store.RecordStepWith(ctx, movespec.StepRecord{
		MoveID: id, Step: stepRefCleaned, RequestSHA256: stepKey(id, stepRefCleaned), Status: 200,
	}, nil)
	return err
}

// abortPreCommit gives up a move that has not reached the commit point: tell the target, move
// the row to ABORTED, then make the source session live again and drop the ref.
func (s *Service) abortPreCommit(ctx context.Context, rec movespec.MoveRecord) {
	if rec.SourcePhase() != movespec.PhasePreparing {
		_ = s.noticeAbort(context.WithoutCancel(ctx), rec) // the caller's context is often the one that was cancelled
	}
	if _, err := s.advanceSource(ctx, rec, movespec.EventAbortRequested); err != nil {
		return
	}
	if rec.SourcePhase() != movespec.PhasePreparing {
		_ = s.Session.ResumeAfterAbort(ctx, rec.SessionUUID)
	}
	s.cleanup(ctx, rec.ID)
}

// abortNoticeTimeout bounds one abort notice so a dead tunnel cannot stall the caller.
const abortNoticeTimeout = 30 * time.Second

type noticeOutcome int

const (
	noticeRetry noticeOutcome = iota
	noticeDelivered
	noticeAbandoned
)

// noticeAbort tells the target an aborted move is over and records the outcome that ends the
// retries. Delivered: success, the target positively saying it has no such move, or it already
// aborted. Abandoned: the target refuses us outright (403, e.g. revoked trust), which retrying
// cannot change. Everything else, including a flag-off "not found", 5xx, auth blips and "retry"
// answers, stays queued. The target's Abort is idempotent.
func (s *Service) noticeAbort(ctx context.Context, rec movespec.MoveRecord) noticeOutcome {
	ctx, cancel := context.WithTimeout(ctx, abortNoticeTimeout)
	defer cancel()
	_, err := s.Peers.Abort(ctx, rec.PeerHostID, AbortRequest{MoveID: rec.ID})
	out := classifyNotice(err)
	if out != noticeRetry {
		s.recordNoticeOutcome(ctx, rec.ID, out)
	}
	return out
}

func classifyNotice(err error) noticeOutcome {
	var pe *Error
	switch {
	case err == nil:
		return noticeDelivered
	case !errors.As(err, &pe):
		return noticeRetry
	case pe.Signed && pe.Code == CodeAborted:
		return noticeDelivered
	case pe.Signed && pe.Code == CodeNotFound && pe.Msg == msgUnknownMove:
		return noticeDelivered
	case pe.Signed && pe.Status == http.StatusForbidden:
		return noticeAbandoned
	}
	return noticeRetry
}

func (s *Service) recordNoticeOutcome(ctx context.Context, id movespec.MoveID, out noticeOutcome) {
	step := stepAbortNotified
	if out == noticeAbandoned {
		step = stepAbortAbandoned
		s.warn(id, "abort_notice_abandoned", "the target will expire the record by lease")
	}
	if _, _, err := s.Store.RecordStepWith(ctx, movespec.StepRecord{
		MoveID: id, Step: step, RequestSHA256: stepKey(id, step), Status: 200,
	}, nil); err != nil {
		s.warn(id, "abort_notice_record_failed", err.Error())
	}
}

// supersedeClaims lists the recently aborted moves of rec's session to the same peer, newest
// first and capped, for the target to abandon if its abort notice never arrived.
func (s *Service) supersedeClaims(ctx context.Context, rec movespec.MoveRecord) []Supersede {
	ended, err := s.Store.ListTerminalMoves(ctx, movespec.RoleSource, s.now().Add(-RefCleanupWindow))
	if err != nil {
		return nil
	}
	var mine []movespec.MoveRecord
	for _, m := range ended {
		if m.ID != rec.ID && m.SessionUUID == rec.SessionUUID && m.PeerHostID == rec.PeerHostID && m.SourcePhase() == movespec.PhaseAborted {
			mine = append(mine, m)
		}
	}
	sort.Slice(mine, func(i, j int) bool { return mine[i].UpdatedAt.After(mine[j].UpdatedAt) })
	out := make([]Supersede, 0, min(len(mine), maxSupersedeClaims))
	for _, m := range mine[:min(len(mine), maxSupersedeClaims)] {
		out = append(out, Supersede{MoveID: m.ID, Epoch: m.Epoch})
	}
	return out
}

// maxSupersedeClaims caps the claims one Prepare carries. An older unnotified stale record that
// the cap omits is still cleared by the reconciler's retryAbortNotices or its lease.
const maxSupersedeClaims = 8

// CancelMove aborts a move that has not reached the commit point; on the target it aborts a
// move that has not activated.
func (s *Service) CancelMove(ctx context.Context, id movespec.MoveID) error {
	rec, err := s.Store.GetMove(ctx, id)
	if err != nil {
		return err
	}
	if rec.Terminal {
		return nil
	}
	if rec.Role == movespec.RoleTarget {
		// An imported target may pair with a fenced source; its RollbackMove then gets the never-started attestation from the aborted row.
		_, err := s.Abort(ctx, rec.PeerHostID, AbortRequest{MoveID: id}) // a source that died never sent its own
		return err
	}
	if !rec.SourcePhase().IsPreCommit() {
		return fmt.Errorf("%w: phase %s", movespec.ErrPostCommitAbort, rec.Phase)
	}
	s.abortPreCommit(ctx, rec)
	return nil
}

// RollbackMove undoes a move that is past the commit point. The target must attest that it
// never started the session; force takes the session back without that attestation, but only
// when the target does not answer a status probe.
func (s *Service) RollbackMove(ctx context.Context, id movespec.MoveID, force bool) error {
	rec, err := s.Store.GetMove(ctx, id)
	if err != nil {
		return err
	}
	if rec.Role != movespec.RoleSource || (rec.SourcePhase() != movespec.PhaseFenced && rec.SourcePhase() != movespec.PhaseActivating) {
		return fmt.Errorf("%w: phase %s", ErrNotRollbackable, rec.Phase)
	}
	ev := movespec.EventRollbackAttested
	resp, err := s.Peers.Abort(ctx, rec.PeerHostID, AbortRequest{MoveID: id})
	var protoErr *Error
	switch {
	case err == nil && resp.NeverStarted:
	case errors.As(err, &protoErr):
		return fmt.Errorf("target refused to abort (%s): finish the move instead: %w", protoErr.Code, err)
	case !force:
		return fmt.Errorf("target did not attest: %w", errOrNotAttested(err))
	default:
		if st, perr := s.Peers.Status(ctx, rec.PeerHostID, id); perr == nil && st.Known && probeShowsProgress(st.Phase) {
			return ErrTargetReachable
		}
		ev = movespec.EventForcedTakeover
	}
	if _, err := s.advanceSource(ctx, rec, ev); err != nil {
		return err
	}
	if err := s.Store.PutOwnership(ctx, movespec.OwnershipRecord{
		SessionUUID: rec.SessionUUID, OwnerHostID: s.Self, Epoch: rec.Epoch + 1,
		State: movespec.OwnershipOwned, UpdatedAt: s.now(),
	}); err != nil {
		return err
	}
	if err := s.Session.RestoreOwned(ctx, rec.SessionUUID); err != nil {
		return err
	}
	s.cleanup(ctx, id)
	return nil
}

func errOrNotAttested(err error) error {
	if err != nil {
		return err
	}
	return errors.New("never-started attestation missing")
}

func probeShowsProgress(p movespec.TargetPhase) bool {
	switch p {
	case movespec.TargetImported, movespec.TargetActivating, movespec.TargetActive:
		return true
	case movespec.TargetPrepared, movespec.TargetReceiving, movespec.TargetReceived, movespec.TargetAborted:
		return false
	}
	return false
}

// Recover re-drives every in-flight source move after a restart. It never starts a local
// session: pre-commit moves resume or abort, post-commit moves re-send the activation.
func (s *Service) Recover(ctx context.Context) error {
	moves, err := s.Store.ListNonTerminalMoves(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, m := range moves {
		if m.Role != movespec.RoleSource {
			continue
		}
		if err := s.Drive(ctx, m.ID, StartOptions{}); err != nil {
			errs = append(errs, fmt.Errorf("move %s: %w", m.ID, err))
		}
	}
	if err := s.recoverRevivals(ctx); err != nil {
		errs = append(errs, fmt.Errorf("settle revivals: %w", err))
	}
	return errors.Join(errs...)
}
