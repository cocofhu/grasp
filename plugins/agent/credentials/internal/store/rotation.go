package store

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/storage/database"
)

// CredentialKey contains the encrypted installation identifier. Every node
// must authenticate it before accepting credential writes, even on a fresh DB.
type CredentialKey struct {
	TenantID string `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
	Marker   string `gorm:"not null" json:"-"`
}

func (s *Store) TenantID(ctx context.Context) string { return database.TenantID(s.db.For(ctx)) }

func (s *Store) KeyMarker(ctx context.Context, first string) (string, error) {
	db := s.db.For(ctx).WithContext(ctx)
	if first != "" {
		if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&CredentialKey{Marker: first}).Error; err != nil {
			return "", err
		}
	}
	var row CredentialKey
	err := db.Take(&row).Error
	if first == "" && errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	return row.Marker, err
}

// Rewrap locks the key marker and changes only ciphertext. Credential versions,
// revocation state and user-visible modification times remain unchanged.
func (s *Store) Rewrap(ctx context.Context, rotate func(string) (string, error)) (int, error) {
	db := s.db.For(ctx).WithContext(ctx)
	lock := clause.Locking{Strength: "UPDATE"}
	var key CredentialKey
	if err := db.Clauses(lock).Take(&key).Error; err != nil {
		return 0, err
	}
	marker, err := rotate(key.Marker)
	if err != nil {
		return 0, err
	}
	var rows []Credential
	if err := db.Select("id", "value_enc").Clauses(lock).Where("value_enc <> ?", "").Order("id").Find(&rows).Error; err != nil {
		return 0, err
	}
	for _, row := range rows {
		value, err := rotate(row.ValueEnc)
		if err != nil {
			return 0, err
		}
		if err := replaceCiphertext(db.Model(&row).Where("value_enc = ?", row.ValueEnc), "value_enc", value); err != nil {
			return 0, err
		}
	}
	var sessions []DeviceLogin
	if err := db.Clauses(lock).Find(&sessions).Error; err != nil {
		return 0, err
	}
	for _, session := range sessions {
		payload, err := rotate(session.Payload)
		if err != nil {
			return 0, err
		}
		if err := replaceCiphertext(db.Model(&session).Where("payload = ?", session.Payload), "payload", payload); err != nil {
			return 0, err
		}
	}
	if err := replaceCiphertext(db.Model(&key).Where("marker = ?", key.Marker), "marker", marker); err != nil {
		return 0, err
	}
	return len(rows), nil
}

func replaceCiphertext(db *gorm.DB, field, value string) error {
	result := db.UpdateColumn(field, value)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("credential changed during offline rotation")
	}
	return nil
}
