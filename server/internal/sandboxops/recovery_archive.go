package sandboxops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxbackup"
)

// RecoveryArchives coordinates archive objects with the Sandbox record's saved
// recovery points. The caller holds the per-resident lock.
type RecoveryArchives struct {
	Store func() sandboxbackup.Store
}

func (a RecoveryArchives) Save(ctx context.Context, id uint, points *[]models.SandboxRecoveryPoint,
	archive func(context.Context) (io.ReadCloser, error), persist func([]models.SandboxRecoveryPoint) error) error {
	key := fmt.Sprintf("sandboxes/%d/%s.tar.gz", id, uuid.NewString())
	// Write the cleanup key before creating the archive so that a failed
	// database commit leaves the object tracked for cleanup.
	point := models.SandboxRecoveryPoint{Store: a.Store().Kind(), Key: key, CreatedAt: time.Now(), Deleting: true}
	*points = append([]models.SandboxRecoveryPoint{point}, *points...)
	if err := persist(*points); err != nil {
		return err
	}
	rc, err := archive(ctx)
	if err != nil {
		return err
	}
	obj, err := a.Store().Put(ctx, key, rc)
	_ = rc.Close()
	if err != nil {
		return err
	}
	point.SHA256, point.Size = obj.SHA256, obj.Size
	(*points)[0] = point
	if err := persist(*points); err != nil {
		return err
	}
	if err := a.Verify(ctx, point); err != nil {
		return err
	}
	(*points)[0].Deleting = false
	return persist(*points)
}

func (a RecoveryArchives) Verify(ctx context.Context, point models.SandboxRecoveryPoint) error {
	if a.Store() == nil || point.Store != a.Store().Kind() {
		return errors.New("recovery point storage is unavailable")
	}
	rc, err := a.Store().Open(ctx, point.Key)
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, rc)
	if err != nil {
		return err
	}
	if n != point.Size || hex.EncodeToString(h.Sum(nil)) != point.SHA256 {
		return errors.New("stored workspace archive failed checksum verification")
	}
	return nil
}

func (a RecoveryArchives) Prune(ctx context.Context, points *[]models.SandboxRecoveryPoint, keep int,
	persist func([]models.SandboxRecoveryPoint) error) error {
	successful := 0
	for i := range *points {
		p := &(*points)[i]
		if !p.Deleting {
			successful++
			if successful > keep {
				p.Deleting = true
			}
		}
	}
	if err := persist(*points); err != nil {
		return err
	}
	remaining := make([]models.SandboxRecoveryPoint, 0, len(*points))
	var failures []error
	for _, point := range *points {
		if !point.Deleting {
			remaining = append(remaining, point)
			continue
		}
		if a.Store() == nil || point.Store != a.Store().Kind() {
			remaining = append(remaining, point)
			failures = append(failures, errors.New("recovery point store is not configured"))
			continue
		}
		if err := a.Store().Delete(ctx, point.Key); err != nil {
			remaining = append(remaining, point)
			failures = append(failures, err)
		}
	}
	*points = remaining
	if err := persist(*points); err != nil {
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

func (a RecoveryArchives) Restore(ctx context.Context, extract func(context.Context, io.Reader) error,
	point models.SandboxRecoveryPoint) error {
	rc, err := a.Store().Open(ctx, point.Key)
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()
	h := sha256.New()
	if err := extract(ctx, io.TeeReader(rc, h)); err != nil {
		return err
	}
	if _, err := io.Copy(h, rc); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != point.SHA256 {
		return errors.New("workspace archive checksum mismatch")
	}
	return nil
}
