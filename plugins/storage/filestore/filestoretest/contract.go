// Package filestoretest exercises the behavior common to filestore providers.
package filestoretest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/storage/filestore/api"
)

const (
	firstArchive  = "8aeea7f0-ac9e-4a55-8822-7f71fbca226a"
	secondArchive = "05b86b64-0a8d-43a3-86a7-2b04dce99fee"
)

// RunContractTests runs the backend contract using a fresh location per case.
func RunContractTests(t *testing.T, newProvider func(context.Context, string) (api.Backend, error)) {
	t.Helper()
	for _, test := range []struct {
		name string
		run  func(*testing.T, api.Backend)
	}{
		{"bytes_and_seek", checkBytesAndSeek},
		{"archives_are_isolated", checkArchiveIsolation},
		{"failed_writes_are_not_published", checkFailedWrites},
		{"cancellation_is_observed", checkCancellation},
		{"close_rejects_late_publication", checkClose},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend, err := newProvider(t.Context(), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if backend == nil {
				t.Fatal("provider returned no backend")
			}
			t.Cleanup(func() { backend.Close(context.Background()) })
			test.run(t, backend)
		})
	}
}

func checkBytesAndSeek(t *testing.T, backend api.Backend) {
	const data = "\x00ab\xffz"
	digest := put(t, backend, "", data, int64(len(data)))
	requireBytes(t, backend, "", digest, data)
	requireBytes(t, backend, "", put(t, backend, "", data, math.MaxInt64), data)
	requireBytes(t, backend, "", put(t, backend, "", "", 0), "")

	reader := open(t, backend, "", digest)
	defer func() { _ = reader.Close() }()
	var sample [1]byte
	for _, seek := range []struct {
		offset int64
		whence int
		want   int64
	}{
		{1, io.SeekStart, 1},
		{1, io.SeekCurrent, 3}, // The first read advanced to offset 2.
		{-1, io.SeekEnd, int64(len(data)) - 1},
	} {
		offset, err := reader.Seek(seek.offset, seek.whence)
		if err != nil || offset != seek.want {
			t.Fatalf("seek(%d, %d) = %d, %v; want %d", seek.offset, seek.whence, offset, err, seek.want)
		}
		if _, err := io.ReadFull(reader, sample[:]); err != nil || sample[0] != data[offset] {
			t.Fatalf("read at offset %d = %x, %v; want %x", offset, sample[0], err, data[offset])
		}
	}
	requireMissing(t, backend, "", contentDigest("missing"))
}

func checkArchiveIsolation(t *testing.T, backend api.Backend) {
	ctx := t.Context()
	const data = "same bytes in three namespaces"
	digest := put(t, backend, "", data, 0)
	for _, id := range []string{firstArchive, secondArchive} {
		if err := backend.PrepareArchive(ctx, id); err != nil {
			t.Fatal(err)
		}
		requireMissing(t, backend, id, digest)
		if got := put(t, backend, id, data, 0); got != digest {
			t.Fatalf("archive digest = %q; shared digest = %q", got, digest)
		}
		requireBytes(t, backend, id, digest, data)
	}

	for range 2 {
		if err := backend.RemoveArchive(ctx, firstArchive); err != nil {
			t.Fatal(err)
		}
	}
	requireMissing(t, backend, firstArchive, digest)
	requireBytes(t, backend, "", digest, data)
	requireBytes(t, backend, secondArchive, digest, data)
}

func checkFailedWrites(t *testing.T, backend api.Backend) {
	ctx := t.Context()
	const data = "123456789"
	const limit = 4
	key, size, err := backend.Put(ctx, strings.NewReader(data), limit)
	if key.Digest != "" || size != limit+1 || err == nil {
		t.Fatalf("oversized write = (%q, %d, %v); want empty digest, %d bytes, and an error", key.Digest, size, err, limit+1)
	}
	requireMissing(t, backend, "", contentDigest(data[:limit+1]))
	requireMissing(t, backend, "", contentDigest(data))

	readErr := errors.New("test source read failed")
	source := io.MultiReader(strings.NewReader(data), failedSource{err: readErr})
	key, size, err = backend.Put(ctx, source, 0)
	if key.Digest != "" || size != 0 || !errors.Is(err, readErr) {
		t.Fatalf("failed source write = (%q, %d, %v); want empty digest, zero bytes, and the source error", key.Digest, size, err)
	}
	requireMissing(t, backend, "", contentDigest(data))
	requireBytes(t, backend, "", put(t, backend, "", data, 0), data)
}

