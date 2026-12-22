package preview

import (
	"context"
	"errors"
	"io"
	guestpath "path"
)

// OpenArtifactSource opens a file in the current authorized sandbox.
func (s *Service) OpenArtifactSource(ctx context.Context, sessionID, path string) (io.ReadCloser, string, error) {
	if s == nil || s.mgr == nil {
		return nil, "", errors.New("sandbox file export is unavailable")
	}
	row, ok := s.PreviewSandbox(sessionID)
	if !ok || !row.Running {
		return nil, "", errors.New("authorized sandbox is not active")
	}
	open, err := s.mgr.ArtifactReader(ctx, row.Name)
	if err != nil {
		return nil, "", err
	}
	if !guestpath.IsAbs(path) {
		path = guestpath.Join(row.WorkDir, path)
	}
	r, err := open(ctx, path)
	return r, row.SessionID, err
}
