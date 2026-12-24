// Package store owns notification read markers and baselines.
package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	notificationschema "github.com/cocofhu/grasp/plugins/conversation/notification/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

type Store struct{ db database.Handle }

func New(db *gorm.DB) Store { return Store{db: database.NewHandle(db)} }

func (s Store) EnsureBaseline(username string) (time.Time, error) {
	db := s.db.For(context.Background())
	var row notificationschema.NotificationBaseline
	err := db.Where("username = ?", username).First(&row).Error
	if err == nil {
		return row.EnabledAt, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return time.Time{}, err
	}
	now := sqlutil.WallTime(db)
	if err := db.Model(&notificationschema.NotificationBaseline{}).Clauses(clause.OnConflict{DoNothing: true}).Create(map[string]any{
		"username": username, "enabled_at": now, "created_at": now,
	}).Error; err != nil {
		return time.Time{}, err
	}
	if err := db.Where("username = ?", username).First(&row).Error; err != nil {
		return time.Time{}, err
	}
	return row.EnabledAt, nil
}
