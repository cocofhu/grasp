package session

import (
	"context"

	"gorm.io/gorm"

	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	"github.com/cocofhu/grasp/internal/models"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// conversationRows connects the Conversation records to the remaining application flows.
type conversationRows struct {
	deliveries      artifactapi.ConversationReads
	retire          func(*gorm.DB, []string) error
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
		return s.retireSpaces(tx, ids)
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
	if s.deliveries == nil {
		return nil, nil
	}
	deliveries, err := s.deliveries.ConversationDeliveries(ctx, sessionID, turnID)
	var out []models.ArtifactAttachment
	for _, file := range deliveries {
		out = append(out, conversationrecords.MessageAttachment(file))
	}
	return out, err
}

// SetWorkspaceRetirement installs the observer before restoring sessions.
func (s *Service) SetWorkspaceRetirement(retire func(*gorm.DB, []string) error) { s.retire = retire }

func (s *conversationRows) retireSpaces(tx *gorm.DB, ids []string) error {
	if s.retire == nil {
		return nil
	}
	return s.retire(tx, ids)
}

// SetDeliveries connects the optional reader before any queue is restored.
func (s *Service) SetDeliveries(reader artifactapi.ConversationReads) { s.deliveries = reader }
