package sessionstream

import (
	"testing"
	"time"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	pkgevents "github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/sshremote"
)

// TestConvertEventToProto_SessionAcknowledged verifies that EventSessionAcknowledged
// is converted to the SessionAcknowledged proto variant with correct fields (UT-GO-01).
func TestConvertEventToProto_SessionAcknowledged(t *testing.T) {
	t.Parallel()
	ts := time.Now()
	event := &events.Event{
		Type:      events.EventSessionAcknowledged,
		Timestamp: ts,
		SessionID: "session-abc",
		Context:   "user_skip",
	}

	protoEvent := convertEventToProto(event)

	if protoEvent == nil {
		t.Fatal("expected non-nil protoEvent")
	}

	ack, ok := protoEvent.Event.(*sessionv1.SessionEvent_SessionAcknowledged)
	if !ok {
		t.Fatalf("expected *SessionEvent_SessionAcknowledged, got %T", protoEvent.Event)
	}

	inner := ack.SessionAcknowledged
	if inner == nil {
		t.Fatal("expected non-nil SessionAcknowledgedEvent")
	}
	if inner.SessionId != "session-abc" {
		t.Errorf("SessionId = %q, want %q", inner.SessionId, "session-abc")
	}
	if inner.Reason != "user_skip" {
		t.Errorf("Reason = %q, want %q", inner.Reason, "user_skip")
	}
	if inner.AcknowledgedAt == nil {
		t.Error("AcknowledgedAt should not be nil")
	}
}

// TestConvertEventToProto_UserInteraction verifies that EventUserInteraction is
// converted to the UserInteraction proto variant with correct fields (UT-GO-02).
func TestConvertEventToProto_UserInteraction(t *testing.T) {
	t.Parallel()
	ts := time.Now()
	event := &events.Event{
		Type:            events.EventUserInteraction,
		Timestamp:       ts,
		SessionID:       "session-xyz",
		InteractionType: "INTERACTION_TYPE_TERMINAL_INPUT",
		Context:         "some context",
	}

	protoEvent := convertEventToProto(event)

	if protoEvent == nil {
		t.Fatal("expected non-nil protoEvent")
	}

	ui, ok := protoEvent.Event.(*sessionv1.SessionEvent_UserInteraction)
	if !ok {
		t.Fatalf("expected *SessionEvent_UserInteraction, got %T", protoEvent.Event)
	}

	inner := ui.UserInteraction
	if inner == nil {
		t.Fatal("expected non-nil UserInteractionEvent")
	}
	if inner.SessionId != "session-xyz" {
		t.Errorf("SessionId = %q, want %q", inner.SessionId, "session-xyz")
	}
	if inner.Context != "some context" {
		t.Errorf("Context = %q, want %q", inner.Context, "some context")
	}
	if inner.Type != sessionv1.UserInteractionEvent_INTERACTION_TYPE_TERMINAL_INPUT {
		t.Errorf("Type = %v, want INTERACTION_TYPE_TERMINAL_INPUT", inner.Type)
	}
}

// TestConvertEventToProto_UserInteraction_UnknownType verifies that an unknown
// InteractionType string falls back to UNSPECIFIED rather than panicking.
func TestConvertEventToProto_UserInteraction_UnknownType(t *testing.T) {
	t.Parallel()
	event := &events.Event{
		Type:            events.EventUserInteraction,
		Timestamp:       time.Now(),
		SessionID:       "session-xyz",
		InteractionType: "not_a_real_type",
		Context:         "ctx",
	}

	protoEvent := convertEventToProto(event)
	if protoEvent == nil {
		t.Fatal("expected non-nil protoEvent")
	}

	ui, ok := protoEvent.Event.(*sessionv1.SessionEvent_UserInteraction)
	if !ok {
		t.Fatalf("expected *SessionEvent_UserInteraction, got %T", protoEvent.Event)
	}
	if ui.UserInteraction.Type != sessionv1.UserInteractionEvent_INTERACTION_TYPE_UNSPECIFIED {
		t.Errorf("unknown type should map to UNSPECIFIED, got %v", ui.UserInteraction.Type)
	}
}

