package store

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"
	"sync/atomic"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrNotFound is returned when a sandbox record does not exist.
var ErrNotFound = errors.New("sandbox not found")

// Store persists sandbox metadata.
type Store struct {
	db         *gorm.DB
	C          *cluster.Cluster
	Routes     *cluster.Routes
	plainReady atomic.Bool
}

// New builds a Store over the given GORM handle.
func New(db *gorm.DB) *Store { return &Store{db: db} }

// RunnerRoutes uses the shared client when lifecycle coordination is enabled.
func (s *Store) RunnerRoutes() *cluster.Routes {
	if s.C != nil {
		return s.C.Routes
	}
	return s.Routes
}

// Ready checks the backing store within the probe's deadline. Shared stores
// already read PostgreSQL when verifying the state key and checking Redis.
func (s *Store) Ready(ctx context.Context) error {
	if s.C != nil {
		return s.C.Ready(ctx)
	}
	db, err := s.db.DB()
	if err != nil {
		return err
	}
	return db.PingContext(ctx)
}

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

func labelsForWrite(sb *models.Sandbox) (map[string]string, error) {
	labels, err := sb.Labels()
	if err != nil {
		return nil, err
	}
	if err := ValidateLabels(labels); err != nil {
		return nil, err
	}
	return labels, nil
}

// Create inserts a new sandbox record.
func (s *Store) Create(ctx context.Context, sb *models.Sandbox) error {
	labels, err := labelsForWrite(sb)
	if err != nil {
		return err
	}
	if err := s.Prepare(ctx); err != nil {
		return err
	}
	v := s.encode(sb)
	owner, name := labels[managedLabel], labels[reservationLabel]
	if owner == "" || name == "" {
		v.ReservationKey = nil
		err = s.sess(ctx).Create(&v).Error
	} else {
		err = s.withReservation(ctx, owner, name, func(tx *gorm.DB, key string) error {
			closed, err := reservationClosed(tx, key)
			if err != nil {
				return err
			}
			if closed {
				return ErrClosedReservation
			}
			present, err := reservationPresent(tx, key)
			if err != nil {
				return err
			}
			if present {
				return ErrDuplicateReservation
			}
			v.ReservationKey = &key
			return tx.Create(&v).Error
		})
	}
	if err != nil {
		return err
	}
	sb.ReservationKey = v.ReservationKey
	sb.CreatedAt, sb.UpdatedAt = v.CreatedAt, v.UpdatedAt
	return nil
}

// Save cannot resurrect a removed sandbox or overwrite a newer transition.
func (s *Store) Save(ctx context.Context, sb *models.Sandbox) error {
	// Full-row updates also write labels. Only decode possible NUL escapes
	// here, since the backslash itself may be escaped.
	if strings.Contains(sb.LabelsJSON, `\u0000`) {
		if _, err := labelsForWrite(sb); err != nil {
			return err
		}
	}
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

// RecordDeleteProgress durably confirms observed writes before deletion
// can erase their evidence. The lifecycle guard serializes these updates.
func (s *Store) RecordDeleteProgress(ctx context.Context, sb *models.Sandbox) error {
	return s.updateDeleting(ctx, sb, "spec", s.encode(sb).SpecJSON)
}

// RecordDeleteError only annotates a pending cancellation. The transition
// into deleting anchors the confirmation window across retries and replicas.
// Updating this diagnostic must not advance that transition's timestamp.
func (s *Store) RecordDeleteError(ctx context.Context, sb *models.Sandbox) error {
	return s.updateDeleting(ctx, sb, "error", sb.Error)
}

func (s *Store) updateDeleting(ctx context.Context, sb *models.Sandbox, column, value string) error {
	res := s.sess(ctx).Model(&models.Sandbox{}).
		Where("id = ? AND status = ? AND updated_at = ?", sb.ID, models.StatusDeleting, sb.UpdatedAt).
		UpdateColumn(column, value)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errors.New("stale sandbox deletion")
	}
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

// Delete retires the admitted reservation in the same commit as the sandbox.
func (s *Store) Delete(ctx context.Context, id string) error {
	if err := s.Prepare(ctx); err != nil {
		return err
	}
	return s.sess(ctx).Transaction(func(tx *gorm.DB) error {
		// A competing delete may have committed while we waited for the row.
		// Once locked, a zero-row DELETE is a failed write.
		var sb models.Sandbox
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("reservation_key").Take(&sb, "id = ?", id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if sb.ReservationKey != nil {
			if err := lockReservation(tx, *sb.ReservationKey); err != nil {
				return err
			}
		}
		res := tx.Delete(&models.Sandbox{}, "id = ?", id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("sandbox deletion did not remove the locked row")
		}
		if sb.ReservationKey == nil {
			return nil
		}
		return s.recordClosure(tx, *sb.ReservationKey)
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
}

// ReconcileIDs separates cleanup from observation. Workers fetch the full
// record again under the lifecycle guard, so no credentials need decoding here.
// Use a stable unique key with the same ordering as Cluster.SweepStart.
func (s *Store) ReconcileIDs(ctx context.Context) (observe, remove []string, err error) {
	var rows []models.Sandbox
	if err := s.sess(ctx).Select("id", "status").Order("id COLLATE \"C\" DESC").Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	for _, row := range rows {
		if row.Status == models.StatusDeleting {
			remove = append(remove, row.ID)
		} else {
			observe = append(observe, row.ID)
		}
	}
	return observe, remove, nil
}

// DeletingIDs selects durable cleanup intents without loading private specs.
func (s *Store) DeletingIDs(ctx context.Context) ([]string, error) {
	var ids []string
	err := s.sess(ctx).Model(&models.Sandbox{}).Where("status = ?", models.StatusDeleting).Order(`id COLLATE "C" DESC`).Pluck("id", &ids).Error
	return ids, err
}

const poolRecord = "gateway/pool/v1"

// ClaimPool reads the immutable claim on restart, even when the pool is empty.
// On first boot PostgreSQL serializes competing inserts on the primary key.
// A separate read observes the winner after waiting for a competing insert.
func (s *Store) ClaimPool(ctx context.Context, digest string) error {
	if err := s.Prepare(ctx); err != nil {
		return err
	}
	if err := s.VerifyPool(ctx, digest); !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	db, err := s.db.DB()
	if err != nil {
		return err
	}
	const name = poolRecord
	body := digest
	if s.C != nil {
		body = s.C.Encode(name, digest)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO gateway_state(name,body,revision) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", name, body, rand.Text()); err != nil {
		return err
	}
	return s.VerifyPool(ctx, digest)
}

// VerifyPool compares the existing claim without initializing a missing one.
func (s *Store) VerifyPool(ctx context.Context, digest string) error {
	db, err := s.db.DB()
	if err != nil {
		return err
	}
	const name = poolRecord
	var saved string
	if err := db.QueryRowContext(ctx, "SELECT body FROM gateway_state WHERE name=$1", name).Scan(&saved); err != nil {
		return err
	}
	if s.C != nil {
		saved, err = s.C.Decode(name, saved)
		if err != nil {
			return err
		}
	}
	if !hmac.Equal([]byte(saved), []byte(digest)) {
		return errors.New("gateway pool ID, signing key or resource target differs from this installation")
	}
	return nil
}
