package api

import (
	"time"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
)

// Session carries the state used to run one conversation. The store maps it to
// a persisted row. HTTP callers receive only the fields selected by SessionRecord.
type Session struct {
	WorkspaceDeleted       bool                       `json:"workspaceDeleted,omitempty"`
	ProjectID              string                     `json:"projectId"`
	TaskID                 string                     `json:"taskId"`
	WorkspaceKind          workspaceapi.WorkspaceKind `json:"workspaceKind"`
	SpaceID                string                     `json:"spaceId"`
	SourceSessionID        string                     `json:"sourceSessionId,omitempty"`
	ChatID                 string                     `json:"-"`
	ToolToken              string                     `json:"-"`
	ChatVersion            uint64                     `json:"-"`
	HistoryRevision        uint64                     `json:"-"`
	WorkDir                string                     `json:"-"`
	PreviewArtifact        string                     `json:"-"`
	CreateDigest           string                     `json:"-"`
	ID                     string                     `json:"id"`
	UserID                 string                     `json:"userId"`
	Title                  string                     `json:"title"`
	AvatarShape            string                     `json:"-"`
	AvatarColor            string                     `json:"-"`
	AgentName              string                     `json:"agentName"`
	InitialModelID         string                     `json:"initialModelId,omitempty"`
	InitialConfigurationID string                     `json:"initialConfigurationId,omitempty"`
	CurrentModelID         string                     `json:"currentModelId,omitempty"`
	CurrentConfigurationID string                     `json:"currentConfigurationId,omitempty"`
	CurrentReasoningEffort string                     `json:"reasoningEffort"`
	CurrentServiceTier     string                     `json:"serviceTier"`
	AppliedModelID         string                     `json:"-"`
	AppliedConfigurationID string                     `json:"-"`
	AppliedReasoningEffort string                     `json:"-"`
	AppliedServiceTier     string                     `json:"-"`
	ModelNotice            apperr.Code                `json:"modelNotice,omitempty"`
	ContextID              string                     `json:"-"`
	ContextResetPending    string                     `json:"-"`
	ContextResetTurnID     string                     `json:"-"`
	Repos                  []reporef.SessionRepo      `json:"repos,omitempty"`
	SandboxID              uint                       `json:"sandboxId,omitempty"`
	Status                 sessionstate.Status        `json:"status"`
	Error                  string                     `json:"error,omitempty"`
	EnvSources             map[string]string          `json:"-"`
	Restarts               int                        `json:"restarts"`
	LastActiveAt           *time.Time                 `json:"lastActiveAt,omitempty"`
	ClosedAt               *time.Time                 `json:"closedAt,omitempty"`
	CreatedAt              time.Time                  `json:"createdAt"`
	UpdatedAt              time.Time                  `json:"updatedAt"`
	TenantID               string                     `json:"-"`
}
