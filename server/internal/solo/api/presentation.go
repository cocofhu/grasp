package api

import (
	"encoding/json"
	"time"

	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/apperr"
	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/repository"
	ledgerapi "github.com/cocofhu/grasp/internal/tokenledger/api"
)

// SessionRecord is the saved portion of a Solo session returned to clients.
type SessionRecord struct {
	WorkspaceDeleted       bool                     `json:"workspaceDeleted,omitempty"`
	WorkDir                string                   `json:"workDir"`
	ProjectID              string                   `json:"projectId"`
	SpaceID                string                   `json:"spaceId"`
	SourceSessionID        string                   `json:"sourceSessionId,omitempty"`
	ID                     string                   `json:"id"`
	UserID                 string                   `json:"userId"`
	Title                  string                   `json:"title"`
	AgentName              string                   `json:"agentName"`
	AgentLanguage          string                   `json:"agentLanguage"`
	InitialModelID         string                   `json:"initialModelId,omitempty"`
	InitialConfigurationID string                   `json:"initialConfigurationId,omitempty"`
	CurrentModelID         string                   `json:"currentModelId,omitempty"`
	CurrentModelSet        bool                     `json:"currentModelSet,omitempty"`
	CurrentConfigurationID string                   `json:"currentConfigurationId,omitempty"`
	ReasoningEffort        string                   `json:"reasoningEffort"`
	ServiceTier            string                   `json:"serviceTier"`
	ModelNotice            apperr.Code              `json:"modelNotice,omitempty"`
	Repos                  []repository.SessionRepo `json:"repos,omitempty"`
	SandboxID              uint                     `json:"sandboxId,omitempty"`
	Status                 string                   `json:"status"`
	Error                  string                   `json:"error,omitempty"`
	KeepAlive              bool                     `json:"keepAlive"`
	Restarts               int                      `json:"restarts"`
	LastActiveAt           *time.Time               `json:"lastActiveAt,omitempty"`
	ClosedAt               *time.Time               `json:"closedAt,omitempty"`
	CreatedAt              time.Time                `json:"createdAt"`
	UpdatedAt              time.Time                `json:"updatedAt"`
}

// SessionView augments the saved record with the session's current runtime view.
type SessionView struct {
	SessionRecord
	TurnStates map[string]TurnState `json:"turnStates,omitempty"`

	Busy                   bool                                 `json:"busy"`
	Waiting                int                                  `json:"waiting"`
	Sandbox                *SandboxView                         `json:"sandbox,omitempty"`
	ArtifactRunID          string                               `json:"artifactRunId,omitempty"`
	Capabilities           *agentcapabilities.AgentCapabilities `json:"capabilities,omitempty"`
	ReasoningEfforts       []string                             `json:"reasoningEfforts"`
	DefaultReasoningEffort string                               `json:"defaultReasoningEffort,omitempty"`
	ServiceTiers           []string                             `json:"serviceTiers"`
	Steerable              bool                                 `json:"steerable,omitempty"`
	IdleReclaimExempt      *bool                                `json:"idleReclaimExempt,omitempty"`
	Backend                clicatalog.Backend                   `json:"backend,omitempty"`
	Model                  string                               `json:"model,omitempty"`
	Skills                 []string                             `json:"skills,omitempty"`
	BackupSize             int64                                `json:"backupSize,omitempty"`
	BackupAt               *time.Time                           `json:"backupAt,omitempty"`
}

// SandboxView is the current environment summary attached to a session view.
type SandboxView struct {
	ID              uint   `json:"id"`
	Name            string `json:"name"`
	Status          string `json:"status"`
	ContainerStatus string `json:"containerStatus,omitempty"`
	Connected       bool   `json:"connected"`
	HasCodeServer   bool   `json:"hasCodeServer"`
	// Paused is set on live views of a running session whose provider
	// sandbox is exited/stopped without a user stop.
	Paused    bool   `json:"paused,omitempty"`
	Error     string `json:"error,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
	// RecoveryKind is "snapshot" (E2B, idle-reclaimed) or "files" (Docker/K8s).
	RecoveryKind string `json:"recoveryKind,omitempty"`
	// ModelActiveAt starts the idle interval; IDE and terminal traffic do not move it.
	ModelActiveAt *time.Time `json:"modelActiveAt,omitempty"`
	// DestroyAt is when idle reclaim saves and pauses the sandbox (live views only).
	DestroyAt *time.Time `json:"destroyAt,omitempty"`
	// ExternalSessions counts open local IDE connections through the SSH gateway.
	ExternalSessions int `json:"externalSessions,omitempty"`
}

// Message is one row of the saved transcript exposed to a client.
type Message struct {
	TurnID          string                          `json:"turnId,omitempty"`
	Files           []artifactapi.Attachment        `json:"files,omitempty"`
	ID              string                          `json:"id"`
	SessionID       string                          `json:"sessionId"`
	Role            string                          `json:"role"`
	Content         string                          `json:"content"`
	Images          []Image                         `json:"images,omitempty"`
	Annotations     []Annotation                    `json:"annotations,omitempty"`
	Events          []json.RawMessage               `json:"events,omitempty"`
	EventsTruncated bool                            `json:"eventsTruncated,omitempty"`
	References      []Reference                     `json:"references,omitempty"`
	Questions       []Question                      `json:"questions,omitempty"`
	Forms           []Form                          `json:"forms,omitempty"`
	Status          string                          `json:"status,omitempty"`
	Error           string                          `json:"error,omitempty"`
	Usage           *ledgerapi.Usage                `json:"usage,omitempty"`
	UsageByModel    map[string]ledgerapi.ModelUsage `json:"usageByModel,omitempty"`
	Execution       *Execution                      `json:"execution,omitempty"`
	DurationMs      int64                           `json:"durationMs,omitempty"`
	CreatedAt       time.Time                       `json:"createdAt"`
}

// MessagePage is the saved transcript before a cursor, in chronological order.
type MessagePage struct {
	Messages []Message `json:"messages"`
	HasMore  bool      `json:"hasMore"`
}
