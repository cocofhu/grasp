package storage_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/plugins/storage"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestStorageOwnsOnePoolAndItsFiles(t *testing.T) {
	root := t.TempDir()
	cfg := &config.Config{}
	cfg.Database.Path = filepath.Join(root, "data.db")
	cfg.Storage.BlobsRoot = filepath.Join(root, "blobs")
	in := storage.Options{Schema: serverschema.New()}
	service, err := storage.New(t.Context(), cfg, in)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := service.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Blobs.Put(t.Context(), strings.NewReader("sample"), blob.Meta{}); err != nil {
		t.Fatal(err)
	}
	if err := service.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := conn.PingContext(t.Context()); err == nil {
		t.Fatal("pool was not closed")
	}
	cfg.Storage.S3 = config.S3Config{Bucket: "test", Prefix: "../bad"}
	if failed, err := storage.New(t.Context(), cfg, in); err == nil || failed != nil {
		t.Fatal("accepted missing blob provider")
	}
	cfg.Storage.S3 = config.S3Config{}
	reopened, err := storage.New(t.Context(), cfg, in)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Storage.BlobsRoot = filepath.Join(root, "unexpected-mount")
	if extra, err := storage.New(t.Context(), cfg, in); err == nil || extra != nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unpinned restart with a missing volume: %v", err)
	}
	cfg.Database.TenantID = database.TenantID(reopened.DB)
	if extra, err := storage.New(t.Context(), cfg, in); err == nil || extra != nil {
		t.Fatal("joined with a missing volume")
	}
	if _, err := os.Stat(cfg.Storage.BlobsRoot); !os.IsNotExist(err) {
		t.Fatalf("created a new volume for a joining member: %v", err)
	}
	if err := reopened.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestNoServiceOnInvalidInputs(t *testing.T) {
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, ctx := range []context.Context{cancelled, t.Context()} {
		if svc, err := storage.New(ctx, nil, storage.Options{}); err == nil || svc != nil {
			t.Fatal("storage opened unexpectedly")
		}
	}
}
