// Package s3 implements file payloads on an S3-compatible bucket.
package s3

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/filestore/api"
	"github.com/cocofhu/grasp/internal/s3store"
)

type store struct {
	client *s3store.Client
	cfg    config.StorageS3Config
	mu     sync.RWMutex
	closed bool
}

func New(ctx context.Context, cfg config.StorageS3Config) (api.Backend, error) {
	client, err := s3store.New(cfg)
	if err != nil {
		return nil, err
	}
	if err := client.HeadBucket(ctx); err != nil {
		return nil, err
	}
	return &store{client: client, cfg: cfg}, nil
}

func (s *store) Close(_ context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
}

func (s *store) isClosed() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.closed
}

func (s *store) Put(ctx context.Context, reader io.Reader, limit int64) (api.ObjectKey, int64, error) {
	if s.isClosed() {
		return api.ObjectKey{}, 0, api.ErrClosed
	}
	staged, err := s3store.Stage(ctx, reader, limit)
	if err != nil {
		return api.ObjectKey{}, staged.Size, err
	}
	defer staged.Close()

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return api.ObjectKey{}, 0, api.ErrClosed
	}
	archive := api.ArchiveID(ctx)
	if err := s.client.Put(ctx, s3store.PayloadKey(archive, staged.Digest), staged.File, staged.Size, s3store.BinaryType); err != nil {
		return api.ObjectKey{}, 0, err
	}
	return api.ObjectKey{ArchiveID: archive, Digest: staged.Digest}, staged.Size, nil
}

func (s *store) Open(ctx context.Context, archive, digest string) (io.ReadSeekCloser, error) {
	reader, _, err := s.client.Open(ctx, s3store.PayloadKey(archive, digest))
	return reader, err
}

func (s *store) PrepareArchive(ctx context.Context, id string) error {
	if id == "" {
		return errors.New("S3 workspace archive ID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return api.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.client.Put(ctx, s3store.PayloadPrefix(id)+".ready", strings.NewReader(""), 0, s3store.BinaryType)
}

func (s *store) RemoveArchive(ctx context.Context, id string) error {
	if id == "" {
		return errors.New("S3 workspace archive ID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return api.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.client.RemovePrefix(ctx, s3store.PayloadPrefix(id))
}

func (s *store) PresignGet(ctx context.Context, archive, digest string, options api.DownloadOptions) (string, error) {
	if !options.Enabled(s.cfg.SignedDownloads, s.cfg.SandboxDirect) {
		return "", nil
	}
	return s.client.PresignGet(ctx, s3store.PayloadKey(archive, digest), options.ContentType, options.Disposition)
}
