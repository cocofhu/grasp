package store

import (
	"time"

	"gorm.io/gorm"
)

type Store struct{ db *gorm.DB }

func New(db *gorm.DB) *Store { return &Store{db: db} }

func (s *Store) Now() time.Time { return s.db.NowFunc() }

func (s *Store) ListConnections() ([]ModelConnection, error) {
	var rows []ModelConnection
	err := s.db.Order("created_at desc").Find(&rows).Error
	return rows, err
}

func (s *Store) GetConnection(id string) (ModelConnection, error) {
	var row ModelConnection
	err := s.db.First(&row, "id = ?", id).Error
	return row, err
}

func (s *Store) CreateConnection(row *ModelConnection) error { return s.db.Create(row).Error }

func (s *Store) SaveConnection(row *ModelConnection) error { return s.db.Save(row).Error }

func (s *Store) DeleteConnection(id string) (int64, error) {
	result := s.db.Delete(&ModelConnection{}, "id = ?", id)
	return result.RowsAffected, result.Error
}

func DeleteConnectionsForCredential(tx *gorm.DB, credentialID string) error {
	return tx.Where("credential_id = ?", credentialID).Delete(&ModelConnection{}).Error
}

func (s *Store) ListConfigurations() ([]ModelConfiguration, error) {
	var rows []ModelConfiguration
	err := s.db.Order("created_at desc").Find(&rows).Error
	return rows, err
}

func (s *Store) GetConfiguration(id string) (ModelConfiguration, error) {
	var row ModelConfiguration
	err := s.db.First(&row, "id = ?", id).Error
	return row, err
}

func (s *Store) CreateConfiguration(row *ModelConfiguration) error { return s.db.Create(row).Error }

func (s *Store) SaveConfiguration(row *ModelConfiguration) error { return s.db.Save(row).Error }

func (s *Store) DeleteConfiguration(id string) (int64, error) {
	result := s.db.Delete(&ModelConfiguration{}, "id = ?", id)
	return result.RowsAffected, result.Error
}
