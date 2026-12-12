package preview

import (
	"context"
	"fmt"
	"time"

	previewapi "github.com/cocofhu/grasp/internal/preview/api"
	runapi "github.com/cocofhu/grasp/internal/run/api"

	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Issues persists human-reported preview issues. Humans submit problems
// from the preview UI via REST; the engine snapshots them into a run
// variable (preview_issues) at gate resume so a downstream node can consume
// them via {{vars.preview_issues}}.
type Issues struct {
	db    *gorm.DB
	blobs blob.Store
	runs  runapi.PreviewCatalog
}

// NewIssues uses the existing database, workflow catalog and attachment store.
func NewIssues(db *gorm.DB, runs runapi.PreviewCatalog, blobs blob.Store) *Issues {
	return &Issues{db: db, runs: runs, blobs: blobs}
}

// Create checks the run and attributes the feedback to its workflow before saving attachments.
func (s *Issues) Create(runID, nodeID, body, selector string, port int, images []previewapi.IssueImage) (previewapi.Issue, error) {
	workflowID, workflowName, err := s.runs.PreviewWorkflow(runID)
	if err != nil {
		return previewapi.Issue{}, fmt.Errorf("look up preview feedback run: %w", err)
	}
	var attachments []models.PromptImage
	if images != nil {
		attachments = make([]models.PromptImage, len(images))
		for i, image := range images {
			attachments[i] = models.PromptImage(image)
		}
	}
	attachments, err = blob.IngestPromptImages(context.Background(), s.blobs, attachments)
	if err != nil {
		return previewapi.Issue{}, fmt.Errorf("ingest attachments: %w", err)
	}

	issue := models.PreviewIssue{
		ID: "iss-" + uuid.NewString()[:8], RunID: runID, NodeID: nodeID,
		WorkflowID: workflowID, WorkflowName: workflowName,
		Body: body, Selector: selector, Port: port, Images: attachments,
		Status: models.PreviewIssueStatusOpen, CreatedAt: time.Now(),
	}
	if err := s.db.Create(&issue).Error; err != nil {
		return previewapi.Issue{}, err
	}
	return issueValue(issue), nil
}

// ListByRunNode returns issues for a single run/node (oldest first) for the UI.
func (s *Issues) ListByRunNode(runID, nodeID string) []previewapi.Issue {
	var rows []models.PreviewIssue
	s.db.Where("run_id = ? AND node_id = ?", runID, nodeID).Order("created_at asc").Find(&rows)
	return issueValues(rows)
}

// OpenByRunNode returns only unresolved issues in the same order as ListByRunNode.
func (s *Issues) OpenByRunNode(runID, nodeID string) ([]previewapi.Issue, error) {
	var rows []models.PreviewIssue
	err := s.db.Where("run_id = ? AND node_id = ? AND status = ?", runID, nodeID, models.PreviewIssueStatusOpen).
		Order("created_at asc").Find(&rows).Error
	return issueValues(rows), err
}

func issueValues(rows []models.PreviewIssue) []previewapi.Issue {
	if rows == nil {
		return nil
	}
	out := make([]previewapi.Issue, len(rows))
	for i, row := range rows {
		out[i] = issueValue(row)
	}
	return out
}

func issueValue(row models.PreviewIssue) previewapi.Issue {
	var attachments []previewapi.IssueImage
	if row.Images != nil {
		attachments = make([]previewapi.IssueImage, len(row.Images))
		for i, image := range row.Images {
			attachments[i] = previewapi.IssueImage(image)
		}
	}
	return previewapi.Issue{
		ID: row.ID, RunID: row.RunID, NodeID: row.NodeID,
		WorkflowID: row.WorkflowID, WorkflowName: row.WorkflowName,
		Body: row.Body, Selector: row.Selector, Port: row.Port, Images: attachments,
		Status: row.Status, CreatedAt: row.CreatedAt,
	}
}

// Delete hard-removes an issue within a run namespace (a user deletes their own
// reported problem from the UI).
func (s *Issues) Delete(runID, nodeID, id string) error {
	return s.db.Where("run_id = ? AND node_id = ? AND id = ?", runID, nodeID, id).
		Delete(&models.PreviewIssue{}).Error
}

// MarkResolvedByNode bulk-updates open PreviewIssues for this run+node to
// resolved. Scope is strictly this node; other nodes and already-resolved rows
// are left untouched. Records are retained for List/chat history.
func (s *Issues) MarkResolvedByNode(runID, nodeID string) error {
	return s.db.Model(&models.PreviewIssue{}).
		Where("run_id = ? AND node_id = ? AND status = ?", runID, nodeID, models.PreviewIssueStatusOpen).
		Update("status", models.PreviewIssueStatusResolved).Error
}
