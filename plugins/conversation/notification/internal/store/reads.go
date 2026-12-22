// Package store owns notification read markers and baselines.
package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/storage/database"
	notificationschema "github.com/cocofhu/grasp/plugins/conversation/notification/schema"
)

type Store struct{ db database.Handle }

func New(db *gorm.DB) Store { return Store{db: database.NewHandle(db)} }

func (s Store) InsertRead(username, sessionID string) error {
	row := notificationschema.NotificationRead{
		Username:  username,
		SessionID: sessionID,
		ReadAt:    time.Now().UTC(),
	}
	return s.db.For(context.Background()).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "username"}, {Name: "session_id"}},
		DoNothing: true,
	}).Create(&row).Error
}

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
	now := time.Now().UTC()
	row = notificationschema.NotificationBaseline{
		Username:  username,
		EnabledAt: now,
		CreatedAt: now,
	}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return time.Time{}, err
	}
	if err := db.Where("username = ?", username).First(&row).Error; err != nil {
		return time.Time{}, err
	}
	return row.EnabledAt, nil
}

func (s Store) ReadSet(username string, sessionIDs []string) (map[string]struct{}, error) {
	out := make(map[string]struct{}, len(sessionIDs))
	if len(sessionIDs) == 0 {
		return out, nil
	}
	var rows []notificationschema.NotificationRead
	if err := s.db.For(context.Background()).Where("username = ? AND session_id IN ?", username, sessionIDs).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.SessionID] = struct{}{}
	}
	return out, nil
}
