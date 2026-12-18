package app

import (
	"context"
	"errors"

	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/filestore"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/textutil"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Sentinel errors for ArtifactService.DeleteByID (mapped by HTTP handlers).
var ErrArtifactNotFound = errors.New("artifact not found")

// visibleArtifactName reports whether a stored name is a product callers may
// list, search, or read. Historical feedback-ledger files stay in the table
// and are treated as absent.
func visibleArtifactName(name string) bool {
	return !api.IsFeedbackArtifactName(name)
}

func excludeHiddenArtifacts(db *gorm.DB, column string) *gorm.DB {
	match := " NOT LIKE ?"
	if db.Name() == string(config.DatabaseDriverPostgres) {
		match = ` COLLATE "C" NOT ILIKE ?`
	}
	return db.Where(column+" <> ? AND "+column+match, api.FeedbackIndexArtifactName, api.FeedbackArtifactPrefix+"%")
}

// ArtifactService persists run products and their revisions.
type ArtifactService struct {
	db           database.Handle
	maxFileBytes int64
	LockSession  func(context.Context, string) error
}

// NewArtifactService builds the service.
func NewArtifactService(db *gorm.DB) *ArtifactService {
	return &ArtifactService{db: database.NewHandle(db), maxFileBytes: MaxArtifactFileBytes}
}

// SetFileSizeLimit is called during startup, before serving imports.
func (s *ArtifactService) SetFileSizeLimit(bytes int64) {
	if bytes > 0 {
		s.maxFileBytes = bytes
	}
}

// Save persists (or replaces) an artifact within a run namespace.
func (s *ArtifactService) Save(runID, nodeID, name, kind, content string) (string, error) {
	return s.SaveWithContext(context.Background(), runID, nodeID, name, kind, content)
}

// SaveWithContext updates an artifact while retaining the store transaction's lifetime.
func (s *ArtifactService) SaveWithContext(ctx context.Context, runID, nodeID, name, kind, content string) (string, error) {
	var id string
	err := s.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.lockArtifactNamespace(ctx, tx, runID); err != nil {
			return err
		}
		writer := &ArtifactService{db: database.NewHandle(tx), maxFileBytes: s.maxFileBytes}
		var err error
		id, err = writer.save(ctx, runID, nodeID, name, models.ArtifactKind(kind), content)
		return err
	})
	return id, err
}

func (s *ArtifactService) save(ctx context.Context, runID, nodeID, name string, kind models.ArtifactKind, content string) (string, error) {
	db := s.db.Connection()
	now := time.Now()
	turnID := api.TurnID(ctx)
	// Replace an existing same-named artifact within the run (idempotent writes).
	var existing models.Artifact
	err := db.Where("run_id = ? AND name = ?", runID, name).First(&existing).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}
	if err == nil {
		if existing.Revision < 1 {
			existing.Revision = 1
		}
		// Identical content within the same turn retains its revision. A
		// different turn owns a different version even if the bytes match.
		if existing.Content != content || existing.Kind != kind || existing.TurnID != turnID {
			ver := models.ArtifactVersion{
				ArtifactID: existing.ID, RunID: existing.RunID, NodeID: existing.NodeID,
				Revision: existing.Revision, Kind: existing.Kind,
				SizeBytes: existing.SizeBytes, Content: existing.Content,
				MimeType: existing.MimeType, SHA256: existing.SHA256,
				TurnID:    existing.TurnID,
				CreatedAt: existing.UpdatedAt,
			}
			if existing.PathRef != "" {
				ver.Content = existing.PathRef
			}
			if err := db.WithContext(filestore.WithSharedReferences(ctx)).Create(&ver).Error; err != nil {
				return "", err
			}
			existing.Revision++
		}
		existing.Content = content
		existing.SHA256 = ""
		existing.MimeType = ""
		existing.Kind = kind
		existing.NodeID = nodeID
		existing.TurnID = turnID
		existing.SizeBytes = len(content)
		existing.UpdatedAt = now
		if err := db.Save(&existing).Error; err != nil {
			return "", err
		}
		return existing.ID, nil
	}

	a := models.Artifact{
		ID: "art-" + uuid.NewString()[:8], RunID: runID, NodeID: nodeID,
		SessionID: runID, Name: name, Kind: kind,
		SizeBytes: len(content), Content: content, CreatedAt: now, UpdatedAt: now, Revision: 1, TurnID: turnID,
	}
	if err := db.Create(&a).Error; err != nil {
		return "", err
	}
	return a.ID, nil
}

// GetRecord returns the full artifact row for a run+name lookup.
func (s *ArtifactService) GetRecord(runID, name string) (models.Artifact, bool) {
	row, found, _ := s.lookupRecord(context.Background(), runID, name)
	return row, found
}

