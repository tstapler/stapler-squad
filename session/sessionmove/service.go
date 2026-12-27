package sessionmove

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/movebundle"
)

// DefaultGrantSkew is the clock tolerance when verifying a grant (matches the v2 request window).
const DefaultGrantSkew = 30 * time.Second

// DefaultTargetLease is how long a target-side record may go without progress before the
// reconciler abandons it. Every accepted upload chunk and the import renew it.
const DefaultTargetLease = 15 * time.Minute

// Service is one instance's move engine: it drives moves it starts (source) and answers
// the peer endpoints for moves started elsewhere (target).
type Service struct {
	Self     movespec.HostID
	Identity hostclaim.HostIdentity
	Store    Store
	Session  SessionPort
	Code     CodePort
	// Transports are the code transports besides origin, which is always available. Each is
	// registered at the composition root; the engine looks them up by name.
	Transports []CodeTransport
	// DefaultTransport is used when a move names none: a transport name or auto; empty is origin.
	DefaultTransport string
	// Tomb, when set, lets a return move revive the archived copy an earlier move left here;
	// nil keeps the session_absent refusal.
	Tomb  TombstonePort
	Peers PeerClient           // source side
	Keys  movespec.KeyResolver // target side: resolves the grant signer
	Flags FlagReader

	// StagingDir holds bundles being built or received. It must exist and be private (0700).
	StagingDir string
	Limits     movebundle.Limits
	GrantTTL   time.Duration
	// TargetLease is how long a target-side record may go without progress before the
	// reconciler abandons it; zero means DefaultTargetLease.
	TargetLease time.Duration
	Now         func() time.Time
	Entropy     io.Reader
	// Observe, when set, is told every phase change (side "source" or "target"); err is the store result.
	Observe func(side, phase string, err error)
	// OnStepError, when set, is told every step failure that stops a move (source Drive) or
	// fails a peer endpoint (target); the composition root logs it.
	OnStepError func(StepFailure)
	// beforeExpireAbort and beforeStageDir are test seams: they run between the expiry re-read
	// and its abort, and right before a chunk's staging directory is made.
	beforeExpireAbort func()
	beforeStageDir    func()
	beforeReplayRenew func()
	// afterImportLease and afterImportBundle run inside Import, after its first renewal and
	// after the bundle landed (tests only).
	afterImportLease  func()
	afterImportBundle func()
	// notices is the in-memory retry state of abort notices and stalled-import findings.
	notices noticeLedger

	// OnWarning, when set, is told every non-fatal degradation of a move (for example a session
	// that will restart from the summary); the composition root logs it. It must be safe for
	// concurrent use and must not block: an import waits for the lease heartbeat, which calls it.
	OnWarning func(MoveWarning)
}

// MoveWarning is one non-fatal finding on a move. Code is a stable label such as a FallbackReason.
type MoveWarning struct {
	MoveID movespec.MoveID
	Code   string
	Detail string
}

// StepFailure is one failed move step. MoveID is empty on the target side, where Step is the
// endpoint path; on the source side Step is the phase that failed.
type StepFailure struct {
	MoveID movespec.MoveID
	Side   string
	Step   string
	Err    error
}

// failStep records why rec's step failed on the move row and reports it. A recording error never
// masks the step error, which the caller still returns.
func (s *Service) failStep(ctx context.Context, rec movespec.MoveRecord, err error) {
	class := CodeInternal
	var pe *Error
	if errors.As(err, &pe) && pe.Code != "" {
		class = pe.Code
	}
	// The caller's context may be the one that failed; the row write must still land.
	_ = s.Store.RecordMoveError(context.WithoutCancel(ctx), rec.ID, class, rec.Phase, err.Error())
	if s.OnStepError != nil {
		s.OnStepError(StepFailure{MoveID: rec.ID, Side: "source", Step: rec.Phase, Err: err})
	}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) entropy() io.Reader {
	if s.Entropy != nil {
		return s.Entropy
	}
	return rand.Reader
}

