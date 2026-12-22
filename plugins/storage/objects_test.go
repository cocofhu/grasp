package storage_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/serverschema"
	"github.com/cocofhu/grasp/plugins/storage"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func testNode(t *testing.T, root string, bucket config.S3Config, id string) *storage.Service {
	t.Helper()
	cfg := &config.Config{}
	cfg.Database = config.DatabaseConfig{Path: filepath.Join(root, "node.db"), TenantID: id}
	cfg.Storage.BlobsRoot = filepath.Join(root, "shared")
	cfg.Storage.S3 = bucket
	cfg.SandboxBackup.LocalDir = filepath.Join(root, "archives")
	schema := database.NewSchema(serverschema.Tables(), serverschema.SeedInstallation, serverschema.TenantID)
	s, err := storage.New(t.Context(), cfg, storage.Options{Schema: schema})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close(t.Context()) })
	return s
}

func TestSharedFileObjects(t *testing.T) { sharedObjects(t, config.S3Config{}) }

func TestSharedS3Objects(t *testing.T) {
	endpoint := os.Getenv("GRASP_TEST_S3")
	if endpoint == "" {
		t.Skip("run scripts/check-object-store.py to test the S3 transport")
	}
	sharedObjects(t, config.S3Config{Bucket: "grasp-test", Prefix: "qa", Endpoint: endpoint, AccessKeyID: "test", SecretAccessKey: "test", PathStyle: true})
}

func sharedObjects(t *testing.T, bucket config.S3Config) {
	t.Helper()
	dir := t.TempDir()
	owner := testNode(t, dir, bucket, "")
	peer := testNode(t, dir, bucket, database.TenantID(owner.DB))
	other := testNode(t, t.TempDir(), bucket, "")
	data := bytes.Repeat([]byte("0123456789"), 900000)
	ctx := t.Context()
	ref, err := owner.Blobs.Put(ctx, bytes.NewReader(data), blob.Meta{Name: "large.bin"})
	if err != nil {
		t.Fatal(err)
	}
	const key = "project/generation/restore"
	saved, err := owner.Backups.Put(ctx, key, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Backups.Put(ctx, key, bytes.NewReader([]byte("isolated"))); err != nil {
		t.Fatal(err)
	}
	if r, _, err := other.Blobs.Open(ctx, ref); err == nil {
		_ = r.Close()
		t.Fatal("read a different tenant's attachment")
	}
	r, meta, err := peer.Blobs.Open(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Name != "large.bin" || meta.SHA256 != saved.SHA256 || meta.Size != saved.Size {
		t.Fatal("wrong attachment metadata")
	}
	checkSeek(t, r, data)
	verifyBytes(t, r, data)
	archive, err := peer.Backups.Open(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	verifyBytes(t, archive, data)
	if err := peer.Blobs.Delete(ctx, ref); err != nil {
		t.Fatal(err)
	}
	if _, _, err := owner.Blobs.Open(ctx, ref); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted object still readable: %v", err)
	}
	if err := peer.Backups.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	isolated, err := other.Backups.Open(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	verifyBytes(t, isolated, []byte("isolated"))
}

func verifyBytes(t *testing.T, r io.ReadCloser, want []byte) {
	t.Helper()
	defer func() { _ = r.Close() }()
	got, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("read %d of %d bytes: %v", len(got), len(want), err)
	}
}

func checkSeek(t *testing.T, reader io.Reader, expected []byte) {
	t.Helper()
	r, ok := reader.(io.ReadSeeker)
	if !ok {
		t.Fatal("object reader lost HTTP range support")
	}
	size, err := r.Seek(0, io.SeekEnd)
	if err != nil || size != int64(len(expected)) {
		t.Fatalf("size %d: %v", size, err)
	}
	if _, err := r.Seek(-17, io.SeekEnd); err != nil {
		t.Fatal(err)
	}
	tail, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(tail, expected[len(expected)-17:]) {
		t.Fatalf("range: %q %v", tail, err)
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
}
