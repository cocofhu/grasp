package ports

import (
	"context"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/models/nodereg"
	previewapi "github.com/cocofhu/grasp/internal/preview/api"
	"github.com/cocofhu/grasp/internal/runtime"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
)

// Engine exposes workflow commands and snapshots used by HTTP entry points.
type Engine interface {
	EngineRuns
	EngineDialogue
	EnginePreview
}

// WorkflowCommands starts, resumes, and updates workflow Runs.
type WorkflowCommands interface {
	Cancel(runID string) error
	ResumeFrom(runID string, nodeID string) error
	StartRunFromPublished(workflowID string, inputs map[string]any, trigger string, tags []string, env []models.EnvEntry, owner ...string) (*models.Run, error)
	StartRunFromPublishedWithFirstMessage(workflowID string, inputs map[string]any, trigger string, priorityLabel string, tags []string, env []models.EnvEntry, title string, firstMessage *models.CompositeText, launch engine.LaunchChoice) (*models.Run, error)
	StartRunWithFirstMessage(workflowID string, inputs map[string]any, trigger string, priorityLabel string, tags []string, env []models.EnvEntry, title string, firstMessage *models.CompositeText, launch engine.LaunchChoice) (*models.Run, error)
	TakeoverNode(runID string, nodeID string, iteration int) (engine.TakeoverResult, error)
	UpdateRunPriority(runID string, priorityLabel string) (*models.Run, error)
	UpdateRunTitle(runID string, title string) (*models.Run, error)
}

// WorkflowEvents reads or subscribes to workflow execution events.
type WorkflowEvents interface {
	Broker() *engine.Broker
	DialogueSnapshot(runID string, nodeID string) (engine.DialogueState, bool)
	LiveNodeEvents(ctx context.Context, runID string, nodeID string) ([]models.AcpEvent, bool, error)
	LiveNodeEventsPage(ctx context.Context, runID string, nodeID string, cursor string, limit int) ([]models.AcpEvent, string, bool, bool, error)
	RecentTurns(runID string) map[string][]models.AcpEvent
	SendDialogues(runID string, write func([]byte) error) error
}

// WorkflowArtifacts reads and saves artifacts and task segments for a Run.
type WorkflowArtifacts interface {
	ArtifactEditState(runID string) engine.ArtifactEditState
	ListGatePrimaryProducts(runID string, gateNodeID string) ([]nodereg.GatePrimaryProduct, error)
	SaveAnnotationArtifact(runID string, gateNodeID string, doc engine.AnnotationArtifactDoc) (*engine.SaveAnnotationArtifactResult, error)
	SaveGateArtifact(runID string, gateNodeID string, name string, content string, ifMatch string) (*engine.GateArtifactSaveResult, error)
	SaveRunArtifact(runID string, name string, content string, ifMatch string, actor string) (*engine.RunArtifactSaveResult, error)
	SegmentTasks(run models.Run, states []models.StateRun, want func(models.StateRun) bool) map[uint]string
}

// GateDecisions acts on internal and shared human decisions.
type GateDecisions interface {
	GateReactInfo(runID string, gateNodeID string) (producerID string, alive bool)
	GateReactReviseAs(owner string, runID string, gateNodeID string, text string, images []models.PromptImage, annotations []models.ReactAnnotation) error
	GateReactReviseIDAs(owner string, runID string, gateNodeID string, clientMessageID string, text string, images []models.PromptImage, annotations []models.ReactAnnotation, refs ...models.MessageReference) error
	ResumeGateAs(runID string, nodeID string, action string, form map[string]any, reviewer string) error
	ResumeGateExternal(share shareapi.ApprovalLinks, token string, action string, comment string, externalName string) (*engine.ExternalResumeResult, error)
	ResumeReviewExternalOpts(share shareapi.ApprovalLinks, token string, action string, abortRunning bool) (*engine.ExternalResumeResult, error)
}

// ReviewSessions manages active review sessions and emits their state.
type ReviewSessions interface {
	CancelReviewSession(runID string, producerID string) error
	EnqueueReviewTurnAs(owner string, runID string, producerID string, text string, images []models.PromptImage, annotations []models.ReactAnnotation, source string, gateNodeID string) (waiting int, err error)
	HasLiveReviewSession(runID string, nodeID string) bool
	ReviewSessionReady(runID string, producerID string) bool
	ReviewSessionSnapshotFor(runID string, producerID string) (engine.ReviewSessionSnapshot, bool)
	ReviewSessionState(runID string, producerID string) (waiting int, thinking bool)
	SendReviewSessions(runID string, write func([]byte) error) error
}

