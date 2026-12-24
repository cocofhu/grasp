package artifact

import (
	"context"
	"errors"
	"io"
	guestpath "path"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// BindWorkspace connects the optional file tools to a live workspace lookup.
func BindWorkspace(resolve attachments.WorkspaceLookup) attachments.WorkspaceFiles {
	files := workspaceFiles{resolve: resolve}
	return attachments.WorkspaceFiles{OpenArtifactSource: files.OpenArtifactSource, PinConversationArtifact: files.PinConversationArtifact}
}

type workspaceFiles struct{ resolve attachments.WorkspaceLookup }

func (s workspaceFiles) PinConversationArtifact(ctx context.Context, sessionID, name string) error {
	w, ok := s.resolve(ctx, sessionID)
	if !ok || w.Pin == nil {
		return errors.New("session is not active")
	}
	return w.Pin(ctx, name)
}

// OpenArtifactSource resolves relative paths against the originating workspace.
func (s workspaceFiles) OpenArtifactSource(ctx context.Context, sessionID, path string) (io.ReadCloser, string, error) {
	row, ok := s.resolve(ctx, sessionID)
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
