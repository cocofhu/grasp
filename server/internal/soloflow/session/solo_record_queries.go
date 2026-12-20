package session

import (
	"context"
	"encoding/json"
	"time"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/models"
	sandboxmodule "github.com/cocofhu/grasp/internal/sandbox"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/cocofhu/grasp/internal/solo/workspaceowner"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
	"gorm.io/gorm"
)

// soloRows connects the Solo records to the remaining application flows.
type soloRows struct {
	db              *gorm.DB
	residentRecords *sandboxmodule.Records
	*solo.Records
}

func newSoloRows(db *gorm.DB) soloRows {
	return soloRows{db: db, Records: solo.NewRecords(db), residentRecords: sandboxmodule.NewRecords(db)}
}

func (s *soloRows) deleteSessionRows(ctx context.Context, row *models.SoloSession) error {
	return s.DeleteSessionRows(ctx, row, deleteSessionChanges)
}

func deleteSessionChanges(ctx context.Context, tx *gorm.DB, id string) error {
	return workspacechanges.Deletion(tx, workspaceowner.Lock).DeleteOwner(ctx, changesapi.SoloOwner, id)
}

// WorkflowSessionDeletion retires workspace archives in the same transaction
// as workflow messages and sessions, while the owner row is still available.
func WorkflowSessionDeletion(db *gorm.DB) func(context.Context, []string) error {
	rows := solo.NewRecords(db)
	return func(ctx context.Context, ids []string) error {
		return rows.DeleteWorkflowSessions(ctx, ids, deleteSessionChanges)
	}
}

func (s *soloRows) deliveredTurnFiles(ctx context.Context, sessionID, turnID string) ([]models.ArtifactAttachment, error) {
	deliveries, err := artifact.SoloReads(s.db).SoloDeliveries(ctx, sessionID, turnID)
	var out []models.ArtifactAttachment
	for _, file := range deliveries {
		out = append(out, artifact.LegacyAttachment(file))
	}
	return out, err
}

// SoloPreviewMessage carries the stored values used by the shared transcript.
type SoloPreviewMessage struct {
	ID            string
	Role          models.SoloMessageRole
	Content       string
	Status        models.SoloMessageStatus
	CreatedAt     time.Time
	Annotations   []models.ReactAnnotation
	Images        []models.PromptImage
	References    []models.MessageReference
	Events        []json.RawMessage
	Execution     *models.ChatExecution
	Usage         *models.TokenUsage
	UsageByModel  models.TokenUsageByModel
	DurationMs    int64
	PreviewShared bool
}

func (s *soloRows) previewMessages(id, user string) ([]SoloPreviewMessage, error) {
	rows, err := s.Messages(id, user)
	if rows == nil {
		return nil, err
	}
	out := make([]SoloPreviewMessage, 0, len(rows))
	for _, row := range rows {
		out = append(out, SoloPreviewMessage{
			ID: row.ID, Role: row.Role, Content: row.Content, Status: row.Status, CreatedAt: row.CreatedAt,
			Annotations: row.Annotations, Images: row.Images, References: row.References, Events: row.Events,
			Execution: row.Execution, Usage: row.Usage, UsageByModel: row.UsageByModel, DurationMs: row.DurationMs,
			PreviewShared: row.PreviewShared,
		})
	}
	return out, err
}

func (s *soloRows) MessagePage(id, user, before string, limit int) (solo.MessagePage, error) {
	rows, more, err := s.ReadMessagePage(id, user, before, limit)
	return solo.MessagePage{Messages: rows, HasMore: more}, err
}
