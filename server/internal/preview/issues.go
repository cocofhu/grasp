package preview

import (
	"context"
	"fmt"
	"time"

	previewapi "github.com/cocofhu/grasp/internal/preview/api"

	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Issues persists human feedback from the authenticated preview UI.
type Issues struct {
	db    *gorm.DB
	blobs blob.Store
}

// NewIssues uses the existing database and attachment store.
func NewIssues(db *gorm.DB, blobs blob.Store) *Issues {
	return &Issues{db: db, blobs: blobs}
}

// Create records feedback within the session authorized by the HTTP handler.
func (s *Issues) Create(runID, nodeID, body, selector string, port int, images []previewapi.IssueImage) (previewapi.Issue, error) {
	var attachments []models.PromptImage
	if images != nil {
		attachments = make([]models.PromptImage, len(images))
		for i, image := range images {
			attachments[i] = models.PromptImage(image)
		}
	}
	attachments, err := blob.IngestPromptImages(context.Background(), s.blobs, attachments)
	if err != nil {
		return previewapi.Issue{}, fmt.Errorf("ingest attachments: %w", err)
	}

	issue := models.PreviewIssue{
		ID: "iss-" + uuid.NewString()[:8], RunID: runID, NodeID: nodeID,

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
