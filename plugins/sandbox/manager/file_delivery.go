package sandboxops

import (
	"context"

	"gorm.io/gorm"

	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// FileDelivery coordinates the receipt and its receiving conversation.
type FileDelivery struct {
	db database.Handle

	conversation conversationapi.FileDeliveryReplies
}

func NewFileDelivery(db *gorm.DB) *FileDelivery {
	return &FileDelivery{db: database.NewHandle(db), conversation: conversationrecords.NewFileDeliveryReplies(db)}
}

func (s *FileDelivery) CommitDelivery(ctx context.Context, target artifactapi.DeliveryTarget, file artifactapi.Attachment, receipt artifactapi.DeliveryReceiptWriter) (bool, error) {
	inserted := false
	err := s.db.For(context.Background()).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ctx := database.WithTx(tx.Statement.Context, tx)
		if err := s.conversation.LockReply(ctx, target); err != nil {
			return err
		}
		if target.Claim != "" {
			owned, err := turnqueue.OwnsTurn(tx, target.SessionID, target.TurnID, target.Claim)
			if err != nil {
				return err
			}
			if !owned {
				return turnqueue.ErrQueueReplaced
			}
		}
		var err error
		inserted, err = receipt.InsertDelivery(ctx)
		if err != nil || !inserted {
			return err
		}
		if err := s.conversation.AppendDeliveryToReply(ctx, target.SessionID, target.TurnID, target.ContextID, file); err != nil || target.Claim == "" {
			return err
		}
		return turnqueue.AppendDeliveryFrame(tx, target.SessionID, target.TurnID, target.Claim, file.Model())
	})
	return inserted, err
}
