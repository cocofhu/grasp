// Package conversation assembles message storage and user notifications.
package conversation

import (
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

func New(storage Storage, wakeups turnqueue.Wakeups) *Service {
	db := storage.Database()
	queues := turnqueue.NewPendingStore(db)
	rows := records.NewRecords(db)
	return &Service{Queues: queues.WithWakeups(wakeups), Records: rows, Notifications: notification.New(db, rows)}
}
