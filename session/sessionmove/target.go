package sessionmove

import (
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
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/movebundle"
)

// msgUnknownMove is the signed answer for a move id the target has no record of; an abort
// notice counts as delivered on this answer only, never on a flag-off "not found".
const msgUnknownMove = "unknown move"

// Ledger step names on the target.
const (
	stepImport   = "import"
	stepActivate = "activate"
)

// MaxChunkBytes caps one upload chunk; the client sends chunks of this size.
const MaxChunkBytes = 4 << 20

func (s *Service) stagingFor(id movespec.MoveID) string {
	return filepath.Join(s.StagingDir, "in-"+string(id))
}

// loadTargetMove returns the target-role row for id, owned by the authenticated sender.
func (s *Service) loadTargetMove(ctx context.Context, id movespec.MoveID, from movespec.HostID) (movespec.MoveRecord, error) {
	rec, err := s.Store.GetMove(ctx, id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return rec, newErr(http.StatusNotFound, CodeNotFound, msgUnknownMove)
		}
		return rec, err
	}
	if rec.Role != movespec.RoleTarget || rec.PeerHostID != from {
		return rec, newErr(http.StatusNotFound, CodeNotFound, msgUnknownMove)
	}
	return rec, nil
}

// Prepare answers the source's preflight. A dry run creates nothing.
func (s *Service) Prepare(ctx context.Context, from movespec.HostID, req PrepareRequest) (PrepareResponse, error) {
	if !s.Enabled() {
		return PrepareResponse{}, newErr(http.StatusNotFound, CodeNotFound, "not found")
	}
	if !req.DryRun {
		if _, err := movespec.ParseMoveID(string(req.MoveID)); err != nil {
			return PrepareResponse{}, newErr(http.StatusBadRequest, CodeBadRequest, "%v", err)
		}
	}
	if _, err := movespec.ParseSessionUUID(string(req.SessionUUID)); err != nil {
		return PrepareResponse{}, newErr(http.StatusBadRequest, CodeBadRequest, "%v", err)
	}
	if err := movespec.ValidateBranchName(req.Branch); err != nil {
		return PrepareResponse{}, newErr(http.StatusBadRequest, CodeBadRequest, "%v", err)
	}
	if !req.DryRun {
		if rec, err := s.Store.GetMove(ctx, req.MoveID); err == nil {
			if rec.Role != movespec.RoleTarget || rec.PeerHostID != from || rec.SessionUUID != req.SessionUUID {
				return PrepareResponse{}, newErr(http.StatusConflict, CodeWrongPhase, "move id already in use")
			}
			if rec.Terminal {
				return PrepareResponse{}, newErr(http.StatusForbidden, CodeAborted, "move %s already ended (%s); start a new move", rec.ID, rec.Phase)
			}
			if rec.TargetPhase() == movespec.TargetPrepared && s.now().After(rec.IntentAt.Add(maxPreparedLifetimeLeases*s.targetLease())) {
				return PrepareResponse{}, newErr(http.StatusForbidden, CodeAborted, "move %s has waited %d leases for its upload; start a new move", rec.ID, maxPreparedLifetimeLeases)
			}
			if s.beforeReplayRenew != nil {
				s.beforeReplayRenew()
			}
			s.renewLeaseFor(ctx, rec.ID, s.preUploadLease())                          // a replay means the source is still in its pre-upload work
			if cur, err := s.Store.GetMove(ctx, rec.ID); err == nil && cur.Terminal { // the reaper won the race with the renewal
				return PrepareResponse{}, newErr(http.StatusForbidden, CodeAborted, "move %s was aborted; start a new move", rec.ID)
			}
			return PrepareResponse{MoveID: rec.ID, OK: true, ExpectedEpoch: rec.Epoch, Checks: []Check{{ID: "resumed", Status: CheckPass}}, Offers: s.offersFor(ctx, req)}, nil
		}
	}
	if own, err := s.Store.GetOwnership(ctx, string(req.SessionUUID)); err == nil && own.Epoch >= req.EpochNext {
		return PrepareResponse{}, newErr(http.StatusConflict, CodeStaleEpoch, "recorded epoch %d, move fences at %d", own.Epoch, req.EpochNext)
	}
	checks := s.withTombstoneChecks(ctx, from, req, s.Session.PreflightTarget(ctx, req))
	offers := s.offersFor(ctx, req)
	if c, none := transportCheck(offers); none {
		checks = append(checks, c)
	}
	resp := PrepareResponse{MoveID: req.MoveID, ExpectedEpoch: req.EpochNext, Checks: checks, Offers: offers}
	resp.OK = !resp.Blocking()
	if req.DryRun || !resp.OK {
		if !req.DryRun {
			_ = os.RemoveAll(s.stagingFor(req.MoveID)) // an offer may have created the inbox
		}
		return resp, nil
	}
	if err := s.createTargetMove(ctx, from, req); err != nil {
		return PrepareResponse{}, err
	}
	return resp, nil
}

