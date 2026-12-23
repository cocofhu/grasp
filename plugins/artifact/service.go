package artifact

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/artifact/internal/app"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

type serviceAdapter struct {
	store *app.ArtifactService
}

func (s serviceAdapter) LookupContent(ctx context.Context, sessionID, name string) (string, bool, error) {
	return s.store.LookupContent(ctx, sessionID, name)
}

func (s serviceAdapter) GetRecord(_ context.Context, sessionID, name string) (attachments.Artifact, bool) {
	row, ok := s.store.GetRecord(sessionID, name)
	return app.ToArtifact(row), ok
}

func (s serviceAdapter) Get(_ context.Context, sessionID, name string) (string, bool) {
	return s.store.Get(sessionID, name)
}

func (s serviceAdapter) BySession(ctx context.Context, id string) ([]attachments.Artifact, error) {
	rows, err := s.store.BySession(ctx, id)
	if err != nil {
		return nil, err
	}
	return artifacts(rows), nil
}

func (s serviceAdapter) GetByID(_ context.Context, id string) (attachments.Artifact, bool) {
	row, ok := s.store.GetByID(id)
	return app.ToArtifact(row), ok
}

func (s serviceAdapter) ListVersions(_ context.Context, artifactID string) []attachments.Version {
	rows := s.store.ListVersions(artifactID)
	if rows == nil {
		return nil
	}
	out := make([]attachments.Version, len(rows))
	for i, row := range rows {
		out[i] = version(row)
	}
	return out
}

func (s serviceAdapter) GetVersion(_ context.Context, artifactID string, revision int) (attachments.Version, bool) {
	row, ok := s.store.GetVersion(artifactID, revision)
	return version(row), ok
}

func (s serviceAdapter) AllPage(ctx context.Context, filter attachments.Filter, page, pageSize int) ([]attachments.Artifact, int64, error) {
	rows, total, err := s.store.AllPage(ctx, filter, page, pageSize)
	return artifacts(rows), total, err
}

func (s serviceAdapter) AllPageBySession(ctx context.Context, filter attachments.Filter, page, pageSize int) ([]attachments.Artifact, int64, error) {
	rows, total, err := s.store.AllPageBySession(ctx, filter, page, pageSize)
	return artifacts(rows), total, err
}

func (s serviceAdapter) Owned(ctx context.Context, id, userID string) bool {
	return s.store.Owned(ctx, id, userID)
}

func (s serviceAdapter) Save(ctx context.Context, sessionID, name, kind, content string) (string, error) {
	// The original Save finishes versioning independently of request cancellation.
	return s.store.SaveWithContext(context.WithoutCancel(ctx), sessionID, name, kind, content)
}

func (s serviceAdapter) SaveFile(ctx context.Context, sessionID, name string, reader io.Reader) (attachments.Artifact, error) {
	row, err := s.store.SaveFile(ctx, sessionID, name, reader)
	return app.ToArtifact(row), err
}

func (s serviceAdapter) Delete(_ context.Context, sessionID, name string) error {
	return s.store.Delete(sessionID, name)
}

func (s serviceAdapter) DeleteByID(_ context.Context, id string) error {
	err := s.store.DeleteByID(id)
	switch {
	case errors.Is(err, attachments.ErrNotFound):
		return apperr.Wrap(err, http.StatusNotFound, conversationcodes.ArtifactRecordNotFound, attachments.ErrNotFound.Error(), nil)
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
		err = apperr.Wrap(err, http.StatusNotFound, conversationcodes.ArtifactRecordNotFound, attachments.ErrNotFound.Error(), nil)
	}
	return attachments.File{Artifact: app.ToArtifact(file.Artifact), Reader: file.Reader, MimeType: file.MimeType, SHA256: file.SHA256}, err
}

func (s serviceAdapter) List(_ context.Context, sessionID string) []attachments.Info {
	return s.store.List(sessionID)
}

func artifacts(rows []artifactschema.Artifact) []attachments.Artifact {
	if rows == nil {
		return nil
	}
	out := make([]attachments.Artifact, len(rows))
	for i, row := range rows {
		out[i] = app.ToArtifact(row)
	}
	return out
}

func version(row artifactschema.ArtifactVersion) attachments.Version {
	return attachments.Version{
		ID: row.ID, ArtifactID: row.ArtifactID, SessionID: row.SessionID, Revision: row.Revision, Kind: string(row.Kind), SizeBytes: row.SizeBytes, Content: row.Content,
		MimeType: row.MimeType, SHA256: row.SHA256, PathRef: row.PathRef, CreatedAt: row.CreatedAt,
	}
}

// References gives reference sources read access to artifacts and their files.
func References(db *gorm.DB) attachments.ReferenceAccess {
	module := New(db, 0)
	return referenceAccess{ReferenceReader: module.Store, Files: module.API()}
}

type referenceAccess struct {
	attachments.ReferenceReader
	attachments.Files
}

func (r referenceAccess) ArtifactReferenceRecord(ctx context.Context, userID, id string) (attachments.Artifact, error) {
	record, err := r.ReferenceReader.ArtifactReferenceRecord(ctx, userID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = fmt.Errorf("%w: %w", attachments.ErrReferenceNotFound, err)
	}
	return record, err
}
