package delivery

import (
	"context"

	"gorm.io/gorm"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// Commit persists the receipt, receiving reply and notification in the same transaction.
func Commit(ctx context.Context, db database.Handle, replies attachments.DeliveryReplies, target attachments.DeliveryTarget, file attachments.Attachment, receipt attachments.DeliveryReceiptWriter) (bool, error) {
	inserted := false
	err := db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ctx := database.WithTx(tx.Statement.Context, tx)
		if err := replies.LockReply(ctx, target); err != nil {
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
		if err := replies.AppendDeliveryToReply(ctx, target.SessionID, target.TurnID, target.ContextID, file); err != nil || target.Claim == "" {
			return err
		}
		return turnqueue.AppendDeliveryFrame(tx, target.SessionID, target.TurnID, target.Claim, file.Model())
	})
	return inserted && err == nil, err
}
