package local

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/cocofhu/grasp/plugins/storage/filestore/api"
)

func (s *store) workspaceArchive(id string) string {
	return filepath.Join(s.root, "workspace", id)
}

func (s *store) PrepareArchive(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return api.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := s.workspaceArchive(id)
	if err := os.MkdirAll(filepath.Join(dir, "sha256"), 0o700); err != nil {
		return err
	}
	return errors.Join(syncDir(dir), syncDir(filepath.Dir(dir)), syncDir(s.root))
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
	dir := s.workspaceArchive(id)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := syncDir(filepath.Dir(dir)); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
