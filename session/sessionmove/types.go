// Package sessionmove drives moving one session between two paired stapler-squad
// instances (ADR-003). The source runs the state machine (PREPARING through
// FINALIZED) and the target answers over the signed peer channel; both persist every
// phase through the movestore ledger so a crash resumes instead of guessing.
//
// Everything that touches a live session, the code transport or the filesystem arrives
// through the consumer-side ports in ports.go, so the package is exercised in-process
// with fakes.
package sessionmove

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

// Check statuses reported by prepare.
const (
	CheckPass = "pass"
	CheckWarn = "warn"
	CheckFail = "fail"
)

// Stable error codes carried in Error.Code and the HTTP body.
const (
	CodeStaleEpoch      = "stale_epoch"
	CodeEpochMismatch   = "epoch_mismatch"
	CodeBadRequest      = "bad_request"
	CodeNotFound        = "not_found"
	CodeWrongPhase      = "wrong_phase"
	CodePreflightFailed = "preflight_failed"
	CodeHashMismatch    = "bundle_hash_mismatch"
	CodeBadBundle       = "bad_bundle"
	CodeAborted         = "aborted"
	CodeGrantRejected   = "grant_rejected"
	CodePaneAlive       = "pane_alive"
	CodeInternal        = "internal"
	CodeUnauthenticated = "unauthenticated"
)

// Error is a protocol error with an HTTP status; the source maps it back from the wire.
type Error struct {
	Status int    `json:"-"`
	Code   string `json:"code"`
	Msg    string `json:"message,omitempty"`
	// Signed is set by the client when the peer's response signature verified. An unsigned
	// rejection (a proxy, a WAF, a pre-handler refusal) can echo attacker-chosen text, so nothing
	// that ends a retry may rest on one.
	Signed bool `json:"-"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("sessionmove: %s (%d): %s", e.Code, e.Status, e.Msg)
}

func newErr(status int, code, format string, a ...any) *Error {
	return &Error{Status: status, Code: code, Msg: fmt.Sprintf(format, a...)}
}

// Sentinels for source-side decisions.
var (
	ErrMovesDisabled = errors.New("sessionmove: moves are disabled (session_move and peer_write_channel must both be on)")
	ErrSessionBusy   = errors.New("sessionmove: session is busy")
	// ErrNotMovable means the session cannot move at all (no branch, no repository identity); the
	// message names the failing check ids.
	ErrNotMovable      = errors.New("sessionmove: session is not movable")
	ErrNotOwner        = errors.New("sessionmove: this host does not own the session")
	ErrPreflightFailed = errors.New("sessionmove: target preflight has blocking failures")
	ErrTargetReachable = errors.New("sessionmove: target answered the status probe; finish the move instead of forcing a takeover")
	ErrNotRollbackable = errors.New("sessionmove: move is not in a state that can be rolled back")
	ErrSessionNotLive  = errors.New("sessionmove: session is not live on this host")
	ErrPaneAlive       = errors.New("sessionmove: the session pane is still alive")
	ErrBundleChanged   = errors.New("sessionmove: staged bundle is missing or changed since it was recorded")
)

// Check is one preflight line.
type Check struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	FixHint  string `json:"fix_hint,omitempty"`
	Blocking bool   `json:"blocking,omitempty"`
}

// PrepareRequest asks the target whether it can receive the session.
type PrepareRequest struct {
	MoveID      movespec.MoveID      `json:"move_id"`
	SessionUUID movespec.SessionUUID `json:"session_uuid"`
	Title       string               `json:"title"`
	Branch      string               `json:"branch"`
	RepoOwner   string               `json:"repo_owner,omitempty"`
	RepoName    string               `json:"repo_name,omitempty"`
	EpochNext   movespec.Epoch       `json:"epoch_next"`
	DryRun      bool                 `json:"dry_run,omitempty"`
	// Transports lists the code transports the source may use, in preference order. Empty means
	// origin only, which is also what an older source sends.
	Transports []string `json:"transports,omitempty"`
	// Supersedes lists earlier moves of this session that the source holds terminal and the
	// target may abandon. It rides inside the signed request body.
	Supersedes []Supersede `json:"supersedes,omitempty"`
}

// Supersede names an earlier move a Prepare replaces and the epoch that move fenced at; the
// target honors it only when both match its own record exactly.
type Supersede struct {
	MoveID movespec.MoveID `json:"move_id"`
	Epoch  movespec.Epoch  `json:"epoch"`
}

// PrepareResponse carries the target's checks; ExpectedEpoch is what it recorded.
type PrepareResponse struct {
	MoveID        movespec.MoveID `json:"move_id"`
	OK            bool            `json:"ok"`
	ExpectedEpoch movespec.Epoch  `json:"expected_epoch"`
	Checks        []Check         `json:"checks"`
	// Offers answers PrepareRequest.Transports, one per name.
	Offers []TransportOffer `json:"offers,omitempty"`
}

// Blocking reports whether any check blocks the move.
func (r PrepareResponse) Blocking() bool {
	for _, c := range r.Checks {
		if c.Blocking && c.Status == CheckFail {
			return true
		}
	}
	return false
}

// ImportRequest tells the target the bundle is uploaded and which tip carries the code.
type ImportRequest struct {
	MoveID       movespec.MoveID `json:"move_id"`
	BundleSHA256 string          `json:"bundle_sha256"`
	TipSHA       string          `json:"tip_sha"`
	// CodeTransport names the transport that staged the code; empty means origin.
	CodeTransport string `json:"code_transport,omitempty"`
}

// ImportResponse reports the inert imported record.
type ImportResponse struct {
	MoveID         movespec.MoveID         `json:"move_id"`
	Phase          movespec.TargetPhase    `json:"phase"`
	TranscriptMode movespec.TranscriptMode `json:"transcript_mode,omitempty"`
}

// ActivateRequest carries the signed grant (the commit point already happened).
type ActivateRequest struct {
	MoveID movespec.MoveID      `json:"move_id"`
	Grant  movespec.SignedGrant `json:"grant"`
}

// ActivateResponse reports the started session.
type ActivateResponse struct {
	MoveID movespec.MoveID      `json:"move_id"`
	Phase  movespec.TargetPhase `json:"phase"`
	Mode   string               `json:"mode"`
}

// AbortRequest asks the target to give up a move that has not started.
type AbortRequest struct {
	MoveID movespec.MoveID `json:"move_id"`
}

// AbortResponse is the never-started attestation, given only by the CAS winner.
type AbortResponse struct {
	MoveID       movespec.MoveID `json:"move_id"`
	NeverStarted bool            `json:"never_started"`
}

// StatusResponse is the target's view of a move.
type StatusResponse struct {
	MoveID movespec.MoveID      `json:"move_id"`
	Known  bool                 `json:"known"`
	Phase  movespec.TargetPhase `json:"phase,omitempty"`
	Epoch  movespec.Epoch       `json:"epoch,omitempty"`
}

// Move endpoint paths (all under hostclaim.SessionMovePathPrefix, so v2 signing is mandatory).
const (
	PathPrepare  = "/internal/session-move/prepare"
	PathUpload   = "/internal/session-move/upload"
	PathImport   = "/internal/session-move/import"
	PathActivate = "/internal/session-move/activate"
	PathAbort    = "/internal/session-move/abort"
	PathStatus   = "/internal/session-move/status"
)

func httpStatusOK(s int) bool { return s >= http.StatusOK && s < http.StatusMultipleChoices }
