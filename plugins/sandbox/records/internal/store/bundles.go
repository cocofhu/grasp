package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

type Bundles struct {
	records *Records
	objects objectstore.ImmutableBucket
}

func NewBundles(db *gorm.DB, objects objectstore.ImmutableBucket) *Bundles {
	if db == nil || objects == nil {
		return nil
	}
	return &Bundles{records: NewRecords(db), objects: objects}
}

var errBundleUnavailable = errors.New("sandbox bundle unavailable")

func bundleOwner(db *gorm.DB) *gorm.DB {
	return db.
		Select("id", "name", "token", "project_id", "project_owner", "workspace_leases").
		Where(projectBinding).Where("cleanup_pending = ? AND status <> ?", false, sandboxstate.SandboxStatusDeleting).
		Where("start_state IN ?", []sandboxstate.SandboxStartState{
			sandboxstate.SandboxStartAllocating, sandboxstate.SandboxStartChecking, sandboxstate.SandboxStartNormal,
		})
}

// The reservation name becomes a gateway ID after admission. Bind downloads
// to the stable project and allocation secret, which rotates on a new attempt.
func authorization(row *sandboxschema.Sandbox, token string) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%d:%q:%q:%q:%q", row.ID, row.ProjectID, row.ProjectOwner, row.Token, token)
	return hex.EncodeToString(h.Sum(nil))
}

func (s *Bundles) Publish(ctx context.Context, name string, ttl time.Duration, inputs ...[]byte) (sandboxrecord.BundleSet, error) {
	var empty sandboxrecord.BundleSet
	if s == nil || len(inputs) == 0 || ttl <= 0 || strings.TrimSpace(name) == "" {
		return empty, errBundleUnavailable
	}
	var owner sandboxschema.Sandbox
	if err := bundleOwner(s.records.db.For(ctx).WithContext(ctx)).Where("name = ?", name).Take(&owner).Error; err != nil {
		return empty, err
	}
	if owner.Name != name {
		return empty, errBundleUnavailable
	}
	now, err := s.records.ActivityTime(ctx)
	if err != nil {
		return empty, err
	}
	nonce := rand.Text()
	set := sandboxrecord.BundleSet{Until: now.Add(ttl), Grant: fmt.Sprintf("%d.%s", owner.ID, nonce), Token: rand.Text()}
	grant := sandboxrecord.BundleGrant{
		Authorization: authorization(&owner, set.Token),
		Until:         set.Until, Sizes: make(map[string]int64, len(inputs)),
	}
	for _, data := range inputs {
		digest, err := s.publishObject(ctx, grant.Until, data)
		if err != nil {
			return empty, fmt.Errorf("publish sandbox bundle: %w", err)
		}
		grant.Sizes[digest] = int64(len(data))
		set.Refs = append(set.Refs, set.Grant+"."+digest)
	}
	if err := s.commit(ctx, &owner, nonce, grant); err != nil {
		return empty, err
	}
	return set, nil
}

// Publish all references together. Never hold a row lock over an S3 call.
// A failed or ambiguous commit leaves only expiring, unadvertised objects.
func (s *Bundles) commit(ctx context.Context, owner *sandboxschema.Sandbox, nonce string, grant sandboxrecord.BundleGrant) error {
	return s.records.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row sandboxschema.Sandbox
		locked := bundleOwner(tx.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err := locked.First(&row, owner.ID).Error; err != nil {
			return err
		}
		if row.Name != owner.Name || row.ProjectID != owner.ProjectID || row.ProjectOwner != owner.ProjectOwner || row.Token != owner.Token {
			return errBundleUnavailable
		}
		now, err := leaseTime(tx)
		if err != nil {
			return err
		}
		if !grant.Until.After(now) {
			return errBundleUnavailable
		}
		expireWorkspaceLeases(&row.WorkspaceLeases, now)
		if row.WorkspaceLeases.Bundles == nil {
			row.WorkspaceLeases.Bundles = make(map[string]sandboxrecord.BundleGrant)
		}
		row.WorkspaceLeases.Bundles[nonce] = grant
		result := tx.Model(&row).Select("workspace_leases").UpdateColumns(&row)
		if result.Error == nil && result.RowsAffected != 1 {
			return errBundleUnavailable
		}
		return result.Error
	})
}

func parseGrant(id string) (uint, string, error) {
	number, nonce, ok := strings.Cut(id, ".")
	n, err := strconv.ParseUint(number, 10, strconv.IntSize)
	if !ok || err != nil || n == 0 || number != strconv.FormatUint(n, 10) || nonce == "" {
		return 0, "", errBundleUnavailable
	}
	return uint(n), nonce, nil
}

func (s *Bundles) Read(ctx context.Context, ref, token string) ([]byte, error) {
	if s == nil || token == "" {
		return nil, errBundleUnavailable
	}
	i := strings.LastIndexByte(ref, '.')
	if i < 0 || !validDigest(ref[i+1:]) {
		return nil, errBundleUnavailable
	}
	digest := ref[i+1:]
	id, nonce, err := parseGrant(ref[:i])
	if err != nil {
		return nil, err
	}
	var row sandboxschema.Sandbox
	if err := bundleOwner(s.records.db.For(ctx).WithContext(ctx)).First(&row, id).Error; err != nil {
		return nil, err
	}
	grant := row.WorkspaceLeases.Bundles[nonce]
	size := grant.Sizes[digest]
	if size <= 0 || subtle.ConstantTimeCompare([]byte(authorization(&row, token)), []byte(grant.Authorization)) != 1 {
		return nil, errBundleUnavailable
	}
	now, err := s.records.ActivityTime(ctx)
	if err != nil || !grant.Until.After(now) {
		return nil, errBundleUnavailable
	}
	var data bytes.Buffer
	if err := s.copyVerified(ctx, grant.Until, digest, size, &data); err != nil {
		return nil, err
	}
	return data.Bytes(), nil
}

func (s *Bundles) Revoke(ctx context.Context, grant string) error {
	id, nonce, err := parseGrant(grant)
	if err != nil || s == nil {
		return errBundleUnavailable
	}
	return s.records.editWorkspace(ctx, id, func(leases *sandboxrecord.WorkspaceLeases, _ time.Time, _ sandboxstate.SandboxStatus) error {
		delete(leases.Bundles, nonce)
		return nil
	})
}
