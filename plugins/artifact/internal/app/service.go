package app

import (
	"context"
	"errors"
	"io"
	"net/http"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	artifactcodes "github.com/cocofhu/grasp/plugins/artifact/api/errcodes"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

type Permission interface {
	CurrentConversationTurn(context.Context, string) (attachments.Turn, error)
	RequireTool(context.Context, string, string, string) error
}

func (s *ArtifactService) API(pins conversationapi.ArtifactPins, permission Permission) attachments.Service {
	return serviceAdapter{store: s, pins: pins, permission: permission}
}

type serviceAdapter struct {
	permission Permission
	store      *ArtifactService
	pins       conversationapi.ArtifactPins
}

// PinArtifact opens only the requested revision, after checking the session
// namespace. Keep an omitted revision unset so the preview follows updates.
func (s serviceAdapter) PinArtifact(ctx context.Context, sessionID, token string, ref attachments.FileRef) error {
	chat, err := s.pins.ChatBinding(ctx, sessionID)
	if err != nil || !chat.Running || chat.ID != sessionID || chat.UserID == "" ||
		chat.ChatID == "" || token == "" || s.permission == nil || s.permission.RequireTool(ctx, sessionID, token, grantsapi.ToolPinArtifact) != nil {
		return errors.New("session is not active")
	}
	owner, found, err := s.ArtifactSession(ctx, ref.ID)
	if err != nil {
		return errors.New("artifact storage unavailable")
	}
	if !found || owner != sessionID {
		return attachments.ErrNotFound
	}
	file, err := s.OpenFile(ctx, ref)
	if err != nil {
		return err
	}
	defer func() { _ = file.Reader.Close() }()
	if file.Artifact.ID != ref.ID || file.Artifact.SessionID != sessionID {
		return attachments.ErrNotFound
	}
	if err := s.permission.RequireTool(ctx, sessionID, token, grantsapi.ToolPinArtifact); err != nil {
		return err
	}
	if err := s.pins.SaveArtifactPin(ctx, chat, ref); err != nil {
		return errors.New("cannot pin the artifact in the current conversation")
	}
	return nil
}

func (s serviceAdapter) LookupContent(ctx context.Context, sessionID, name string) (string, bool, error) {
	return s.store.LookupContent(ctx, sessionID, name)
}

func (s serviceAdapter) GetRecord(ctx context.Context, sessionID, name string) (attachments.Artifact, bool, error) {
	row, ok, err := s.store.GetRecord(ctx, sessionID, name)
	return ToArtifact(row), ok, err
}

func (s serviceAdapter) BySession(ctx context.Context, id string) ([]attachments.Artifact, error) {
	rows, err := s.store.BySession(ctx, id)
	if err != nil {
		return nil, err
	}
	return artifacts(rows), nil
}

func (s serviceAdapter) GetByID(ctx context.Context, id string) (attachments.Artifact, bool, error) {
	row, ok, err := s.store.GetByID(ctx, id)
	return ToArtifact(row), ok, err
}

func (s serviceAdapter) ArtifactSession(ctx context.Context, id string) (string, bool, error) {
	return s.store.ArtifactSession(ctx, id)
}

func (s serviceAdapter) ListVersions(ctx context.Context, artifactID string) ([]attachments.Version, error) {
	rows, err := s.store.ListVersions(ctx, artifactID)
	if err != nil {
		return nil, err
	}
	out := make([]attachments.Version, len(rows))
	for i, row := range rows {
		out[i] = version(row)
	}
	return out, nil
}

func (s serviceAdapter) GetVersion(ctx context.Context, artifactID string, revision int) (attachments.Version, bool, error) {
	row, ok, err := s.store.GetVersion(ctx, artifactID, revision)
	return version(row), ok, err
}

func (s serviceAdapter) AllPage(ctx context.Context, filter attachments.Filter, page, pageSize int) ([]attachments.Artifact, int64, error) {
	rows, total, err := s.store.AllPage(ctx, filter, page, pageSize)
	return artifacts(rows), total, err
}

func (s serviceAdapter) AllPageBySession(ctx context.Context, filter attachments.Filter, page, pageSize int) ([]attachments.Artifact, int64, error) {
	rows, total, err := s.store.AllPageBySession(ctx, filter, page, pageSize)
	return artifacts(rows), total, err
}

func (s serviceAdapter) Owned(ctx context.Context, id, userID string) (bool, error) {
	return s.store.Owned(ctx, id, userID)
}

func (s serviceAdapter) Save(ctx context.Context, sessionID, name, kind, content string) (string, error) {
	// The original Save finishes versioning independently of request cancellation.
	return s.store.SaveWithContext(context.WithoutCancel(ctx), sessionID, name, kind, content)
}

func (s serviceAdapter) SaveFile(ctx context.Context, sessionID, name string, reader io.Reader) (attachments.Artifact, error) {
	row, err := s.store.SaveFile(ctx, sessionID, name, reader)
	return ToArtifact(row), err
}

func (s serviceAdapter) Delete(ctx context.Context, sessionID, name string) error {
	return s.store.Delete(ctx, sessionID, name)
}

func (s serviceAdapter) DeleteByID(ctx context.Context, id string) error {
	err := s.store.DeleteByID(ctx, id)
	switch {
	case errors.Is(err, attachments.ErrNotFound):
		return apperr.Wrap(err, http.StatusNotFound, artifactcodes.ArtifactRecordNotFound, attachments.ErrNotFound.Error(), nil)
	default:
		return err
	}
}

func (s serviceAdapter) DeleteForSessions(_ context.Context, sessionIDs ...string) error {
	return s.store.DeleteForSessions(sessionIDs...)
}

func (s serviceAdapter) OpenFile(ctx context.Context, ref attachments.FileRef) (attachments.File, error) {
	file, err := s.store.OpenFile(ctx, ref.ID, ref.Revision)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = apperr.Wrap(err, http.StatusNotFound, artifactcodes.ArtifactRecordNotFound, attachments.ErrNotFound.Error(), nil)
	} else if err != nil {
		err = apperr.Wrap(err, http.StatusServiceUnavailable, artifactcodes.ArtifactFileUnavailable, "The artifact file is unavailable", nil)
	}
	return attachments.File{Artifact: ToArtifact(file.Artifact), Reader: file.Reader, MimeType: file.MimeType, SHA256: file.SHA256}, err
}

func (s serviceAdapter) List(ctx context.Context, sessionID string) ([]attachments.Info, error) {
	rows, err := s.ReadableArtifacts(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	items := make([]attachments.Info, 0, len(rows))
	for _, a := range rows {
		items = append(items, attachments.Info{ID: a.ID, Revision: a.Revision, Name: a.Name, Size: a.SizeBytes, Shared: a.Shared, Referenced: a.Referenced})
	}
	return items, nil
}

func artifacts(rows []artifactschema.Artifact) []attachments.Artifact {
	if rows == nil {
		return nil
	}
	out := make([]attachments.Artifact, len(rows))
	for i, row := range rows {
		out[i] = ToArtifact(row)
	}
	return out
}

func version(row artifactschema.ArtifactVersion) attachments.Version {
	return attachments.Version{
		ID: row.ID, ArtifactID: row.ArtifactID, SessionID: row.SessionID, Revision: row.Revision, Kind: string(row.Kind), SizeBytes: row.SizeBytes, Content: row.Content,
		MimeType: row.MimeType, SHA256: row.SHA256, PathRef: row.PathRef, CreatedAt: row.CreatedAt,
	}
}
