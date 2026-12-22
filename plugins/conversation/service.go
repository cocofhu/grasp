// Package conversation assembles message storage and user notifications.
package conversation

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/plugins/conversation/notification"
	records "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
)

type Storage interface{ Database() *gorm.DB }
type Service struct {
	Records       records.Records
	Notifications *notification.Service
}

func New(ctx context.Context, _ *config.Config, storage Storage) (*Service, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	db := storage.Database()
	rows := records.NewRecords(db)
	return &Service{Records: rows, Notifications: notification.New(db, rows)}, nil
}
