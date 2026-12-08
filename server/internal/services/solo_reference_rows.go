package services

import (
	"errors"
	"strings"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/textutil"
	"gorm.io/gorm"
)

const (
	soloReferencePageSize = 20
	postgresDialectName   = "postgres"
)

type soloReferenceTarget struct {
	ID    string
	Title string
}

func (s *soloRows) readReferenceTarget(userID, target string) (soloReferenceTarget, error) {
	var other models.SoloSession
	err := s.db.Where("id = ? AND user_id = ?", target, userID).First(&other).Error
	return soloReferenceTarget{ID: other.ID, Title: other.Title}, err
}

func (s *soloRows) readPinnedReferenceAnchor(sessionID string) (string, int, error) {
	var last models.SoloMessage
	err := s.db.Where("session_id = ?", sessionID).Order("created_at desc, id desc").First(&last).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", 0, err
	}
	var count int64
	if last.ID != "" {
		s.db.Model(&models.SoloMessage{}).Where("session_id = ? AND (created_at < ? OR (created_at = ? AND id <= ?))", sessionID, last.CreatedAt, last.CreatedAt, last.ID).Count(&count)
	}
	return last.ID, int(count), nil
}

type soloInstruction struct {
	ID          string
	Content     string
	Annotations []models.ReactAnnotation
}

func soloInstructions(rows []models.SoloMessage) []soloInstruction {
	instructions := make([]soloInstruction, 0, len(rows))
	for _, row := range rows {
		instructions = append(instructions, soloInstruction{ID: row.ID, Content: row.Content, Annotations: row.Annotations})
	}
	return instructions
}

func (s *soloRows) readReferenceInstructions(targetID, anchorID string) ([]soloInstruction, bool) {
	var anchor models.SoloMessage
	if s.db.Where("id = ?", anchorID).First(&anchor).Error != nil {
		return nil, false
	}
	var rows []models.SoloMessage
	s.db.Where("session_id = ? AND role = ? AND (created_at < ? OR (created_at = ? AND id <= ?))", targetID, "user", anchor.CreatedAt, anchor.CreatedAt, anchor.ID).
		Order("created_at asc, id asc").Find(&rows)
	return soloInstructions(rows), true
}

func (s *soloRows) readReferenceCandidatePage(userID, skipID, term string, page int) ([]models.SoloSession, error) {
	db := s.db.Model(&models.SoloSession{}).Select("id", "title", "status", "last_active_at").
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
		Offset((page - 1) * soloReferencePageSize).Limit(soloReferencePageSize + 1).Find(&rows).Error
	return rows, err
}
