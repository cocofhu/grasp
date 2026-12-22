package sandboxops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/google/uuid"

	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/archive"
)

// RecoveryArchives coordinates archive objects with the Sandbox record's saved
// recovery points. The caller holds the per-resident lock.
type RecoveryArchives struct {
	Store func() archive.Store
}

func (a RecoveryArchives) Save(ctx context.Context, id uint, points *[]sandboxrecord.RecoveryPoint,
	archive func(context.Context) (io.ReadCloser, error), persist func([]sandboxrecord.RecoveryPoint) error) error {
	key := fmt.Sprintf("sandboxes/%d/%s.tar.gz", id, uuid.NewString())
	// Write the cleanup key before creating the archive so that a failed
	// database commit leaves the object tracked for cleanup.
	point := sandboxrecord.RecoveryPoint{Store: a.Store().Kind(), Key: key, CreatedAt: time.Now(), Deleting: true}
	*points = append([]sandboxrecord.RecoveryPoint{point}, *points...)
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
	// A checksum verifies the object, not the live workspace. Keep the
	// archive staged until the final workspace and activity checks pass.
	return a.Verify(ctx, point)
}

func (a RecoveryArchives) Verify(ctx context.Context, point sandboxrecord.RecoveryPoint) error {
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

// A no-op sweep must neither acquire a workspace writer nor advance the
// revision that a concurrent resume checked before verifying its archive.
func needsPrune(points []sandboxrecord.RecoveryPoint, keep int) bool {
	return len(points) > keep || slices.ContainsFunc(points, func(p sandboxrecord.RecoveryPoint) bool { return p.Deleting })
}

func (a RecoveryArchives) Prune(ctx context.Context, points *[]sandboxrecord.RecoveryPoint, keep int,
	persist func([]sandboxrecord.RecoveryPoint) error) error {
	if !needsPrune(*points, keep) {
		return nil
	}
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
	remaining := make([]sandboxrecord.RecoveryPoint, 0, len(*points))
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
	point sandboxrecord.RecoveryPoint) error {
	rc, err := a.Store().Open(ctx, point.Key)
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()
	// The object may have changed since Verify. Extract only from the same
	// private file we hashed, before the guest can publish a restore receipt.
	tmp, err := os.CreateTemp("", "grasp-restore-*")
	if err != nil {
		return err
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(rc, point.Size))
	if err != nil {
		return err
	}
	var extra [1]byte
	_, err = io.ReadFull(rc, extra[:])
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if n != point.Size || err == nil || hex.EncodeToString(h.Sum(nil)) != point.SHA256 {
		return errors.New("workspace archive checksum mismatch")
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return extract(ctx, tmp)
}
