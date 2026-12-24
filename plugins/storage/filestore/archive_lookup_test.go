package filestore_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

func TestPutResolvesArchiveAfterSuccessfulCopy(t *testing.T) {
	store, err := filestore.New(databasetest.Bucket(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	const archiveID = "03d7d8af-b4b9-44e2-9a54-78337fca0f2b"
	archive, err := store.PrepareWorkspaceArchive(t.Context(), archiveID)
	if err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(archive)
	cancel()
	const payload = "workspace payload"
	sourceErr := errors.New("fixture source failed")

	for _, tc := range []struct {
		name   string
		ctx    context.Context
		source io.Reader
		err    error
	}{
		{"canceled", canceled, strings.NewReader(payload), context.Canceled},
		{"failed_source", archive, io.MultiReader(strings.NewReader(payload), iotest.ErrReader(sourceErr)), sourceErr},
		{"published", archive, strings.NewReader(payload), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := &archiveSource{Reader: tc.source}
			lookups := 0
			ctx := archiveLookupContext{Context: tc.ctx, id: archiveID, onLookup: func() {
				lookups++
				if !source.eof {
					t.Error("archive lookup preceded the end of the source stream")
				}
			}}
			ref, size, err := store.Put(ctx, source, filestore.Bytes)
			if !errors.Is(err, tc.err) {
				t.Fatalf("put error = %v, want %v", err, tc.err)
			}
			if tc.err != nil {
				if ref != "" || size != 0 || lookups != 0 {
					t.Fatalf("failed put returned (%q, %d) after %d archive lookups", ref, size, lookups)
				}
				return
			}
			want := fmt.Sprintf("%sworkspace/%s/%s/%x", filestore.Prefix, archiveID, filestore.Bytes, sha256.Sum256([]byte(payload)))
			if ref != want || size != int64(len(payload)) || lookups != 1 {
				t.Fatalf("put returned (%q, %d) after %d archive lookups, want (%q, %d) after one", ref, size, lookups, want, len(payload))
			}
			if got, err := store.Read(t.Context(), ref); err != nil || string(got) != payload {
				t.Fatalf("read published payload = %q, %v", got, err)
			}
		})
	}
}

type archiveLookupContext struct {
	context.Context
	id       string
	onLookup func()
}

func (c archiveLookupContext) Value(key any) any {
	value := c.Context.Value(key)
	if id, ok := value.(string); ok && id == c.id {
		c.onLookup()
	}
	return value
}

type archiveSource struct {
	io.Reader
	eof bool
}

func (r *archiveSource) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.eof = err == io.EOF
	return n, err
}
