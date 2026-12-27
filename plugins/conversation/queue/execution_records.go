package turnqueue

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	records "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

// InterruptedTurns limits recovery to settling a lost activation or committing
// the result that was saved in its queue before the controller stopped.
type InterruptedTurns interface {
	SettleOwnedTurn(sessionID, turnID, claim string) (bool, error)
	SaveTurnResult(sessionID, turnID string, started time.Time, out conversationturn.TurnResult,
		readFiles func(context.Context, string, string) ([]attachments.ArtifactAttachment, error),
	) error
}

// ExecutionRecords separates the live worker from the recovery worker.
// Both guards lock the same queue head in the transcript write transaction.
type ExecutionRecords struct {
	Active      records.Records
	Interrupted InterruptedTurns
}

func NewExecutionRecords(db *gorm.DB) *ExecutionRecords {
	return &ExecutionRecords{
		Active: records.NewExecutionRecords(db, func(tx *gorm.DB, id, turn, claim string) error {
			return verifyActivation(tx, id, turn, claim, false)
		}, revokePlatform),
		Interrupted: records.NewExecutionRecords(db, GuardInterrupted, revokePlatform),
	}
}
