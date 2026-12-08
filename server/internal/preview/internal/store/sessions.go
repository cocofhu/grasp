package store

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/internal/database"
	previewapi "github.com/cocofhu/grasp/internal/preview/api"
	previewtypes "github.com/cocofhu/grasp/internal/preview/types"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

type Sessions struct{ db database.Handle }

func NewSessions(db *gorm.DB) *Sessions { return &Sessions{db: database.NewHandle(db)} }

func (s *Sessions) List(runID, nodeID string, openOnly bool) []previewapi.Session {
	var rows []LiveSession
	q := s.db.For(context.Background()).Where("run_id = ? AND node_id = ?", runID, nodeID)
	if openOnly {
		q = q.Where("state NOT IN ?", []previewtypes.LiveState{previewtypes.LiveStateAccepted, previewtypes.LiveStateDiscarded, previewtypes.LiveStateDone})
	}
	if err := q.Order("created_at desc").Limit(50).Find(&rows).Error; err != nil {
		log.Warn().Err(err).Str("run", runID).Str("node", nodeID).Msg("list live sessions")
		return nil
	}
	if rows == nil {
		return nil
	}
	out := make([]previewapi.Session, len(rows))
	for i, row := range rows {
		out[i] = previewapi.Session(row)
	}
	return out
}

func (s *Sessions) Lookup(runID, nodeID, sid string) (*previewapi.Session, error) {
	var row LiveSession
	err := s.db.For(context.Background()).Where("id = ? AND run_id = ? AND node_id = ?", sid, runID, nodeID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return (*previewapi.Session)(&row), nil
}

func (s *Sessions) Exists(sid string) bool {
	var row LiveSession
	return s.db.For(context.Background()).Where("id = ?", sid).First(&row).Error == nil
}

func (s *Sessions) Save(session *previewapi.Session) error {
	// The pointer conversion lets GORM set generated timestamps on the same
	// session used by the caller for duplicate detection and event publication.
	return s.db.For(context.Background()).Save((*LiveSession)(session)).Error
}

func (s *Sessions) Delete(sid string) error {
	return s.db.For(context.Background()).Delete(&LiveSession{}, "id = ?", sid).Error
}

func (s *Sessions) Count(runID, nodeID string) (int64, error) {
	var count int64
	err := s.db.For(context.Background()).Model(&LiveSession{}).Where("run_id = ? AND node_id = ?", runID, nodeID).Count(&count).Error
	return count, err
}