func (s *ArtifactService) lookupRecord(ctx context.Context, runID, name string) (models.Artifact, bool, error) {
	if !visibleArtifactName(name) {
		return models.Artifact{}, false, nil
	}
	var a models.Artifact
	err := s.db.For(ctx).Where("run_id = ? AND name = ?", runID, name).First(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.Artifact{}, false, nil
	}
	if err != nil {
		return models.Artifact{}, false, err
	}
	return a, true, nil
}

// LookupContent distinguishes missing optional input from a storage failure.
func (s *ArtifactService) LookupContent(ctx context.Context, runID, name string) (string, bool, error) {
	row, found, err := s.lookupRecord(ctx, runID, name)
	return row.Content, found, err
}

// Get returns an artifact's content within a run.
func (s *ArtifactService) Get(runID, name string) (string, bool) {
	a, ok := s.GetRecord(runID, name)
	if !ok {
		return "", false
	}
	return a.Content, true
}

// Stamps returns live revisions for the run. Same-name overwrites bump
// Revision, which is how a later execution detects its own write.
func (s *ArtifactService) Stamps(runID string) []api.Stamp {
	var arts []models.Artifact
	excludeHiddenArtifacts(s.db.For(context.Background()).Select("name", "node_id", "revision").Where("run_id = ?", runID), "name").Find(&arts)
	out := make([]api.Stamp, 0, len(arts))
	for _, a := range arts {
		out = append(out, api.Stamp{Name: a.Name, Node: a.NodeID, Revision: a.Revision})
	}
	return out
}

// List returns the run's artifact metadata (scoped to the run only).
func (s *ArtifactService) List(runID string) []api.Info {
	var arts []models.Artifact
	excludeHiddenArtifacts(s.db.For(context.Background()).Where("run_id = ?", runID), "name").Find(&arts)
	out := make([]api.Info, 0, len(arts))
	for _, a := range arts {
		out = append(out, api.Info{Name: a.Name, Node: a.NodeID, Size: a.SizeBytes})
	}
	return out
}

// Delete removes a named artifact within a session.
func (s *ArtifactService) Delete(runID, name string) error {
	if runID == "" || name == "" {
		return nil
	}
	var existing models.Artifact
	db := s.db.For(context.Background())
	if err := db.Where("run_id = ? AND name = ?", runID, name).First(&existing).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if err := s.deleteVersionsForArtifact(existing.ID); err != nil {
		return err
	}
	return db.Delete(&existing).Error
}

// ByRun returns artifact records for a run (for the API). Content is omitted.
func (s *ArtifactService) ByRun(runID string) []models.Artifact {
	var arts []models.Artifact
	excludeHiddenArtifacts(s.db.For(context.Background()).Where("run_id = ?", runID), "name").Omit("Content").Order("created_at").Find(&arts)
	return arts
}

// DeleteForRuns removes artifacts belonging to ephemeral internal checks.
// Callers must supply server-minted run IDs rather than user input.
func (s *ArtifactService) DeleteForRuns(runIDs ...string) error {
	if len(runIDs) == 0 {
		return nil
	}
	db := s.db.For(context.Background())
	if err := db.Where("run_id IN ?", runIDs).Delete(&models.ArtifactVersion{}).Error; err != nil {
		return err
	}
	return db.Delete(&models.Artifact{}, "run_id IN ?", runIDs).Error
}

// ArtifactFilter selects a user catalog.
type ArtifactFilter = api.Filter

func (s *ArtifactService) allQuery(f ArtifactFilter) *gorm.DB {
	db := s.db.Connection()
	query := db.Table("artifacts").
		Select(`artifacts.id, artifacts.run_id, artifacts.node_id,
			artifacts.name, artifacts.kind, artifacts.size_bytes, artifacts.created_at, artifacts.updated_at, artifacts.revision,
			artifacts.mime_type, artifacts.sha256, artifacts.session_id, artifacts.private_file,
			solo_sessions.title as run_title`).
		Joins("JOIN solo_sessions ON solo_sessions.id = artifacts.session_id AND artifacts.run_id = solo_sessions.id").
		Where("solo_sessions.user_id = ? AND solo_sessions.user_id <> ''", f.UserID)
	if f.SessionID != "" {
		query = query.Where("artifacts.session_id = ?", f.SessionID)
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		pattern := "%" + strings.ToLower(textutil.EscapeLikePattern(q)) + "%"
		like := " LIKE ? ESCAPE '\\'"
		collation := ""
		if db.Name() == string(config.DatabaseDriverPostgres) {
			// Keep SQLite's ASCII-only SQL case folding with any database locale.
			collation = ` COLLATE "C"`
		}
		query = query.Where(
			"(LOWER(artifacts.name"+collation+")"+like+
				" OR LOWER(artifacts.node_id"+collation+")"+like+
				" OR LOWER(COALESCE(solo_sessions.title, '')"+collation+")"+like+")",
			pattern, pattern, pattern,
		)
	}
	return excludeHiddenArtifacts(query, "artifacts.name")
}

