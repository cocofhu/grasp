package artifact

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/artifact/internal/app"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

type serviceAdapter struct {
	store *app.ArtifactService
}

func (s serviceAdapter) LookupContent(ctx context.Context, sessionID, name string) (string, bool, error) {
	return s.store.LookupContent(ctx, sessionID, name)
}

func (s serviceAdapter) GetRecord(_ context.Context, sessionID, name string) (api.Artifact, bool) {
	row, ok := s.store.GetRecord(sessionID, name)
	return app.ToArtifact(row), ok
}

func (s serviceAdapter) Get(_ context.Context, sessionID, name string) (string, bool) {
	return s.store.Get(sessionID, name)
}

func (s serviceAdapter) BySession(_ context.Context, id string) []api.Artifact {
	return artifacts(s.store.BySession(id))
}

func (s serviceAdapter) GetByID(_ context.Context, id string) (api.Artifact, bool) {
	row, ok := s.store.GetByID(id)
	return app.ToArtifact(row), ok
}

func (s serviceAdapter) ListVersions(_ context.Context, artifactID string) []api.Version {
	rows := s.store.ListVersions(artifactID)
	if rows == nil {
		return nil
	}
	out := make([]api.Version, len(rows))
	for i, row := range rows {
		out[i] = version(row)
	}
	return out
}

func (s serviceAdapter) GetVersion(_ context.Context, artifactID string, revision int) (api.Version, bool) {
	row, ok := s.store.GetVersion(artifactID, revision)
	return version(row), ok
}

func (s serviceAdapter) AllPage(_ context.Context, filter api.Filter, page, pageSize int) ([]api.Artifact, int64) {
	rows, total := s.store.AllPage(filter, page, pageSize)
	return artifacts(rows), total
}

func (s serviceAdapter) AllPageBySession(_ context.Context, filter api.Filter, page, pageSize int) ([]api.Artifact, int64) {
	rows, total := s.store.AllPageBySession(filter, page, pageSize)
	return artifacts(rows), total
}

func (s serviceAdapter) Owned(ctx context.Context, id, userID string) bool {
	return s.store.Owned(ctx, id, userID)
}

func (s serviceAdapter) Save(ctx context.Context, sessionID, name, kind, content string) (string, error) {
	// The original Save finishes versioning independently of request cancellation.
	return s.store.SaveWithContext(context.WithoutCancel(ctx), sessionID, name, kind, content)
}

func (s serviceAdapter) SaveFile(ctx context.Context, sessionID, name string, reader io.Reader) (api.Artifact, error) {
	row, err := s.store.SaveFile(ctx, sessionID, name, reader)
	return app.ToArtifact(row), err
}

func (s serviceAdapter) Delete(_ context.Context, sessionID, name string) error {
	return s.store.Delete(sessionID, name)
}

func (s serviceAdapter) DeleteByID(_ context.Context, id string) error {
	err := s.store.DeleteByID(id)
	switch {
	case errors.Is(err, ErrNotFound):
		return apperr.Wrap(err, http.StatusNotFound, apperr.ArtifactRecordNotFound, ErrNotFound.Error(), nil)
	default:
		return err
	}
}

func (s serviceAdapter) DeleteForSessions(_ context.Context, sessionIDs ...string) error {
	return s.store.DeleteForSessions(sessionIDs...)
}

func (s serviceAdapter) OpenFile(ctx context.Context, ref api.FileRef) (api.File, error) {
	file, err := s.store.OpenFile(ctx, ref.ID, ref.Revision)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = apperr.Wrap(err, http.StatusNotFound, apperr.ArtifactRecordNotFound, ErrNotFound.Error(), nil)
	}
	return api.File{Artifact: app.ToArtifact(file.Artifact), Reader: file.Reader, MimeType: file.MimeType, SHA256: file.SHA256}, err
}

func (s serviceAdapter) List(_ context.Context, sessionID string) []api.Info {
	return s.store.List(sessionID)
}

func artifacts(rows []models.Artifact) []api.Artifact {
	if rows == nil {
		return nil
	}
	out := make([]api.Artifact, len(rows))
	for i, row := range rows {
		out[i] = app.ToArtifact(row)
	}
	return out
}

func version(row models.ArtifactVersion) api.Version {
	return api.Version{
		ID: row.ID, ArtifactID: row.ArtifactID, SessionID: row.SessionID, Revision: row.Revision, Kind: string(row.Kind), SizeBytes: row.SizeBytes, Content: row.Content,
		MimeType: row.MimeType, SHA256: row.SHA256, PathRef: row.PathRef, CreatedAt: row.CreatedAt,
	}
}

func SoloReads(db *gorm.DB) api.SoloReads { return app.NewReads(db) }

// References gives reference sources read access to artifacts and their files.
func References(db *gorm.DB) api.ReferenceAccess {
	module := New(db, 0)
	return referenceAccess{ReferenceReader: module.Store, Files: module.API()}
}

type referenceAccess struct {
	api.ReferenceReader
	api.Files
}

func (r referenceAccess) ArtifactReferenceRecord(ctx context.Context, userID, id string) (api.Artifact, error) {
	record, err := r.ReferenceReader.ArtifactReferenceRecord(ctx, userID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = fmt.Errorf("%w: %w", api.ErrReferenceNotFound, err)
	}
	return record, err
}
