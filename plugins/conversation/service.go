// Package conversation assembles message storage and user notifications.
package conversation

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/notification"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	records "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
)

type Storage interface{ Database() *gorm.DB }
type Service struct {
	Queues        *turnqueue.PendingStore
	Records       records.Records
	Notifications *notification.Service
}

func New(ctx context.Context, maxConcurrentTurns func() int, storage Storage, wakeups turnqueue.Wakeups) (*Service, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	db := storage.Database()
	queues, err := turnqueue.OpenPendingStore(db, maxConcurrentTurns)
	if err != nil {
		return nil, err
	}
	rows := records.NewRecords(db)
	return &Service{Queues: queues.WithWakeups(wakeups), Records: rows, Notifications: notification.New(db, rows)}, nil
}
