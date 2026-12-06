package engine

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/chatcmd"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

// appendContextCommand records a context command and its acknowledgement in
// the node's language l.
func appendContextCommand(l lang.Tag, messages []models.ReactMessage, item *reviewQueueItem) []models.ReactMessage {
	human := models.ReactMessage{
		Role: models.ReactMessageRoleHuman, Text: item.Text, At: time.Now().Format(time.RFC3339), TurnID: item.ID,
		ClientMessageID: item.ClientMessageID, GateNodeID: item.GateNodeID, ContextCommand: item.Command.Name,
	}
	ack := human
	ack.Role, ack.Text, ack.Outcome = models.ReactMessageRoleAgent, chatcmd.Scheduled(l, item.Command.Name), models.OutcomeOK
	return append(messages, human, ack)
}

func (e *Engine) saveContextCommand(ctx context.Context, conv *models.ReactConversation, item *reviewQueueItem) (bool, error) {
	conv.Messages = appendContextCommand(e.nodeLanguageOf(conv.RunID, conv.NodeID), conv.Messages, item)
	if err := e.db.WithContext(ctx).Model(conv).Select("Messages").Updates(conv).Error; err != nil {
		return ctx.Err() != nil, err
	}
	if item.Source == string(models.ReviewTurnSourceGate) {
		// Gate preview also renders acknowledgments through the live event stream.
		e.publishAcp(conv.RunID, conv.NodeID, []models.AcpEvent{{Kind: models.AcpKindMessage, Text: conv.Messages[len(conv.Messages)-1].Text}}, true)
	}
	e.publishReact(conv.RunID, conv.NodeID)
	return false, nil
}
