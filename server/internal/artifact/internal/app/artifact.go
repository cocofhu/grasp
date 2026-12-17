package app

import (
	"context"
	"errors"
	"fmt"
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
var (
	ErrArtifactNotFound       = errors.New("artifact not found")
	ErrArtifactRunNotTerminal = errors.New("cannot delete artifact: owning run has not ended")
)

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
	fileSave     api.FileSaveTransaction
}

// NewArtifactService builds the service.
func NewArtifactService(db *gorm.DB) *ArtifactService {
	return &ArtifactService{db: database.NewHandle(db), maxFileBytes: MaxArtifactFileBytes}
}

// NewArtifactServiceWithFileSave builds the store for sandbox file imports.
func NewArtifactServiceWithFileSave(db *gorm.DB, fileSave api.FileSaveTransaction) *ArtifactService {
	service := NewArtifactService(db)
	service.fileSave = fileSave
	return service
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
		if err := lockArtifactNamespace(tx, runID); err != nil {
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
	turnID := models.WorkflowTurnScopeFromContext(ctx).TurnID
	// Replace an existing same-named artifact within the run (idempotent writes).
	var existing models.Artifact
	if err := db.Where("run_id = ? AND name = ?", runID, name).First(&existing).Error; err == nil {
		if existing.Revision < 1 {
			existing.Revision = 1
		}
		// Identical content within the same turn retains its revision. A
		// different turn owns a different version even if the bytes match.
		if existing.Content != content || existing.Kind != kind || existing.WorkflowTurnID != turnID {
			ver := models.ArtifactVersion{
				ArtifactID: existing.ID, RunID: existing.RunID, NodeID: existing.NodeID,
				Revision: existing.Revision, Kind: existing.Kind,
				SizeBytes: existing.SizeBytes, Content: existing.Content,
				MimeType: existing.MimeType, SHA256: existing.SHA256,
				WorkflowTurnID: existing.WorkflowTurnID,
				CreatedAt:      existing.UpdatedAt,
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
		existing.WorkflowTurnID = turnID
		existing.SizeBytes = len(content)
		existing.UpdatedAt = now
		if err := db.Save(&existing).Error; err != nil {
			return "", err
		}
		return existing.ID, nil
	}

	var run models.Run
	db.Select("workflow_id", "workflow_name").Limit(1).Find(&run, "id = ?", runID)
	a := models.Artifact{
		ID: "art-" + uuid.NewString()[:8], RunID: runID, NodeID: nodeID,
		WorkflowID: run.WorkflowID, WorkflowName: run.WorkflowName, Name: name, Kind: kind,
		SizeBytes: len(content), Content: content, CreatedAt: now, UpdatedAt: now, Revision: 1, WorkflowTurnID: turnID,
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

// Delete removes a named artifact within a run (idempotent). Used to drop stale
// node_complete.json when ClearOutcome starts a new attempt/iteration.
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

// ByRunWithContent returns all artifacts for a run including Content (for pack/download).
func (s *ArtifactService) ByRunWithContent(runID string) []models.Artifact {
	var arts []models.Artifact
	excludeHiddenArtifacts(s.db.For(context.Background()).Where("run_id = ?", runID), "name").Order("created_at").Find(&arts)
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

// ArtifactFilter scopes artifact list queries. Session selects workflow-less
// artifacts (Agent test / session runs) and is exclusive with WorkflowID.
type ArtifactFilter = api.Filter

func (s *ArtifactService) allQuery(f ArtifactFilter) *gorm.DB {
	db := s.db.Connection()
	query := db.Table("artifacts").
		Select(`artifacts.id, artifacts.run_id, artifacts.node_id, artifacts.workflow_id, artifacts.workflow_name,
			artifacts.name, artifacts.kind, artifacts.size_bytes, artifacts.created_at, artifacts.updated_at, artifacts.revision,
			artifacts.mime_type, artifacts.sha256, artifacts.session_id, artifacts.private_file,
			runs.title as run_title`).
		Joins("LEFT JOIN runs ON runs.id = artifacts.run_id")
	if f.Session {
		query = query.Where("(artifacts.workflow_id IS NULL OR artifacts.workflow_id = '')")
	} else if f.WorkflowID != "" {
		query = query.Where("artifacts.workflow_id = ?", f.WorkflowID)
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
				" OR LOWER(COALESCE(runs.title, '')"+collation+")"+like+")",
			pattern, pattern, pattern,
		)
	}
	return excludeHiddenArtifacts(query, "artifacts.name")
}

// BySession retains imported files across sandbox generations. The caller
// must first authorize the stable Solo session, including stopped sessions.
func (s *ArtifactService) BySession(id string) []models.Artifact {
	var rows []models.Artifact
	s.allQuery(ArtifactFilter{}).Where("artifacts.session_id = ?", id).Order("artifacts.created_at").Scan(&rows)
	return rows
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

// ArtifactTreeWorkflow is one workflow bucket of the artifact tree.
type ArtifactTreeWorkflow = api.TreeWorkflow
type ArtifactTree = api.Tree

// Tree aggregates artifact counts per workflow, ordered by workflow name.
// Workflow-less artifacts are counted in SessionCount.
func (s *ArtifactService) Tree() (ArtifactTree, error) {
	var buckets []ArtifactTreeWorkflow
	query := s.db.For(context.Background()).Table("artifacts").
		Select(`COALESCE(artifacts.workflow_id, '') AS workflow_id,
			COALESCE(MAX(workflow_defs.name), MAX(artifacts.workflow_name), '') AS workflow_name,
			COUNT(*) AS count`).
		Joins("LEFT JOIN workflow_defs ON workflow_defs.id = artifacts.workflow_id")
	err := excludeHiddenArtifacts(query, "artifacts.name").
		Group("COALESCE(artifacts.workflow_id, '')").
		Order("workflow_name").
		Scan(&buckets).Error
	if err != nil {
		return ArtifactTree{}, err
	}
	out := ArtifactTree{Workflows: []ArtifactTreeWorkflow{}}
	for _, b := range buckets {
		out.Count += b.Count
		if b.WorkflowID == "" {
			out.SessionCount += b.Count
			continue
		}
		out.Workflows = append(out.Workflows, b)
	}
	return out, nil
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

// DeleteByID hard-deletes one artifact by id when its owning run is terminal
// (completed / failed / cancelled). Existence is checked first so missing ids
// map to 404; non-terminal runs map to 409.
func (s *ArtifactService) DeleteByID(id string) error {
	a, ok := s.GetByID(id)
	if !ok {
		return ErrArtifactNotFound
	}
	var run models.Run
	db := s.db.For(context.Background())
	err := db.Select("status").First(&run, "id = ?", a.RunID).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	// Missing run (orphan artifact): no active execution to protect — allow delete.
	if err == nil && !run.Status.IsTerminal() {
		return fmt.Errorf("%w (status %q; allowed: completed, failed, cancelled)", ErrArtifactRunNotTerminal, run.Status)
	}
	if err := s.deleteVersionsForArtifact(id); err != nil {
		return err
	}
	return db.Delete(&models.Artifact{}, "id = ?", id).Error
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
