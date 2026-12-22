// Package local implements the filesystem payload backend.
package local

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/cocofhu/grasp/plugins/storage/filestore/api"
	"github.com/cocofhu/grasp/plugins/storage/filestore/internal/readctx"
)

type store struct {
	root             string
	mu               sync.Mutex
	closed           bool
	preparationSweep sync.Once
}

func New(_ context.Context, root string) (api.Backend, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("file storage root is required")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(abs, 0o700); err != nil {
		return nil, err
	}
	if err = os.MkdirAll(filepath.Join(abs, "sha256"), 0o700); err != nil {
		return nil, err
	}
	if err = syncDir(abs); err != nil {
		return nil, err
	}
	if err = syncDir(filepath.Dir(abs)); err != nil {
		return nil, err
	}
	return &store{root: abs}, nil
}

// Close waits for active namespace mutations. A reader still copying to a
// temporary file will encounter the closed flag at publication.
func (s *store) Close(_ context.Context) {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}

func (s *store) createTemp() (*os.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, api.ErrClosed
	}
	dir := filepath.Join(s.root, "tmp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return os.CreateTemp(dir, "upload-*")
}

func syncDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	err = dir.Sync()
	closeErr := dir.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func (s *store) path(archive, digest string) string {
	root := s.root
	if archive != "" {
		root = s.workspaceArchive(archive)
	}
	return filepath.Join(root, "sha256", digest[:2], digest)
}

func (s *store) Put(ctx context.Context, reader io.Reader, limit int64) (api.ObjectKey, int64, error) {
	if err := ctx.Err(); err != nil {
		return api.ObjectKey{}, 0, err
	}
	if limit > 0 && limit < math.MaxInt64 {
		reader = &io.LimitedReader{R: reader, N: limit + 1}
	}
	f, err := s.createTemp()
	if err != nil {
		return api.ObjectKey{}, 0, err
	}
	defer func() { _ = f.Close(); _ = os.Remove(f.Name()) }()
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(f, h), readctx.Wrap(ctx, reader))
	if err != nil {
		return api.ObjectKey{}, 0, err
	}
	if limit > 0 && size > limit {
		return api.ObjectKey{}, size, fmt.Errorf("file exceeds %d byte limit", limit)
	}
	if err = f.Sync(); err != nil {
		return api.ObjectKey{}, 0, err
	}
	if err = f.Close(); err != nil {
		return api.ObjectKey{}, 0, err
	}
	digest := hex.EncodeToString(h.Sum(nil))
	archive := api.ArchiveID(ctx)
	dest := s.path(archive, digest)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return api.ObjectKey{}, 0, api.ErrClosed
	}
	if err = os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return api.ObjectKey{}, 0, err
	}
	if err = syncDir(filepath.Dir(filepath.Dir(dest))); err != nil {
		return api.ObjectKey{}, 0, err
	}
	if err = ctx.Err(); err != nil {
		return api.ObjectKey{}, 0, err
	}
	if err = os.Rename(f.Name(), dest); err != nil {
		return api.ObjectKey{}, 0, err
	}
	dir, err := os.Open(filepath.Dir(dest))
	if err != nil {
		return api.ObjectKey{}, 0, err
	}
	err = dir.Sync()
	closeErr := dir.Close()
	if err != nil {
		return api.ObjectKey{}, 0, err
	}
	if closeErr != nil {
		return api.ObjectKey{}, 0, closeErr
	}
	return api.ObjectKey{ArchiveID: archive, Digest: digest}, size, nil
}

func (s *store) Open(_ context.Context, archive, digest string) (io.ReadSeekCloser, error) {
	f, err := os.Open(s.path(archive, digest))
	if err != nil {
		return nil, err
	}
	return f, nil
}
