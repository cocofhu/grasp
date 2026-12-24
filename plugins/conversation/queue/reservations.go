package turnqueue

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

// Reservations uses the database clock for liveness. Expired holders cannot
// renew, even if the original controller resumes after another node swept it.
type Reservations struct {
	db    *gorm.DB
	files *filestore.Store
}

func requestKey(key string) string {
	digest := sha256.Sum256([]byte(key))
	return hex.EncodeToString(digest[:])
}

func (r *Reservations) HoldPreparation(key string) (func(), error) {
	return r.reserve(context.Background(), turnqueueschema.ChatReservation{ID: uuid.NewString(), RequestKey: requestKey(key)})
}
func (r *Reservations) Preparing(key string) (bool, error) {
	var n int64
	err := r.live(r.db).Where("request_key = ?", requestKey(key)).Count(&n).Error
	return n > 0, err
}

func (r *Reservations) live(db *gorm.DB) *gorm.DB {
	return db.Model(&turnqueueschema.ChatReservation{}).Where("expires_at > " + clockMillis(db))
}

func (r *Reservations) reserve(ctx context.Context, row turnqueueschema.ChatReservation) (func(), error) {
	db := r.db.WithContext(ctx)
	now, err := databaseMillis(db)
	if err != nil {
		return nil, err
	}
	row.ExpiresAt = now + leaseDuration.Milliseconds()
	if err := db.Create(&row).Error; err != nil {
		return nil, err
	}
	lifetime, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-lifetime.Done():
				return
			case <-ticker.C:
				tx := r.live(r.db.WithContext(lifetime)).Where("id = ?", row.ID).UpdateColumn("expires_at", gorm.Expr(clockMillis(r.db)+" + ?", leaseDuration.Milliseconds()))
				if tx.Error == nil && tx.RowsAffected == 0 {
					return
				}
			}
		}
	}()
	return sync.OnceFunc(func() {
		cancel()
		<-done
		ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		db := r.db.WithContext(ctx)
		if row.Transfer {
			if db.Model(&row).UpdateColumn("expires_at", 0).Error != nil {
				return
			}
		}
		_ = r.retire(ctx, row)
	}), nil
}

// Reserve first so a crash during upload leaves the archive discoverable.
// Publish the reference only while the original lease is still alive.
func (r *Reservations) StageTransfer(ctx context.Context, data []byte) (string, func(), error) {
	id := uuid.NewString()
	release, err := r.reserve(ctx, turnqueueschema.ChatReservation{ID: id, Transfer: true})
	if err != nil {
		return "", nil, err
	}
	archive, err := r.files.PrepareWorkspaceArchive(ctx, id)
	if err == nil {
		var ref string
		ref, _, err = r.files.Put(archive, bytes.NewReader(data), filestore.Bytes)
		if err == nil {
			tx := r.live(r.db.WithContext(ctx)).Where("id = ?", id).UpdateColumn("payload_ref", ref)
			err = tx.Error
			if err == nil && tx.RowsAffected != 1 {
				err = ErrQueueReplaced
			}
		}
	}
	if err != nil {
		release()
		return "", nil, err
	}
	return id, release, nil
}

func (r *Reservations) transfer(ctx context.Context, id string) (string, error) {
	var row turnqueueschema.ChatReservation
	err := r.live(r.db.WithContext(ctx)).Where("id = ? AND transfer = ?", id, true).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && row.PayloadRef == "" {
		return "", fs.ErrNotExist
	}
	return row.PayloadRef, err
}

func (r *Reservations) TransferActive(id string) (bool, error) {
	_, err := r.transfer(context.Background(), id)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (r *Reservations) ReadTransfer(ctx context.Context, id string) ([]byte, error) {
	ref, err := r.transfer(ctx, id)
	if err != nil {
		return nil, err
	}
	return r.files.Read(ctx, ref)
}

func (r *Reservations) retire(ctx context.Context, row turnqueueschema.ChatReservation) error {
	if row.Transfer {
		if err := r.files.RemoveWorkspaceArchive(ctx, row.ID); err != nil {
			return err
		}
	}
	return r.db.WithContext(ctx).Delete(&row).Error
}

func (r *Reservations) SweepTransfers() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var rows []turnqueueschema.ChatReservation
	if err := r.db.WithContext(ctx).Where("expires_at <= " + clockMillis(r.db)).Limit(100).Find(&rows).Error; err != nil {
		return err
	}
	var failures error
	for _, row := range rows {
		failures = errors.Join(failures, r.retire(ctx, row))
	}
	return failures
}
