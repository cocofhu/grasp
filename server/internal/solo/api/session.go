package api

import (
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/repository"
	"github.com/cocofhu/grasp/internal/sessionstate"
)

// Session carries the state used to run one conversation. The store maps it to
// a persisted row. HTTP callers receive only the fields selected by SessionRecord.
type Session struct {
	WorkspaceDeleted       bool                     `json:"workspaceDeleted,omitempty"`
	ProjectID              string                   `json:"projectId"`
	SpaceID                string                   `json:"spaceId"`
	SourceSessionID        string                   `json:"sourceSessionId,omitempty"`
	ChatID                 string                   `json:"-"`
	ToolToken              string                   `json:"-"`
	ChatVersion            uint64                   `json:"-"`
	CloseRequested         bool                     `json:"-"`
	WorkDir                string                   `json:"-"`
	PreviewArtifact        string                   `json:"-"`
	CreateDigest           string                   `json:"-"`
	ID                     string                   `json:"id"`
	UserID                 string                   `json:"userId"`
	Title                  string                   `json:"title"`
	AgentName              string                   `json:"agentName"`
	AgentLanguage          string                   `json:"agentLanguage"`
	InitialModelID         string                   `json:"initialModelId,omitempty"`
	InitialConfigurationID string                   `json:"initialConfigurationId,omitempty"`
	CurrentModelID         string                   `json:"currentModelId,omitempty"`
	CurrentConfigurationID string                   `json:"currentConfigurationId,omitempty"`
	CurrentReasoningEffort string                   `json:"reasoningEffort"`
	CurrentServiceTier     string                   `json:"serviceTier"`
	AppliedModelID         string                   `json:"-"`
	AppliedConfigurationID string                   `json:"-"`
	AppliedReasoningEffort string                   `json:"-"`
	AppliedServiceTier     string                   `json:"-"`
	ModelNotice            apperr.Code              `json:"modelNotice,omitempty"`
	ContextID              string                   `json:"-"`
	ContextResetPending    string                   `json:"-"`
	ContextResetTurnID     string                   `json:"-"`
	Repos                  []repository.SessionRepo `json:"repos,omitempty"`
	SandboxID              uint                     `json:"sandboxId,omitempty"`
	Status                 sessionstate.Status      `json:"status"`
	Error                  string                   `json:"error,omitempty"`
	KeepAlive              bool                     `json:"keepAlive"`
	EnvSources             map[string]string        `json:"-"`
	Restarts               int                      `json:"restarts"`
	LastActiveAt           *time.Time               `json:"lastActiveAt,omitempty"`
	ClosedAt               *time.Time               `json:"closedAt,omitempty"`
	CreatedAt              time.Time                `json:"createdAt"`
	UpdatedAt              time.Time                `json:"updatedAt"`
}

// Language is the session's pinned Agent language.
func (s Session) Language() lang.Tag { return lang.OrDefault(lang.Tag(s.AgentLanguage)) }