// TestConvertEventToProto_RemoteHealthChanged verifies that
// EventRemoteHealthChanged (session/sshremote.RemoteHealthProber, Epic 6.4)
// is converted to the RemoteHealthChanged proto variant with the Go
// string-typed RemoteConnectionState correctly mapped to the wire enum
// (ssh-remote-workspaces Epic 6.2, closing the gap where this event type had
// no oneof case and was silently dropped on the wire).
func TestConvertEventToProto_RemoteHealthChanged(t *testing.T) {
	event := &events.Event{
		Type:      events.EventRemoteHealthChanged,
		Timestamp: time.Now(),
		RemoteHealthPayload: &events.RemoteHealthEventPayload{
			RemoteName:    "prod-box",
			State:         sshremote.RemoteConnectionStateReconnecting,
			PreviousState: sshremote.RemoteConnectionStateConnected,
		},
	}

	protoEvent := convertEventToProto(event)
	if protoEvent == nil {
		t.Fatal("expected non-nil protoEvent")
	}

	rh, ok := protoEvent.Event.(*sessionv1.SessionEvent_RemoteHealthChanged)
	if !ok {
		t.Fatalf("expected *SessionEvent_RemoteHealthChanged, got %T", protoEvent.Event)
	}

	inner := rh.RemoteHealthChanged
	if inner == nil {
		t.Fatal("expected non-nil RemoteHealthChangedEvent")
	}
	if inner.RemoteName != "prod-box" {
		t.Errorf("RemoteName = %q, want %q", inner.RemoteName, "prod-box")
	}
	if inner.State != sessionv1.RemoteConnectionState_REMOTE_CONNECTION_STATE_RECONNECTING {
		t.Errorf("State = %v, want RECONNECTING", inner.State)
	}
	if inner.PreviousState != sessionv1.RemoteConnectionState_REMOTE_CONNECTION_STATE_CONNECTED {
		t.Errorf("PreviousState = %v, want CONNECTED", inner.PreviousState)
	}
}

// A remote that needs trust must reach the wire as its own state, not UNSPECIFIED (which the UI
// renders as nothing at all).
func TestRemoteConnectionStateToProto_should_MapNeedsTrust(t *testing.T) {
	t.Parallel()
	got := remoteConnectionStateToProto(sshremote.RemoteConnectionStateNeedsTrust)
	if got != sessionv1.RemoteConnectionState_REMOTE_CONNECTION_STATE_NEEDS_TRUST {
		t.Errorf("state = %v, want NEEDS_TRUST", got)
	}
}

// TestConvertEventToProto_RemoteHealthChanged_NilPayload verifies a nil
// RemoteHealthPayload doesn't panic and leaves the oneof unset rather than
// sending a RemoteHealthChangedEvent with zero-value fields indistinguishable
// from a real UNSPECIFIED state.
func TestConvertEventToProto_RemoteHealthChanged_NilPayload(t *testing.T) {
	event := &events.Event{
		Type:      events.EventRemoteHealthChanged,
		Timestamp: time.Now(),
	}

	protoEvent := convertEventToProto(event)
	if protoEvent == nil {
		t.Fatal("expected non-nil protoEvent")
	}
	if protoEvent.Event != nil {
		t.Errorf("expected nil oneof for nil RemoteHealthPayload, got %T", protoEvent.Event)
	}
}

// T-CT-02: the live event carries the same pending-decision answer the history
// record will, so a toast shown before any record exists agrees with it.
func TestEventConverter_ShouldStampIsPendingDecision_WhenLiveApprovalNeededOrUnstampedWarningAndNotWhenWarningIsAutoRemediating(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		typ  sessionv1.NotificationType
		md   map[string]string
		want bool
	}{
		{"approval needed", sessionv1.NotificationType_NOTIFICATION_TYPE_APPROVAL_NEEDED, nil, true},
		{"unstamped warning", sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING, nil, true},
		{"auto-remediating warning", sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING, map[string]string{pkgevents.MetadataKeyAutoRemediating: "true"}, false},
		{"info", sessionv1.NotificationType_NOTIFICATION_TYPE_INFO, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			protoEvent := convertEventToProto(&events.Event{
				Type:                 events.EventNotification,
				Timestamp:            time.Unix(1700000000, 0),
				SessionID:            "s1",
				NotificationType:     int32(tc.typ),
				NotificationMetadata: tc.md,
				NotificationID:       "n1",
			})
			n, ok := protoEvent.Event.(*sessionv1.SessionEvent_Notification)
			if !ok {
				t.Fatalf("expected *SessionEvent_Notification, got %T", protoEvent.Event)
			}
			if got := n.Notification.IsPendingDecision; got != tc.want {
				t.Errorf("IsPendingDecision = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestConvertEventToProto_should_NotPanic_When_SessionIsNilInstance(t *testing.T) {
	t.Parallel()
	var nilInst *instance.Instance
	for _, ev := range []*events.Event{
		events.NewSessionCreatedEvent(nilInst),
		events.NewSessionUpdatedEvent(nilInst, []string{"status"}),
	} {
		if ev.Session != nil {
			t.Fatal("Event.Session must be a true nil interface")
		}
		if got := convertEventToProto(ev); got == nil {
			t.Fatal("expected a proto event")
		}
		if eventInstance(ev) != nil {
			t.Fatal("eventInstance must be nil for a nil session")
		}
	}
}
