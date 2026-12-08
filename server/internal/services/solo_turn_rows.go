package services

import (
	"context"
	"encoding/json"
	"time"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm/clause"
)

type soloUserInput struct {
	ID            string
	Text          string
	Images        []models.PromptImage
	Annotations   []models.ReactAnnotation
	PreviewShared bool
	References    []models.MessageReference
}

type soloSavedUser struct {
	ID         string
	ContextID  string
	References []models.MessageReference
}

type soloTurnResult struct {
	ContextID    string
	NoticeBefore string
	Execution    *models.ChatExecution
	Text         string
	Events       []json.RawMessage
	Usage        *models.TokenUsage
	ByModel      models.TokenUsageByModel
	Questions    []models.ReactQuestion
	Forms        []models.ReactForm
	Status       models.SoloMessageStatus
	ErrorText    string
	Failed       bool
	UsedPreamble bool
}

// recordPreparationFailure leaves a reply even when the CLI never starts. The
// transcript renders failures on assistant rows, including after a reload.
func (s *soloRows) recordPreparationFailure(ctx context.Context, sessionID, turnID, contextID string, started time.Time, err error) {
	status := models.SoloMessageStatusFailed
	if ctx.Err() != nil {
		status = models.SoloMessageStatusStopped
	}
	errText := failureText(s.sessionLanguage(sessionID), err)
	s.db.Model(&models.SoloMessage{}).Where("id = ?", turnID).
		Updates(map[string]any{"status": status, "error": errText})
	reply := models.SoloMessage{
		ID: "reply:" + turnID, TurnID: turnID, SessionID: sessionID, ContextID: contextID, Role: models.SoloMessageRoleAssistant,
		Status: status, Error: errText, DurationMs: time.Since(started).Milliseconds(),
	}
	if perr := s.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"status", "error", "duration_ms", "turn_id"})}).Create(&reply).Error; perr != nil {
		log.Warn().Err(perr).Str("session", sessionID).Msg("solo preparation failure persist failed")
	}
}

// saveUserMessage persists the user row, pinning its references first.
func (s *soloRows) saveUserMessage(sessionID string, input soloUserInput, started time.Time,
	pin func(*models.SoloSession, []models.MessageReference) []models.MessageReference,
) (soloSavedUser, error) {
	row, err := s.load(sessionID)
	if err != nil {
		return soloSavedUser{}, err
	}
	userMsg := models.SoloMessage{ID: input.ID, SessionID: sessionID, ContextID: row.ContextID, Role: models.SoloMessageRoleUser, Content: input.Text, Images: input.Images, Annotations: input.Annotations, PreviewShared: input.PreviewShared}
	if len(input.References) > 0 {
		userMsg.References = pin(row, input.References)
	}
	err = s.db.Create(&userMsg).Error
	user := soloSavedUser{ID: userMsg.ID, ContextID: userMsg.ContextID, References: userMsg.References}
	if err != nil {
		return user, err
	}
	s.db.Model(&models.SoloSession{}).Where("id = ?", sessionID).Update("last_active_at", &started)
	return user, nil
}

func (s *soloRows) recordSoloPromptFailure(turnID string, language lang.Tag, err error) {
	s.db.Model(&models.SoloMessage{}).Where("id = ?", turnID).Updates(map[string]any{"status": models.SoloMessageStatusFailed, "error": failureText(language, err)})
}

// saveTurnResult persists the reply with its delivered files, settles the
// user row and session flags, and ledgers the usage.
func (s *soloRows) saveTurnResult(sessionID, turnID string, started time.Time, out soloTurnResult) {
	reply := models.SoloMessage{
		ID: "reply:" + turnID, TurnID: turnID, SessionID: sessionID, ContextID: out.ContextID, Role: models.SoloMessageRoleAssistant, Content: out.Text, Events: out.Events,
		Status: out.Status, Error: out.ErrorText, Usage: out.Usage, UsageByModel: out.ByModel,
		Questions: out.Questions, Forms: out.Forms,
		Execution:  out.Execution,
		DurationMs: time.Since(started).Milliseconds(),
	}
	deliveries, deliveryErr := artifact.SoloReads(s.db).SoloDeliveries(s.db.Statement.Context, sessionID, turnID)
	if deliveryErr != nil {
		log.Warn().Err(deliveryErr).Msg("read delivered files")
	}
	for _, file := range deliveries {
		reply.Files = append(reply.Files, artifact.LegacyAttachment(file))
	}
	if out.Text != "" || len(out.Events) > 0 || out.Failed || len(reply.Files) > 0 || len(out.Questions) > 0 || len(out.Forms) > 0 {
		// Delivery owns the placeholder's files. A tool may finish between the
		// delivery query above and this upsert; never overwrite its attachments.
		if perr := s.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"content", "events", "questions", "forms", "status", "error", "usage", "usage_by_model", "execution", "duration_ms", "turn_id"})}).Create(&reply).Error; perr != nil {
			log.Warn().Err(perr).Str("session", sessionID).Msg("solo reply persist failed")
		}
	}
	if out.Status != models.SoloMessageStatusOK {
		s.db.Model(&models.SoloMessage{}).Where("id = ?", turnID).Update("status", out.Status)
	}
	if out.UsedPreamble && out.Status == models.SoloMessageStatusOK {
		s.db.Model(&models.SoloSession{}).Where("id = ?", sessionID).Updates(map[string]any{
			"needs_preamble": false, "model_context_pending": false, "resume_context_pending": false,
			"session_context_pending": false, "context_reset_pending": "",
		})
	}
	// A switch that failed on an earlier turn leaves model_notice set. Once a
	// later turn succeeds on the model that is already applied, the banner is
	// stale. A failure from this turn's own alignment never reaches here.
	if out.Status == models.SoloMessageStatusOK && out.NoticeBefore != "" {
		s.db.Model(&models.SoloSession{}).Where("id = ? AND model_notice = ?", sessionID, out.NoticeBefore).Update("model_notice", "")
	}
	now := time.Now()
	s.db.Model(&models.SoloSession{}).Where("id = ?", sessionID).Update("last_active_at", &now)
}
