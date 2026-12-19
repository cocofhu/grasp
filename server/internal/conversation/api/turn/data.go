// Package turn describes the inputs and results of a single conversation turn.
package turn

import (
	"encoding/json"

	"github.com/cocofhu/grasp/internal/models"
)

type UserTurn struct {
	Claim         string
	ID            string
	Text          string
	Images        []models.PromptImage
	Annotations   []models.ReactAnnotation
	PreviewShared bool
	References    []models.MessageReference
}

type SavedUser struct {
	ID         string
	ContextID  string
	References []models.MessageReference
}

type TurnResult struct {
	Claim        string
	ContextID    string
	NoticeBefore string
	Execution    *models.ChatExecution
	Text         string
	Events       []json.RawMessage
	Usage        *models.TokenUsage
	ByModel      models.TokenUsageByModel
	Questions    []models.ReactQuestion
	Forms        []models.ReactForm
	Status       models.ConversationMessageStatus
	ErrorText    string
	Failed       bool
	ResetContext bool
}

type Instruction struct {
	ID          string
	Content     string
	Annotations []models.ReactAnnotation
}
