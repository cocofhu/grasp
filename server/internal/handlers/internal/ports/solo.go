package ports

import (
	"context"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	projectapi "github.com/cocofhu/grasp/internal/project/api"
	referenceapi "github.com/cocofhu/grasp/internal/reference/api"
	"github.com/cocofhu/grasp/internal/reporting"
	"github.com/cocofhu/grasp/internal/solo"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
	soloflowapi "github.com/cocofhu/grasp/internal/soloflow/api"
	"github.com/cocofhu/grasp/internal/soloflow/session"
)

// Solo exposes session commands and views needed by the HTTP transport.
type Solo interface {
	SoloSessions
	SoloResidents
	SoloIdlePolicy
	SoloTranscript
	SoloTurnQueue
	SoloPreview
	SoloModels
	SoloReferences
}

// SoloSessions manages owned Solo sessions and their metadata.
type SoloSessions interface {
	ActiveProjectSessionCount(id string) int
	Create(ctx context.Context, user string, in session.SoloCreateInput) (*session.SoloSessionView, error)
	Delete(ctx context.Context, id string, user string) error
	Get(ctx context.Context, id string, user string) (*session.SoloSessionView, error)
	List(ctx context.Context, user string, status string) ([]session.SoloSessionView, error)
	Projects() projectapi.Repositories
	RenameSession(id string, user string, title string) (soloapi.SessionRecord, error)
	SessionRecord(id string, user string) (soloapi.SessionRecord, error)
}

// SoloIdlePolicy reads and updates the idle policy of session sandboxes.
type SoloIdlePolicy interface {
	WorkflowKeepAlive(ctx context.Context, sessions map[string]string) (map[string]bool, error)
	SetKeepAlive(ctx context.Context, id string, user string, on bool) (*session.SoloSessionView, error)
}

// SoloResidents controls and observes the sandbox used by a session.
type SoloResidents interface {
	Close(ctx context.Context, id string, user string) (*session.SoloSessionView, error)
	Restart(ctx context.Context, id string, user string) (*session.SoloSessionView, error)
	Resume(ctx context.Context, id string, user string) (*session.SoloSessionView, error)
	SandboxResources(id string, user string) (soloapi.SandboxResources, error)
	Stop(ctx context.Context, id string, user string) (*session.SoloSessionView, error)
	TaskInfo(ctx context.Context, id string, user string) (reporting.SoloTaskInfo, error)
	Wake(ctx context.Context, id string, user string) (*session.SoloSessionView, error)
}

// SoloTranscript reads a session transcript and subscribes to live updates.
type SoloTranscript interface {
	TurnStates(ctx context.Context, id, user string, ids []string) (map[string]soloapi.TurnState, error)
	Env(id string, user string) ([]soloapi.EnvEntry, error)
	MessageHasAttachment(sessionID string, messageID string, ref string) bool
	MessagePage(id string, user string, before string, limit int) (solo.MessagePage, error)
	Transcript(id string, user string) ([]soloapi.Message, error)
	Subscribe(id string, user string, afterSeq int, streamID ...string) (<-chan chatsession.Event, func(), error)
}

// SoloTurnQueue submits and controls the owner’s queued turns.
type SoloTurnQueue interface {
	Cancel(id string, user string) error
	QueueTurn(id, user string, input session.SoloTurnInput) (soloflowapi.TurnWaiting, error)
	RemoveQueued(id string, user string, turnID string) error
	ReorderQueued(id string, user string, ids []string) error
	SendAndSteer(ctx context.Context, id string, user string, text string, images []models.PromptImage, refs []session.ReferenceInput, picks ...models.ReactAnnotation) (chatsession.SteerOutcome, error)
	SteerQueued(ctx context.Context, id string, user string, turnID string) (chatsession.SteerOutcome, error)
}

// SoloPreview serves the session chat shown in app previews.
type SoloPreview interface {
	CancelPreviewTurn(id string, user string, turnID string) error
	PreviewActiveTurnID(id string) string
	PreviewLiveReply(id string) (*session.SoloPreviewMessage, bool)
	PreviewMessageAttachments(sessionID string, messageID string) []models.PromptImage
	PreviewPending(id string) []session.SoloPreviewMessage
	PreviewTranscript(id string, user string) ([]session.SoloPreviewMessage, bool, error)
	SendPreview(id string, user string, text string, images []models.PromptImage, refs []models.MessageReference, picks []models.ReactAnnotation) error
}

// SoloModels reads and changes the selected model route.
type SoloModels interface {
	PreviewModelContext(id string, user string) (soloapi.SessionRecord, []string, error)
	SetCurrentModelRouteSettings(ctx context.Context, id string, user string, requestedConfiguration *string, requested *string, requestedEffort *string, requestedServiceTier *string) (*session.SoloSessionView, error)
}

// SoloReferences resolves references for a Solo turn.
type SoloReferences interface {
	PrepareScopedReferences(ctx context.Context, scope referenceapi.Scope, inputs []session.ReferenceInput) ([]models.MessageReference, error)
	RenderReferenceBlock(l lang.Tag, refs []models.MessageReference) string
	SessionReferenceScope(id string, user string) (referenceapi.Scope, error)
	LaunchReferenceScope(user string, agentName string, projectIDs []string) (referenceapi.Scope, error)
}
