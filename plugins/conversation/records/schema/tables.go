// Package schema defines the conversation tables for a fresh installation.
package schema

import (
	"encoding/json"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

// ConversationCreationKey binds an owner-scoped request digest to a random session ID.
// PendingDigest binds the request while its workspace is being prepared.
// When both pointers are nil the original session was permanently deleted.
type ConversationCreationKey struct {
	PendingDigest *string `gorm:"size:64"`
	Digest        string  `gorm:"primaryKey;size:64"`
	SessionID     *string `gorm:"size:64;uniqueIndex"`
	TenantID      string  `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
}

// ConversationAutoTitle exists only while a new, unnamed session accepts a
// native title. HasText prevents later prompts from replacing the first one.
// Sessions created before this feature and explicitly named sessions have no row.
type ConversationAutoTitle struct {
	SessionID string `gorm:"primaryKey;size:64"`
	TenantID  string `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
	HasText   bool   `gorm:"not null;default:false"`
}

// Conversation is a direct CLI chat with one Agent. Its sandbox follows the
// shared idle-recovery policy; saved environments wake before the next turn.
type Conversation struct {
	WorkspaceDeleted bool                       `gorm:"not null;default:false" json:"workspaceDeleted,omitempty"`
	ProjectID        string                     `gorm:"size:64;not null;index" json:"projectId"`
	TaskID           string                     `gorm:"size:36;index" json:"taskId"`
	WorkspaceKind    workspaceapi.WorkspaceKind `gorm:"size:16" json:"workspaceKind"`
	SpaceID          string                     `gorm:"size:64;not null;index" json:"spaceId"`
	SourceSessionID  string                     `json:"sourceSessionId,omitempty"`
	// A sandbox is shared, but every conversation owns its bridge.
	ChatID string `gorm:"size:64" json:"-"`
	// ChatVersion fences delayed cleanup against a restarted conversation.
	ChatVersion uint64 `gorm:"not null;default:0" json:"-"`
	// HistoryRevision changes with transcript writes, including short turns
	// that can start and finish between two reads of the pending queue.
	HistoryRevision uint64               `gorm:"not null;default:0" json:"-"`
	WorkDir         string               `json:"-"`
	PreviewArtifact *attachments.FileRef `gorm:"serializer:json" json:"-"`
	CreateDigest    string               `json:"-"`
	ID              string               `gorm:"primaryKey" json:"id"`
	UserID          string               `gorm:"index" json:"userId"` // Stable account key of the session owner, empty for internal sessions.
	Title           string               `json:"title"`
	AutoTitle       bool                 `gorm:"-" json:"-"` // Creation only.
	AvatarShape     string               `gorm:"size:16;not null;default:circle" json:"-"`
	AvatarColor     string               `gorm:"size:16;not null;default:blue" json:"-"`
	AgentName       string               `gorm:"index" json:"agentName"`
	// InitialModelID is the model chosen for this session's first chat.
	// Empty follows the Agent configuration's primary model and does not change it.
	// Switching models later does not rewrite this value.
	InitialModelID         string `json:"initialModelId,omitempty"`
	InitialConfigurationID string `json:"initialConfigurationId,omitempty"`
	// CurrentModelID is the model later turns use. Empty means the primary model.
	CurrentModelID         string `json:"currentModelId,omitempty"`
	CurrentConfigurationID string `json:"currentConfigurationId,omitempty"`
	// CurrentReasoningEffort is a session choice, independent of the Agent's
	// saved configuration. Empty selects the tool's default reasoning behavior.
	CurrentReasoningEffort string `json:"reasoningEffort"`
	// CurrentServiceTier is the session speed tier; empty is the standard tier.
	CurrentServiceTier string `json:"serviceTier"`
	// The applied route belongs to the current sandbox operation. A change
	// to the next turn's route must not affect recovery of an active turn.
	AppliedModelID         string `json:"-"`
	AppliedConfigurationID string `json:"-"`
	AppliedReasoningEffort string `json:"-"`
	AppliedServiceTier     string `json:"-"`
	// ContextID changes on /new. Empty denotes the original conversation.
	ContextID string `json:"-"`
	// ContextResetPending asks the next turn to open a fresh native session.
	ContextResetPending string `json:"-"`
	// ContextResetTurnID identifies the only turn allowed to consume this reset.
	ContextResetTurnID string `json:"-"`
	// Repos lists the repositories available when the session opened.
	Repos     []reporef.SessionRepo `gorm:"serializer:json" json:"repos,omitempty"`
	SandboxID uint                  `gorm:"index" json:"sandboxId,omitempty"`
	Status    sessionstate.Status   `gorm:"index" json:"status"`
	Error     string                `json:"error,omitempty"`

	// EnvSources maps each injected env key to where it came from
	// (platform | agent | repository | credential | system). Values are never stored.
	EnvSources map[string]string `gorm:"serializer:json" json:"-"`
	// Restarts counts fresh chat bindings issued after a close or failure.
	Restarts     int        `json:"restarts"`
	LastActiveAt *time.Time `json:"lastActiveAt,omitempty"`
	ClosedAt     *time.Time `json:"closedAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
	TenantID     string     `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
}

// ConversationMessage is one persisted turn of a Conversation. Agent turns keep the raw
// ACP frames so the UI can replay thoughts and tool calls.
type ConversationMessage struct {
	// Sender is populated in one batch for shared transcript pages.
	Sender string `gorm:"-" json:"sender,omitempty"`
	// Transcript writes serialize on the session. Database order is stable
	// across controllers, including when their wall clocks disagree.
	Sequence  uint64                           `gorm:"primaryKey;autoIncrement" json:"-"`
	TurnID    string                           `gorm:"index" json:"turnId,omitempty"`
	Files     []attachments.ArtifactAttachment `gorm:"serializer:json" json:"files,omitempty"`
	ID        string                           `gorm:"size:191;uniqueIndex:uidx_message_id;not null" json:"id"`
	SessionID string                           `gorm:"index" json:"sessionId"`
	ContextID string                           `json:"-"`
	// Role: user | assistant | system (system marks restarts).
	Role        message.ConversationMessageRole `json:"role"`
	Content     string                          `gorm:"serializer:filetext" json:"content"`
	Images      []blob.PromptImage              `gorm:"serializer:filejson" json:"images,omitempty"`
	Annotations []message.ReactAnnotation       `gorm:"serializer:filejson" json:"annotations,omitempty"`
	Events      []json.RawMessage               `gorm:"serializer:filejson" json:"events,omitempty"`
	// References are the contexts the user explicitly picked for this turn.
	// They are the only authority read_reference accepts.
	References []chatref.Reference `gorm:"column:message_references;serializer:json" json:"references,omitempty"`
	// Questions and Forms are what the assistant raised this turn through
	// ask_question / ask_form; the user answers them with the next message.
	Questions []message.ReactQuestion `gorm:"serializer:json" json:"questions,omitempty"`
	Forms     []message.ReactForm     `gorm:"serializer:json" json:"forms,omitempty"`
	// Queued inputs are private until activation. Finished turns and system commands have terminal statuses.
	Status       message.ConversationMessageStatus `json:"status,omitempty"`
	Error        string                            `json:"error,omitempty"`
	Usage        *tokens.TokenUsage                `gorm:"serializer:json" json:"usage,omitempty"`
	UsageByModel tokens.TokenUsageByModel          `gorm:"serializer:json" json:"usageByModel,omitempty"`
	// Execution freezes the route applied when this assistant turn started.
	// A turn that failed before selection has no execution snapshot.
	Execution  *message.ChatExecution `gorm:"serializer:json" json:"execution,omitempty"`
	DurationMs int64                  `json:"durationMs,omitempty"`
	CreatedAt  time.Time              `json:"createdAt"`
	TenantID   string                 `gorm:"uniqueIndex:uidx_message_id;size:32;not null;<-:create" json:"-"`
}

// ConversationAttachment pins a managed upload for a queued or recorded input.
// A withdrawn draft has a bounded lifetime, ending sooner on session close.
type ConversationAttachment struct {
	Ref       string     `gorm:"primaryKey;size:191"`
	SessionID string     `gorm:"primaryKey;size:64;index"`
	TenantID  string     `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
	TurnID    string     `gorm:"primaryKey;size:191"`
	ReleaseAt *time.Time `gorm:"index"`
}

// ConversationSender stores the authenticated author separately from the
// execution account. Old private conversations need no backfill.
type ConversationSender struct {
	TenantID  string `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
	SessionID string `gorm:"primaryKey;size:64"`
	MessageID string `gorm:"primaryKey;size:191"`
	Username  string `gorm:"not null;size:191"`
}

func Tables() []any {
	return []any{&Conversation{}, &ConversationCreationKey{}, &ConversationAutoTitle{}, &ConversationMessage{}, &ConversationAttachment{}, &ConversationSender{}}
}
