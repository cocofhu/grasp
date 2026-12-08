package httpapi

import (
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"
)

// SessionResponse is the public Solo view returned by lifecycle and model operations.
type SessionResponse struct {
	ID                     string               `json:"id"`
	UserID                 string               `json:"userId"`
	Title                  string               `json:"title"`
	AgentName              string               `json:"agentName"`
	AgentLanguage          string               `json:"agentLanguage"`
	InitialModelID         string               `json:"initialModelId,omitempty"`
	InitialConfigurationID string               `json:"initialConfigurationId,omitempty"`
	CurrentModelID         string               `json:"currentModelId,omitempty"`
	CurrentModelSet        bool                 `json:"currentModelSet,omitempty"`
	CurrentConfigurationID string               `json:"currentConfigurationId,omitempty"`
	ReasoningEffort        string               `json:"reasoningEffort"`
	ServiceTier            string               `json:"serviceTier"`
	ModelNotice            apperr.Code          `json:"modelNotice,omitempty"`
	Repos                  []models.SessionRepo `json:"repos,omitempty"`
	SandboxID              uint                 `json:"sandboxId,omitempty"`
	Status                 models.SoloStatus    `json:"status"`
	Error                  string               `json:"error,omitempty"`
	KeepAlive              bool                 `json:"keepAlive"`
	Restarts               int                  `json:"restarts"`
	LastActiveAt           *time.Time           `json:"lastActiveAt,omitempty"`
	ClosedAt               *time.Time           `json:"closedAt,omitempty"`
	CreatedAt              time.Time            `json:"createdAt"`
	UpdatedAt              time.Time            `json:"updatedAt"`

	Busy                   bool                      `json:"busy"`
	Waiting                int                       `json:"waiting"`
	Sandbox                *services.SoloSandboxInfo `json:"sandbox,omitempty"`
	ArtifactRunID          string                    `json:"artifactRunId,omitempty"`
	Capabilities           *models.AgentCapabilities `json:"capabilities,omitempty"`
	ReasoningEfforts       []string                  `json:"reasoningEfforts"`
	DefaultReasoningEffort string                    `json:"defaultReasoningEffort,omitempty"`
	ServiceTiers           []string                  `json:"serviceTiers"`
	Steerable              bool                      `json:"steerable,omitempty"`
	IdleReclaimExempt      bool                      `json:"idleReclaimExempt,omitempty"`
	Backend                clicatalog.Backend        `json:"backend,omitempty"`
	Model                  string                    `json:"model,omitempty"`
	Skills                 []string                  `json:"skills,omitempty"`
	BackupSize             int64                     `json:"backupSize,omitempty"`
	BackupAt               *time.Time                `json:"backupAt,omitempty"`
}

// Session projects the existing Solo view without exposing the stored session row.
func Session(view *services.SoloSessionView) *SessionResponse {
	if view == nil {
		return nil
	}
	return &SessionResponse{
		ID:                     view.ID,
		UserID:                 view.UserID,
		Title:                  view.Title,
		AgentName:              view.AgentName,
		AgentLanguage:          view.AgentLanguage,
		InitialModelID:         view.InitialModelID,
		InitialConfigurationID: view.InitialConfigurationID,
		CurrentModelID:         view.CurrentModelID,
		CurrentModelSet:        view.CurrentModelSet,
		CurrentConfigurationID: view.CurrentConfigurationID,
		ReasoningEffort:        view.CurrentReasoningEffort,
		ServiceTier:            view.CurrentServiceTier,
		ModelNotice:            view.ModelNotice,
		Repos:                  view.Repos,
		SandboxID:              view.SandboxID,
		Status:                 view.Status,
		Error:                  view.Error,
		KeepAlive:              view.KeepAlive,
		Restarts:               view.Restarts,
		LastActiveAt:           view.LastActiveAt,
		ClosedAt:               view.ClosedAt,
		CreatedAt:              view.CreatedAt,
		UpdatedAt:              view.UpdatedAt,
		Busy:                   view.Busy,
		Waiting:                view.Waiting,
		Sandbox:                view.Sandbox,
		ArtifactRunID:          view.ArtifactRunID,
		Capabilities:           view.Capabilities,
		ReasoningEfforts:       view.ReasoningEfforts,
		DefaultReasoningEffort: view.DefaultReasoningEffort,
		ServiceTiers:           view.ServiceTiers,
		Steerable:              view.Steerable,
		IdleReclaimExempt:      view.IdleReclaimExempt,
		Backend:                view.Backend,
		Model:                  view.Model,
		Skills:                 view.Skills,
		BackupSize:             view.BackupSize,
		BackupAt:               view.BackupAt,
	}
}
