package turnqueue

import (
	"bytes"
	"maps"
	"slices"

	"gorm.io/gorm"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

// syncPendingTurns runs after locking and verifying the entire FIFO. Keep
// existing rows in place: even assigning the same payload to a column would
// send its bytes through the file serializer and sync the object again.
func syncPendingTurns(tx *gorm.DB, key string, before []turnqueueschema.ChatPendingTurn, after []PendingTurn) error {
	remaining := make(map[string]turnqueueschema.ChatPendingTurn, len(before))
	for _, row := range before {
		remaining[row.ID] = row
	}
	var additions []turnqueueschema.ChatPendingTurn
	for i, turn := range after {
		row := turnqueueschema.ChatPendingTurn{ID: turn.ID, SessionID: key, Position: i, Started: turn.Started, Payload: turn.Payload}
		row.ActivationClaim, row.ActivationDigest = activationClaim(turn)
		if old, found := remaining[turn.ID]; found {
			if err := updatePendingTurn(tx, old, &row); err != nil {
				return err
			}
			delete(remaining, turn.ID)
			continue
		}
		if turn.RequestID != "" {
			receipt := turnqueueschema.ChatReceipt{SessionID: key, RequestID: turn.RequestID, TurnID: turn.ID, Digest: turn.Digest}
			if err := requireRows(tx.Create(&receipt), 1); err != nil {
				return err
			}
		}
		additions = append(additions, row)
	}
	if len(remaining) != 0 {
		remove := tx.Where("session_id = ? AND id IN ?", key, slices.Collect(maps.Keys(remaining))).Delete(&turnqueueschema.ChatPendingTurn{})
		if err := requireRows(remove, len(remaining)); err != nil {
			return err
		}
	}
	if len(additions) != 0 {
		if err := requireRows(tx.Create(&additions), len(additions)); err != nil {
			return err
		}
	}
	if len(after) == 0 {
		return nil
	}
	return recordStandaloneSteer(tx, key, before, after[0])
}

func updatePendingTurn(tx *gorm.DB, before turnqueueschema.ChatPendingTurn, row *turnqueueschema.ChatPendingTurn) error {
	var fields []string
	if before.Position != row.Position {
		fields = append(fields, "position")
	}
	if before.Started != row.Started {
		fields = append(fields, "started")
	}
	if before.ActivationClaim != row.ActivationClaim || before.ActivationDigest != row.ActivationDigest {
		fields = append(fields, "activation_claim", "activation_digest")
	}
	if !bytes.Equal(before.Payload, row.Payload) {
		fields = append(fields, "payload")
	}
	if len(fields) == 0 {
		return nil
	}
	update := tx.Model(&turnqueueschema.ChatPendingTurn{}).Where("session_id = ? AND id = ?", row.SessionID, row.ID).Select(fields).Updates(row)
	return requireRows(update, 1)
}

// A trigger can silently skip an insert, update or deletion. Acknowledge
// neither the edit nor its receipt if any part of the change is missing.
func requireRows(result *gorm.DB, count int) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != int64(count) {
		return ErrPendingSave
	}
	return nil
}
