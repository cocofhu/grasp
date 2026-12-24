package filestore_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

func TestHistoricalReferenceIsSeekableAcrossArchiveContexts(t *testing.T) {
	root := t.TempDir()
	const payload = "existing file payload"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(payload)))
	folder := filepath.Join(root, "sha256", digest[:2])
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, digest), []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := filestore.New(databasetest.Bucket(root))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	const archiveID = "03d7d8af-b4b9-44e2-9a54-78337fca0f2b"
	archive, err := store.PrepareWorkspaceArchive(t.Context(), archiveID)
	if err != nil {
		t.Fatal(err)
	}
	ref := filestore.Prefix + filestore.Binary + "/" + digest
	file, err := store.Open(archive, ref)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	const offset = 9
	if got, err := file.Seek(offset, io.SeekStart); err != nil || got != offset {
		t.Fatalf("seek = %d, %v", got, err)
	}
	if contents, err := io.ReadAll(file); err != nil || string(contents) != payload[offset:] {
		t.Fatalf("historical payload = %q, %v", contents, err)
	}
	archived, size, err := store.PutBounded(archive, strings.NewReader(payload), filestore.Bytes, int64(len(payload)))
	wantArchive := filestore.Prefix + "workspace/" + archiveID + "/" + filestore.Bytes + "/" + digest
	if err != nil || size != int64(len(payload)) || archived != wantArchive {
		t.Fatalf("archived reference = %q, %d, %v", archived, size, err)
	}
	if err := store.RemoveWorkspaceArchive(t.Context(), archiveID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Read(t.Context(), archived); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed archive read = %v", err)
	}
	if data, err := store.Read(t.Context(), ref); err != nil || string(data) != payload {
		t.Fatalf("shared payload after archive removal = %q, %v", data, err)
	}
}

func TestStoreBoundaryPreservesErrorsAndReportedSize(t *testing.T) {
	store, err := filestore.New(databasetest.Bucket(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := store.Open(ctx, "invalid"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled open with invalid reference = %v", err)
	}
	if err := store.Verify(ctx, "invalid"); err == nil || err.Error() != "invalid file reference" {
		t.Fatalf("canceled verify with invalid reference = %v", err)
	}
	if _, _, err := store.Put(ctx, strings.NewReader("data"), "invalid"); err == nil || err.Error() != "invalid file encoding" {
		t.Fatalf("canceled put with invalid encoding = %v", err)
	}
	failure := errors.New("fixture reader failed")
	source := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(failure))
	if ref, size, err := store.PutBounded(t.Context(), source, filestore.Bytes, 16); ref != "" || size != 0 || !errors.Is(err, failure) {
		t.Fatalf("failed read = %q, %d, %v", ref, size, err)
	}
	if ref, size, err := store.PutBounded(t.Context(), strings.NewReader("long payload"), filestore.Bytes, 4); ref != "" || size != 5 || err == nil || err.Error() != "file exceeds 4 byte limit" {
		t.Fatalf("oversize read = %q, %d, %v", ref, size, err)
	}
	store.Close()
	const archiveID = "03d7d8af-b4b9-44e2-9a54-78337fca0f2b"
	if _, err := store.PrepareWorkspaceArchive(ctx, archiveID); !errors.Is(err, filestore.ErrClosed) {
		t.Fatalf("prepare after close with canceled context = %v", err)
	}
	if err := store.RemoveWorkspaceArchive(ctx, "invalid"); err == nil || err.Error() != "invalid workspace archive ID" {
		t.Fatalf("remove after close with invalid archive ID = %v", err)
	}
}
