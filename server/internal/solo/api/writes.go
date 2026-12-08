package api

import (
	"encoding/json"

	"github.com/cocofhu/grasp/internal/models"
)

type ContextChange struct {
	TurnID     string
	Text       string
	Pending    string
	NewContext bool
}

type UserTurn struct {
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

type ReferenceTarget struct {
	ID    string
	Title string
}

type Instruction struct {
	ID          string
	Content     string
	Annotations []models.ReactAnnotation
}