func (s *Service) grantTTL() time.Duration {
	if s.GrantTTL > 0 {
		return s.GrantTTL
	}
	return movespec.DefaultGrantTTL
}

func (s *Service) targetLease() time.Duration {
	if s.TargetLease > 0 {
		return s.TargetLease
	}
	return DefaultTargetLease
}

// preUploadLease covers the source's quiesce, code staging and bundle build between Prepare and
// the first chunk, during which the target hears nothing; it is twice the lease.
func (s *Service) preUploadLease() time.Duration { return 2 * s.targetLease() }

// renewLease pushes a live target record's deadline out by one lease. A failure is logged and
// otherwise ignored: the transfer in hand matters more than the bookkeeping.
func (s *Service) renewLease(ctx context.Context, id movespec.MoveID) {
	s.renewLeaseFor(ctx, id, s.targetLease())
}

func (s *Service) renewLeaseFor(ctx context.Context, id movespec.MoveID, d time.Duration) {
	defer func() { // a panicking store port must not take the process or the caller's request down
		if r := recover(); r != nil {
			s.warn(id, "lease_renew_panic", fmt.Sprint(r))
		}
	}()
	if err := s.Store.ExtendDeadline(ctx, id, s.now().Add(d)); err != nil {
		s.warn(id, "lease_renew_failed", err.Error())
	}
}

// minLeaseTick floors the heartbeat interval so a tiny TargetLease cannot panic the ticker.
const minLeaseTick = time.Millisecond

// keepLeaseAlive renews the lease every third of its length until stop is called, so a long
// import is not mistaken for a stalled move. stop waits for the heartbeat to exit: no renewal
// runs after it returns. Defer it, so a panic cannot leave the heartbeat renewing forever.
func (s *Service) keepLeaseAlive(ctx context.Context, id movespec.MoveID) (stop func()) {
	done := make(chan struct{})
	exited := make(chan struct{})
	ctx = context.WithoutCancel(ctx)
	s.renewLease(ctx, id)
	go func() {
		defer close(exited)
		t := time.NewTicker(max(s.targetLease()/3, minLeaseTick))
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				s.renewLease(ctx, id)
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() { close(done) })
		<-exited
	}
}

func (s *Service) limits() movebundle.Limits {
	if s.Limits == (movebundle.Limits{}) {
		return movebundle.DefaultLimits()
	}
	return s.Limits
}

// Enabled reports whether both config-only flags are on.
func (s *Service) Enabled() bool {
	return s.Flags != nil && s.Flags.SessionMoveEnabled() && s.Flags.PeerWriteChannelEnabled()
}

