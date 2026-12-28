package store

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/transcript"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

func (s *Records) BoundHistorySession(ctx context.Context, sessionID string, sandboxID uint, agent string) (*transcript.Session, error) {
	var row conversationschema.Conversation
	err := s.db.For(ctx).WithContext(ctx).Select("id", "user_id", "context_id", "title", "project_id", "chat_id", "chat_version").
		Where("id = ? AND sandbox_id = ? AND agent_name = ? AND status = ?", sessionID, sandboxID, agent, sessionstate.Running).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, api.ErrReferenceTargetNotFound
	}
	if err != nil {
		return nil, err
	}
	return &transcript.Session{
		ID: row.ID, UserID: row.UserID, ContextID: row.ContextID, Title: row.Title,
		ProjectID: row.ProjectID, ChatID: row.ChatID, ChatVersion: row.ChatVersion,
	}, nil
}

func (s *Records) historyQuery(ctx context.Context, sessionID, contextID string) *gorm.DB {
	query := publishedMessages(s.db.For(ctx).WithContext(ctx)).Model(&conversationschema.ConversationMessage{}).Where("session_id = ?", sessionID)
	if contextID != "" {
		query = query.Where("context_id = ?", contextID)
	}
	return query.Session(&gorm.Session{})
}

// AttachedReference trusts only exact reference IDs persisted on user messages.
func (s *Records) AttachedReference(ctx context.Context, sessionID, contextID, refID string) (*chatref.Reference, error) {
	var rows []conversationschema.ConversationMessage
	err := s.historyQuery(ctx, sessionID, contextID).Select("id", "message_references").
		Where("role = ? AND message_references LIKE ? ESCAPE ?", messageapi.ConversationMessageRoleUser, "%"+sqlutil.EscapeLikePattern(refID)+"%", "\\").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		for i := range row.References {
			if row.References[i].ID == refID {
				return &row.References[i], nil
			}
		}
	}
	return nil, api.ErrReferenceTargetNotFound
}

func historyMessages(rows []conversationschema.ConversationMessage) []transcript.Message {
	out := make([]transcript.Message, len(rows))
	for i, row := range rows {
		out[i] = transcript.Message{
			ID: row.ID, Role: row.Role, Content: row.Content, Annotations: row.Annotations,
			Status: row.Status, Error: row.Error, CreatedAt: row.CreatedAt,
			Images: row.Images, Files: row.Files, Events: row.Events,
		}
	}
	return out
}

func (s *Records) HistoryPage(ctx context.Context, q transcript.Query) (transcript.Page, error) {
	var page transcript.Page
	base := frozenMessages(s.historyQuery(ctx, q.SessionID, q.ContextID)).Session(&gorm.Session{})
	anchor := base.Select("id", "sequence")
	if q.SnapshotID != "" {
		anchor = anchor.Where("id = ?", q.SnapshotID)
	} else {
		anchor = anchor.Order("sequence desc")
	}
	var snapshot conversationschema.ConversationMessage
	if err := anchor.First(&snapshot).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) && q.SnapshotID == "" {
			return page, nil
		}
		return page, errors.New("history snapshot unavailable")
	}
	page.SnapshotID = snapshot.ID
	upToSnapshot := base.Where("sequence <= ?", snapshot.Sequence).Session(&gorm.Session{})
	query := upToSnapshot
	if q.BeforeID != "" {
		var before conversationschema.ConversationMessage
		if err := base.Select("id", "sequence").Where("id = ?", q.BeforeID).First(&before).Error; err != nil {
			return page, errors.New("history cursor unavailable")
		}
		query = query.Where("sequence < ?", before.Sequence)
	}
	if q.IncludeInstructions {
		var anchors []conversationschema.ConversationMessage
		if err := upToSnapshot.Select("id", "content", "annotations").Where("role = ?", messageapi.ConversationMessageRoleUser).
			Order("sequence asc").Find(&anchors).Error; err != nil {
			return page, err
		}
		page.Instructions = projectInstructions(anchors)
	}
	var rows []conversationschema.ConversationMessage
	if err := query.Order("sequence desc").Limit(q.Limit).Find(&rows).Error; err != nil {
		return page, err
	}
	page.Messages = historyMessages(rows)
	return page, nil
}

func (s *Records) HistoryPreamble(ctx context.Context, sessionID, contextID, exclude string, limit int) (transcript.Preamble, error) {
	var result transcript.Preamble
	base := s.historyQuery(ctx, sessionID, contextID).Where("role <> ? AND id <> ?", messageapi.ConversationMessageRoleSystem, exclude).Session(&gorm.Session{})
	var recent, anchors []conversationschema.ConversationMessage
	if err := base.Order("sequence desc").Limit(limit).Find(&recent).Error; err != nil || len(recent) == 0 {
		return result, err
	}
	if err := base.Select("id", "content", "annotations", "message_references").Where("role = ?", messageapi.ConversationMessageRoleUser).
		Order("sequence asc").Find(&anchors).Error; err != nil {
		return result, err
	}
	if err := base.Count(&result.Total).Error; err != nil {
		return result, err
	}
	result.Recent = historyMessages(recent)
	result.Instructions = projectInstructions(anchors)
	for _, row := range anchors {
		result.References = append(result.References, row.References...)
	}
	return result, nil
}
