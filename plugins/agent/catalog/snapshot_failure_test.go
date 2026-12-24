package agentcatalog_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	agentcatalog "github.com/cocofhu/grasp/plugins/agent/catalog"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

// Fail a download or lose the response after the S3 endpoint stored a snapshot.
type catalogBucket struct {
	objectstore.Bucket
	readErr, receiptErr error
}

func (b *catalogBucket) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if b.readErr != nil {
		return nil, b.readErr
	}
	return b.Bucket.Open(ctx, key)
}

func (b *catalogBucket) Put(ctx context.Context, key string, body io.Reader) (objectstore.Object, error) {
	obj, err := b.Bucket.Put(ctx, key, body)
	if err == nil && b.receiptErr != nil {
		return objectstore.Object{}, b.receiptErr
	}
	return obj, err
}

func newCatalogBucket(t *testing.T) (*gorm.DB, *catalogBucket) {
	t.Helper()
	db, err := serverschema.New().OpenSQLiteTest(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	s3, err := objectstore.NewS3(databasetest.S3Server(t), 0)
	if err != nil {
		t.Fatal(err)
	}
	bucket := &catalogBucket{Bucket: s3}
	if err := filestore.Attach(db, bucket); err != nil {
		t.Fatal(err)
	}
	return db, bucket
}

func openSnapshotReader(t *testing.T, db *gorm.DB) (*agentcatalog.Service, *agentcatalog.Shared) {
	t.Helper()
	agents, shared, err := agentcatalog.Open(db, agentcatalog.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := agents.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return agents, shared
}

func TestCatalogLostUploadReceiptCannotPublish(t *testing.T) {
	db, bucket := newCatalogBucket(t)
	writer, _ := openSnapshotReader(t, db)
	agent := agentapi.Agent{Name: "editor", AcpBackend: clicatalog.BackendCodex,
		Files: []agentapi.AgentFile{{Path: "rules.md", Content: "original"}}}
	bucket.receiptErr = errors.New("lost upload response")
	if saved, err := writer.Create(agent); !errors.Is(err, bucket.receiptErr) || saved.Name != "" {
		t.Fatalf("reported uncommitted profile: %+v %v", saved, err)
	}
	bucket.receiptErr = nil
	reader, _ := openSnapshotReader(t, db)
	if _, ok, err := reader.Lookup(agent.Name); ok || err != nil {
		t.Fatalf("lost response advanced the catalog: found=%v err=%v", ok, err)
	}
	if saved, err := writer.Create(agent); err != nil || saved.Name != agent.Name {
		t.Fatalf("retry: %+v %v", saved, err)
	}
	dir := reader.WorkDir(agent.Name)
	if err := writer.Rename(agent.Name, "writer"); err != nil {
		t.Fatal(err)
	}
	bucket.readErr = errors.New("snapshot unavailable")
	if _, _, err := agentcatalog.Open(db, agentcatalog.Options{}); !errors.Is(err, bucket.readErr) {
		t.Fatalf("cold start ignored missing profiles: %v", err)
	}
	if _, ok, err := reader.Lookup("editor"); ok || !errors.Is(err, bucket.readErr) {
		t.Fatalf("served a stale profile: found=%v err=%v", ok, err)
	}
	bucket.readErr = nil
	got, ok, err := reader.Lookup("writer")
	if err != nil || !ok || len(got.Files) != 1 || got.Files[0] != agent.Files[0] || reader.Exists(agent.Name) {
		t.Fatalf("recovered profile: %+v %v", got, err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "rules.md")); err != nil || string(data) != "original" {
		t.Fatalf("checkout already in use changed: %q %v", data, err)
	}
}