func checkCancellation(t *testing.T, backend api.Backend) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	const data = "keep archived content"
	if err := backend.PrepareArchive(t.Context(), firstArchive); err != nil {
		t.Fatal(err)
	}
	digest := put(t, backend, firstArchive, data, 0)

	if key, size, err := backend.Put(ctx, strings.NewReader(data), 0); key.Digest != "" || size != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled write = (%q, %d, %v)", key.Digest, size, err)
	}
	requireMissing(t, backend, "", digest)

	if err := backend.PrepareArchive(ctx, secondArchive); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled archive preparation = %v", err)
	}
	if err := backend.RemoveArchive(ctx, firstArchive); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled archive removal = %v", err)
	}
	requireBytes(t, backend, firstArchive, digest, data)
}

func checkClose(t *testing.T, backend api.Backend) {
	ctx := t.Context()
	const existing = "already published"
	const late = "must remain unpublished"
	digest := put(t, backend, "", existing, 0)
	reader := open(t, backend, "", digest)
	defer func() { _ = reader.Close() }()
	source := &heldSource{
		Reader:  strings.NewReader(late),
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	release := sync.OnceFunc(func() { close(source.release) })
	defer release()

	type result struct {
		digest string
		size   int64
		err    error
	}
	written := make(chan result, 1)
	go func() {
		key, size, err := backend.Put(ctx, source, 0)
		written <- result{key.Digest, size, err}
	}()
	waitFor(t, "source read to start", source.started)
	closed := make(chan struct{})
	go func() {
		backend.Close(ctx)
		close(closed)
	}()
	waitFor(t, "backend to close with the source still blocked", closed)
	release()

	got := waitFor(t, "late write to finish", written)
	if got.digest != "" || got.size != 0 || !errors.Is(got.err, api.ErrClosed) {
		t.Fatalf("late write = %+v; want empty digest, zero bytes, and ErrClosed", got)
	}
	requireMissing(t, backend, "", contentDigest(late))

	backend.Close(ctx) // Repeated calls remain safe.
	if key, size, err := backend.Put(ctx, strings.NewReader(late), 0); key.Digest != "" || size != 0 || !errors.Is(err, api.ErrClosed) {
		t.Fatalf("write after close = (%q, %d, %v)", key.Digest, size, err)
	}
	if err := backend.PrepareArchive(ctx, firstArchive); !errors.Is(err, api.ErrClosed) {
		t.Fatalf("archive preparation after close = %v", err)
	}
	if err := backend.RemoveArchive(ctx, firstArchive); !errors.Is(err, api.ErrClosed) {
		t.Fatalf("archive removal after close = %v", err)
	}
	if bytes, err := io.ReadAll(reader); err != nil || string(bytes) != existing {
		t.Fatalf("read using already-open stream after close = (%q, %v)", bytes, err)
	}
	requireBytes(t, backend, "", digest, existing)
}

type failedSource struct {
	err error
}

func (r failedSource) Read([]byte) (int, error) { return 0, r.err }

type heldSource struct {
	io.Reader
	started chan struct{}
	release chan struct{}
	pause   sync.Once
}

func (r *heldSource) Read(p []byte) (int, error) {
	r.pause.Do(func() {
		close(r.started)
		<-r.release
	})
	return r.Reader.Read(p)
}

func waitFor[T any](t *testing.T, phase string, done <-chan T) T {
	t.Helper()
	// Bound a deadlock in a failed test. Ordering comes from the channels.
	select {
	case value := <-done:
		return value
	case <-time.After(5 * time.Second):
		t.Fatalf("waiting for %s", phase)
	}
	var zero T
	return zero
}

func put(t *testing.T, backend api.Backend, archive, data string, limit int64) string {
	t.Helper()
	key, size, err := backend.Put(api.WithArchive(t.Context(), archive), strings.NewReader(data), limit)
	digest := key.Digest
	if want := contentDigest(data); err != nil || digest != want || size != int64(len(data)) {
		t.Fatalf("put = (%q, %d, %v); want digest %q and %d bytes", digest, size, err, want, len(data))
	}
	if key.ArchiveID != archive {
		t.Fatalf("put archive = %q; want %q", key.ArchiveID, archive)
	}
	return digest
}

func open(t *testing.T, backend api.Backend, archive, digest string) io.ReadSeekCloser {
	t.Helper()
	reader, err := backend.Open(t.Context(), archive, digest)
	if err != nil || reader == nil {
		t.Fatalf("open = (%v, %v)", reader, err)
	}
	return reader
}

func requireBytes(t *testing.T, backend api.Backend, archive, digest, want string) {
	t.Helper()
	reader := open(t, backend, archive, digest)
	defer func() { _ = reader.Close() }()
	got, err := io.ReadAll(reader)
	if err != nil || string(got) != want {
		t.Fatalf("read = (%q, %v); want %q", got, err, want)
	}
}

func requireMissing(t *testing.T, backend api.Backend, archive, digest string) {
	t.Helper()
	reader, err := backend.Open(t.Context(), archive, digest)
	if reader != nil {
		_ = reader.Close()
	}
	if reader != nil || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("open missing content = (%v, %v); want not exist", reader, err)
	}
}

func contentDigest(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}
