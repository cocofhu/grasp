package store

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

const postgresDialectName = "postgres"

func (s *Records) ReadReferenceTarget(ctx context.Context, userID, target string) (api.ReferenceTarget, error) {
	var other conversationschema.Conversation
	err := referenceSessions(ctx, s.db.For(ctx).WithContext(ctx), userID).
		Select("id", "title").Where("id = ?", target).First(&other).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return api.ReferenceTarget{}, api.ErrReferenceTargetNotFound
	}
	return api.ReferenceTarget{ID: other.ID, Title: other.Title}, err
}

// Keep queries for new references off the general Records method set.
// Products without the conversation source still read saved references.
type referenceIndex struct{ records *Records }

func NewReferenceIndex(records *Records) api.ReferenceIndex {
	return referenceIndex{records: records}
}

func (s referenceIndex) ReferenceTarget(ctx context.Context, userID, id string) (api.ReferenceTarget, error) {
	return s.records.ReadReferenceTarget(ctx, userID, id)
}

// In-progress tool deliveries share a row with the eventual reply. They
// must not become an anchor whose contents change after it was pinned.
func frozenMessages(db *gorm.DB) *gorm.DB {
	return publishedMessages(db).Where("role <> ? OR turn_id = ? OR status <> ?", messageapi.ConversationMessageRoleAssistant, "", messageapi.ConversationMessageStatusUnset)
}

func (s referenceIndex) PinnedReferenceAnchor(ctx context.Context, sessionID string) (string, int, error) {
	var last conversationschema.ConversationMessage
	err := frozenMessages(s.records.db.For(ctx).WithContext(ctx)).Where("session_id = ?", sessionID).Order("sequence desc").First(&last).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", 0, err
	}
	var count int64
	if last.ID != "" {
		if err := frozenMessages(s.records.db.For(ctx).WithContext(ctx)).Model(&conversationschema.ConversationMessage{}).Where("session_id = ? AND sequence <= ?", sessionID, last.Sequence).Count(&count).Error; err != nil {
			return "", 0, err
		}
	}
	return last.ID, int(count), nil
}

func projectInstructions(rows []conversationschema.ConversationMessage) []conversationturn.Instruction {
	instructions := make([]conversationturn.Instruction, 0, len(rows))
	for _, row := range rows {
		instructions = append(instructions, conversationturn.Instruction{ID: row.ID, Content: row.Content, Annotations: row.Annotations})
	}
	return instructions
}

func (s *Records) ReadReferenceInstructions(targetID, anchorID string) ([]conversationturn.Instruction, bool) {
	var anchor conversationschema.ConversationMessage
	if publishedMessages(s.connection()).Select("id", "sequence").Where("session_id = ? AND id = ?", targetID, anchorID).First(&anchor).Error != nil {
		return nil, false
	}
	var rows []conversationschema.ConversationMessage
	if err := publishedMessages(s.connection()).Select("id", "content", "annotations").
		Where("session_id = ? AND role = ? AND (sequence <= ?)",
			targetID, messageapi.ConversationMessageRoleUser, anchor.Sequence).
		Order("sequence asc").Find(&rows).Error; err != nil {
		return nil, false
	}
	return projectInstructions(rows), true
}

func (s referenceIndex) ReferenceCandidates(ctx context.Context, userID, skipID, term string, page int, targets ...string) ([]api.ReferenceCandidate, error) {
	db := referenceSessions(ctx, s.records.db.For(ctx).WithContext(ctx), userID).Select("id", "title", "status", "last_active_at").
		Where("id <> ?", skipID)
	if len(targets) > 0 {
		db = db.Where("id IN ?", targets)
	}
	if term = strings.TrimSpace(term); term != "" {
		match := "title LIKE ? ESCAPE ?"
		if db.Name() == postgresDialectName {
			match = `title COLLATE "C" ILIKE ? ESCAPE ?`
		}
		db = db.Where(match, "%"+sqlutil.EscapeLikePattern(term)+"%", `\`)
	}
	var rows []api.ReferenceCandidate
	err := db.Order("COALESCE(last_active_at, updated_at) desc, id desc").
		Offset((page - 1) * api.ReferencePageSize).Limit(api.ReferencePageSize + 1).Find(&rows).Error
	return rows, err
}
