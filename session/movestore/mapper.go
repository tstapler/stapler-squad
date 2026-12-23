package movestore

import (
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/ent"
)

func moveToRecord(row *ent.SessionMove) movespec.MoveRecord {
	return movespec.MoveRecord{
		ID:             movespec.MoveID(row.ID),
		SessionUUID:    movespec.SessionUUID(row.SessionUUID),
		Role:           movespec.MoveRole(row.Role),
		PeerHostID:     movespec.HostID(row.PeerHostID),
		Phase:          row.Phase,
		SubState:       movespec.SubState(row.SubState),
		Terminal:       row.Terminal,
		Epoch:          movespec.Epoch(row.Epoch),
		BundleSHA256:   row.BundleSha256,
		BundleBytes:    row.BundleBytes,
		FallbackReason: movespec.FallbackReason(row.FallbackReason),
		TranscriptMode: movespec.TranscriptMode(row.TranscriptMode),
		LastErrorClass: row.LastErrorClass,
		LastErrorStep:  row.LastErrorStep,
		LastError:      row.LastError,
		IntentAt:       row.IntentAt,
		DeadlineAt:     row.DeadlineAt,
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
	}
}

func ownershipToRecord(row *ent.SessionOwnership) movespec.OwnershipRecord {
	return movespec.OwnershipRecord{
		SessionUUID:   movespec.SessionUUID(row.ID),
		OwnerHostID:   movespec.HostID(row.OwnerHostID),
		Epoch:         movespec.Epoch(row.Epoch),
		State:         movespec.OwnershipState(row.State),
		MovedToHostID: movespec.HostID(row.MovedToHostID),
		TombstoneAt:   row.TombstoneAt,
		RetentionHold: row.RetentionHold,
		UpdatedAt:     row.UpdatedAt,
	}
}

func stepToRecord(row *ent.SessionMoveStep) movespec.StepRecord {
	return movespec.StepRecord{
		MoveID:        movespec.MoveID(row.MoveID),
		Step:          row.Step,
		RequestSHA256: row.RequestSha256,
		Status:        row.ResponseStatus,
		Body:          row.ResponseBody,
	}
}
