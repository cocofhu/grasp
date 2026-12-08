package preview

import (
	"context"
	"errors"
	"io"
)

// OpenArtifactSource opens a file in the current authorized sandbox.
func (preview *Service) OpenArtifactSource(ctx context.Context, runID, nodeID, path string) (io.ReadCloser, string, error) {
	if preview == nil || preview.mgr == nil {
		return nil, "", errors.New("sandbox file export is unavailable")
	}
	row, ok := preview.PreviewSandbox(runID, nodeID)
	if !ok || !row.Running {
		return nil, "", errors.New("authorized sandbox is not active")
	}
	sb, err := preview.mgr.AttachNoEnsure(ctx, row.Name)
	if err != nil {
		return nil, "", err
	}
	r, err := sb.OpenArtifactFile(ctx, path)
	session := ""
	if row.Solo {
		session = row.ThreadID
	}
	return r, session, err
}
