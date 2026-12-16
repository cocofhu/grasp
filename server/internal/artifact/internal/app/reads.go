package app

import (
	"context"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"

	"gorm.io/gorm"
)

// Reads fetches delivered attachments for session replay.
type Reads struct {
	db database.Handle
}

func NewReads(db *gorm.DB) Reads { return Reads{db: database.NewHandle(db)} }

func (q Reads) SoloDeliveries(ctx context.Context, sessionID, turnID string) ([]api.Attachment, error) {
	return readAttachments(q.db.For(ctx).WithContext(ctx).Where("session_id = ? AND turn_id = ?", sessionID, turnID))
}

func readAttachments(query *gorm.DB) ([]api.Attachment, error) {
	var rows []models.ArtifactDelivery
	err := query.Order("created_at,id").Find(&rows).Error
	out := make([]api.Attachment, 0, len(rows))
	for _, row := range rows {
		out = append(out, ToAttachment(row.ArtifactAttachment))
	}
	return out, err
}

func ToArtifact(row models.Artifact) api.Artifact {
	return api.Artifact{
		ID: row.ID, RunID: row.RunID, NodeID: row.NodeID, WorkflowID: row.WorkflowID,
		WorkflowName: row.WorkflowName, Name: row.Name, Kind: string(row.Kind),
		SizeBytes: row.SizeBytes, Content: row.Content, MimeType: row.MimeType, SHA256: row.SHA256,
		SessionID: row.SessionID, PrivateFile: row.PrivateFile, PathRef: row.PathRef,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, Revision: row.Revision, RunTitle: row.RunTitle,
	}
}

func ToAttachment(row models.ArtifactAttachment) api.Attachment {
	return api.Attachment{
		ArtifactID: row.ArtifactID, Revision: row.Revision, Name: row.Name, Kind: string(row.Kind),
		MimeType: row.MimeType, SizeBytes: row.SizeBytes, Caption: row.Caption,
	}
}

// LookupArtifact preserves the optional metadata capability of the legacy store.
func (s *ArtifactService) LookupArtifact(runID, name string) (api.Artifact, bool) {
	row, ok := s.GetRecord(runID, name)
	return ToArtifact(row), ok
}

// LookupArtifactByID reads the metadata needed to authorize delivery.
func (s *ArtifactService) LookupArtifactByID(id string) (api.Artifact, bool) {
	row, ok := s.GetByID(id)
	return ToArtifact(row), ok
}
