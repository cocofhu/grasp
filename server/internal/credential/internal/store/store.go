package store

import (
	"context"
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/database"
	"gorm.io/gorm"
)

type Store struct {
	db                     database.Handle
	deleteModelConnections func(tx *gorm.DB, credentialID string) error
}

func New(db *gorm.DB, deleteModelConnections func(*gorm.DB, string) error) *Store {
	if db == nil {
		return nil
	}
	return &Store{db: database.NewHandle(db), deleteModelConnections: deleteModelConnections}
}

func (s *Store) List() ([]Credential, error) {
	var rows []Credential
	err := s.db.For(context.Background()).Order("created_at desc").Find(&rows).Error
	return rows, err
}

func (s *Store) Get(id string) (Credential, error) {
	return s.GetFor(context.Background(), id)
}

func (s *Store) GetFor(ctx context.Context, id string) (Credential, error) {
	var row Credential
	err := s.db.For(ctx).Where("id = ?", id).First(&row).Error
	return row, err
}

func (s *Store) GetEnabled(id string) (Credential, error) {
	var row Credential
	err := s.db.For(context.Background()).Where("id = ? AND enabled = ? AND revoked_at IS NULL", id, true).First(&row).Error
	return row, err
}

func (s *Store) ListByEnvKey(envKey string) ([]Credential, error) {
	var rows []Credential
	err := s.db.For(context.Background()).Where("env_key = ?", envKey).Find(&rows).Error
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

func (s *Store) Create(row *Credential) error {
	return s.db.For(context.Background()).Create(row).Error
}

func (s *Store) Update(row *Credential, previousValue string, previousRevision uint64) (int64, error) {
	result := s.db.For(context.Background()).Model(&Credential{}).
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

// Remove retains the transaction shared with legacy model connection deletion.
// #1474 moves both operations into the same lifecycle unit of work.
func (s *Store) Remove(id string, modelAccount func(Credential) (bool, error)) error {
	ctx := context.Background()
	return s.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := database.WithTx(ctx, tx)
		row, err := s.GetFor(txCtx, id)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return api.ErrCredentialNotFound
			}
			return err
		}
		removeConnections, err := modelAccount(row)
		if err != nil {
			return err
		}
		if removeConnections {
			if s.deleteModelConnections == nil {
				return errors.New("model connection deletion is not configured")
			}
			if err := s.deleteModelConnections(tx, id); err != nil {
				return err
			}
		}
		return s.Delete(txCtx, id)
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