func hashOf(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		_, _ = fmt.Fprintf(h, "%d:%s|", len(p), p)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// stepKey is the ledger request hash for a step that carries no request body of its own.
func stepKey(id movespec.MoveID, step string) string { return hashOf(string(id), step) }

// recordOnce stores body under (id, step) the first time and returns the stored body
// afterwards, so a re-driven step reuses what the first run produced.
func (s *Service) recordOnce(ctx context.Context, id movespec.MoveID, step string, produce func() ([]byte, error)) ([]byte, error) {
	if stored, found, err := s.Store.GetStep(ctx, id, step); err != nil {
		return nil, err
	} else if found {
		return stored.Body, nil
	}
	body, err := produce()
	if err != nil {
		return nil, err
	}
	stored, _, err := s.Store.RecordStepWith(ctx, movespec.StepRecord{
		MoveID: id, Step: step, RequestSHA256: stepKey(id, step), Status: 200, Body: body,
	}, nil)
	if err != nil {
		return nil, err
	}
	return stored.Body, nil
}

// observe reports one phase change to Observe (the session_move_phase_total counter and log
// line at the composition root). It carries the side and phase only, never ids or content.
func (s *Service) observe(side, phase string, err error) {
	if s.Observe != nil {
		s.Observe(side, phase, err)
	}
}

func (s *Service) advanceSource(ctx context.Context, rec movespec.MoveRecord, ev movespec.Event) (movespec.MoveRecord, error) {
	next, err := movespec.Apply(rec.SourcePhase(), ev)
	if err != nil {
		return rec, err
	}
	out, err := s.Store.AdvanceMove(ctx, rec.ID, rec.Phase, string(next))
	s.observe("source", string(next), err)
	return out, err
}

func (s *Service) advanceTarget(ctx context.Context, rec movespec.MoveRecord, ev movespec.TargetEvent) (movespec.MoveRecord, error) {
	return s.advanceTargetIfLapsed(ctx, rec, ev, nil)
}

// advanceTargetIfLapsed is advanceTarget that, when lapsedAt is set, also requires the record's
// deadline to have passed at that time (see Store.AdvanceMoveIfLapsed).
func (s *Service) advanceTargetIfLapsed(ctx context.Context, rec movespec.MoveRecord, ev movespec.TargetEvent, lapsedAt *time.Time) (movespec.MoveRecord, error) {
	next, err := movespec.ApplyTarget(rec.TargetPhase(), ev)
	if err != nil {
		return rec, err
	}
	var out movespec.MoveRecord
	if lapsedAt != nil {
		out, err = s.Store.AdvanceMoveIfLapsed(ctx, rec.ID, rec.Phase, string(next), *lapsedAt)
	} else {
		out, err = s.Store.AdvanceMove(ctx, rec.ID, rec.Phase, string(next))
	}
	s.observe("target", string(next), err)
	return out, err
}

func isCode(err error, code string) bool {
	var pe *Error
	return errors.As(err, &pe) && pe.Code == code
}

// maxPreparedLifetimeLeases bounds how long replayed Prepares may keep a record that never
// received a chunk alive: past it the replay is refused and the lease lapses.
const maxPreparedLifetimeLeases = 4

// Retry bounds for abort notices. The attempt counts live in memory: a restart resets the
// backoff and the cap (the delivered and abandoned outcomes are in the ledger and survive).
const (
	maxNoticeAttempts = 8
	noticeBackoffBase = time.Minute
	noticeBackoffCap  = time.Hour
	maxNoticesPerPass = 20
)

type noticeTry struct {
	attempts int
	next     time.Time
}

// noticeLedger holds per-move retry state for undelivered abort notices and the set of moves
// already reported as stalled.
type noticeLedger struct {
	mu      sync.Mutex
	tries   map[movespec.MoveID]noticeTry
	stalled map[movespec.MoveID]bool
}

func (l *noticeLedger) due(id movespec.MoveID, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return !now.Before(l.tries[id].next)
}

// failed records one failed attempt, schedules the next with exponential backoff and returns the count.
func (l *noticeLedger) failed(id movespec.MoveID, now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.tries == nil {
		l.tries = map[movespec.MoveID]noticeTry{}
	}
	t := l.tries[id]
	t.attempts++
	t.next = now.Add(min(noticeBackoffBase<<min(t.attempts-1, 10), noticeBackoffCap))
	l.tries[id] = t
	return t.attempts
}

func (l *noticeLedger) forget(id movespec.MoveID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.tries, id)
}

// pruneStalled forgets stalled moves that are no longer imported-and-open.
func (l *noticeLedger) pruneStalled(open map[movespec.MoveID]bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for id := range l.stalled {
		if !open[id] {
			delete(l.stalled, id)
		}
	}
}

// firstStall reports true once per move per process.
func (l *noticeLedger) firstStall(id movespec.MoveID) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stalled[id] {
		return false
	}
	if l.stalled == nil {
		l.stalled = map[movespec.MoveID]bool{}
	}
	l.stalled[id] = true
	return true
}
