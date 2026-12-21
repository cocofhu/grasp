package session

import (
	"context"
	"encoding/json"
	"time"

	"gorm.io/gorm"

	artifactqueries "github.com/cocofhu/grasp/internal/artifact/api/queries"
	"github.com/cocofhu/grasp/internal/changes/api/capture"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	conversationrecords "github.com/cocofhu/grasp/internal/conversation/api/storage"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	projectapi "github.com/cocofhu/grasp/internal/projects/api"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
	"github.com/cocofhu/grasp/internal/turnqueue"
)

// conversationRows connects the Conversation records to the remaining application flows.
type conversationRows struct {
	db              *gorm.DB
	residentRecords sandboxrecords.Records
	conversationrecords.Records
}

func newConversationRows(db *gorm.DB) conversationRows {
	records := conversationrecords.NewGuardedRecords(db, func(tx *gorm.DB, id, turn, claim string) error {
		ok, err := turnqueue.OwnsTurn(tx, id, turn, claim)
		if err == nil && !ok {
			err = turnqueue.ErrQueueReplaced
		}
		return err
	})
	return conversationRows{db: db, Records: records, residentRecords: sandboxrecords.NewRecords(db)}
}

// publishSession serializes session changes with workspace deletion. The
// callback only writes records. Sandbox preparation and workers run outside.
func (s *Service) publishSession(ctx context.Context, user string, loc projectapi.Location, publish func(context.Context) error) error {
	return database.NewHandle(s.db).For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := database.WithTx(ctx, tx)
		if err := s.projects.LockSession(txCtx, user, loc); err != nil {
			return err
		}
		return publish(txCtx)
	})
}

func (s *conversationRows) deleteSessionRows(ctx context.Context, row *conversationapi.Session) error {
	return s.DeleteSessionRows(ctx, row, func(ctx context.Context, tx *gorm.DB, id string) error {
		if err := deleteSessionChanges(ctx, tx, id); err != nil || !row.WorkspaceDeleted {
			return err
		}
		ids := []string{row.SpaceID}
		remaining, err := s.WorkspaceSessions(database.WithTx(ctx, tx), row.UserID, row.ProjectID, ids)
		if err != nil || len(remaining) > 0 {
			return err
		}
		return capture.RetireSpaces(tx, ids)
	})
}

// The workspace baseline belongs to the directory and survives a chat ending.
func deleteSessionChanges(_ context.Context, tx *gorm.DB, id string) error {
	if err := checkPendingWriters(tx, []string{id}); err != nil {
		return err
	}
	return turnqueue.DeleteReceipts(tx, id)
}

func (s *conversationRows) deliveredTurnFiles(ctx context.Context, sessionID, turnID string) ([]models.ArtifactAttachment, error) {
	deliveries, err := artifactqueries.ConversationReads(s.db).ConversationDeliveries(ctx, sessionID, turnID)
	var out []models.ArtifactAttachment
	for _, file := range deliveries {
		out = append(out, conversationrecords.MessageAttachment(file))
	}
	return out, err
}

// ConversationPreviewMessage carries the stored values used by the shared transcript.
type ConversationPreviewMessage struct {
	ID            string
	Role          models.ConversationMessageRole
	Content       string
	Status        models.ConversationMessageStatus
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

func (s *conversationRows) previewMessages(id, user string) ([]ConversationPreviewMessage, error) {
	rows, err := s.Messages(id, user)
	if rows == nil {
		return nil, err
	}
	out := make([]ConversationPreviewMessage, 0, len(rows))
	for _, row := range rows {
		out = append(out, ConversationPreviewMessage{
			ID: row.ID, Role: row.Role, Content: row.Content, Status: row.Status, CreatedAt: row.CreatedAt,
			Annotations: row.Annotations, Images: row.Images, References: row.References, Events: row.Events,
			Execution: row.Execution, Usage: row.Usage, UsageByModel: row.UsageByModel, DurationMs: row.DurationMs,
			PreviewShared: row.PreviewShared,
		})
	}
	return out, err
}
