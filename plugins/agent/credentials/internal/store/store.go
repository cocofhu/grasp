package store

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

type Store struct {
	db database.Handle
}

func New(db *gorm.DB) *Store {
	if db == nil {
		return nil
	}
	return &Store{db: database.NewHandle(db)}
}

func (s *Store) List() ([]Credential, error) {
	var rows []Credential
	err := s.db.For(context.Background()).Order("created_at desc").Find(&rows).Error
	return rows, err
}

func (s *Store) Get(ctx context.Context, id string) (Credential, error) {
	var row Credential
	err := s.db.For(ctx).WithContext(ctx).Where("id = ?", id).First(&row).Error
	return row, err
}

// Lock serializes account removal with connection creation and rebinding.
// SQLite acquires the writer lock before taking a read snapshot.
func (s *Store) Lock(ctx context.Context, id string) (Credential, error) {
	db := s.db.For(ctx).WithContext(ctx)
	if db.Name() == string(config.DatabaseDriverSQLite) {
		if err := db.Model(&Credential{}).Where("id = ?", id).UpdateColumn("secret_revision", gorm.Expr("secret_revision")).Error; err != nil {
			return Credential{}, err
		}
	}
	var row Credential
	err := db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, "id = ?", id).Error
	return row, err
}

func (s *Store) GetEnabled(id string) (Credential, error) {
	var row Credential
	err := s.db.For(context.Background()).Where("id = ? AND enabled = ? AND revoked_at IS NULL", id, true).First(&row).Error
	return row, err
}

func (s *Store) ListByEnvKey(ctx context.Context, envKey string) ([]Credential, error) {
	var rows []Credential
	err := s.db.For(ctx).WithContext(ctx).Where("env_key = ?", envKey).Find(&rows).Error
	return rows, err
}

func (s *Store) ListEnabled() ([]Credential, error) {
	var rows []Credential
	err := s.db.For(context.Background()).Where("enabled = ? AND revoked_at IS NULL", true).Find(&rows).Error
	return rows, err
}

func (s *Store) ListEnabledByEnvKey(envKey string) ([]Credential, error) {
	var rows []Credential
	err := s.db.For(context.Background()).Where("enabled = ? AND revoked_at IS NULL AND env_key = ?", true, envKey).Find(&rows).Error
	return rows, err
}

func (s *Store) Create(ctx context.Context, row *Credential) error {
	return s.db.For(ctx).WithContext(ctx).Create(row).Error
}

func (s *Store) Update(ctx context.Context, row *Credential, previousValue string, previousRevision uint64) (int64, error) {
	result := s.db.For(ctx).WithContext(ctx).Model(&Credential{}).
		Where("id = ? AND value_enc = ? AND secret_revision = ?", row.ID, previousValue, previousRevision).
		Select("*").Omit("id", "created_at").Updates(row)
	return result.RowsAffected, result.Error
}

func (s *Store) Revoke(id string, now time.Time) (int64, error) {
	result := s.db.For(context.Background()).Model(&Credential{}).Where("id = ?", id).
		Updates(map[string]any{"revoked_at": now, "enabled": false, "updated_at": now, "secret_revision": gorm.Expr("secret_revision + 1")})
	return result.RowsAffected, result.Error
}

func (s *Store) Clear(id string, now time.Time) (int64, error) {
	result := s.db.For(context.Background()).Model(&Credential{}).Where("id = ?", id).Updates(map[string]any{
		"value_enc": "", "metadata": nil, "secret_revision": gorm.Expr("secret_revision + 1"),
		"revoked_at": nil, "enabled": true, "updated_at": now,
	})
	return result.RowsAffected, result.Error
}

func (s *Store) Transaction(ctx context.Context, run func(context.Context) error) error {
	return s.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		return run(database.WithTx(ctx, tx))
	})
}

func (s *Store) Delete(ctx context.Context, id string) error {
	result := s.db.For(ctx).Delete(&Credential{}, "id = ?", id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return api.ErrCredentialNotFound
	}
	return nil
}

func (s *Store) SaveCodexLogin(id, previousValue, value string, revision uint64, now time.Time) (int64, error) {
	result := s.db.For(context.Background()).Model(&Credential{}).
		Where("id = ? AND value_enc = ? AND enabled = ? AND revoked_at IS NULL", id, previousValue, true).
		Updates(map[string]any{"value_enc": value, "updated_at": now, "secret_revision": revision})
	return result.RowsAffected, result.Error
}