// BySession returns products for a session already authorized by the caller.
func (s *ArtifactService) BySession(id string) []models.Artifact {
	var rows []models.Artifact
	excludeHiddenArtifacts(s.db.For(context.Background()).Where("run_id = ? AND session_id = ?", id, id), "name").
		Omit("Content").Order("created_at, id").Find(&rows)
	return rows
}

// Owned authorizes a revision without reading the payload.
func (s *ArtifactService) Owned(ctx context.Context, id, userID string) bool {
	if userID == "" || id == "" {
		return false
	}
	var count int64
	err := s.allQuery(ArtifactFilter{UserID: userID}).WithContext(ctx).Where("artifacts.id = ?", id).Count(&count).Error
	return err == nil && count == 1
}

// AllPage returns a page of artifacts plus total count.
func (s *ArtifactService) AllPage(f ArtifactFilter, page, pageSize int) ([]models.Artifact, int64) {
	base := s.allQuery(f)
	var total int64
	base.Count(&total)
	var arts []models.Artifact
	offset := (page - 1) * pageSize
	base.Order("artifacts.created_at desc").Limit(pageSize).Offset(offset).Scan(&arts)
	return arts, total
}

// AllPageByRun pages by Run (not artifact row): total/pageSize are Run counts.
// Stage 1 aggregates DISTINCT run_id under the filter (including Q), ordered by
// MAX(created_at) desc. Stage 2 expands those Runs' full artifacts without Q so
// a search hit returns the whole Run.
func (s *ArtifactService) AllPageByRun(f ArtifactFilter, page, pageSize int) ([]models.Artifact, int64) {
	var total int64
	s.allQuery(f).Distinct("artifacts.run_id").Count(&total)
	if total == 0 || pageSize <= 0 {
		return []models.Artifact{}, total
	}
	offset := (page - 1) * pageSize
	if offset < 0 {
		offset = 0
	}

	type runIDRow struct {
		RunID string `gorm:"column:run_id"`
	}
	var rows []runIDRow
	s.allQuery(f).
		Select("artifacts.run_id as run_id, MAX(artifacts.created_at) as latest_at").
		Group("artifacts.run_id").
		Order("latest_at DESC").
		Limit(pageSize).
		Offset(offset).
		Scan(&rows)
	if len(rows) == 0 {
		return []models.Artifact{}, total
	}

	runIDs := make([]string, len(rows))
	for i, r := range rows {
		runIDs[i] = r.RunID
	}

	expand := f
	expand.Q = ""
	var arts []models.Artifact
	s.allQuery(expand).
		Where("artifacts.run_id IN ?", runIDs).
		Order("artifacts.created_at DESC").
		Scan(&arts)
	return arts, total
}

// Get loads one artifact by id (for download).
func (s *ArtifactService) GetByID(id string) (models.Artifact, bool) {
	var a models.Artifact
	if err := s.db.For(context.Background()).First(&a, "id = ?", id).Error; err != nil {
		return models.Artifact{}, false
	}
	if !visibleArtifactName(a.Name) {
		return models.Artifact{}, false
	}
	return a, true
}

// DeleteByID removes an authorized artifact and its revisions atomically.
func (s *ArtifactService) DeleteByID(id string) error {
	a, ok := s.GetByID(id)
	if !ok {
		return ErrArtifactNotFound
	}
	return s.db.Connection().Transaction(func(tx *gorm.DB) error {
		if err := s.lockArtifactNamespace(context.Background(), tx, a.RunID); err != nil {
			return err
		}
		if err := tx.Where("artifact_id = ?", id).Delete(&models.ArtifactVersion{}).Error; err != nil {
			return err
		}
		return tx.Delete(&models.Artifact{}, "id = ?", id).Error
	})
}

func (s *ArtifactService) deleteVersionsForArtifact(artifactID string) error {
	if artifactID == "" {
		return nil
	}
	return s.db.For(context.Background()).Where("artifact_id = ?", artifactID).Delete(&models.ArtifactVersion{}).Error
}

// ListVersions returns archived snapshots for an artifact (no content).
func (s *ArtifactService) ListVersions(artifactID string) []models.ArtifactVersion {
	var vers []models.ArtifactVersion
	s.db.For(context.Background()).Where("artifact_id = ?", artifactID).Omit("Content").Order("revision").Find(&vers)
	return vers
}

// GetVersion returns one archived snapshot including content.
func (s *ArtifactService) GetVersion(artifactID string, revision int) (models.ArtifactVersion, bool) {
	var v models.ArtifactVersion
	if err := s.db.For(context.Background()).Where("artifact_id = ? AND revision = ?", artifactID, revision).First(&v).Error; err != nil {
		return models.ArtifactVersion{}, false
	}
	return v, true
}
