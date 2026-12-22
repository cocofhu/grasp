package app

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	"github.com/cocofhu/grasp/internal/models"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// Reads fetches delivered attachments for session replay.
type Reads struct {
	db database.Handle
}

func NewReads(db *gorm.DB) Reads { return Reads{db: database.NewHandle(db)} }

func (q Reads) ConversationDeliveries(ctx context.Context, sessionID, turnID string) ([]api.Attachment, error) {
	return readAttachments(q.db.For(ctx).WithContext(ctx).Where("session_id = ? AND turn_id = ?", sessionID, turnID))
}

func readAttachments(query *gorm.DB) ([]api.Attachment, error) {
	var rows []artifactschema.ArtifactDelivery
	err := query.Order("created_at,id").Find(&rows).Error
	out := make([]api.Attachment, 0, len(rows))
	for _, row := range rows {
		out = append(out, ToAttachment(row.ArtifactAttachment))
	}
	return out, err
}

func ToArtifact(row artifactschema.Artifact) api.Artifact {
	return api.Artifact{
		ID:   row.ID,
		Name: row.Name, Kind: string(row.Kind),
		SizeBytes: row.SizeBytes, Content: row.Content, MimeType: row.MimeType, SHA256: row.SHA256,
		SessionID: row.SessionID, PrivateFile: row.PrivateFile, PathRef: row.PathRef,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, Revision: row.Revision, SessionTitle: row.SessionTitle,
	}
}

func ToAttachment(row models.ArtifactAttachment) api.Attachment {
	return api.Attachment{
		ArtifactID: row.ArtifactID, Revision: row.Revision, Name: row.Name, Kind: string(row.Kind),
		MimeType: row.MimeType, SizeBytes: row.SizeBytes, Caption: row.Caption,
	}
}
