package store

import (
	"errors"
	"strings"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
	"github.com/cocofhu/grasp/internal/textutil"
	"gorm.io/gorm"
)

const postgresDialectName = "postgres"

func (s *Records) ReadReferenceTarget(userID, target string) (api.ReferenceTarget, error) {
	var other models.SoloSession
	err := s.connection().Where("id = ? AND user_id = ?", target, userID).First(&other).Error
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

func ProjectInstructions(rows []models.SoloMessage) []Instruction {
	instructions := make([]Instruction, 0, len(rows))
	for _, row := range rows {
		instructions = append(instructions, Instruction{ID: row.ID, Content: row.Content, Annotations: row.Annotations})
	}
	return instructions
}

func (s *Records) ReadReferenceInstructions(targetID, anchorID string) ([]Instruction, bool) {
	var anchor models.SoloMessage
	if s.connection().Where("id = ?", anchorID).First(&anchor).Error != nil {
		return nil, false
	}
	var rows []models.SoloMessage
	s.connection().Where("session_id = ? AND role = ? AND (created_at < ? OR (created_at = ? AND id <= ?))", targetID, "user", anchor.CreatedAt, anchor.CreatedAt, anchor.ID).
		Order("created_at asc, id asc").Find(&rows)
	return ProjectInstructions(rows), true
}

func (s *Records) ReadReferenceCandidatePage(userID, skipID, term string, page int) ([]models.SoloSession, error) {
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
	return rows, err
}
