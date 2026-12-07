package filestore

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

const workspaceArchiveNamespace = "workspace"

type workspaceArchiveKey struct{}

func validArchiveID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id
}

// PrepareWorkspaceArchive scopes writes to one disposable archive. Identical
// payloads in other archives or in the shared store have their own files.
func (s *Store) PrepareWorkspaceArchive(ctx context.Context, id string) (context.Context, error) {
	if !validArchiveID(id) {
		return nil, errors.New("invalid workspace archive ID")
	}
	if err := s.backend.PrepareArchive(ctx, id); err != nil {
		return nil, err
	}
	return context.WithValue(ctx, workspaceArchiveKey{}, id), nil
}

// RemoveWorkspaceArchive is only for IDs retired in a committed SQL
// transaction. The shared store and other workspace archives are separate.
func (s *Store) RemoveWorkspaceArchive(ctx context.Context, id string) error {
	if !validArchiveID(id) {
		return errors.New("invalid workspace archive ID")
	}
	return s.backend.RemoveArchive(ctx, id)
}
