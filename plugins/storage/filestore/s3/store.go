// Package s3 stores immutable payloads in an installation's S3 bucket.
package s3

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sync"

	"github.com/cocofhu/grasp/plugins/storage/filestore/api"
	"github.com/cocofhu/grasp/plugins/storage/filestore/internal/readctx"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

type store struct {
	bucket objectstore.Bucket
	mu     sync.RWMutex
	closed bool
}

func New(bucket objectstore.Bucket) api.Backend { return &store{bucket: bucket} }

func (s *store) Close(context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
}

func key(archive, digest string) string {
	prefix := ""
	if archive != "" {
		prefix = "workspace/" + archive + "/"
	}
	return prefix + "sha256/" + digest[:2] + "/" + digest
}

// Digest first so incomplete input cannot publish a reference. Bound memory
// per writer and only spill large streams into disposable scratch space.
func (s *store) Put(ctx context.Context, reader io.Reader, limit int64) (api.ObjectKey, int64, error) {
	if err := s.PrepareArchive(ctx, ""); err != nil {
		return api.ObjectKey{}, 0, err
	}
	if limit > 0 && limit < math.MaxInt64 {
		reader = io.LimitReader(reader, limit+1)
	}
	h := sha256.New()
	src := io.TeeReader(readctx.Wrap(ctx, reader), h)
	const memory = 256 << 10
	head, err := io.ReadAll(io.LimitReader(src, memory+1))
	if err != nil {
		return api.ObjectKey{}, 0, err
	}
	size := int64(len(head))
	var body io.Reader = bytes.NewReader(head)
	if size > memory {
		f, err := os.CreateTemp("", "grasp-payload-*")
		if err != nil {
			return api.ObjectKey{}, 0, err
		}
		defer func() { _ = f.Close(); _ = os.Remove(f.Name()) }()
		n, err := io.Copy(f, src)
		if err != nil {
			return api.ObjectKey{}, 0, err
		}
		size += n
		body = io.MultiReader(body, io.NewSectionReader(f, 0, n))
	}
	if limit > 0 && size > limit {
		return api.ObjectKey{}, size, fmt.Errorf("file exceeds %d byte limit", limit)
	}
	if err := ctx.Err(); err != nil {
		return api.ObjectKey{}, 0, err
	}
	archive := api.ArchiveID(ctx)
	digest := hex.EncodeToString(h.Sum(nil))
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return api.ObjectKey{}, 0, api.ErrClosed
	}
	obj, err := s.bucket.Put(ctx, key(archive, digest), body)
	if err != nil {
		return api.ObjectKey{}, 0, err
	}
	if obj.SHA256 != digest || obj.Size != size {
		return api.ObjectKey{}, 0, errors.New("payload upload checksum mismatch")
	}
	return api.ObjectKey{ArchiveID: archive, Digest: digest}, size, nil
}

func (s *store) Open(ctx context.Context, archive, digest string) (io.ReadSeekCloser, error) {
	r, err := s.bucket.Open(ctx, key(archive, digest))
	if err != nil {
		return nil, err
	}
	if stream, ok := r.(io.ReadSeekCloser); ok {
		return stream, nil
	}
	_ = r.Close()
	return nil, errors.New("S3 payload missing content length")
}

func (s *store) PrepareArchive(ctx context.Context, _ string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return api.ErrClosed
	}
	return ctx.Err()
}

func (s *store) RemoveArchive(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return api.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	keys, err := s.bucket.List(ctx, "workspace/"+id)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if err := s.bucket.Delete(ctx, k); err != nil {
			return err
		}
	}
	return nil
}
