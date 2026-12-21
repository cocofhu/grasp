package ports

import (
	"context"

	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	conversationopsapi "github.com/cocofhu/grasp/internal/conversationops/api"
	"github.com/cocofhu/grasp/internal/conversationops/session"
	"github.com/cocofhu/grasp/internal/models"
	referenceapi "github.com/cocofhu/grasp/internal/reference/api"
	"github.com/cocofhu/grasp/internal/reporting"
	"github.com/cocofhu/grasp/internal/turnqueue"
)

// Conversation exposes session commands and views needed by the HTTP transport.
type Conversation interface {
	Conversations
	ConversationResidents
	ConversationTranscript
	ConversationTurnQueue
	ConversationPreview
	ConversationModels
}

// Conversations manages owned Conversations and their metadata.
type Conversations interface {
	ActiveRepositorySessionCount(ctx context.Context, id string) (int, error)
	Create(ctx context.Context, user string, in conversationopsapi.CreateInput) (*session.ConversationView, error)
	Delete(ctx context.Context, id string, user string) error
	Get(ctx context.Context, id string, user string) (*session.ConversationView, error)
	List(ctx context.Context, user string, status string) ([]session.ConversationView, error)
	RenameSession(id string, user string, title string) (conversationapi.SessionRecord, error)
	SessionRecord(id string, user string) (conversationapi.SessionRecord, error)
}

// ConversationResidents controls and observes the sandbox used by a session.
type ConversationResidents interface {
	Close(ctx context.Context, id string, user string) (*session.ConversationView, error)
	Restart(ctx context.Context, id string, user string) (*session.ConversationView, error)
	SandboxResources(id string, user string) (conversationapi.SandboxResources, error)
	TaskInfo(ctx context.Context, id string, user string) (reporting.ConversationTaskInfo, error)
}

// ConversationTranscript reads a session transcript and subscribes to live updates.
type ConversationTranscript interface {
	TurnStates(ctx context.Context, id, user string, ids []string) (map[string]conversationapi.TurnState, error)
	Env(id string, user string) ([]conversationapi.EnvEntry, error)
	MessageHasAttachment(sessionID string, messageID string, ref string) bool
	MessagePage(id string, user string, before string, limit int) (conversationapi.MessagePage, error)
	Subscribe(id string, user string, afterSeq int, streamID string) (<-chan turnqueue.Event, func(), error)
}

// ConversationTurnQueue submits and controls the owner’s queued turns.
type ConversationTurnQueue interface {
	MessageReceipt(context.Context, string, string, string) (conversationopsapi.Receipt, error)
	Cancel(id string, user string) error
	QueueTurn(id, user string, input conversationopsapi.TurnInput) (conversationopsapi.TurnWaiting, error)
	SubmitSteer(ctx context.Context, id, user string, input conversationopsapi.TurnInput) (turnqueue.SteerOutcome, error)
	RemoveQueued(id string, user string, turnID string) error
	ReorderQueued(id string, user string, ids []string) error
	SteerQueued(ctx context.Context, id string, user string, turnID string) (turnqueue.SteerOutcome, error)
}

// ConversationPreview serves the session chat shown in app previews.
type ConversationPreview interface {
	CancelPreviewTurn(id string, user string, turnID string) error
	PreviewActiveTurnID(id string) string
	PreviewLiveReply(id string) (*session.ConversationPreviewMessage, bool)
	PreviewMessageAttachments(sessionID string, messageID string) []models.PromptImage
	PreviewPending(id string) []session.ConversationPreviewMessage
	PreviewTranscript(id string, user string) ([]session.ConversationPreviewMessage, bool, error)
	SendPreview(id string, user string, text string, images []models.PromptImage, refs []models.MessageReference, picks []models.ReactAnnotation) error
}

// ConversationModels reads and changes the selected model route.
type ConversationModels interface {
	PreviewModelContext(id string, user string) (conversationapi.SessionRecord, []string, error)
	SetCurrentModelRouteSettings(ctx context.Context, id string, user string, requestedConfiguration *string, requested *string, requestedEffort *string, requestedServiceTier *string) (*session.ConversationView, error)
}

// ConversationReferences resolves references for a Conversation turn.
type ConversationReferences interface {
	SessionReferenceScope(id string, user string) (referenceapi.Scope, error)
	LaunchReferenceScope(user string, agentName string, repositoryIDs []string) (referenceapi.Scope, error)
}
