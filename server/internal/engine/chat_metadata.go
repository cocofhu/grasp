package engine

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
)

// applyReplyMetadata stores this provider call's reply metadata and failure
// kind. StateRun's token aggregate spans the whole visit.
func applyReplyMetadata(message *models.ReactMessage, turn runtime.ReactTurn) {
	message.ReplyMetadata = turn.ReplyMetadata()
	message.FailureKind = turn.FailureKind
	message.Outcome = models.OutcomeOK
	if turn.Err != nil || turn.SetupErr != nil {
		message.Outcome = models.OutcomeFailed
	}
	if execution := message.Execution; execution != nil && !execution.StartedAt.IsZero() {
		started, ended := execution.StartedAt, time.Now().UTC()
		message.StartedAt, message.EndedAt = &started, &ended
	}
}
