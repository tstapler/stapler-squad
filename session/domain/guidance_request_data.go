package domain

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
)

// GuidanceQuestionsRetention is how long a terminal (answered or cancelled) row
// keeps its questions_json: option text can quote user content (pre-mortem #18).
const GuidanceQuestionsRetention = 30 * 24 * time.Hour

// DefaultGuidanceRequestPendingCap is the fallback per-(scope, scope_key)
// pending cap used when a caller doesn't supply one (CreateGuidanceRequestInput.Cap
// == 0). Phase 4 of the durable-guidance-request plan wires a real,
// operator-configurable value (config.GetGuidanceRequestPendingCap) through as
// the Cap field on every call site; until then, this constant is what backs
// it. Cap is a caller-supplied parameter rather than something this method
// reads from config directly, so that wiring lands as a call-site change, not
// a change to CreateGuidanceRequest's own logic.
const DefaultGuidanceRequestPendingCap = 4

// ErrPendingCapExceeded is returned by CreateGuidanceRequest when creating a
// new GuidanceRequest would push a scope's open (pending) row count past its
// cap. Never returned for a call that resolves to a pre-existing open row via
// dedup — see CreateGuidanceRequest's doc comment.
var ErrPendingCapExceeded = errors.New("guidance request pending cap exceeded")

// GuidanceRequestStatus is the derived (never stored) lifecycle state of a
// GuidanceRequest row — see GuidanceRequestData.Status.
type GuidanceRequestStatus string

const (
	GuidanceRequestStatusPending   GuidanceRequestStatus = "pending"
	GuidanceRequestStatusAnswered  GuidanceRequestStatus = "answered"
	GuidanceRequestStatusCancelled GuidanceRequestStatus = "cancelled"
)

// GuidanceRequestData is the plain, ent-independent view of a GuidanceRequest
// row returned by this file's repository methods — mirrors OpenStuckStateData's
// role of exposing entity data outside the ent package.
type GuidanceRequestData struct {
	ID           string
	Scope        RequestScope
	ItemID       *uuid.UUID
	SessionUUID  string
	QuestionText string
	QuestionType QuestionType
	Options      string
	Answer       string
	CreatedAt    time.Time
	NotifiedAt   *time.Time
	AnsweredAt   *time.Time
	CancelledAt  *time.Time

	// Live-question and peer-help columns (ADR-003); legacy rows carry the defaults.
	Source              QuestionSource
	AskerSessionUUID    string
	AnswererKind        AnswererKind
	AnswererSessionUUID string
	MultiSelect         bool
	QuestionsJSON       string
	DeliveryRoute       DeliveryRoute
	DeliveryState       DeliveryState
	DeliveryAttempts    int
	HookCallID          HookCallID
	ExpiresAt           *time.Time
	CancelReason        CancelReason

	// Batched-ask columns (ask_owner); AskVersion 0 is a legacy single question.
	AskVersion     int
	AskSpecJSON    string
	AskSpecHash    string
	AskAnswersJSON string
	AskEffectsJSON string
	// AskFollowedUpAt is nil until everything after an answered ask has run.
	AskFollowedUpAt *time.Time
	ContextJSON     string
}

// LegacyQuestionText is question_text for readers that match it as text. It is ""
// for a batched ask, whose question_text is an agent-written title.
func (d GuidanceRequestData) LegacyQuestionText() string {
	if d.AskVersion > 0 {
		return ""
	}
	return d.QuestionText
}

// Status derives the row's lifecycle state from its timestamps. Cancelled is
// terminal and dominates even if AnsweredAt is also set (matching the Domain
// Glossary's "cancelled, terminal" rule) — an answer recorded moments before a
// self-heal sweep cancels the row (e.g. its owning item was hard-deleted in
// between) should not read back as "answered".
func (d GuidanceRequestData) Status() GuidanceRequestStatus {
	switch {
	case d.CancelledAt != nil:
		return GuidanceRequestStatusCancelled
	case d.AnsweredAt != nil:
		return GuidanceRequestStatusAnswered
	default:
		return GuidanceRequestStatusPending
	}
}

// AskerPolicy says whether an agent_mcp create may reuse another asker's open row.
type AskerPolicy int

const (
	// AskerKeyed reuses only the asker's own row (request_owner_action: a row
	// shared by two askers fails the second's wake check and gets cancelled).
	AskerKeyed AskerPolicy = iota
	// AskerShared reuses any open row with the same scope and question.
	AskerShared
	// AskerTakesOver is AskerShared where the asker also becomes the reused row's
	// asker, so it may arm a wake. Only for a verified caller.
	AskerTakesOver
)

// CreateGuidanceRequestInput carries the fields needed by CreateGuidanceRequest.
type CreateGuidanceRequestInput struct {
	Scope        RequestScope
	ItemID       *uuid.UUID // required for Scope == RequestScopeBacklogItem
	SessionUUID  string     // required for Scope == RequestScopeSession
	QuestionText string
	QuestionType QuestionType
	Options      string // JSON-encoded []string; only meaningful for QuestionTypeMultipleChoice
	// AskerSessionUUID is the session that may wait on the answer of an agent_mcp
	// row; hook and peer rows carry theirs in Mirror instead.
	AskerSessionUUID string
	AskerPolicy      AskerPolicy
	// HoldAnnouncement, when set, receives the owner announcement of a newly
	// created row instead of it firing at once; a reused row passes nothing.
	HoldAnnouncement func(announce func())
	// Cap is the caller-supplied per-(scope, scope_key) pending-request limit.
	// Zero means "use DefaultGuidanceRequestPendingCap" — see that constant's
	// doc comment for why this is a parameter rather than a config read here.
	Cap int

	// Mirror is set only by CreateMirroredGuidanceRequest, from a request that
	// passed NewGuidanceRequest; nil means a legacy agent_mcp create.
	Mirror *GuidanceRequestParams
}

// CreateAskInput carries one batched ask. The scope is Spec.ItemID's item, or the
// session when it is empty.
type CreateAskInput struct {
	Spec             AskSpec // from NewAskSpec, then WithTargets
	SessionUUID      string  // required without Spec.ItemID
	AskerSessionUUID string
	AskerPolicy      AskerPolicy // AskerTakesOver hands a reused row to this asker
	// HoldAnnouncement is CreateGuidanceRequestInput.HoldAnnouncement.
	HoldAnnouncement func(announce func())
}

// HasPendingAskEffects reports an effect of a batched ask that is still to be applied.
func (d GuidanceRequestData) HasPendingAskEffects() bool {
	var effects []AskEffectResult
	if d.AskEffectsJSON == "" || json.Unmarshal([]byte(d.AskEffectsJSON), &effects) != nil {
		return false
	}
	return slices.ContainsFunc(effects, func(e AskEffectResult) bool { return e.Status == AskEffectPending })
}
