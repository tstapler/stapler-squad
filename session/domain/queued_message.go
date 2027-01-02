package domain

import (
	"errors"
	"slices"
	"time"
)

// Limits of a session's composer queue.
const (
	MaxQueuedMessagesPerSession = 20
	MaxQueuedMessageBytes       = 16 * 1024
	MaxQueuedAttachments        = 10
	QueuedMessageTTL            = 7 * 24 * time.Hour
	QueuedMessageEditLease      = 2 * time.Minute
)

// QueuedMessageExpired is the detail of a message that was not sent in time.
const QueuedMessageExpired = "expired before it could be sent"

// QueuedMessageInterrupted is the detail of a message whose delivery a restart cut off.
const QueuedMessageInterrupted = "the server restarted while this was being sent"

var (
	ErrComposerQueueFull   = errors.New("composer queue is full")
	ErrComposerMessageSize = errors.New("composer message is too large")
	ErrComposerInput       = errors.New("invalid composer message")
	ErrComposerKeyReused   = errors.New("client key already used for another message")
	ErrComposerNotFound    = errors.New("queued message not found")
)

// QueuedMessageState is where a queued message stands.
type QueuedMessageState string

const (
	QueuedMessageQueued     QueuedMessageState = "queued"
	QueuedMessageDelivering QueuedMessageState = "delivering"
	QueuedMessageDelivered  QueuedMessageState = "delivered"
	// QueuedMessageUnconfirmed: delivery could not be confirmed. It is never resent by itself.
	QueuedMessageUnconfirmed QueuedMessageState = "unconfirmed"
	QueuedMessageFailed      QueuedMessageState = "failed"
	QueuedMessageCancelled   QueuedMessageState = "cancelled"
)

var queuedMessageTransitions = map[QueuedMessageState][]QueuedMessageState{
	QueuedMessageQueued:     {QueuedMessageDelivering, QueuedMessageCancelled, QueuedMessageFailed},
	QueuedMessageDelivering: {QueuedMessageDelivered, QueuedMessageUnconfirmed, QueuedMessageFailed},
}

// CanTransitionTo reports whether a message may move from s to next.
func (s QueuedMessageState) CanTransitionTo(next QueuedMessageState) bool {
	return slices.Contains(queuedMessageTransitions[s], next)
}

// ComposerMode says how a message is to be delivered.
type ComposerMode string

const (
	ComposerModeQueue     ComposerMode = "queue"
	ComposerModeSendNow   ComposerMode = "send_now"
	ComposerModeInterrupt ComposerMode = "interrupt"
)

// IsValid reports whether m is a known mode.
func (m ComposerMode) IsValid() bool {
	return m == ComposerModeQueue || m == ComposerModeSendNow || m == ComposerModeInterrupt
}

// ComposerHoldReason says why a session's queue releases nothing.
type ComposerHoldReason string

const (
	ComposerHoldStopped             ComposerHoldReason = "stopped"
	ComposerHoldDeliveryFailed      ComposerHoldReason = "delivery_failed"
	ComposerHoldUnconfirmed         ComposerHoldReason = "unconfirmed"
	ComposerHoldTurnAbnormal        ComposerHoldReason = "turn_abnormal"
	ComposerHoldConversationChanged ComposerHoldReason = "conversation_changed"
)

// IsValid reports whether r is a known reason.
func (r ComposerHoldReason) IsValid() bool {
	switch r {
	case ComposerHoldStopped, ComposerHoldDeliveryFailed, ComposerHoldUnconfirmed,
		ComposerHoldTurnAbnormal, ComposerHoldConversationChanged:
		return true
	}
	return false
}

// QueuedMessageData is the ent-independent view of a queued message.
type QueuedMessageData struct {
	ID             string
	SessionUUID    string
	ClientKey      string
	Text           string
	Attachments    []string
	Mode           ComposerMode
	State          QueuedMessageState
	Version        int64
	Position       int64
	ConversationID string
	Detail         string
	EditHeldUntil  *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
	ExpiresAt      time.Time
}

// EnqueueMessageInput carries the fields of a new queued message.
type EnqueueMessageInput struct {
	SessionUUID    string
	ClientKey      string
	Text           string
	Attachments    []string
	Mode           ComposerMode
	ConversationID string
}
