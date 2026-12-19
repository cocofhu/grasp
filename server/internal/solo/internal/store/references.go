package store

import (
	"context"
	"errors"
	"strings"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
	soloturn "github.com/cocofhu/grasp/internal/solo/api/turn"
	"github.com/cocofhu/grasp/internal/textutil"
	"gorm.io/gorm"
)

const postgresDialectName = "postgres"

func (s *Records) ReadReferenceTarget(ctx context.Context, userID, target string) (api.ReferenceTarget, error) {
	var other models.SoloSession
	err := s.db.For(ctx).WithContext(ctx).Select("id", "title").Where("id = ? AND user_id = ?", target, userID).First(&other).Error
	return api.ReferenceTarget{ID: other.ID, Title: other.Title}, err
}

func (s *Records) ReadPinnedReferenceAnchor(sessionID string) (string, int, error) {
	var last models.SoloMessage
	err := s.connection().Where("session_id = ?", sessionID).Order("created_at desc, id desc").First(&last).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", 0, err
	}
	var count int64
	if last.ID != "" {
		s.connection().Model(&models.SoloMessage{}).Where("session_id = ? AND (created_at < ? OR (created_at = ? AND id <= ?))", sessionID, last.CreatedAt, last.CreatedAt, last.ID).Count(&count)
	}
	return last.ID, int(count), nil
}

func ProjectInstructions(rows []models.SoloMessage) []soloturn.Instruction {
	instructions := make([]soloturn.Instruction, 0, len(rows))
	for _, row := range rows {
		instructions = append(instructions, soloturn.Instruction{ID: row.ID, Content: row.Content, Annotations: row.Annotations})
	}
	return instructions
}

func (s *Records) ReadReferenceInstructions(targetID, anchorID string) ([]soloturn.Instruction, bool) {
	var anchor models.SoloMessage
	if s.connection().Select("id", "created_at").Where("session_id = ? AND id = ?", targetID, anchorID).First(&anchor).Error != nil {
		return nil, false
	}
	var rows []models.SoloMessage
	if err := s.connection().Select("id", "content", "annotations").
		Where("session_id = ? AND role = ? AND (created_at < ? OR (created_at = ? AND id <= ?))",
			targetID, models.SoloMessageRoleUser, anchor.CreatedAt, anchor.CreatedAt, anchor.ID).
		Order("created_at asc, id asc").Find(&rows).Error; err != nil {
		return nil, false
	}
	return ProjectInstructions(rows), true
}

func (s *Records) ReadReferenceCandidatePage(userID, skipID, term string, page int) ([]api.Session, error) {
	db := s.connection().Model(&models.SoloSession{}).Select("id", "title", "status", "last_active_at").
		Where("user_id = ? AND id <> ?", userID, skipID)
	if term = strings.TrimSpace(term); term != "" {
		match := "title LIKE ? ESCAPE ?"
		if db.Name() == postgresDialectName {
			match = `title COLLATE "C" ILIKE ? ESCAPE ?`
		}
		db = db.Where(match, "%"+textutil.EscapeLikePattern(term)+"%", `\`)
	}
	var rows []models.SoloSession
	err := db.Order("COALESCE(last_active_at, updated_at) desc, id desc").
		Offset((page - 1) * api.ReferencePageSize).Limit(api.ReferencePageSize + 1).Find(&rows).Error
	return sessionsFromRows(rows), err
}