// createTargetMove records the target side of a move with a lease. A stale record of an earlier
// move of the session blocks it unless the source claims that move terminal.
func (s *Service) createTargetMove(ctx context.Context, from movespec.HostID, req PrepareRequest) error {
	deadline := s.now().Add(s.preUploadLease())
	rec := movespec.MoveRecord{
		ID: req.MoveID, SessionUUID: req.SessionUUID, Role: movespec.RoleTarget, PeerHostID: from,
		Phase: string(movespec.TargetPrepared), Epoch: req.EpochNext, IntentAt: s.now(), DeadlineAt: &deadline,
	}
	err := s.Store.CreateMove(ctx, rec)
	if !errors.Is(err, movespec.ErrMoveInProgress) {
		return err
	}
	if err := s.supersedeBlocker(ctx, from, req); err != nil {
		return err
	}
	if err := s.Store.CreateMove(ctx, rec); errors.Is(err, movespec.ErrMoveInProgress) {
		return newErr(http.StatusConflict, CodeWrongPhase, "another move of this session is in progress")
	} else if err != nil {
		return err
	}
	return nil
}

// UploadChunk appends one verified chunk at offset and returns the staged size. A replay of an
// already-staged offset is a no-op that reports the current size; a gap is refused.
func (s *Service) UploadChunk(ctx context.Context, from movespec.HostID, id movespec.MoveID, offset int64, wantSHA string, body io.Reader) (int64, error) {
	if !s.Enabled() {
		return 0, newErr(http.StatusNotFound, CodeNotFound, "not found")
	}
	rec, err := s.loadTargetMove(ctx, id, from)
	if err != nil {
		return 0, err
	}
	if p := rec.TargetPhase(); p != movespec.TargetPrepared && p != movespec.TargetReceiving {
		return 0, newErr(http.StatusConflict, CodeWrongPhase, "move is %s", p)
	}
	chunk, err := io.ReadAll(io.LimitReader(body, MaxChunkBytes+1))
	if err != nil {
		return 0, newErr(http.StatusBadRequest, CodeHashMismatch, "chunk body: %v", err)
	}
	if len(chunk) > MaxChunkBytes {
		return 0, newErr(http.StatusRequestEntityTooLarge, CodeBadRequest, "chunk over %d bytes", MaxChunkBytes)
	}
	sum := sha256.Sum256(chunk)
	if hex.EncodeToString(sum[:]) != wantSHA {
		return 0, newErr(http.StatusBadRequest, CodeHashMismatch, "chunk hash differs from the signed hash")
	}
	s.renewLease(ctx, id)
	if cur, err := s.Store.GetMove(ctx, id); err == nil && cur.Terminal {
		return 0, newErr(http.StatusForbidden, CodeAborted, "move was aborted")
	}
	dir := s.stagingFor(id)
	defer s.dropStagingIfEnded(ctx, id, dir) // every exit path: an abort may land at any point below
	if s.beforeStageDir != nil {
		s.beforeStageDir()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	path := filepath.Join(dir, "bundle")
	size := int64(0)
	if st, err := os.Stat(path); err == nil {
		size = st.Size()
	}
	switch {
	case offset < size:
		return size, nil
	case offset > size:
		return size, newErr(http.StatusConflict, CodeWrongPhase, "offset %d is past staged size %d", offset, size)
	}
	if size+int64(len(chunk)) > s.limits().MaxCompressedTotal {
		return size, newErr(http.StatusRequestEntityTooLarge, CodeBadRequest, "bundle over the size cap")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600) // #nosec G304 -- path is built from a validated move id under StagingDir
	if err != nil {
		return size, err
	}
	if _, err := f.Write(chunk); err != nil {
		_ = f.Close()
		return size, err
	}
	if err := f.Close(); err != nil {
		return size, err
	}
	if cur, err := s.Store.GetMove(ctx, id); err == nil && cur.Terminal {
		return size, newErr(http.StatusForbidden, CodeAborted, "move was aborted")
	}
	if rec.TargetPhase() == movespec.TargetPrepared {
		if _, err := s.advanceTarget(ctx, rec, movespec.TargetEventChunkReceived); err != nil && !errors.Is(err, movespec.ErrStalePhase) {
			return size, err
		}
	}
	return size + int64(len(chunk)), nil
}

// dropStagingIfEnded removes dir once the move is terminal, so a chunk that raced an abort's
// cleanup does not leave an empty staging directory behind.
func (s *Service) dropStagingIfEnded(ctx context.Context, id movespec.MoveID, dir string) {
	// A cancelled request must still clean up: its context is often why the chunk stopped.
	if cur, err := s.Store.GetMove(context.WithoutCancel(ctx), id); err == nil && cur.Terminal {
		_ = os.RemoveAll(dir)
	}
}

type importStored struct {
	TranscriptMode movespec.TranscriptMode `json:"transcript_mode"`
}

// Import verifies the whole bundle, lands the branch and builds the inert imported record.
func (s *Service) Import(ctx context.Context, from movespec.HostID, req ImportRequest) (ImportResponse, error) {
	if !s.Enabled() {
		return ImportResponse{}, newErr(http.StatusNotFound, CodeNotFound, "not found")
	}
	rec, err := s.loadTargetMove(ctx, req.MoveID, from)
	if err != nil {
		return ImportResponse{}, err
	}
	switch rec.TargetPhase() {
	case movespec.TargetImported, movespec.TargetActivating, movespec.TargetActive:
		return s.storedImport(ctx, rec)
	case movespec.TargetAborted:
		return ImportResponse{}, newErr(http.StatusForbidden, CodeAborted, "move was aborted")
	case movespec.TargetReceiving:
	case movespec.TargetPrepared, movespec.TargetReceived:
		return ImportResponse{}, newErr(http.StatusConflict, CodeWrongPhase, "move is %s", rec.TargetPhase())
	}
	stopLease := s.keepLeaseAlive(ctx, rec.ID)
	defer stopLease()
	if s.afterImportLease != nil {
		s.afterImportLease()
	}
	if cur, err := s.Store.GetMove(ctx, rec.ID); err == nil && cur.Terminal {
		return ImportResponse{}, newErr(http.StatusForbidden, CodeAborted, "move was aborted")
	}
	mode, err := s.importBundle(ctx, rec, req)
	if err != nil {
		s.discardImport(ctx, rec)
		return ImportResponse{}, err
	}
	if s.afterImportBundle != nil {
		s.afterImportBundle()
	}
	body, err := json.Marshal(importStored{TranscriptMode: mode})
	if err != nil {
		return ImportResponse{}, err
	}
	if _, _, err := s.Store.RecordStepWith(ctx, movespec.StepRecord{
		MoveID: rec.ID, Step: stepImport, RequestSHA256: hashOf(string(rec.ID), req.BundleSHA256, req.TipSHA), Status: 200, Body: body,
	}, nil); err != nil {
		return ImportResponse{}, err
	}
	received, err := s.advanceTarget(ctx, rec, movespec.TargetEventUploadCommitted)
	if errors.Is(err, movespec.ErrStalePhase) {
		s.discardImport(ctx, rec) // an abort landed while the bundle was landing: leave no orphan copy
		return ImportResponse{}, newErr(http.StatusForbidden, CodeAborted, "move was aborted")
	}
	if err != nil {
		return ImportResponse{}, err
	}
	if _, err := s.advanceTarget(ctx, received, movespec.TargetEventImported); err != nil {
		return ImportResponse{}, err
	}
	_ = os.RemoveAll(s.stagingFor(rec.ID))
	s.renewLease(ctx, rec.ID) // the stalled-import finding counts from here
	return ImportResponse{MoveID: rec.ID, Phase: movespec.TargetImported, TranscriptMode: mode}, nil
}

func (s *Service) storedImport(ctx context.Context, rec movespec.MoveRecord) (ImportResponse, error) {
	step, found, err := s.Store.GetStep(ctx, rec.ID, stepImport)
	if err != nil || !found {
		return ImportResponse{}, fmt.Errorf("sessionmove: import step missing for %s: %v", rec.ID, err)
	}
	var st importStored
	if err := json.Unmarshal(step.Body, &st); err != nil {
		return ImportResponse{}, err
	}
	return ImportResponse{MoveID: rec.ID, Phase: rec.TargetPhase(), TranscriptMode: st.TranscriptMode}, nil
}

func (s *Service) importBundle(ctx context.Context, rec movespec.MoveRecord, req ImportRequest) (movespec.TranscriptMode, error) {
	bundle := filepath.Join(s.stagingFor(rec.ID), "bundle")
	sum, _, err := fileSHA256(bundle)
	if err != nil {
		return "", newErr(http.StatusConflict, CodeWrongPhase, "no staged bundle: %v", err)
	}
	if sum != req.BundleSHA256 {
		return "", newErr(http.StatusBadRequest, CodeHashMismatch, "staged bundle hash differs from the declared hash")
	}
	f, err := os.Open(bundle) // #nosec G304 -- path is built from a validated move id under StagingDir
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	ex, err := movebundle.Extract(f, filepath.Join(s.stagingFor(rec.ID), "x"), s.limits())
	if err != nil {
		return "", newErr(http.StatusBadRequest, CodeBadBundle, "%v", err)
	}
	h := ex.Manifest.Header
	if h.MoveID != string(rec.ID) || h.SessionUUID != string(rec.SessionUUID) || h.TargetHost != string(s.Self) ||
		h.SourceHost != string(rec.PeerHostID) || h.EpochNext != uint64(rec.Epoch) || h.TipSHA != req.TipSHA {
		return "", newErr(http.StatusBadRequest, CodeBadBundle, "bundle header does not match the move")
	}
	instPath, ok := ex.Path(movebundle.KindInstance)
	if !ok {
		return "", newErr(http.StatusBadRequest, CodeBadBundle, "bundle has no instance record")
	}
	raw, err := os.ReadFile(instPath) // #nosec G304 -- path computed by Extract inside its own temp dir
	if err != nil {
		return "", err
	}
	proj, err := movespec.DecodeProjection(raw)
	if err != nil || proj.SessionUUID != rec.SessionUUID {
		return "", newErr(http.StatusBadRequest, CodeBadBundle, "invalid instance record")
	}
	tpath, _ := ex.Path(movebundle.KindTranscript)
	tr, ok := s.transport(req.CodeTransport)
	if !ok {
		return "", newErr(http.StatusBadRequest, CodeBadRequest, "unsupported code transport %q", req.CodeTransport)
	}
	packPath, err := tr.PackPath(LandInput{Extracted: ex, InboxDir: s.inboxFor(rec.ID)})
	if err != nil {
		return "", newErr(http.StatusBadRequest, CodeBadBundle, "%s transport: %v", tr.Name(), err)
	}
	fetch := FetchRequest{
		MoveID: rec.ID, SessionUUID: rec.SessionUUID, Branch: proj.Branch, Tip: req.TipSHA,
		RepoOwner: proj.GitHubOwner, RepoName: proj.GitHubRepo, PackPath: packPath,
	}
	if own, ok := s.tombstoneLeftBy(ctx, rec.SessionUUID, rec.PeerHostID); ok && s.Tomb.HoldsTombstone(ctx, rec.SessionUUID) {
		return s.reviveTombstone(ctx, rec, own, fetch, ImportedSession{MoveID: rec.ID, Projection: proj, TranscriptPath: tpath})
	}
	worktree, err := s.Code.FetchIntoWorktree(ctx, fetch)
	if err != nil {
		return "", newErr(http.StatusUnprocessableEntity, CodePreflightFailed, "fetch branch: %v", err)
	}
	mode, err := s.Session.CreateImported(ctx, ImportedSession{MoveID: rec.ID, Projection: proj, WorktreePath: worktree, TranscriptPath: tpath})
	if err != nil {
		return "", fmt.Errorf("create imported session: %w", err)
	}
	return mode, s.Store.PutOwnership(ctx, movespec.OwnershipRecord{
		SessionUUID: rec.SessionUUID, OwnerHostID: rec.PeerHostID, Epoch: rec.Epoch - 1,
		State: movespec.OwnershipImportPending, UpdatedAt: s.now(),
	})
}

// reviveTombstone imports over the archived copy this host kept from an earlier move of the
// session. The newer epoch wins: a row at or above the move's epoch is a replay.
func (s *Service) reviveTombstone(ctx context.Context, rec movespec.MoveRecord, own movespec.OwnershipRecord, fetch FetchRequest, in ImportedSession) (movespec.TranscriptMode, error) {
	if own.Epoch >= rec.Epoch {
		return "", newErr(http.StatusConflict, CodeStaleEpoch, "recorded epoch %d, move fences at %d", own.Epoch, rec.Epoch)
	}
	if err := s.settleLeftoverRevival(ctx, rec.SessionUUID, rec.ID); err != nil {
		s.warn(rec.ID, "revival_settle_failed", err.Error())
		return "", newErr(http.StatusConflict, CodePreflightFailed, "an earlier revival of this session could not be settled on the target; see its log")
	}
	mode, err := s.Tomb.Revive(ctx, fetch, in)
	if err != nil {
		return "", newErr(http.StatusUnprocessableEntity, CodePreflightFailed, "revive archived copy: %v", err)
	}
	// The hold stays on the revived copy: retention must not delete it before the session runs.
	if err := s.Store.PutOwnership(ctx, movespec.OwnershipRecord{
		SessionUUID: rec.SessionUUID, OwnerHostID: rec.PeerHostID, Epoch: rec.Epoch - 1,
		State: movespec.OwnershipImportPending, TombstoneAt: own.TombstoneAt,
		RetentionHold: movespec.RetentionHoldMovedTombstone, UpdatedAt: s.now(),
	}); err != nil {
		_, _ = s.Tomb.Rollback(ctx, rec.SessionUUID, rec.ID)
		return "", err
	}
	return mode, nil
}

func (s *Service) discardImport(ctx context.Context, rec movespec.MoveRecord) {
	kept, err := s.discardImported(ctx, rec.SessionUUID, rec.ID)
	s.restoreKeptCopy(ctx, rec.SessionUUID, rec.ID, kept, err)
	_ = os.RemoveAll(s.stagingFor(rec.ID))
}

// Activate verifies the grant and starts the imported session exactly once.
func (s *Service) Activate(ctx context.Context, from movespec.HostID, req ActivateRequest) (ActivateResponse, error) {
	if !s.Enabled() {
		return ActivateResponse{}, newErr(http.StatusNotFound, CodeNotFound, "not found")
	}
	rec, err := s.loadTargetMove(ctx, req.MoveID, from)
	if err != nil {
		return ActivateResponse{}, err
	}
	token, err := req.Grant.Verify(s.Self, s.now(), DefaultGrantSkew, s.Keys)
	if err != nil {
		return ActivateResponse{}, newErr(http.StatusForbidden, CodeGrantRejected, "%v", err)
	}
	g := token.Grant()
	if g.MoveID != rec.ID || g.SessionUUID != rec.SessionUUID || g.From != from {
		return ActivateResponse{}, newErr(http.StatusForbidden, CodeGrantRejected, "grant does not match the move")
	}
	if g.Epoch != rec.Epoch {
		return ActivateResponse{}, newErr(http.StatusConflict, CodeEpochMismatch, "grant epoch %d, expected %d", g.Epoch, rec.Epoch)
	}
	switch rec.TargetPhase() {
	case movespec.TargetActive:
		return s.storedActivate(ctx, rec)
	case movespec.TargetAborted:
		return ActivateResponse{}, newErr(http.StatusForbidden, CodeAborted, "move was aborted")
	case movespec.TargetPrepared, movespec.TargetReceiving, movespec.TargetReceived,
		movespec.TargetImported, movespec.TargetActivating:
	}
	own, err := s.Store.GetOwnership(ctx, string(rec.SessionUUID))
	if err != nil {
		return ActivateResponse{}, err
	}
	if g.Epoch <= own.Epoch {
		return ActivateResponse{}, newErr(http.StatusConflict, CodeStaleEpoch, "grant epoch %d is not above recorded %d", g.Epoch, own.Epoch)
	}
	switch rec.TargetPhase() {
	case movespec.TargetImported:
		if rec, err = s.advanceTarget(ctx, rec, movespec.TargetEventActivateGranted); err != nil {
			return ActivateResponse{}, err
		}
	case movespec.TargetActivating:
	case movespec.TargetPrepared, movespec.TargetReceiving, movespec.TargetReceived, movespec.TargetActive, movespec.TargetAborted:
		return ActivateResponse{}, newErr(http.StatusConflict, CodeWrongPhase, "move is %s", rec.TargetPhase())
	}
	return s.startOnce(ctx, rec, token)
}

// startOnce starts the session unless a pane already runs (a previous attempt crashed after the
// start), then records ownership and the terminal phase.
func (s *Service) startOnce(ctx context.Context, rec movespec.MoveRecord, token *movespec.ActivationToken) (ActivateResponse, error) {
	alive, err := s.Session.PaneAlive(ctx, rec.SessionUUID)
	if err != nil {
		return ActivateResponse{}, err
	}
	mode := "adopted"
	if !alive {
		mode, err = s.Session.Activate(ctx, token, StartContext{MoveID: rec.ID, Epoch: rec.Epoch})
		if err != nil {
			return ActivateResponse{}, fmt.Errorf("start session: %w", err)
		}
	}
	if err := s.Store.PutOwnership(ctx, movespec.OwnershipRecord{
		SessionUUID: rec.SessionUUID, OwnerHostID: s.Self, Epoch: rec.Epoch, State: movespec.OwnershipOwned, UpdatedAt: s.now(),
	}); err != nil {
		return ActivateResponse{}, err
	}
	s.finalizeRevival(ctx, rec)
	body, err := json.Marshal(ActivateResponse{MoveID: rec.ID, Phase: movespec.TargetActive, Mode: mode})
	if err != nil {
		return ActivateResponse{}, err
	}
	if _, _, err := s.Store.RecordStepWith(ctx, movespec.StepRecord{
		MoveID: rec.ID, Step: stepActivate, RequestSHA256: stepKey(rec.ID, stepActivate), Status: 200, Body: body,
	}, nil); err != nil {
		return ActivateResponse{}, err
	}
	if _, err := s.advanceTarget(ctx, rec, movespec.TargetEventStarted); err != nil {
		return ActivateResponse{}, err
	}
	return ActivateResponse{MoveID: rec.ID, Phase: movespec.TargetActive, Mode: mode}, nil
}

// finalizeRevival drops the old copy a revival kept aside. The session runs and the move can no
// longer be aborted, so nothing can ask for the old copy back; a failure only leaves it on disk.
func (s *Service) finalizeRevival(ctx context.Context, rec movespec.MoveRecord) {
	if s.Tomb == nil {
		return
	}
	if err := s.Tomb.Finalize(ctx, rec.SessionUUID, rec.ID); err != nil {
		s.warn(rec.ID, "revival_finalize_failed", err.Error())
	}
}

func (s *Service) storedActivate(ctx context.Context, rec movespec.MoveRecord) (ActivateResponse, error) {
	step, found, err := s.Store.GetStep(ctx, rec.ID, stepActivate)
	if err != nil || !found {
		return ActivateResponse{}, fmt.Errorf("sessionmove: activate step missing for %s: %v", rec.ID, err)
	}
	var resp ActivateResponse
	return resp, json.Unmarshal(step.Body, &resp)
}

// Abort gives up a move that has not started. Only the caller that wins the phase CAS gets
// the never-started attestation; a move that is activating or active refuses.
func (s *Service) Abort(ctx context.Context, from movespec.HostID, req AbortRequest) (AbortResponse, error) {
	return s.abortTarget(ctx, from, req.MoveID, nil)
}

// abortTarget is Abort; with lapsedAt set it aborts only a record whose deadline passed by then,
// so the lease reaper never beats a renewal.
func (s *Service) abortTarget(ctx context.Context, from movespec.HostID, id movespec.MoveID, lapsedAt *time.Time) (AbortResponse, error) {
	req := AbortRequest{MoveID: id}
	if !s.Enabled() {
		return AbortResponse{}, newErr(http.StatusNotFound, CodeNotFound, "not found")
	}
	rec, err := s.loadTargetMove(ctx, req.MoveID, from)
	if err != nil {
		return AbortResponse{}, err
	}
	switch rec.TargetPhase() {
	case movespec.TargetAborted:
		return AbortResponse{MoveID: rec.ID, NeverStarted: true}, nil
	case movespec.TargetActivating, movespec.TargetActive:
		return AbortResponse{}, newErr(http.StatusConflict, CodeWrongPhase, "move is %s; it cannot be aborted", rec.TargetPhase())
	case movespec.TargetPrepared, movespec.TargetReceiving, movespec.TargetReceived, movespec.TargetImported:
	}
	hadRecord := rec.TargetPhase() == movespec.TargetImported
	if _, err := s.advanceTargetIfLapsed(ctx, rec, movespec.TargetEventAbort, lapsedAt); err != nil {
		if errors.Is(err, movespec.ErrStalePhase) {
			return AbortResponse{}, newErr(http.StatusConflict, CodeWrongPhase, "move changed phase; retry")
		}
		return AbortResponse{}, err
	}
	switch {
	case hadRecord:
		kept, err := s.discardImported(ctx, rec.SessionUUID, rec.ID)
		if kept || err != nil {
			s.restoreKeptCopy(ctx, rec.SessionUUID, rec.ID, kept, err)
		} else {
			_ = s.Store.PutOwnership(ctx, movespec.OwnershipRecord{
				SessionUUID: rec.SessionUUID, OwnerHostID: from, Epoch: rec.Epoch - 1,
				State: movespec.OwnershipMoved, MovedToHostID: from, UpdatedAt: s.now(),
			})
		}
	case s.Tomb != nil:
		// A crash inside the revival leaves its marker while the phase is still before IMPORTED.
		restored, err := s.Tomb.Rollback(ctx, rec.SessionUUID, rec.ID)
		s.restoreKeptCopy(ctx, rec.SessionUUID, rec.ID, restored, err)
		if !restored {
			s.discardFetched(ctx, rec.SessionUUID, rec.ID)
		}
	default:
		s.discardFetched(ctx, rec.SessionUUID, rec.ID)
	}
	_ = os.RemoveAll(s.stagingFor(rec.ID))
	return AbortResponse{MoveID: rec.ID, NeverStarted: true}, nil
}

// Status reports this host's view of a move for the sender.
func (s *Service) Status(ctx context.Context, from movespec.HostID, id movespec.MoveID) (StatusResponse, error) {
	if !s.Enabled() {
		return StatusResponse{}, newErr(http.StatusNotFound, CodeNotFound, "not found")
	}
	rec, err := s.loadTargetMove(ctx, id, from)
	if err != nil {
		if isCode(err, CodeNotFound) {
			return StatusResponse{MoveID: id}, nil
		}
		return StatusResponse{}, err
	}
	return StatusResponse{MoveID: id, Known: true, Phase: rec.TargetPhase(), Epoch: rec.Epoch}, nil
}
