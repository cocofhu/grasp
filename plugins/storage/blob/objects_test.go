package blob_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

type failMetadata struct {
	objectstore.Store
	cancel context.CancelFunc
	key    string
}

func (f *failMetadata) Put(ctx context.Context, key string, r io.Reader) (objectstore.Object, error) {
	if strings.HasSuffix(key, "meta.json") {
		f.cancel()
		return objectstore.Object{}, context.Canceled
	}
	f.key = key
	return f.Store.Put(ctx, key, r)
}

func TestMetadataFailureCleansUnpublishedBytes(t *testing.T) {
	dir := t.TempDir()
	local, err := databasetest.NewBucket(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	failed := &failMetadata{Store: local, cancel: cancel}
	store := blob.New(failed)
	if ref, err := store.Put(ctx, strings.NewReader("pending"), blob.Meta{}); !errors.Is(err, context.Canceled) || ref != "" {
		t.Fatalf("published after cancellation: %q %v", ref, err)
	}
	if _, err := os.Stat(filepath.Join(dir, failed.key)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("bytes survived cleanup: %v", err)
	}
}

func TestVerifiedObjectReader(t *testing.T) {
	root := t.TempDir()
	bucketstore, err := databasetest.NewBucket(root, 0)
	store := blob.New(bucketstore)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := store.Put(t.Context(), strings.NewReader("original"), blob.Meta{})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"truncated", "short", "modified"} {
		file := filepath.Join(root, ref.ID()[:2], ref.ID(), "blob")
		if err := os.WriteFile(file, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		r, _, err := store.Open(t.Context(), ref)
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.ReadAll(r)
		_ = r.Close()
		if !errors.Is(err, blob.ErrCorrupt) {
			t.Errorf("accepted corrupt data of size %d: %v", len(bad), err)
		}
	}
}
