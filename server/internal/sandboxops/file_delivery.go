package sandboxops

import (
	"context"

	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/database"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
	solo "github.com/cocofhu/grasp/internal/solo/api/storage"
	"gorm.io/gorm"
)

// FileDelivery coordinates the receipt and its receiving conversation.
type FileDelivery struct {
	db database.Handle

	solo soloapi.FileDeliveryReplies
}

func NewFileDelivery(db *gorm.DB) *FileDelivery {
	return &FileDelivery{db: database.NewHandle(db), solo: solo.NewFileDeliveryReplies(db)}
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
		return s.solo.AppendDeliveryToReply(ctx, target.SessionID, target.TurnID, target.ContextID, file)
	})
	return inserted, err
}
