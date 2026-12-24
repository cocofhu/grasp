package store

import (
	"context"
	"errors"
	"net/http"
	"time"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

type Store struct{ db database.Handle }

func New(db *gorm.DB) *Store { return &Store{db: database.NewHandle(db)} }

func (s *Store) Now() time.Time { return s.db.For(context.Background()).NowFunc() }

func (s *Store) ListConnections() ([]ModelConnection, error) {
	var rows []ModelConnection
	err := s.db.For(context.Background()).Order("created_at desc").Find(&rows).Error
	return rows, err
}

func (s *Store) GetConnection(ctx context.Context, id string) (ModelConnection, error) {
	var row ModelConnection
	err := s.db.For(ctx).WithContext(ctx).First(&row, "id = ?", id).Error
	return row, err
}

func (s *Store) CreateConnection(ctx context.Context, row *ModelConnection) error {
	return s.db.For(ctx).WithContext(ctx).Create(row).Error
}

func (s *Store) SaveConnection(ctx context.Context, row *ModelConnection) error {
	return s.updateRevision(ctx, row, row.ID, row.Revision-1)
}

func (s *Store) DeleteConnection(id string) (int64, error) {
	result := s.db.For(context.Background()).Delete(&ModelConnection{}, "id = ?", id)
	return result.RowsAffected, result.Error
}

func DeleteConnectionsForCredential(ctx context.Context, credentialID string) error {
	var transaction database.Handle
	db := transaction.For(ctx)
	if db == nil {
		return errors.New("model connection deletion requires a credential transaction")
	}
	return db.Where("credential_id = ?", credentialID).Delete(&ModelConnection{}).Error
}

func (s *Store) ListConfigurations() ([]ModelConfiguration, error) {
	var rows []ModelConfiguration
	err := s.db.For(context.Background()).Order("created_at desc").Find(&rows).Error
	return rows, err
}

func (s *Store) GetConfiguration(id string) (ModelConfiguration, error) {
	var row ModelConfiguration
	err := s.db.For(context.Background()).First(&row, "id = ?", id).Error
	return row, err
}

func (s *Store) CreateConfiguration(row *ModelConfiguration) error {
	return s.db.For(context.Background()).Create(row).Error
}

func (s *Store) SaveConfiguration(row *ModelConfiguration) error {
	return s.updateRevision(context.Background(), row, row.ID, row.Revision-1)
}

func (s *Store) DeleteConfiguration(id string) (int64, error) {
	result := s.db.For(context.Background()).Delete(&ModelConfiguration{}, "id = ?", id)
	return result.RowsAffected, result.Error
}

// Save would reinsert a row that was deleted between validation and update.
// Include zero-valued fields so clearing optional settings still works.
func (s *Store) updateRevision(ctx context.Context, row any, id string, previous uint64) error {
	db := s.db.For(ctx).WithContext(ctx)
	result := db.Model(row).Where("id = ? AND revision = ?", id, previous).
		Select("*").Omit("ID", "CreatedAt").Updates(row)
	if result.Error != nil || result.RowsAffected == 1 {
		return result.Error
	}
	var count int64
	if err := db.Model(row).Where("id = ?", id).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return gorm.ErrRecordNotFound
	}
	return apperr.New(http.StatusConflict, apperr.RequestConflict, "model settings changed. Refresh and retry", nil)
}
