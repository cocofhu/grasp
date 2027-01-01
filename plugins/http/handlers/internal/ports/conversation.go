package ports

import (
	"context"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/transcript"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/usage/api/stats"
)

// Conversation exposes session commands and views needed by the HTTP transport.
type Conversation interface {
	Conversations
	ConversationResidents
	ConversationTranscript
	ConversationTurnQueue
	ConversationModels
}

// Conversations manages owned Conversations and their metadata.
type Conversations interface {
	ActiveRepositorySessionCount(ctx context.Context, id string) (int, error)
	Create(ctx context.Context, user string, in conversationopsapi.CreateInput) (*session.ConversationView, error)
	DeleteChats(ctx context.Context, id string, user string) ([]string, error)
	Get(ctx context.Context, id string, user string) (*session.ConversationView, error)
	List(ctx context.Context, user string, status string) ([]session.ConversationView, error)
	PatchSession(ctx context.Context, id, user string, patch conversationapi.SessionPatch) (conversationapi.SessionRecord, error)
	SessionRecord(id string, user string) (conversationapi.SessionRecord, error)
}

// ConversationResidents controls and observes the sandbox used by a session.
type ConversationResidents interface {
	Close(ctx context.Context, id string, user string) (*session.ConversationView, error)
	Restart(ctx context.Context, id string, user string) (*session.ConversationView, error)
	SandboxResources(id string, user string) (conversationapi.SandboxResources, error)
	TaskInfo(ctx context.Context, id string, user string) (stats.ConversationTaskInfo, error)
}

// ConversationTranscript reads a session transcript and subscribes to live updates.
type ConversationTranscript interface {
	TurnStates(ctx context.Context, id, user string, ids []string) (map[string]conversationapi.TurnState, error)
	Env(id string, user string) ([]conversationapi.EnvEntry, error)
	MessageHasAttachment(sessionID string, messageID string, ref string) bool
	MessageWindow(ctx context.Context, id, user, before, around string, limit int) (conversationapi.MessagePage, error)
	SearchMessages(ctx context.Context, user, project, query, cursor string) (transcript.SearchPage, error)
	Subscribe(id string, user string, afterSeq int, streamID string) (<-chan turnqueue.Event, func(), error)
}

// ConversationTurnQueue submits and controls the owner’s queued turns.
type ConversationTurnQueue interface {
	DecideActionReview(ctx context.Context, id, user, turnID string, choice turn.ReviewChoice) (bool, error)
	MessageReceipt(context.Context, string, string, string) (conversationopsapi.Receipt, error)
	Cancel(ctx context.Context, id, user string, input conversationopsapi.CancelInput) (conversationopsapi.CancelResult, error)
	QueueTurn(id, user string, input conversationopsapi.TurnInput) (conversationopsapi.TurnWaiting, error)
	SubmitSteer(ctx context.Context, id, user string, input conversationopsapi.TurnInput) (turnqueue.SteerOutcome, error)
	RemoveQueued(id string, user string, turnID string) error
	ReorderQueued(id string, user string, ids []string) error
	SteerQueued(ctx context.Context, id string, user string, turnID string) (turnqueue.SteerOutcome, error)
}

// ConversationModels reads and changes the selected model route.
type ConversationModels interface {
	SetCurrentModelRouteSettings(ctx context.Context, id string, user string, requestedConfiguration *string, requested *string, requestedEffort *string, requestedServiceTier *string) (*session.ConversationView, error)
}
