package store

import (
	"context"
	"errors"
	"sync/atomic"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/models"

	"gorm.io/gorm"
)

// ErrNotFound is returned when a sandbox record does not exist.
var ErrNotFound = errors.New("sandbox not found")

// Store persists sandbox metadata.
type Store struct {
	db         *gorm.DB
	C          *cluster.Cluster
	plainReady atomic.Bool
}

// New builds a Store over the given GORM handle.
func New(db *gorm.DB) *Store { return &Store{db: db} }

// Prepare claims the plaintext marker once per store. Encrypted stores
// already claimed and authenticated their marker in cluster.Open.
func (s *Store) Prepare(ctx context.Context) error {
	if s.C != nil || s.plainReady.Load() {
		return nil
	}
	db, err := s.db.DB()
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := cluster.ClaimPlain(ctx, db); err != nil {
		return err
	}
	s.plainReady.Store(true)
	return nil
}

func (s *Store) decode(sb *models.Sandbox) error {
	if s.C == nil {
		return nil
	}
	var err error
	sb.EnvJSON, err = s.C.Decode("env/"+sb.ID, sb.EnvJSON)
	if err != nil {
		return err
	}
	sb.SpecJSON, err = s.C.Decode("spec/"+sb.ID, sb.SpecJSON)
	return err
}
func (s *Store) encode(sb *models.Sandbox) models.Sandbox {
	v := *sb
	if s.C != nil {
		v.EnvJSON = s.C.Encode("env/"+sb.ID, v.EnvJSON)
		v.SpecJSON = s.C.Encode("spec/"+sb.ID, v.SpecJSON)
	}
	return v
}

func (s *Store) sess(ctx context.Context) *gorm.DB {
	if ctx == nil {
		return s.db
	}
	return s.db.WithContext(ctx)
}

// Create inserts a new sandbox record.
func (s *Store) Create(ctx context.Context, sb *models.Sandbox) error {
	if err := s.Prepare(ctx); err != nil {
		return err
	}
	v := s.encode(sb)
	if err := s.sess(ctx).Create(&v).Error; err != nil {
		return err
	}
	sb.CreatedAt, sb.UpdatedAt = v.CreatedAt, v.UpdatedAt
	return nil
}

// Save cannot resurrect a removed sandbox or overwrite a newer transition.
func (s *Store) Save(ctx context.Context, sb *models.Sandbox) error {
	if err := s.Prepare(ctx); err != nil {
		return err
	}
	v := s.encode(sb)
	res := s.sess(ctx).Model(&v).Where("id=? AND updated_at=?", sb.ID, sb.UpdatedAt).Select("*").Updates(&v)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errors.New("stale sandbox update")
	}
	sb.UpdatedAt = v.UpdatedAt
	return nil
}

// TransitionStatus sets status and error only while the record still has the
// observed status and version, so a concurrent lifecycle write wins. It reports
// whether the record changed.
func (s *Store) TransitionStatus(ctx context.Context, observed *models.Sandbox, to, reason string) (bool, error) {
	if err := s.Prepare(ctx); err != nil {
		return false, err
	}
	res := s.sess(ctx).Model(&models.Sandbox{}).Where("id = ? AND status = ? AND updated_at = ?", observed.ID, observed.Status, observed.UpdatedAt).
		Updates(map[string]any{"status": to, "error": reason})
	return res.RowsAffected > 0, res.Error
}

// FinishRuntimeRecovery never recreates a deleted row or overwrites a later
// stop, restore or reinstall. Runner instances do not publish endpoints.
func (s *Store) FinishRuntimeRecovery(ctx context.Context, interrupted *models.Sandbox, status, reason string) error {
	if err := s.Prepare(ctx); err != nil {
		return err
	}
	return s.sess(ctx).Model(&models.Sandbox{}).
		Where("id = ? AND status = ? AND updated_at = ? AND workload_released = ?", interrupted.ID, interrupted.Status, interrupted.UpdatedAt, false).
		Updates(map[string]any{"status": status, "error": reason}).Error
}

// Get returns a sandbox by id.
func (s *Store) Get(ctx context.Context, id string) (*models.Sandbox, error) {
	var sb models.Sandbox
	err := s.sess(ctx).First(&sb, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := s.decode(&sb); err != nil {
		return nil, err
	}
	return &sb, nil
}

// GetByName returns a sandbox by driver-native name (e.g. sbx-<id>).
func (s *Store) GetByName(ctx context.Context, name string) (*models.Sandbox, error) {
	var sb models.Sandbox
	err := s.sess(ctx).First(&sb, "name = ?", name).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := s.decode(&sb); err != nil {
		return nil, err
	}
	return &sb, nil
}

// ListFilter selects sandboxes. Empty Labels means no label filter.
type ListFilter struct {
	Labels map[string]string // all key/value pairs must match (AND)
}

// List returns sandbox records matching filter, newest first.
func (s *Store) List(ctx context.Context, filter ListFilter) ([]models.Sandbox, error) {
	var out []models.Sandbox
	err := s.sess(ctx).Order("created_at desc").Find(&out).Error
	for i := range out {
		if err := s.decode(&out[i]); err != nil {
			return nil, err
		}
	}
	if err != nil || len(filter.Labels) == 0 {
		return out, err
	}
	matched := make([]models.Sandbox, 0, len(out))
	for i := range out {
		labels, err := out[i].Labels()
		if err != nil {
			return nil, err
		}
		ok := true
		for k, v := range filter.Labels {
			if labels[k] != v {
				ok = false
				break
			}
		}
		if ok {
			matched = append(matched, out[i])
		}
	}
	return matched, nil
}

// Delete removes a sandbox record.
func (s *Store) Delete(ctx context.Context, id string) error {
	if err := s.Prepare(ctx); err != nil {
		return err
	}
	return s.sess(ctx).Delete(&models.Sandbox{}, "id = ?", id).Error
}
