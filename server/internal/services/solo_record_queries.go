package services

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

func (s *soloRows) deleteSessionRows(ctx context.Context, id string) error {
	return s.DeleteSessionRows(ctx, id, func(ctx context.Context, tx *gorm.DB, id string) error {
		return workspacechanges.Deletion(tx, workspaceowner.Lock).DeleteOwner(ctx, changesapi.SoloOwner, id)
	})
}

func (s *soloRows) deliveredTurnFiles(ctx context.Context, sessionID, turnID string) ([]models.ArtifactAttachment, error) {
	deliveries, err := artifact.SoloReads(s.db).SoloDeliveries(ctx, sessionID, turnID)
	var out []models.ArtifactAttachment
	for _, file := range deliveries {
		out = append(out, artifact.LegacyAttachment(file))
	}
	return out, err
}

// SoloMessagePage is one page of saved messages, oldest first.
type SoloMessagePage struct {
	Messages []models.SoloMessage `json:"messages"`
	HasMore  bool                 `json:"hasMore"`
}

func (s *soloRows) MessagePage(id, user, before string, limit int) (SoloMessagePage, error) {
	rows, more, err := s.ReadMessagePage(id, user, before, limit)
	return SoloMessagePage{Messages: rows, HasMore: more}, err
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

type soloInstruction = solo.Instruction

func soloInstructions(rows []models.SoloMessage) []soloInstruction {
	return solo.ProjectInstructions(rows)
}
