package artifact

import (
	"context"
	"io"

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

func (s serviceAdapter) Save(_ context.Context, runID, nodeID, name, kind, content string) (string, error) {
	return s.legacy.Save(runID, nodeID, name, kind, content)
}

func (s serviceAdapter) SaveFile(ctx context.Context, runID, nodeID, name, sessionID string, reader io.Reader) (api.Artifact, error) {
	row, err := s.legacy.SaveFile(ctx, runID, nodeID, name, sessionID, reader)
	return app.ToArtifact(row), err
}

func (s serviceAdapter) Delete(_ context.Context, runID, name string) error {
	return s.legacy.Delete(runID, name)
}

func (s serviceAdapter) DeleteByID(_ context.Context, id string) error {
	return s.legacy.DeleteByID(id)
}

func (s serviceAdapter) DeleteForRuns(_ context.Context, runIDs ...string) error {
	return s.legacy.DeleteForRuns(runIDs...)
}

func (s serviceAdapter) OpenFile(ctx context.Context, ref api.FileRef) (api.File, error) {
	file, err := s.legacy.OpenFile(ctx, ref.ID, ref.Revision)
	return api.File{Artifact: app.ToArtifact(file.Artifact), Reader: file.Reader, MimeType: file.MimeType, SHA256: file.SHA256}, err
}

func (s serviceAdapter) Stamps(_ context.Context, runID string) []api.Stamp {
	stamps := s.legacy.Stamps(runID)
	out := make([]api.Stamp, len(stamps))
	for i, stamp := range stamps {
		out[i] = api.Stamp(stamp)
	}
	return out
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

func RunReads(db *gorm.DB) api.RunReads { return app.Reads{DB: db} }

func SoloReads(db *gorm.DB) api.SoloReads { return app.Reads{DB: db} }
