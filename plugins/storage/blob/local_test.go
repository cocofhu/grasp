package blob_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

func TestObjectPutOpenDelete(t *testing.T) {
	root := t.TempDir()
	bucketstore, err := databasetest.NewBucket(root, 0)
	store := blob.New(bucketstore)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ref, err := store.Put(ctx, bytes.NewReader([]byte("hello")), blob.Meta{MimeType: "text/plain", Name: "a.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ref.String(), "blob:") {
		t.Fatalf("ref = %q", ref)
	}
	rc, meta, err := store.Open(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(raw) != "hello" || meta.MimeType != "text/plain" || meta.Name != "a.txt" || meta.Size != 5 {
		t.Fatalf("got %q meta=%+v", raw, meta)
	}
	if meta.SHA256 == "" {
		t.Fatal("expected sha256")
	}
	// Sharded path exists.
	id := ref.ID()
	if _, err := filepath.Glob(filepath.Join(root, id[:2], id, "blob")); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, ref); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Open(ctx, ref); err == nil {
		t.Fatal("expected miss after delete")
	}
}

func TestParseRefRejectsTraversal(t *testing.T) {
	for _, s := range []string{"", "file:///tmp/x", "blob:", "blob:../x", "blob:a/b", "blob:a.b"} {
		if _, err := blob.ParseRef(s); err == nil {
			t.Fatalf("expected error for %q", s)
		}
	}
	if _, err := blob.ParseRef("blob:abcDEF0123"); err != nil {
		t.Fatal(err)
	}
}

func TestIngestAndResolve(t *testing.T) {
	store := blob.NewMemory()
	ctx := context.Background()
	b64 := base64.StdEncoding.EncodeToString([]byte("png-bytes"))
	out, err := blob.IngestPromptImages(ctx, store, []blob.PromptImage{{
		Data: b64, MimeType: "image/png", Name: "x.png",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if out[0].Data != "" || out[0].Ref == "" || out[0].SizeBytes != 9 {
		t.Fatalf("ingest = %+v", out[0])
	}
	wire, err := blob.ResolveForWire(ctx, store, out)
	if err != nil {
		t.Fatal(err)
	}
	if wire[0].Data != b64 {
		t.Fatalf("resolve data = %q", wire[0].Data)
	}

	history := []blob.PromptImage{{Ref: "blob:gone", MimeType: "image/png", History: true}, {Ref: out[0].Ref, MimeType: "image/png", History: true}}
	wire, err = blob.ResolveForWire(ctx, store, history)
	if err != nil || len(wire) != 1 || wire[0].Data != b64 || !wire[0].History {
		t.Fatalf("history resolve = %+v %v", wire, err)
	}
	if _, err := blob.ResolveForWire(ctx, store, []blob.PromptImage{{Ref: "blob:gone", MimeType: "image/png"}}); err == nil {
		t.Fatal("missing current-turn attachment must fail the turn")
	}
}

func TestDiscardOnlyIngestedImages(t *testing.T) {
	bucketstore, err := databasetest.NewBucket(t.TempDir(), 0)
	store := blob.New(bucketstore)
	if err != nil {
		t.Fatal(err)
	}
	existing, err := store.Put(t.Context(), strings.NewReader("saved"), blob.Meta{})
	if err != nil {
		t.Fatal(err)
	}
	input := []blob.PromptImage{{Ref: existing.String()}, {Data: "YWJj"}}
	stored, err := blob.IngestPromptImages(t.Context(), store, input)
	if err != nil {
		t.Fatal(err)
	}
	blob.DiscardIngested(store, input, stored)
	fresh, err := blob.ParseRef(stored[1].Ref)
	if err != nil {
		t.Fatal(err)
	}
	if rc, _, err := store.Open(t.Context(), fresh); err == nil {
		_ = rc.Close()
		t.Fatal("leaked upload")
	}
	if _, err := blob.IngestPromptImages(t.Context(), store, append(input, blob.PromptImage{Data: "bad!"})); err == nil {
		t.Fatal("accepted invalid image")
	}
	rc, _, err := store.Open(t.Context(), existing)
	if err != nil {
		t.Fatal(err)
	}
	_ = rc.Close()
}
