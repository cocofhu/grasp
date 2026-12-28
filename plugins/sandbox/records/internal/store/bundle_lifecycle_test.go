package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	"github.com/cocofhu/grasp/plugins/storage/tenant"
)

func bundleFixture(t *testing.T) (*Bundles, *objectstore.S3) {
	t.Helper()
	bucket := databasetest.S3Bucket(t)
	store := NewBundles(databasetest.TemporarySQLite(t), bucket)
	seedOwner(t, store, "reserved")
	return store, bucket
}

func publish(t *testing.T, store *Bundles, data []byte) sandboxrecord.BundleSet {
	t.Helper()
	set, err := store.Publish(t.Context(), "reserved", time.Minute, data)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

type interruptedBucket struct {
	objectstore.ImmutableBucket
	t       *testing.T
	records *Records
	fault   string
	count   int
}

// Interrupt the second write after checking that only the previous grant
// is visible. Exercise the real conditional PUT for each committed object.
func (b *interruptedBucket) Create(ctx context.Context, key string, data []byte) error {
	b.count++
	if b.count == 1 {
		return b.ImmutableBucket.Create(ctx, key, data)
	}
	db := b.records.db.For(ctx)
	var row sandboxschema.Sandbox
	if err := db.First(&row).Error; err != nil || len(row.WorkspaceLeases.Bundles) != 1 {
		b.t.Fatalf("partial publication was visible: %v", err)
	}
	switch b.fault {
	case "failed":
		return errors.New("interrupted PUT")
	case "truncated":
		return b.ImmutableBucket.Create(ctx, key, data[:1])
	case "conflict":
		if err := b.ImmutableBucket.Create(ctx, key, version(3)); err != nil {
			b.t.Fatal(err)
		}
		return os.ErrExist
	default:
		if err := db.Model(&row).UpdateColumn("project_owner", "changed").Error; err != nil {
			b.t.Fatal(err)
		}
		return b.ImmutableBucket.Create(ctx, key, data)
	}
}

func TestBundlePublishCommitsOnlyCompleteSet(t *testing.T) {
	for _, fault := range []string{"failed", "truncated", "conflict", "changed owner"} {
		t.Run(fault, func(t *testing.T) {
			store, bucket := bundleFixture(t)
			db := store.records.db.For(t.Context())
			previous := publish(t, store, version(2))
			interrupted := &interruptedBucket{ImmutableBucket: bucket, t: t, records: store.records, fault: fault}
			store.objects = interrupted
			set, err := store.Publish(t.Context(), "reserved", time.Minute, version(0), version(1))
			if err == nil || interrupted.count != 2 || set.Grant != "" || set.Token != "" || len(set.Refs) != 0 {
				t.Fatalf("incomplete publication returned a reference, calls=%d err=%v", interrupted.count, err)
			}
			var row sandboxschema.Sandbox
			if err := db.First(&row).Error; err != nil || len(row.WorkspaceLeases.Bundles) != 1 {
				t.Fatalf("grant set changed after failure: %v", err)
			}
			if fault != "changed owner" {
				checkDownload(t, store, download{previous.Refs[0], previous.Token}, version(2))
			}
		})
	}
}

func TestBundleBindingAndDigest(t *testing.T) {
	store, _ := bundleFixture(t)
	ctx := t.Context()
	set := publish(t, store, version(0))
	ref := set.Refs[0]
	other := publish(t, store, version(1))
	for _, bad := range []string{
		"latest", "../" + ref, "0." + ref, "1.." + strings.Repeat("a", 64),
		set.Grant + "." + strings.Repeat("Z", 64), fmt.Sprintf("%s.%x", set.Grant, sha256.Sum256(version(1))),
	} {
		rejectDownload(t, store, bad, set.Token)
	}
	rejectDownload(t, store, ref, other.Token)
	rejectDownload(t, store, ref, "")
	foreign := tenant.Bind(ctx, tenant.Principal{TenantID: "other", Subject: "user"})
	if _, err := store.Read(foreign, ref, set.Token); err == nil {
		t.Fatal("foreign tenant read grant")
	}
	db := store.records.db.For(ctx)
	var row sandboxschema.Sandbox
	if err := db.First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.records.AcquireWorkspace(ctx, row.ID, "writer", true, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&row).UpdateColumn("name", "pool/guest").Error; err != nil {
		t.Fatal(err)
	}
	checkDownload(t, store, download{ref, set.Token}, version(0))
	if err := store.Revoke(ctx, other.Grant); err != nil {
		t.Fatal(err)
	}
	if err := store.records.CheckWorkspace(ctx, row.ID, "writer"); err != nil {
		t.Fatal("revocation damaged workspace writer", err)
	}
	if _, err := store.Publish(ctx, "reserved", time.Minute, version(1)); err == nil {
		t.Fatal("stale reservation published")
	}
	for field, value := range map[string]any{
		"project_owner": "other", "project_id": "other", "token": "rotated", "cleanup_pending": true,
	} {
		if err := db.Model(&sandboxschema.Sandbox{}).Where("id = ?", row.ID).UpdateColumn(field, value).Error; err != nil {
			t.Fatal(err)
		}
		rejectDownload(t, store, ref, set.Token)
		if err := db.Model(&row).Select("project_owner", "project_id", "token", "cleanup_pending").UpdateColumns(&row).Error; err != nil {
			t.Fatal(err)
		}
		checkDownload(t, store, download{ref, set.Token}, version(0))
	}
}

func TestBundleCleanupPreservesLiveContent(t *testing.T) {
	store, bucket := bundleFixture(t)
	ctx := t.Context()
	data := version(0)
	set := publish(t, store, data)
	// Simulate a crashed publisher from a retired window. A new grant
	// for these same bytes must survive even a delayed cleanup pass.
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	old := bundleKey(time.Unix(0, 0), digest)
	if err := bucket.Create(ctx, old, data); err != nil {
		t.Fatal(err)
	}
	if err := store.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := bucket.Open(ctx, old); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired object survived: %v", err)
	}
	checkDownload(t, store, download{set.Refs[0], set.Token}, data)
	keys, err := bucket.List(ctx, "sha256")
	if err != nil || len(keys) != 1 {
		t.Fatalf("cleanup keys=%v err=%v", keys, err)
	}
	if _, err := bucket.Put(ctx, keys[0], bytes.NewReader(append(data, 0))); err != nil {
		t.Fatal(err)
	}
	rejectDownload(t, store, set.Refs[0], set.Token)
	if err := store.sweepObjects(ctx, time.Now().Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if keys, err := bucket.List(ctx, "sha256"); err != nil || len(keys) != 0 {
		t.Fatalf("retired keys=%v err=%v", keys, err)
	}
}
