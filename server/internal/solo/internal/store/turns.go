package store

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RecordPreparationFailure leaves a reply even when the CLI never starts. The
// transcript renders failures on assistant rows, including after a reload.
func (s *Records) RecordPreparationFailure(ctx context.Context, sessionID, turnID, contextID string, started time.Time, err error, render func(lang.Tag, error) string) {
	status := models.SoloMessageStatusFailed
	if ctx.Err() != nil {
		status = models.SoloMessageStatusStopped
	}
	errText := render(s.SessionLanguage(sessionID), err)
	s.connection().Model(&models.SoloMessage{}).Where("id = ?", turnID).
		Updates(map[string]any{"status": status, "error": errText})
	reply := models.SoloMessage{
		ID: "reply:" + turnID, TurnID: turnID, SessionID: sessionID, ContextID: contextID, Role: models.SoloMessageRoleAssistant,
		Status: status, Error: errText, DurationMs: time.Since(started).Milliseconds(),
	}
	if perr := s.connection().Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"status", "error", "duration_ms", "turn_id"})}).Create(&reply).Error; perr != nil {
		log.Warn().Err(perr).Str("session", sessionID).Msg("solo preparation failure persist failed")
	}
}

// SaveUserMessage persists the user row, pinning its references first.
func (s *Records) SaveUserMessage(sessionID string, input UserTurn, started time.Time,
	pin func(*models.SoloSession, []models.MessageReference) []models.MessageReference,
) (SavedUser, error) {
	row, err := s.Load(sessionID)
	if err != nil {
		return SavedUser{}, err
	}
	userMsg := models.SoloMessage{ID: input.ID, SessionID: sessionID, ContextID: row.ContextID, Role: models.SoloMessageRoleUser, Content: input.Text, Images: input.Images, Annotations: input.Annotations, PreviewShared: input.PreviewShared}
	if len(input.References) > 0 {
		userMsg.References = pin(row, input.References)
	}
	err = s.connection().Create(&userMsg).Error
	user := SavedUser{ID: userMsg.ID, ContextID: userMsg.ContextID, References: userMsg.References}
	if err != nil {
		return user, err
	}
	s.connection().Model(&models.SoloSession{}).Where("id = ?", sessionID).Update("last_active_at", &started)
	return user, nil
}

func (s *Records) RecordSoloPromptFailure(turnID, message string) {
	s.connection().Model(&models.SoloMessage{}).Where("id = ?", turnID).Updates(map[string]any{"status": models.SoloMessageStatusFailed, "error": message})
}

// SaveTurnResult persists the reply with its delivered files, settles the
// user row and session flags, and ledgers the usage.
func (s *Records) SaveTurnResult(sessionID, turnID string, started time.Time, out TurnResult,
	readFiles func(context.Context, string, string) ([]models.ArtifactAttachment, error),
) error {
	reply := models.SoloMessage{
		ID: "reply:" + turnID, TurnID: turnID, SessionID: sessionID, ContextID: out.ContextID, Role: models.SoloMessageRoleAssistant, Content: out.Text, Events: out.Events,
		Status: out.Status, Error: out.ErrorText, Usage: out.Usage, UsageByModel: out.ByModel,
		Questions: out.Questions, Forms: out.Forms,
		Execution:  out.Execution,
		DurationMs: time.Since(started).Milliseconds(),
	}
	db := s.connection()
	deliveries, deliveryErr := readFiles(db.Statement.Context, sessionID, turnID)
	if deliveryErr != nil {
		log.Warn().Err(deliveryErr).Msg("read delivered files")
	}
	reply.Files = append(reply.Files, deliveries...)
	var persistErr error
	if out.PersistEmpty || out.Text != "" || len(out.Events) > 0 || out.Failed || len(reply.Files) > 0 || len(out.Questions) > 0 || len(out.Forms) > 0 {
		// Delivery owns the placeholder's files. A tool may finish between the
		// delivery query above and this upsert; never overwrite its attachments.
		columns := []string{"content", "events", "questions", "forms", "status", "error", "usage", "usage_by_model", "execution", "duration_ms", "turn_id"}
		if out.PersistEmpty {
			// A workflow uses the final reply timestamp to recover its budget.
			// A delivery placeholder may have been created much earlier.
			columns = append(columns, "created_at")
		}
		persistErr = db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns(columns)}).Create(&reply).Error
		if persistErr != nil {
			log.Warn().Err(persistErr).Str("session", sessionID).Msg("solo reply persist failed")
		}
	}
	if out.Status != models.SoloMessageStatusOK {
		db.Model(&models.SoloMessage{}).Where("id = ?", turnID).Update("status", out.Status)
	}
	if out.UsedPreamble && out.Status == models.SoloMessageStatusOK && persistErr == nil {
		persistErr = db.Transaction(func(tx *gorm.DB) error {
			var session models.SoloSession
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("context_reset_pending").Take(&session, "id = ?", sessionID).Error; err != nil {
				return err
			}
			if session.ContextResetPending == models.ContextCommandCompact {
				if err := finishExcerpt(tx, sessionID, "", compactApplied); err != nil {
					return err
				}
			}
			return tx.Model(&models.SoloSession{}).Where("id = ?", sessionID).Updates(map[string]any{
				"needs_preamble": false, "model_context_pending": false, "resume_context_pending": false,
				"session_context_pending": false, "context_reset_pending": "",
			}).Error
		})
	}
	// A switch that failed on an earlier turn leaves model_notice set. Once a
	// later turn succeeds on the model that is already applied, the banner is
	// stale. A failure from this turn's own alignment never reaches here.
	if out.Status == models.SoloMessageStatusOK && out.NoticeBefore != "" {
		db.Model(&models.SoloSession{}).Where("id = ? AND model_notice = ?", sessionID, out.NoticeBefore).Update("model_notice", "")
	}
	now := time.Now()
	db.Model(&models.SoloSession{}).Where("id = ?", sessionID).Update("last_active_at", &now)
	return persistErr
}
