package blob_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

func TestStoreReadAfterFailedWritesAndDelete(t *testing.T) {
	bucketlocal, err := databasetest.NewBucket(t.TempDir(), 0)
	local := blob.New(bucketlocal)
	if err != nil {
		t.Fatal(err)
	}
	for name, store := range map[string]blob.Store{"memory": blob.NewMemory(), "local": local} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			ref, err := store.Put(ctx, strings.NewReader("original"), blob.Meta{Name: "file"})
			if err != nil {
				t.Fatal(err)
			}
			checkRejectedOperations(t, store, ref)

			r, meta, err := store.Open(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			body, readErr := io.ReadAll(r)
			if err := errors.Join(readErr, r.Close()); err != nil {
				t.Fatal(err)
			}
			if string(body) != "original" || meta.Size != 8 || meta.Name != "file" || meta.MimeType != "application/octet-stream" {
				t.Fatalf("unexpected stored object: %q, %+v", body, meta)
			}
			if err := store.Delete(ctx, ref); err != nil {
				t.Fatal(err)
			}
			if r, _, err := store.Open(ctx, ref); r != nil || err == nil {
				t.Fatal("object still available after delete")
			}
		})
	}
}

func checkRejectedOperations(t *testing.T, store blob.Store, ref blob.Ref) {
	t.Helper()
	ctx := t.Context()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if id, err := store.Put(canceled, strings.NewReader("new"), blob.Meta{}); id != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled put: %q, %v", id, err)
	}
	partial := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF))
	if id, err := store.Put(ctx, partial, blob.Meta{}); id != "" || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("partial put: %q, %v", id, err)
	}
	if r, _, err := store.Open(canceled, ref); r != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled open: %v, %v", r, err)
	}
	invalid := blob.Ref("blob:../" + ref.ID())
	if r, _, err := store.Open(ctx, invalid); r != nil || err == nil {
		t.Fatal("opened a malformed reference")
	}
	if err := store.Delete(ctx, invalid); err == nil {
		t.Fatal("deleted a malformed reference")
	}
}

func TestMemoryCanceledDeletePreservesSeekableContent(t *testing.T) {
	store := blob.NewMemory()
	ref, err := store.Put(t.Context(), strings.NewReader("prefix-range"), blob.Meta{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := store.Delete(ctx, ref); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled delete: %v", err)
	}
	r, _, err := store.Open(t.Context(), ref)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	seeker, ok := r.(io.Seeker)
	if !ok {
		t.Fatal("reader must support range requests")
	}
	if _, err := seeker.Seek(-5, io.SeekEnd); err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(r); err != nil || string(got) != "range" {
		t.Fatalf("range read: %q, %v", got, err)
	}
}
