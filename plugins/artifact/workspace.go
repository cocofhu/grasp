package artifact

import (
	"context"
	"errors"
	"io"
	guestpath "path"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// BindWorkspace resolves file paths against the originating workspace on each call.
func BindWorkspace(resolve attachments.WorkspaceLookup) attachments.ArtifactSource {
	return func(ctx context.Context, sessionID, path string) (io.ReadCloser, string, error) {
		row, ok := resolve(ctx, sessionID)
		if !ok {
			return nil, "", errors.New("authorized sandbox is not active")
		}
		if row.Reader == nil {
			return nil, "", errors.New("sandbox file export is unavailable")
		}
		open, err := row.Reader(ctx)
		if err != nil {
			return nil, "", err
		}
		if !guestpath.IsAbs(path) {
			path = guestpath.Join(row.WorkDir, path)
		}
		r, err := open(ctx, path)
		return r, row.SessionID, err
	}
}
