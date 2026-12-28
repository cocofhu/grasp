package store

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

// DeviceLogin stores a short-lived, encrypted authorization request. The lease
// is held across provider I/O, never a transaction or database connection.
type DeviceLogin struct {
	TenantID   string `gorm:"primaryKey;size:32;not null;<-:create"`
	ID         string `gorm:"primaryKey;size:48"`
	Owner      string `gorm:"size:255;not null;index:idx_device_owner"`
	Provider   string `gorm:"size:16;not null;index:idx_device_owner"`
	Payload    string `gorm:"type:text;not null" json:"-"`
	Interval   time.Duration
	NextPoll   int64
	ExpiresAt  int64 `gorm:"index"`
	LeaseUntil int64
	Lease      string `gorm:"size:36"`
}

func (s *Store) StartDevice(ctx context.Context, row *DeviceLogin, now int64, limit int) error {
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Serialize admission on the installation's key row. SQLite serializes
		// writers on the first delete, before we count this owner's sessions.
		if tx.Name() != sqlutil.SQLiteDialect {
			var key CredentialKey
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("tenant_id").Find(&key).Error; err != nil {
				return err
			}
		}
		// An exchange started before expiry may still be saving its result.
		if err := tx.Where("expires_at <= ? AND lease_until <= ?", now, now).Delete(&DeviceLogin{}).Error; err != nil {
			return err
		}
		var ids []string
		if err := tx.Model(&DeviceLogin{}).Where("owner = ? AND provider = ?", row.Owner, row.Provider).
			Order("expires_at DESC, id DESC").Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) >= limit {
			if err := tx.Where("id IN ?", ids[limit-1:]).Delete(&DeviceLogin{}).Error; err != nil {
				return err
			}
		}
		return tx.Create(row).Error
	})
}

func (s *Store) Device(ctx context.Context, owner, provider, id string) (DeviceLogin, error) {
	var row DeviceLogin
	err := s.db.For(ctx).WithContext(ctx).Where("id = ? AND owner = ? AND provider = ?", id, owner, provider).Take(&row).Error
	return row, err
}

func (s *Store) ClaimDevice(ctx context.Context, row DeviceLogin, now, until int64, lease string) (bool, error) {
	result := s.db.For(ctx).WithContext(ctx).Model(&row).
		Where("next_poll <= ? AND lease_until <= ? AND expires_at > ?", now, now, now).
		Updates(map[string]any{"lease": lease, "lease_until": until})
	return result.RowsAffected == 1, result.Error
}

// FinishDevice rejects stale responses after cancellation, pruning or takeover.
func (s *Store) FinishDevice(ctx context.Context, row DeviceLogin, terminal bool) (bool, error) {
	db := s.db.For(ctx).WithContext(ctx).Model(&row).Where("lease = ?", row.Lease)
	var result *gorm.DB
	if terminal {
		result = db.Delete(&row)
	} else {
		result = db.Updates(map[string]any{"lease": "", "lease_until": 0, "next_poll": row.NextPoll, "interval": row.Interval})
	}
	return result.RowsAffected == 1, result.Error
}

func (s *Store) CancelDevice(ctx context.Context, owner, provider, id string) error {
	return s.db.For(ctx).WithContext(ctx).Where("id = ? AND owner = ? AND provider = ?", id, owner, provider).Delete(&DeviceLogin{}).Error
}
