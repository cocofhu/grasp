package preview

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	previewapi "github.com/cocofhu/grasp/plugins/agent-loop/preview/api"
	previewschema "github.com/cocofhu/grasp/plugins/agent-loop/preview/schema"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	"github.com/cocofhu/grasp/plugins/storage/blob"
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
func (s *Issues) Create(sessionID, body, selector string, port int, images []previewapi.IssueImage) (previewapi.Issue, error) {
	var attachments []blob.PromptImage
	if images != nil {
		attachments = make([]blob.PromptImage, len(images))
		for i, image := range images {
			attachments[i] = blob.PromptImage(image)
		}
	}
	attachments, err := blob.IngestPromptImages(context.Background(), s.blobs, attachments)
	if err != nil {
		return previewapi.Issue{}, fmt.Errorf("ingest attachments: %w", err)
	}

	issue := previewschema.PreviewIssue{
		ID: "iss-" + uuid.NewString()[:8], SessionID: sessionID,

		Body: body, Selector: selector, Port: port, Images: attachments,
		Status: previewtypes.PreviewIssueStatusOpen, CreatedAt: time.Now(),
	}
	if err := s.db.Create(&issue).Error; err != nil {
		return previewapi.Issue{}, err
	}
	return issueValue(issue), nil
}

// ListBySession returns issues for a single session (oldest first) for the UI.
func (s *Issues) ListBySession(sessionID string) []previewapi.Issue {
	var rows []previewschema.PreviewIssue
	s.db.Where("session_id = ?", sessionID).Order("created_at asc").Find(&rows)
	return issueValues(rows)
}

func issueValues(rows []previewschema.PreviewIssue) []previewapi.Issue {
	if rows == nil {
		return nil
	}
	out := make([]previewapi.Issue, len(rows))
	for i, row := range rows {
		out[i] = issueValue(row)
	}
	return out
}

func issueValue(row previewschema.PreviewIssue) previewapi.Issue {
	var attachments []previewapi.IssueImage
	if row.Images != nil {
		attachments = make([]previewapi.IssueImage, len(row.Images))
		for i, image := range row.Images {
			attachments[i] = previewapi.IssueImage(image)
		}
	}
	return previewapi.Issue{
		ID: row.ID, SessionID: row.SessionID,

		Body: row.Body, Selector: row.Selector, Port: row.Port, Images: attachments,
		Status: row.Status, CreatedAt: row.CreatedAt,
	}
}

// Delete hard-removes an issue within the session (a user deletes their own
// reported problem from the UI).
func (s *Issues) Delete(sessionID, id string) error {
	return s.db.Where("session_id = ? AND id = ?", sessionID, id).
		Delete(&previewschema.PreviewIssue{}).Error
}
