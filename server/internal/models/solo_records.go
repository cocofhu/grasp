package models

import (
	"encoding/json"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/repository"
)

// SoloArtifactRunPrefix reserves the run namespace used by resident Solo sandboxes.
const SoloArtifactRunPrefix = "solo-"

type (
	RepoChoice  = repository.RepoChoice
	SessionRepo = repository.SessionRepo
)

// SoloCreationKey binds an owner-scoped request digest to a random session ID.
// A nil session ID is a tombstone and must never identify another conversation.
type SoloCreationKey struct {
	Digest    string  `gorm:"primaryKey;size:64"`
	SessionID *string `gorm:"size:64;uniqueIndex"`
}

// SoloSession is a direct CLI chat with one Agent. Its sandbox follows the
// shared idle-recovery policy; saved environments wake before the next turn.
type SoloSession struct {
	WorkspaceDeleted bool   `gorm:"not null;default:false" json:"workspaceDeleted,omitempty"`
	ProjectID        string `gorm:"size:64;index" json:"projectId"`
	SpaceID          string `gorm:"size:64;index" json:"spaceId"`
	SourceSessionID  string `json:"sourceSessionId,omitempty"`
	// A sandbox is shared, but every conversation owns its bridge and grants.
	ChatID    string `gorm:"size:64" json:"-"`
	ToolToken string `json:"-"`
	// ChatVersion fences lifecycle changes even when a resume reuses ChatID.
	ChatVersion uint64 `gorm:"not null;default:0" json:"-"`
	// During stopping, release this exact binding before publishing closed or stopped.
	CloseRequested  bool   `gorm:"not null;default:false" json:"-"`
	WorkDir         string `json:"-"`
	PreviewArtifact string `json:"-"`
	CreateDigest    string `json:"-"`
	ID              string `gorm:"primaryKey" json:"id"`
	UserID          string `gorm:"index" json:"userId"`
	Title           string `json:"title"`
	AgentName       string `gorm:"index" json:"agentName"`
	// AgentLanguage pins the Agent language when the session is created.
	AgentLanguage string `json:"agentLanguage"`
	// InitialModelID is the model chosen for this session's first chat.
	// Empty follows the Agent configuration's primary model and does not change it.
	// Switching models later does not rewrite this value.
	InitialModelID         string `json:"initialModelId,omitempty"`
	InitialConfigurationID string `json:"initialConfigurationId,omitempty"`
	// CurrentModelID is the model later turns use. Empty means the primary model.
	// It is independent of InitialModelID. CurrentModelSet distinguishes that
	// explicit primary from an old row that never stored a current model.
	CurrentModelID         string `json:"currentModelId,omitempty"`
	CurrentModelSet        bool   `json:"currentModelSet,omitempty"`
	CurrentConfigurationID string `json:"currentConfigurationId,omitempty"`
	// CurrentReasoningEffort is a session choice, independent of the Agent's
	// saved configuration. Empty selects the tool's default reasoning behavior.
	CurrentReasoningEffort string `json:"reasoningEffort"`
	// CurrentServiceTier is the session speed tier; empty is the standard tier.
	CurrentServiceTier string `json:"serviceTier"`
	// AppliedModelID is the model last given to the sandbox chat. It is not
	// part of the API. AppliedModelSet false means the sandbox still has the
	// opening model (or has not been aligned yet).
	AppliedModelID         string `json:"-"`
	AppliedConfigurationID string `json:"-"`
	AppliedModelSet        bool   `json:"-"`
	AppliedReasoningEffort string `json:"-"`
	AppliedServiceTier     string `json:"-"`
	// ModelNotice is a stable error code shown after a switch is rolled back.
	ModelNotice apperr.Code `json:"modelNotice,omitempty"`
	// ContextID changes on /new. Empty denotes the original conversation.
	ContextID string `json:"-"`
	// ContextResetPending asks the next turn to open a fresh native session.
	ContextResetPending string `json:"-"`
	// ContextResetTurnID identifies the only turn allowed to consume this reset.
	ContextResetTurnID string `json:"-"`
	// Repos is the ordered repository snapshot. Empty means an empty workspace
	// when the list is empty.
	Repos     []SessionRepo `gorm:"serializer:json" json:"repos,omitempty"`
	SandboxID uint          `gorm:"index" json:"sandboxId,omitempty"`
	Status    SoloStatus    `gorm:"index" json:"status"`
	Error     string        `json:"error,omitempty"`

	// KeepAlive exempts this session's environment from automatic idle
	// reclaim, across restarts, recovery and rebuilds.
	KeepAlive bool `gorm:"not null;default:false" json:"keepAlive"`

	// EnvSources maps each injected env key to where it came from
	// (platform | agent | repository | credential | system). Values are never stored.
	EnvSources map[string]string `gorm:"serializer:json" json:"-"`
	// Restarts counts sandbox re-creations.
	Restarts     int        `json:"restarts"`
	LastActiveAt *time.Time `json:"lastActiveAt,omitempty"`
	ClosedAt     *time.Time `json:"closedAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

// Language is the session's pinned Agent language, defaulting older sessions
// to Chinese.
func (s SoloSession) Language() lang.Tag { return lang.OrDefault(lang.Tag(s.AgentLanguage)) }

// ReferenceErrorDeleted marks a reference whose target was deleted before
// the turn ran.
const ReferenceErrorDeleted = "deleted"

// MessageReference is one context the user explicitly attached to a turn.
// Solo entries pin a snapshot of another session owned by the same user;
// artifact entries pin a revision. GitHub entries are links the Agent reads with gh.
type MessageReference struct {
	ID     string        `json:"id"`
	Kind   ReferenceKind `json:"kind"`
	Target string        `json:"target"`
	// Title is resolved by the server and kept after the target is deleted.
	Title string `json:"title"`
	URL   string `json:"url,omitempty"`
	// Anchor is the last message of a referenced session or the revision of a referenced artifact.
	Anchor   string `json:"anchor,omitempty"`
	Messages int    `json:"messages,omitempty"`
	// State is the GitHub state at send time, for display only.
	State     ReferenceState  `json:"state,omitempty"`
	Access    ReferenceAccess `json:"access,omitempty"`
	Error     string          `json:"error,omitempty"`
	CreatedAt time.Time       `json:"createdAt"`
	// UserID is the sender on workflow run turns. Server only: it is carried
	// in memory and persisted through RunReference, never in client JSON.
	UserID string `json:"-"`
}

// SoloMessage is one persisted turn of a Solo session. Agent turns keep the raw
// ACP frames so the UI can replay thoughts and tool calls.
type SoloMessage struct {
	TurnID    string               `gorm:"index" json:"turnId,omitempty"`
	Files     []ArtifactAttachment `gorm:"serializer:json" json:"files,omitempty"`
	ID        string               `gorm:"primaryKey" json:"id"`
	SessionID string               `gorm:"index" json:"sessionId"`
	ContextID string               `json:"-"`
	// Role: user | assistant | system (system marks restarts).
	Role          SoloMessageRole   `json:"role"`
	Content       string            `gorm:"serializer:filetext" json:"content"`
	Images        []PromptImage     `gorm:"serializer:filejson" json:"images,omitempty"`
	Annotations   []ReactAnnotation `gorm:"serializer:filejson" json:"annotations,omitempty"`
	PreviewShared bool              `json:"-"`
	Events        []json.RawMessage `gorm:"serializer:filejson" json:"events,omitempty"`
	// EventsTruncated marks a reply saved when timelines were cut at 6000
	// frames; Content still holds its whole text.
	EventsTruncated bool `gorm:"-" json:"eventsTruncated,omitempty"`
	// References are the contexts the user explicitly picked for this turn.
	// They are the only authority read_reference accepts.
	References []MessageReference `gorm:"column:message_references;serializer:json" json:"references,omitempty"`
	// Questions and Forms are what the assistant raised this turn through
	// ask_question / ask_form; the user answers them with the next message.
	Questions []ReactQuestion `gorm:"serializer:json" json:"questions,omitempty"`
	Forms     []ReactForm     `gorm:"serializer:json" json:"forms,omitempty"`
	// Status: ok | failed | stopped for turns, or context_new | context_compact for system commands.
	Status       SoloMessageStatus `json:"status,omitempty"`
	Error        string            `json:"error,omitempty"`
	Usage        *TokenUsage       `gorm:"serializer:json" json:"usage,omitempty"`
	UsageByModel TokenUsageByModel `gorm:"serializer:json" json:"usageByModel,omitempty"`
	// Execution freezes the route applied when this assistant turn started.
	// Legacy messages remain nil; readers must not infer it from current settings.
	Execution  *ChatExecution `gorm:"serializer:json" json:"execution,omitempty"`
	DurationMs int64          `json:"durationMs,omitempty"`
	CreatedAt  time.Time      `json:"createdAt"`
}
