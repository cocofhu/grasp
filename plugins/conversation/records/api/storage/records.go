// Package storage exposes conversation operations grouped by responsibility.
package storage

import (
	"context"
	"encoding/json"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/transcript"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/conversation/records/internal/store"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

// Records binds the operations to one database handle.
type Records interface {
	SessionRecords
	TurnRecords
	ResidentRecords
	WorkspaceLifecycle
}

// SessionRecords manages the session lifecycle and its settings.
type SessionRecords interface {
	Conversations
	SharedConversationQueries
	Creation
	SessionLifecycle
	AttachmentLifecycle
	api.PreviewQueries
	Settings
}

// TurnRecords persists turns and reads their conversation history.
type TurnRecords interface {
	Queue
	Turns
	Messages
	TranscriptQueries
	transcript.Reader
}

// ResidentRecords owns the association between sessions and their sandbox.
type ResidentRecords interface {
	ResidentBinding
	ResidentQueries
}

func NewRecords(db *gorm.DB) Records { return store.NewRecords(db) }

// NewExecutionRecords uses the queue owner's guards for both admission and settlement.
func NewExecutionRecords(db *gorm.DB, guard func(*gorm.DB, string, string, string) error, retire func(*gorm.DB, string, string) error) Records {
	return store.NewRecords(db).WithTurnGuard(guard).WithRetirement(retire)
}

// NewGuardedRecords verifies turn ownership in the transaction that saves each message.
func NewGuardedRecords(db *gorm.DB, guard func(*gorm.DB, string, string, string) error) Records {
	return store.NewRecords(db).WithTurnGuard(guard)
}

type Conversations interface {
	Load(id string) (*api.Session, error)
	LoadContext(context.Context, string) (*api.Session, error)
	SubscriptionVersion(context.Context, string) (*api.Session, error)
	Require(id, user string) (*api.Session, error)
	Env(id, user string) ([]api.EnvEntry, error)
	ListOwned(user string, activeOnly bool) ([]api.Session, error)
	// CountActiveForPlatform accepts a parenthesized single-column query of started session IDs.
	CountActiveForPlatform(ctx context.Context, startedSessionIDs clause.Expression) (int64, error)
}

// SharedConversationQueries selects shared sessions for project totals and member lists.
type SharedConversationQueries interface {
	SharedSessionIDs(ctx context.Context, owner, project string) clause.Expression
	ListVisible(ctx context.Context, user string, activeOnly bool, shared map[string]string) ([]api.Session, error)
}

// PlatformCounter binds a queue query to the record store. Both use the
// caller's context each time the dashboard requests an activity count.
func PlatformCounter(sessions Conversations, startedSessionIDs func(context.Context) clause.Expression) func(context.Context) (int64, error) {
	return func(ctx context.Context) (int64, error) {
		return sessions.CountActiveForPlatform(ctx, startedSessionIDs(ctx))
	}
}

type Creation interface {
	CreateSession(row *api.Session) error
	CreateSessionWithKey(ctx context.Context, key string, row *api.Session) error
	LockHandoffSource(ctx context.Context, source *api.Session) error
	ReserveCreation(ctx context.Context, key, digest string) error
	CreationSessionID(ctx context.Context, key, digest string) (string, error)
}

type AttachmentLifecycle interface {
	ChatGroup(ctx context.Context, id string) ([]api.Session, error)
	ArtifactParticipants(ctx context.Context, ids ...string) ([]api.Session, error)
	ArtifactReferences(ctx context.Context, sessionID, contextID string) (map[attachments.FileRef]string, error)
	// ArtifactSessions returns a parenthesized, owner-scoped relation with id and title.
	ArtifactSessions(ctx context.Context, user string) clause.Expression
	PinAttachments(ctx context.Context, id, turnID string, refs map[string]bool) error
	CollectAttachments(ctx context.Context, drop func(string) error) error
}

type SessionLifecycle interface {
	DeletionGroup(ctx context.Context, source *api.Session) ([]api.Session, error)
	LockChatAdmission(ctx context.Context, id, chatID string, version uint64, sandboxID uint) (bool, error)
	LockSession(ctx context.Context, id string) error
	PendingChatCloses(ctx context.Context) ([]api.Session, error)
	SaveConversationCloseError(row *api.Session, message string) error
	TransitionChat(ctx context.Context, old, next *api.Session) (bool, error)
	UpdatePresentation(ctx context.Context, id, user string, patch api.SessionPatch) error
	DeleteSessionRows(ctx context.Context, row *api.Session, deleteChanges func(context.Context, *gorm.DB, string) error) error
}

type Messages interface {
	FindMessages(ctx context.Context, sessions []string, query, cursor string) (transcript.SearchPage, error)
	ReadMessageWindow(ctx context.Context, id, user, before, around string, limit int) ([]conversationschema.ConversationMessage, bool, error)
	DialogueAfter(ctx context.Context, id, after string, limit int) ([]conversationschema.ConversationMessage, error)
	Messages(id, user string) ([]conversationschema.ConversationMessage, error)
	ReadMessagePage(id, user, before string, limit int) ([]conversationschema.ConversationMessage, bool, error)
	MessageHasAttachment(sessionID, messageID, ref string) bool
}

type Settings interface {
	HasContextHistory(ctx context.Context, sessionID, contextID string) (bool, error)
	WriteContextChange(ctx context.Context, sessionID string, change api.ContextChange, started time.Time) error
	SaveCurrentModelSelection(ctx context.Context, expected *api.Session, configuration, model, effort, tier string) (bool, error)
	RememberAppliedRoute(id, configuration, model, effort, tier string) error
	SaveArtifactPin(ctx context.Context, chat api.ChatBinding, ref attachments.FileRef) error
}

type Queue interface {
	FinalReply(ctx context.Context, sessionID, turnID string) (string, []json.RawMessage, error)
	DeleteQueuedUsers(ctx context.Context, sessionID string, ids []string) error
	StopDiscardedInputs(ctx context.Context, sessionID string, ids []string) error
	SessionsUsingSandbox(sandboxID uint) ([]string, error)
	UnfinishedTurnStart(sessionID, turnID string) (time.Time, error)
	StopPreparingInput(sessionID, turnID string, claim string) error
	SettleOwnedTurn(sessionID, turnID, claim string) (bool, error)
	SavedTurnStates(ctx context.Context, sessionID string, ids []string) (map[string]api.TurnState, error)
}

type Turns interface {
	RecordPreparationFailure(ctx context.Context, sessionID, turnID, contextID string, started time.Time, err error, render func(i18n.Tag, error) string, claim string) error
	ClaimRestoredContext(sessionID, contextID, turnID, claim string) error
	StopClaimedTurn(sessionID, turnID, claim string) error
	FailTurnStorage(sessionID, turnID, claim string) error
	SaveQueuedUser(ctx context.Context, sessionID string, input conversationturn.UserTurn) error
	SaveUserMessage(sessionID string, input conversationturn.UserTurn, started time.Time,
		pin func(*api.Session, []chatref.Reference) []chatref.Reference,
	) (conversationturn.SavedUser, error)
	SaveTurnResult(sessionID, turnID string, started time.Time, out conversationturn.TurnResult,
		readFiles func(context.Context, string, string) ([]attachments.ArtifactAttachment, error),
	) error
}

type ResidentBinding interface {
	PrepareRestoredSessions(context.Context, uint) error
	ReloadSession(row *api.Session) error
	SaveOpeningEnvironment(id string, sources map[string]string)
	CompleteStartup(context.Context, *api.Session, sessionstate.Status, string) (bool, error)
	MarkResidentGone(row *api.Session, message string) bool
}

type ResidentQueries interface {
	SessionsWithResidentStatus(sandboxID uint, status sessionstate.Status) []api.Session
	SessionsWithResidentStatuses(sandboxID uint, statuses []sessionstate.Status) []api.Session
	StartingOrRunningWithResident() []api.Session
}

type WorkspaceLifecycle interface {
	OtherProjectSessions(context.Context, string, string) (int, error)
	ChatBinding(ctx context.Context, id string) (api.ChatBinding, error)
	VisitWorkspaces(ctx context.Context, id uint, projectID, user string, visit func(spaceID, dir string, repos []reporef.SessionRepo) error) error
	WorkspaceSessions(ctx context.Context, user, projectID string, ids []string) ([]api.Session, error)
	ProjectSessionsForRemoval(ctx context.Context, user, projectID string) ([]api.Session, error)
	RetireWorkspaceRows(ctx context.Context, rows []api.Session, remove bool, deleteChanges func(context.Context, *gorm.DB, string) error, retire func(*gorm.DB) error) error
}

type TranscriptQueries interface {
	api.NotificationSource
	ReadReferenceInstructions(targetID, anchorID string) ([]conversationturn.Instruction, bool)
}
