package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

// Group identical bytes by a common destruction deadline. No later grant
// can reference a retired group, even if a sweeper pauses before DELETE.
// Uncommitted uploads and deleted residents need no separate cleanup log.
func bundleKey(until time.Time, digest string) string {
	const window = 30 * time.Minute
	deadline := until.Truncate(window).Add(window)
	return fmt.Sprintf("sha256/%d/%s", deadline.Unix(), digest)
}

func validDigest(digest string) bool {
	if len(digest) != sha256.Size*2 || strings.ToLower(digest) != digest {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

func (s *Bundles) publishObject(ctx context.Context, until time.Time, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("empty sandbox bundle")
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	err := s.objects.Create(ctx, bundleKey(until, digest), data)
	if err != nil && !errors.Is(err, os.ErrExist) && !errors.Is(err, objectstore.ErrCreateUncertain) {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// A competing creator may have won or our PUT may have lost its reply.
	// Verify the same immutable key against the caller's bytes in every case.
	if err := s.copyVerified(ctx, until, digest, int64(len(data)), io.Discard); err != nil {
		return "", err
	}
	return digest, nil
}

func (s *Bundles) copyVerified(ctx context.Context, until time.Time, digest string, size int64, dst io.Writer) error {
	r, err := s.objects.Open(ctx, bundleKey(until, digest))
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(r, size+1))
	if err := errors.Join(err, r.Close()); err != nil {
		return err
	}
	if n != size || hex.EncodeToString(h.Sum(nil)) != digest {
		return errors.New("sandbox bundle size or digest mismatch")
	}
	return nil
}

func (s *Bundles) Sweep(ctx context.Context) error {
	if s == nil {
		return errBundleUnavailable
	}
	now, err := s.records.ActivityTime(ctx)
	if err != nil {
		return err
	}
	return errors.Join(s.sweepObjects(ctx, now), s.sweepGrants(ctx, now))
}

func (s *Bundles) sweepObjects(ctx context.Context, now time.Time) error {
	keys, err := s.objects.List(ctx, "sha256")
	if err != nil {
		return err
	}
	for _, key := range keys {
		dir, name, ok := strings.Cut(strings.TrimPrefix(key, "sha256/"), "/")
		deadline, err := strconv.ParseInt(dir, 10, 64)
		if !ok || err != nil || !validDigest(name) || deadline > now.Unix() {
			continue
		}
		if err := s.objects.Delete(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

func (s *Bundles) sweepGrants(ctx context.Context, now time.Time) error {
	var rows []sandboxschema.Sandbox
	db := s.records.db.For(ctx).WithContext(ctx)
	if err := db.Select("id", "workspace_leases").Where("workspace_leases LIKE ?", `%"bundles":%`).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		for _, grant := range row.WorkspaceLeases.Bundles {
			if grant.Until.After(now) {
				continue
			}
			// Re-read under the lease lock to preserve concurrent publications.
			if err := s.records.editWorkspace(ctx, row.ID, nil); err != nil {
				return err
			}
			break
		}
	}
	return nil
}
