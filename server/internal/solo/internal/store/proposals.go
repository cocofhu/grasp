package store

import (
	"context"
	"time"

	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/models"
)

// ProposalRecord carries the visible request and its durable preparation checkpoint.
type ProposalRecord models.SessionProposal

func (s *Records) InsertProposal(ctx context.Context, row *ProposalRecord) (bool, error) {
	result := s.db.For(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create((*models.SessionProposal)(row))
	return result.RowsAffected == 1, result.Error
}

func (s *Records) Proposal(ctx context.Context, session, id string) (ProposalRecord, error) {
	var row ProposalRecord
	err := s.db.For(ctx).First((*models.SessionProposal)(&row), "id = ? AND session_id = ?", id, session).Error
	return row, err
}

func (s *Records) SessionProposals(ctx context.Context, session string) ([]ProposalRecord, error) {
	var rows []ProposalRecord
	err := s.db.For(ctx).Model(&models.SessionProposal{}).Where("session_id = ?", session).Order("created_at desc, id desc").Find(&rows).Error
	return rows, err
}

// AdvanceProposal is a compare-and-swap for cancellation, confirmation,
// and durable progress checkpoints. No database lock is held across Git I/O.
func (s *Records) AdvanceProposal(ctx context.Context, row *ProposalRecord) (bool, error) {
	result := s.db.For(ctx).Model(&models.SessionProposal{}).Where("id = ? AND session_id = ? AND version = ?", row.ID, row.SessionID, row.Version).
		Updates(map[string]any{"state": row.State, "claim": row.Claim, "space_id": row.SpaceID, "target_session_id": row.TargetSessionID, "version": row.Version + 1})
	if result.RowsAffected == 1 {
		row.Version++
	}
	return result.RowsAffected == 1, result.Error
}

func (s *Records) PendingProposal(source *models.SoloSession, id string, kind models.ProposalKind, fromAgent bool, payload, digest string, expires time.Time) ProposalRecord {
	return ProposalRecord{ID: id, SessionID: source.ID, ChatID: source.ChatID, Kind: kind, State: models.ProposalPending, FromAgent: fromAgent, Payload: payload, Digest: digest, ExpiresAt: expires}
}
