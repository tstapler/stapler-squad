package sessionstream

import (
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/adapters"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/notifications"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// remoteConnectionStateToProto maps session/sshremote.RemoteConnectionState
// (the Go string-typed state RemoteHealthProber owns) to the wire enum
// (Epic 6.2). Falls back to UNSPECIFIED for any value not in the three the
// prober's state machine actually produces, rather than panicking on an
// unrecognized string.
func remoteConnectionStateToProto(s sshremote.RemoteConnectionState) sessionv1.RemoteConnectionState {
	switch s {
	case sshremote.RemoteConnectionStateConnected:
		return sessionv1.RemoteConnectionState_REMOTE_CONNECTION_STATE_CONNECTED
	case sshremote.RemoteConnectionStateReconnecting:
		return sessionv1.RemoteConnectionState_REMOTE_CONNECTION_STATE_RECONNECTING
	case sshremote.RemoteConnectionStateDisconnected:
		return sessionv1.RemoteConnectionState_REMOTE_CONNECTION_STATE_DISCONNECTED
	case sshremote.RemoteConnectionStateNeedsTrust:
		return sessionv1.RemoteConnectionState_REMOTE_CONNECTION_STATE_NEEDS_TRUST
	default:
		return sessionv1.RemoteConnectionState_REMOTE_CONNECTION_STATE_UNSPECIFIED
	}
}

// convertEventToProto converts an internal event to a protobuf SessionEvent.
// This handles the mapping between the Go event bus and the gRPC streaming protocol.
func convertEventToProto(event *events.Event) *sessionv1.SessionEvent {
	protoEvent := &sessionv1.SessionEvent{
		Timestamp: timestamppb.New(event.Timestamp),
		Seq:       event.Seq,
		DeployId:  events.DeployID(),
	}

	switch event.Type {
	case events.EventSessionCreated:
		protoEvent.Event = &sessionv1.SessionEvent_SessionCreated{
			SessionCreated: &sessionv1.SessionCreatedEvent{
				Session: adapters.InstanceToProto(eventInstance(event), nil),
			},
		}

	case events.EventSessionUpdated:
		sessionUpdatedProto := &sessionv1.SessionUpdatedEvent{
			Session:       adapters.InstanceToProto(eventInstance(event), nil),
			UpdatedFields: event.UpdatedFields,
		}
		// Populate detection fields when detection data is present.
		// StatusUnknown (zero value) means "no detection data" — map it to UNSPECIFIED.
		if event.DetectedStatusTyped != detection.StatusUnknown {
			sessionUpdatedProto.DetectedStatus = detection.DetectedStatusToProto(event.DetectedStatusTyped)
			sessionUpdatedProto.DetectedContext = event.DetectedContext
		}
		protoEvent.Event = &sessionv1.SessionEvent_SessionUpdated{
			SessionUpdated: sessionUpdatedProto,
		}

	case events.EventSessionDeleted:
		protoEvent.Event = &sessionv1.SessionEvent_SessionDeleted{
			SessionDeleted: &sessionv1.SessionDeletedEvent{
				SessionId: event.SessionID,
				Reason:    "", // Optional: could be populated from event context
			},
		}

	case events.EventNotification:
		protoEvent.Event = &sessionv1.SessionEvent_Notification{
			Notification: &sessionv1.NotificationEvent{
				SessionId:        event.SessionID,
				SessionName:      event.Context, // SessionName stored in Context field
				NotificationType: sessionv1.NotificationType(event.NotificationType),
				Priority:         sessionv1.NotificationPriority(event.NotificationPriority),
				Title:            event.NotificationTitle,
				Message:          event.NotificationMessage,
				Metadata:         event.NotificationMetadata,
				Timestamp:        timestamppb.New(event.Timestamp),
				NotificationId:   event.NotificationID,
				// A live event is unread by definition, so read=false.
				IsPendingDecision: notifications.IsPendingDecision(event.NotificationType, event.NotificationMetadata, false),
			},
		}

	case events.EventSessionAcknowledged:
		protoEvent.Event = &sessionv1.SessionEvent_SessionAcknowledged{
			SessionAcknowledged: &sessionv1.SessionAcknowledgedEvent{
				SessionId:      event.SessionID,
				AcknowledgedAt: timestamppb.New(event.Timestamp),
				Reason:         event.Context,
			},
		}

	case events.EventUserInteraction:
		interactionType := sessionv1.UserInteractionEvent_INTERACTION_TYPE_UNSPECIFIED
		if v, ok := sessionv1.UserInteractionEvent_InteractionType_value[event.InteractionType]; ok {
			interactionType = sessionv1.UserInteractionEvent_InteractionType(v)
		}
		protoEvent.Event = &sessionv1.SessionEvent_UserInteraction{
			UserInteraction: &sessionv1.UserInteractionEvent{
				SessionId: event.SessionID,
				Type:      interactionType,
				Context:   event.Context,
			},
		}

	case events.EventApprovalResponse:
		protoEvent.Event = &sessionv1.SessionEvent_ApprovalResponse{
			ApprovalResponse: &sessionv1.ApprovalResponseEvent{
				SessionId:   event.SessionID,
				Approved:    event.Approved,
				Context:     event.Context, // carries approval ID for client-side correlation
				RespondedAt: timestamppb.New(event.Timestamp),
			},
		}

	case events.EventRemoteHealthChanged:
		if event.RemoteHealthPayload != nil {
			protoEvent.Event = &sessionv1.SessionEvent_RemoteHealthChanged{
				RemoteHealthChanged: &sessionv1.RemoteHealthChangedEvent{
					RemoteName:    event.RemoteHealthPayload.RemoteName,
					State:         remoteConnectionStateToProto(event.RemoteHealthPayload.State),
					PreviousState: remoteConnectionStateToProto(event.RemoteHealthPayload.PreviousState),
				},
			}
		}
	}

	return protoEvent
}

// createInitialSnapshotEvent creates a SessionCreated event for initial snapshot.
// This is used when a client first connects to WatchSessions to receive current state.
func createInitialSnapshotEvent(instance *instance.Instance) *sessionv1.SessionEvent {
	return &sessionv1.SessionEvent{
		Timestamp: timestamppb.Now(),
		Event: &sessionv1.SessionEvent_SessionCreated{
			SessionCreated: &sessionv1.SessionCreatedEvent{
				Session: adapters.InstanceToProto(instance, nil),
			},
		},
	}
}

// eventInstance recovers the concrete *instance.Instance published on the bus;
// nil when the event carries no session (or a non-Instance SessionRef).
func eventInstance(event *events.Event) *instance.Instance {
	inst, _ := event.Session.(*instance.Instance)
	return inst
}
