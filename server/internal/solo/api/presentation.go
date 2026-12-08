package api

import (
	"encoding/json"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/models"
)

// SessionRecord is the saved portion of a Solo session returned to clients.
type SessionRecord struct {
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
}

// SessionView augments the saved record with the session's current runtime view.
type SessionView struct {
	SessionRecord

	Busy                   bool                      `json:"busy"`
	Waiting                int                       `json:"waiting"`
	Sandbox                *SandboxView              `json:"sandbox,omitempty"`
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

// SandboxView is the current environment summary attached to a session view.
type SandboxView struct {
	ID              uint                 `json:"id"`
	Name            string               `json:"name"`
	Status          models.SandboxStatus `json:"status"`
	ContainerStatus string               `json:"containerStatus,omitempty"`
	Connected       bool                 `json:"connected"`
	HasCodeServer   bool                 `json:"hasCodeServer"`
	// Paused is set on live views of a running session whose provider
	// sandbox is exited/stopped without a user stop.
	Paused    bool   `json:"paused,omitempty"`
	Error     string `json:"error,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
	// RecoveryKind is "snapshot" (E2B, idle-reclaimed) or "files" (Docker/K8s).
	RecoveryKind models.SandboxRecoveryKind `json:"recoveryKind,omitempty"`
	// ModelActiveAt starts the idle interval; IDE and terminal traffic do not move it.
	ModelActiveAt *time.Time `json:"modelActiveAt,omitempty"`
	// DestroyAt is when idle reclaim saves and pauses the sandbox (live views only).
	DestroyAt *time.Time `json:"destroyAt,omitempty"`
	// ExternalSessions counts open local IDE connections through the SSH gateway.
	ExternalSessions int `json:"externalSessions,omitempty"`
}

// Message is one row of the saved transcript exposed to a client.
type Message struct {
	TurnID          string                      `json:"turnId,omitempty"`
	Files           []models.ArtifactAttachment `json:"files,omitempty"`
	ID              string                      `json:"id"`
	SessionID       string                      `json:"sessionId"`
	Role            models.SoloMessageRole      `json:"role"`
	Content         string                      `json:"content"`
	Images          []models.PromptImage        `json:"images,omitempty"`
	Annotations     []models.ReactAnnotation    `json:"annotations,omitempty"`
	Events          []json.RawMessage           `json:"events,omitempty"`
	EventsTruncated bool                        `json:"eventsTruncated,omitempty"`
	References      []models.MessageReference   `json:"references,omitempty"`
	Questions       []models.ReactQuestion      `json:"questions,omitempty"`
	Forms           []models.ReactForm          `json:"forms,omitempty"`
	Status          models.SoloMessageStatus    `json:"status,omitempty"`
	Error           string                      `json:"error,omitempty"`
	Usage           *models.TokenUsage          `json:"usage,omitempty"`
	UsageByModel    models.TokenUsageByModel    `json:"usageByModel,omitempty"`
	Execution       *models.ChatExecution       `json:"execution,omitempty"`
	DurationMs      int64                       `json:"durationMs,omitempty"`
	CreatedAt       time.Time                   `json:"createdAt"`
}

// MessagePage is the saved transcript before a cursor, in chronological order.
type MessagePage struct {
	Messages []Message `json:"messages"`
	HasMore  bool      `json:"hasMore"`
}