// ClarifyTurns submits and confirms clarification turns.
type ClarifyTurns interface {
	CancelClarifyTurn(runID string, nodeID string) error
	EnqueueClarifyTurnWithIDAs(owner string, runID string, nodeID string, clientMessageID string, text string, images []models.PromptImage, annotations []models.ReactAnnotation, refs ...models.MessageReference) (waiting int, err error)
	ReactConfirmAs(owner string, runID string, nodeID string, humanText string, images []models.PromptImage, annotations []models.ReactAnnotation, abortRunning bool, refs ...models.MessageReference) error
	ReactReplyLiveCtxWithIDAs(owner string, runID string, nodeID string, clientMessageID string, text string, images []models.PromptImage, annotations []models.ReactAnnotation, ctx *models.LiveCtx, refs ...models.MessageReference) error
	ReactReplyLiveCtxWithPermissionIDAs(owner string, runID string, nodeID string, clientMessageID string, text string, images []models.PromptImage, annotations []models.ReactAnnotation, ctx *models.LiveCtx, allowLive bool, refs ...models.MessageReference) error
	ReactReplyRetryLastAs(owner string, runID string, nodeID string) error
}

// WorkflowTurnQueue changes queued dialogue items.
type WorkflowTurnQueue interface {
	RemoveQueuedItem(runID string, producerID string, itemID string) error
	ReorderQueuedItems(runID string, producerID string, itemIDs []string) error
	SteerQueuedItem(ctx context.Context, runID string, producerID string, itemID string) (chatsession.SteerOutcome, error)
}

// WorkflowPreview operates live workflow app previews.
type WorkflowPreview interface {
	CancelPreviewShareTurn(runID string, nodeID string, turnID string) bool
	DiscardAllLiveAs(owner string, runID string, nodeID string) (int, error)
	EnqueuePreviewShareTurn(owner string, runID string, nodeID string, text string, images []models.PromptImage, annotations []models.ReactAnnotation, refs []models.MessageReference, iteration int) error
	InflightPrompts(runID string) map[string]runtime.InflightPrompt
	LiveEnabled(runID string, nodeID string) bool
	LiveSessions(runID string, nodeID string, openOnly bool) []previewapi.Session
	ManualSessionBusy(runID string, nodeID string) bool
	ReactLiveWithAttachmentsAs(owner string, runID string, nodeID string, ev models.LiveEvent, images []models.PromptImage, annotations []models.ReactAnnotation) (*previewapi.Session, error)
}

// VisitorCommands controls turns in shared preview visitor lanes.
type VisitorCommands interface {
	CancelVisitorTurn(runID string, producerID string, lane string) error
	EnqueueVisitorTurn(t engine.VisitorTarget, text string, images []models.PromptImage, annotations []models.ReactAnnotation) (waiting int, err error)
	RemoveVisitorQueuedItem(runID string, producerID string, lane string, itemID string) error
	ReorderVisitorQueuedItems(runID string, producerID string, lane string, itemIDs []string) error
	RetireVisitorLanesForLink(linkIDs ...string)
	SteerVisitorQueuedItem(ctx context.Context, runID string, producerID string, lane string, itemID string) (chatsession.SteerOutcome, error)
}

// VisitorState reads the conversation and events in a visitor lane.
type VisitorState interface {
	PublicLaneDialogueSnapshot(runID string, nodeID string, lane string, linkID string) (engine.PublicDialogueState, bool)
	VisitorLanesSupported() bool
	VisitorLiveEvents(runID string, producerID string, lane string) []models.AcpEvent
	VisitorSessionSnapshot(runID string, producerID string, lane string) (engine.ReviewSessionSnapshot, bool)
	VisitorTurns(linkID string, lane string, runID string, producerID string) []models.ReactMessage
}

// EngineRuns combines the ports for workflow execution and artifacts.
type EngineRuns interface {
	WorkflowCommands
	WorkflowEvents
	WorkflowArtifacts
}

// EngineDialogue combines the ports for human decisions and dialogue.
type EngineDialogue interface {
	GateDecisions
	ReviewSessions
	ReviewProjection
	ClarifyTurns
	WorkflowTurnQueue
}

// ReviewProjection reads the session and dialogue snapshots used by HTTP refreshes.
type ReviewProjection interface {
	DialoguesForRun(runID string) map[string]engine.DialogueState
	ReviewSessionsForRun(runID string) []engine.ReviewSessionSnapshot
}

// EnginePreview combines the ports for interactive previews and visitor lanes.
type EnginePreview interface {
	WorkflowPreview
	VisitorCommands
	VisitorState
}
