package session

import (
	"context"
	"encoding/json"
	"time"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	projectapi "github.com/cocofhu/grasp/internal/projects/api"
	sandboxmodule "github.com/cocofhu/grasp/internal/sandbox"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	"gorm.io/gorm"
)

// soloRows connects the Solo records to the remaining application flows.
type soloRows struct {
	db              *gorm.DB
	residentRecords *sandboxmodule.Records
	*solo.Records
}

func newSoloRows(db *gorm.DB) soloRows {
	records := solo.NewRecords(db).WithTurnGuard(func(tx *gorm.DB, id, turn, claim string) (bool, error) {
		ok, err := chatsession.OwnsTurn(tx, soloPendingSurface, id, turn, claim)
		if err == nil && !ok {
			err = chatsession.ErrQueueReplaced
		}
		return ok, err
	})
	return soloRows{db: db, Records: records, residentRecords: sandboxmodule.NewRecords(db)}
}

// publishSession serializes session changes with workspace deletion. The
// callback only writes records. Sandbox preparation and workers run outside.
func (s *SoloService) publishSession(ctx context.Context, user string, loc projectapi.Location, publish func(context.Context) error) error {
	return database.NewHandle(s.db).For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := database.WithTx(ctx, tx)
		if err := s.projects.LockSession(txCtx, user, loc); err != nil {
			return err
		}
		return publish(txCtx)
	})
}

func (s *soloRows) deleteSessionRows(ctx context.Context, row *models.SoloSession) error {
	return s.DeleteSessionRows(ctx, row, func(ctx context.Context, tx *gorm.DB, id string) error {
		if err := deleteSessionChanges(ctx, tx, id); err != nil || !row.WorkspaceDeleted {
			return err
		}
		ids := []string{row.SpaceID}
		remaining, err := s.WorkspaceSessions(database.WithTx(ctx, tx), row.UserID, row.ProjectID, ids)
		if err != nil || len(remaining) > 0 {
			return err
		}
		return workspacechanges.RetireSpaces(tx, ids)
	})
}

// The workspace baseline belongs to the directory and survives a chat ending.
func deleteSessionChanges(_ context.Context, tx *gorm.DB, id string) error {
	return chatsession.DeleteReceipts(tx, id)
}

func (s *soloRows) deliveredTurnFiles(ctx context.Context, sessionID, turnID string) ([]models.ArtifactAttachment, error) {
	deliveries, err := artifact.SoloReads(s.db).SoloDeliveries(ctx, sessionID, turnID)
	var out []models.ArtifactAttachment
	for _, file := range deliveries {
		out = append(out, artifact.ToMessageAttachment(file))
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
