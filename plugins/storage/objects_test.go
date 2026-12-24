package storage_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/storage"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func testNode(t *testing.T, root string, bucket config.S3Config, id string) *storage.Service {
	t.Helper()
	cfg := &config.Config{}
	cfg.Database = databasetest.SQLite(filepath.Join(root, "node.db"))
	cfg.Database.TenantID = id

	cfg.Storage.S3 = bucket

	schema := serverschema.New()
	s, err := storage.New(t.Context(), cfg, storage.Options{Schema: schema})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close(t.Context()) })
	return s
}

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
	checkPayloads(t, owner, peer, other, data)
	checkArtifactVersions(t, owner, peer)
}

func checkArtifactVersions(t *testing.T, owner, peer *storage.Service) {
	t.Helper()
	artifact := artifactschema.Artifact{ID: "sample", Kind: "text", Content: "latest", Revision: 2}
	previous := artifactschema.ArtifactVersion{ArtifactID: artifact.ID, Kind: "text", Content: "first", Revision: 1}
	if err := owner.DB.Create(&artifact).Error; err != nil {
		t.Fatal(err)
	}
	if err := owner.DB.Create(&previous).Error; err != nil {
		t.Fatal(err)
	}
	var reference string
	if err := peer.DB.Table("artifacts").Select("content").Where("id = ?", artifact.ID).Row().Scan(&reference); err != nil || !filestore.IsRef(reference) {
		t.Fatalf("invalid artifact reference: %q %v", reference, err)
	}
	var current artifactschema.Artifact
	if err := peer.DB.Take(&current, "id = ?", artifact.ID).Error; err != nil || current.Content != artifact.Content {
		t.Fatalf("latest: %q %v", current.Content, err)
	}
	var old artifactschema.ArtifactVersion
	if err := peer.DB.Take(&old, "artifact_id = ?", artifact.ID).Error; err != nil || old.Content != previous.Content {
		t.Fatalf("previous: %q %v", old.Content, err)
	}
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

func checkPayloads(t *testing.T, owner, peer, other *storage.Service, data []byte) {
	t.Helper()
	ctx := t.Context()
	files := func(s *storage.Service) *filestore.Store {
		store, err := filestore.FromDB(s.DB)
		if err != nil {
			t.Fatal(err)
		}
		return store
	}
	a, b := files(owner), files(peer)
	id := uuid.NewString()
	archive, err := a.PrepareWorkspaceArchive(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	shared, _, err := a.Put(ctx, bytes.NewReader(data), filestore.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	scoped, _, err := a.Put(archive, bytes.NewReader(data), filestore.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := files(other).Read(ctx, shared); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("foreign access: %v", err)
	}
	stream, err := b.Open(ctx, scoped)
	if err != nil {
		t.Fatal(err)
	}
	checkSeek(t, stream, data)
	verifyBytes(t, stream, data)
	if err := b.RemoveWorkspaceArchive(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Read(ctx, scoped); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("archive still visible: %v", err)
	}
	if got, err := b.Read(ctx, shared); err != nil || !bytes.Equal(data, got) {
		t.Fatalf("lost shared bytes: %v", err)
	}
}
