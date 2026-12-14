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
	legacy *LegacyService
}

// APIOf adapts an existing service without replacing its database or options.
func APIOf(legacy *LegacyService) api.Service {
	if legacy == nil {
		return nil
	}
	return serviceAdapter{legacy: legacy}
}

func (s serviceAdapter) LookupContent(ctx context.Context, runID, name string) (string, bool, error) {
	return s.legacy.LookupContent(ctx, runID, name)
}

func (s serviceAdapter) GetRecord(_ context.Context, runID, name string) (api.Artifact, bool) {
	row, ok := s.legacy.GetRecord(runID, name)
	return app.ToArtifact(row), ok
}

func (s serviceAdapter) Get(_ context.Context, runID, name string) (string, bool) {
	return s.legacy.Get(runID, name)
}

func (s serviceAdapter) ByRun(_ context.Context, runID string) []api.Artifact {
	return artifacts(s.legacy.ByRun(runID))
}

func (s serviceAdapter) ByRunWithContent(_ context.Context, runID string) []api.Artifact {
	return artifacts(s.legacy.ByRunWithContent(runID))
}

func (s serviceAdapter) BySession(_ context.Context, id string) []api.Artifact {
	return artifacts(s.legacy.BySession(id))
}

func (s serviceAdapter) GetByID(_ context.Context, id string) (api.Artifact, bool) {
	row, ok := s.legacy.GetByID(id)
	return app.ToArtifact(row), ok
}

func (s serviceAdapter) ListVersions(_ context.Context, artifactID string) []api.Version {
	rows := s.legacy.ListVersions(artifactID)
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
	row, ok := s.legacy.GetVersion(artifactID, revision)
	return version(row), ok
}

func (s serviceAdapter) AllPage(_ context.Context, filter api.Filter, page, pageSize int) ([]api.Artifact, int64) {
	rows, total := s.legacy.AllPage(filter, page, pageSize)
	return artifacts(rows), total
}

func (s serviceAdapter) AllPageByRun(_ context.Context, filter api.Filter, page, pageSize int) ([]api.Artifact, int64) {
	rows, total := s.legacy.AllPageByRun(filter, page, pageSize)
	return artifacts(rows), total
}

func (s serviceAdapter) Tree(_ context.Context) (api.Tree, error) {
	return s.legacy.Tree()
}

func (s serviceAdapter) Save(ctx context.Context, runID, nodeID, name, kind, content string) (string, error) {
	// The original Save finishes versioning independently of request cancellation.
	return s.legacy.SaveWithContext(context.WithoutCancel(ctx), runID, nodeID, name, kind, content)
}

func (s serviceAdapter) SaveFile(ctx context.Context, runID, nodeID, name, sessionID string, reader io.Reader) (api.Artifact, error) {
	row, err := s.legacy.SaveFile(ctx, runID, nodeID, name, sessionID, reader)
	return app.ToArtifact(row), err
}

func (s serviceAdapter) Delete(_ context.Context, runID, name string) error {
	return s.legacy.Delete(runID, name)
}

func (s serviceAdapter) DeleteByID(_ context.Context, id string) error {
	err := s.legacy.DeleteByID(id)
	switch {
	case errors.Is(err, ErrNotFound):
		return apperr.Wrap(err, http.StatusNotFound, apperr.ArtifactRecordNotFound, ErrNotFound.Error(), nil)
	case errors.Is(err, ErrRunNotTerminal):
		return apperr.Wrap(err, http.StatusConflict, apperr.ArtifactDeleteRunActive, ErrRunNotTerminal.Error(), nil)
	default:
		return err
	}
}

func (s serviceAdapter) DeleteForRuns(_ context.Context, runIDs ...string) error {
	return s.legacy.DeleteForRuns(runIDs...)
}

func (s serviceAdapter) OpenFile(ctx context.Context, ref api.FileRef) (api.File, error) {
	file, err := s.legacy.OpenFile(ctx, ref.ID, ref.Revision)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = apperr.Wrap(err, http.StatusNotFound, apperr.ArtifactRecordNotFound, ErrNotFound.Error(), nil)
	}
	return api.File{Artifact: app.ToArtifact(file.Artifact), Reader: file.Reader, MimeType: file.MimeType, SHA256: file.SHA256}, err
}

func (s serviceAdapter) Stamps(_ context.Context, runID string) []api.Stamp {
	return s.legacy.Stamps(runID)
}

func (s serviceAdapter) List(_ context.Context, runID string) []api.Info {
	items := s.legacy.List(runID)
	out := make([]api.Info, len(items))
	for i, item := range items {
		out[i] = api.Info(item)
	}
	return out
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
		ID: row.ID, ArtifactID: row.ArtifactID, RunID: row.RunID, NodeID: row.NodeID,
		Revision: row.Revision, Kind: string(row.Kind), SizeBytes: row.SizeBytes, Content: row.Content,
		MimeType: row.MimeType, SHA256: row.SHA256, PathRef: row.PathRef, CreatedAt: row.CreatedAt,
	}
}

func SoloReads(db *gorm.DB) api.SoloReads { return app.NewReads(db) }

// References gives reference sources read access to artifacts and their files.
func References(db *gorm.DB) api.ReferenceAccess {
	legacy := NewLegacyService(db)
	return referenceAccess{ReferenceReader: legacy, Files: APIOf(legacy)}
}

type referenceAccess struct {
	api.ReferenceReader
	api.Files
}

func (r referenceAccess) ArtifactReferenceRecord(ctx context.Context, id string) (api.Artifact, error) {
	record, err := r.ReferenceReader.ArtifactReferenceRecord(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = fmt.Errorf("%w: %w", api.ErrReferenceNotFound, err)
	}
	return record, err
}
