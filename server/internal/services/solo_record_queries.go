package services

import (
	"context"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
	"github.com/cocofhu/grasp/internal/solo/workspaceowner"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
	"gorm.io/gorm"
)

// soloRows connects the Solo records to the remaining application flows.
type soloRows struct {
	db *gorm.DB
	*solo.Records
}

func newSoloRows(db *gorm.DB) soloRows {
	return soloRows{db: db, Records: solo.NewRecords(db)}
}

func soloSessionLanguage(db *gorm.DB, id string) lang.Tag {
	return solo.NewRecords(db).SessionLanguage(id)
}

func (s *soloRows) deleteSessionRows(ctx context.Context, id string) error {
	return s.DeleteSessionRows(ctx, id, func(ctx context.Context, tx *gorm.DB, id string) error {
		return workspacechanges.Deletion(tx, workspaceowner.Lock).DeleteOwner(ctx, changesapi.SoloOwner, id)
	})
}

func (s *soloRows) deliveredTurnFiles(ctx context.Context, sessionID, turnID string) ([]models.ArtifactAttachment, error) {
	deliveries, err := artifact.SoloReads(s.db).SoloDeliveries(ctx, sessionID, turnID)
	var out []models.ArtifactAttachment
	for _, file := range deliveries {
		out = append(out, artifact.LegacyAttachment(file))
	}
	return out, err
}

// SoloMessagePage is one page of saved messages, oldest first.
type SoloMessagePage struct {
	Messages []models.SoloMessage `json:"messages"`
	HasMore  bool                 `json:"hasMore"`
}

func (s *soloRows) MessagePage(id, user, before string, limit int) (SoloMessagePage, error) {
	rows, more, err := s.ReadMessagePage(id, user, before, limit)
	return SoloMessagePage{Messages: rows, HasMore: more}, err
}

type SoloPreviewMessage = soloapi.PreviewMessage

type soloInstruction = soloapi.Instruction

func soloInstructions(rows []models.SoloMessage) []soloInstruction {
	return solo.ProjectInstructions(rows)
}
