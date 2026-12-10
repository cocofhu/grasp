package sandboxops

import (
	"context"

	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/run"
	runapi "github.com/cocofhu/grasp/internal/run/api"
	"github.com/cocofhu/grasp/internal/solo"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
	"gorm.io/gorm"
)

// FileDelivery coordinates the receipt and its receiving conversation.
type FileDelivery struct {
	db   database.Handle
	run  runapi.FileDeliveryFlags
	solo soloapi.FileDeliveryReplies
}

func NewFileDelivery(db *gorm.DB) *FileDelivery {
	return &FileDelivery{db: database.NewHandle(db), run: run.NewFileDeliveryFlags(db), solo: solo.NewFileDeliveryReplies(db)}
}

func (s *FileDelivery) CommitDelivery(ctx context.Context, target artifactapi.DeliveryTarget, file artifactapi.Attachment, receipt artifactapi.DeliveryReceiptWriter) (bool, error) {
	inserted := false
	err := s.db.For(context.Background()).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ctx := database.WithTx(tx.Statement.Context, tx)
		var err error
		inserted, err = receipt.InsertDelivery(ctx)
		if err != nil || !inserted {
			return err
		}
		if target.SessionID != "" {
			return s.solo.AppendDeliveryToReply(ctx, target.SessionID, target.TurnID, target.ContextID, file)
		}
		if target.StateRunID != 0 {
			if err := s.run.MarkStateFileDelivery(ctx, target.StateRunID); err != nil {
				return err
			}
		}
		return s.run.MarkConversationFileDelivery(ctx, target.RunID, target.NodeID, target.Iteration)
	})
	return inserted, err
}
