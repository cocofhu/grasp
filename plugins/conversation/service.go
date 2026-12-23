// Package conversation assembles message storage and user notifications.
package conversation

import (
	"context"
	"errors"
	"os"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/config"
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

func New(ctx context.Context, cfg *config.Config, storage Storage, wakeups turnqueue.Wakeups) (*Service, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if wakeups == nil && os.Getenv("GRASP_REDIS_URL") != "" {
		return nil, errors.New("GRASP_REDIS_URL requires the redis plugin in this profile")
	}
	db := storage.Database()
	queues, err := turnqueue.OpenPendingStore(db, cfg.Engine.MaxConcurrentTurns)
	if err != nil {
		return nil, err
	}
	rows := records.NewRecords(db)
	return &Service{Queues: queues.WithWakeups(wakeups), Records: rows, Notifications: notification.New(db, rows)}, nil
}
