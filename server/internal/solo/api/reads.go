package api

import (
	"encoding/json"
	"time"

	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
)

// EnvEntry is one injected env key and where it came from.
type EnvEntry struct {
	Key    string            `json:"key"`
	Source envauth.EnvSource `json:"source"`
}

// PreviewMessage carries the stored values used by the shared transcript.
type PreviewMessage struct {
	ID            string
	Role          models.SoloMessageRole
	Content       string
	Status        models.SoloMessageStatus
	CreatedAt     time.Time
	Annotations   []models.ReactAnnotation
	Images        []models.PromptImage
	References    []models.MessageReference
	Events        []json.RawMessage
	Execution     *models.ChatExecution
	Usage         *models.TokenUsage
	UsageByModel  models.TokenUsageByModel
	DurationMs    int64
	PreviewShared bool
}

// ReferencePageSize is the number of sessions in one reference search page.
const ReferencePageSize = 20
