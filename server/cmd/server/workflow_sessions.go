package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sync"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/artifact"
	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	engineapi "github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/solo"
	soloapi "github.com/cocofhu/grasp/internal/soloflow/api"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
	"github.com/cocofhu/grasp/internal/tokenledger/usageinput"
)

type workflowSessions struct {
	solo      *solosession.SoloService
	artifacts *artifact.LegacyService
}

var _ engineapi.Sessions = workflowSessions{}

func workflowSessionLink(load func(string) (string, string, error), getRun func(string) (models.Run, bool)) func(string) (models.Run, string, error) {
	return func(id string) (models.Run, string, error) {
		runID, owner, err := load(id)
		if err != nil || runID == "" {
			return models.Run{}, "", err
		}
		run, ok := getRun(runID)
		if !ok || run.ExecutionVersion != models.RunExecutionSession || run.SessionID != id || run.SessionFlow == nil || run.SessionFlow.Owner != owner {
			return models.Run{}, "", apperr.New(http.StatusNotFound, apperr.SessionNotFound, "solo session not found", nil)
		}
		return run, owner, nil
	}
}

func (s workflowSessions) CanSupplement(ctx context.Context, id string, target engineapi.TurnScope) (bool, error) {
	return s.solo.CanSupplementWorkflow(ctx, id, models.WorkflowTurnScope{
		RunID: target.RunID, StateRunID: target.StateRunID, NodeID: target.NodeID, TurnID: target.TurnID,
	})
}

func (s workflowSessions) ValidateInput(agent string, in engineapi.Turn) error {
	return s.solo.ValidateWorkflowInput(agent, soloapi.WorkflowInput(in))
}

func (s workflowSession) SubmittedID(ctx context.Context, requestID string) (string, error) {
	return s.solo.SubmittedWorkflowID(ctx, s.id, s.runID, requestID)
}

func (s workflowSessions) Open(ctx context.Context, in engineapi.SessionSpec) (engineapi.Session, error) {
	id, err := s.solo.OpenWorkflow(ctx, soloapi.WorkflowOpen(in))
	if err != nil {
		return nil, workflowSessionAdmissionError(err)
	}
	return workflowSession{workflowSessions: s, id: id, userID: in.UserID, runID: in.RunID}, nil
}

func (s workflowSessions) ByRun(ctx context.Context, runID string) (engineapi.Session, error) {
	row, err := s.solo.WorkflowSession(ctx, runID)
	if err != nil || row == nil {
		return nil, err
	}
	return workflowSession{workflowSessions: s, id: row.ID, userID: row.UserID, runID: runID}, nil
}

func (s workflowSessions) Get(_ context.Context, id string) (engineapi.Session, error) {
	row, err := s.solo.RequireWorkflowSession(id)
	if err != nil {
		return nil, err
	}
	return workflowSession{workflowSessions: s, id: id, userID: row.UserID, runID: *row.RunID}, nil
}

type workflowSession struct {
	workflowSessions
	id, userID, runID string
}

var _ engineapi.Session = workflowSession{}
var _ engineapi.QueueSession = workflowSession{}

func (s workflowSession) ID() string {
	return s.id
}

func (s workflowSession) UseAgent(ctx context.Context, agent string, language lang.Tag) error {
	return workflowSessionAdmissionError(s.solo.UseWorkflowAgent(ctx, s.id, agent, language))
}

func (s workflowSession) Submit(ctx context.Context, in engineapi.Turn) (string, error) {
	return s.solo.SubmitWorkflow(ctx, s.id, soloapi.WorkflowInput(in))
}

func (s workflowSession) TurnStatuses(ctx context.Context, ids []string) (map[string]*engineapi.TurnResult, error) {
	rows, err := s.solo.WorkflowTurnStatuses(ctx, s.id, s.runID, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*engineapi.TurnResult, len(rows))
	for _, row := range rows {
		result := &engineapi.TurnResult{
			Scope:  engineapi.TurnScope{RunID: row.RunID, StateRunID: row.StateRunID, NodeID: row.NodeID, TurnID: row.ID},
			Status: string(row.Status),
		}
		if row.Status == models.WorkflowTurnRunning {
			result.StartedAt = row.UpdatedAt
		}
		byID[row.ID] = result
	}
	return byID, nil
}

func (s workflowSession) Result(ctx context.Context, turnID string) (*engineapi.TurnResult, error) {
	row, err := s.solo.WorkflowTurn(ctx, s.id, turnID)
	if err != nil || row == nil {
		return nil, err
	}
	result := &engineapi.TurnResult{
		Scope:  engineapi.TurnScope{RunID: row.RunID, StateRunID: row.StateRunID, NodeID: row.NodeID, TurnID: row.ID},
		Status: string(row.Status), Reply: workflowTurnReply(row.Result),
	}
	// The dispatch after preparation is the last write until settlement.
	// Settlement preserves that start time and replaces UpdatedAt with the end.
	if row.Status == models.WorkflowTurnRunning {
		result.StartedAt = row.UpdatedAt
	}
	if !row.Status.Terminal() {
		return result, nil
	}
	result.SettledAt = row.UpdatedAt
	if row.Result != nil {
		result.StartedAt = row.Result.StartedAt
		result.NotDispatched = row.Result.NotDispatched
		result.UserStopped = row.Result.UserStopped
		if !row.Result.FinishedAt.IsZero() {
			result.SettledAt = row.Result.FinishedAt
		}
	}
	revisions, err := s.artifacts.WorkflowRevisions(ctx, row.RunID, row.ID)
	if err != nil {
		return nil, err
	}
	for _, revision := range revisions {
		result.Artifacts = append(result.Artifacts, engineapi.ArtifactRevision(revision))
		if revision.Name == mcp.NodeOutcomeArtifactName {
			body, found, err := s.ReadArtifact(ctx, engineapi.ArtifactRevision(revision))
			if err != nil {
				return nil, err
			}
			// Older deliveries have no digest. For new ones, a correction
			// invalidates the previous mark even if its artifact write failed.
			result.Completion = nil
			if found && (row.Result == nil || row.Result.CompletionDigest == "" || row.Result.CompletionDigest == completionDigest(body)) {
				result.Completion = json.RawMessage(body)
			}
		}
	}
	return result, nil
}

func workflowTurnReply(result *models.WorkflowTurnResult) *engineapi.TurnReply {
	if result == nil {
		return nil
	}
	usage, byModel := usageinput.Measurements(result.Usage, result.UsageByModel)
	return &engineapi.TurnReply{
		Text: result.Text, Error: result.Error, JoinedTurnID: result.JoinedTurnID,
		Usage: usage, UsageByModel: byModel,
	}
}

func (s workflowSession) ReadArtifact(ctx context.Context, revision engineapi.ArtifactRevision) (string, bool, error) {
	return s.artifacts.ReadWorkflowRevision(ctx, s.runID, artifactapi.WorkflowRevision(revision))
}

func (s workflowSession) Events(ctx context.Context, after int) (<-chan engineapi.Event, func(), error) {
	events, unsubscribe, err := s.solo.Subscribe(s.id, s.userID, after)
	if err != nil {
		return nil, nil, err
	}
	closeStream := sync.OnceFunc(unsubscribe)
	stop := context.AfterFunc(ctx, closeStream)
	return events, func() {
		stop()
		closeStream()
	}, nil
}

func (s workflowSession) Cancel(ctx context.Context) error {
	return s.solo.CancelWorkflow(ctx, s.id)
}

func (s workflowSession) CancelTurn(ctx context.Context, clearQueue bool) error {
	return s.solo.CancelWorkflowTurn(ctx, s.id, clearQueue)
}

func (s workflowSession) Close(ctx context.Context) error {
	return s.solo.CloseWorkflow(ctx, s.id)
}

func (s workflowSession) Reopen(ctx context.Context) error {
	row, err := s.solo.RequireWorkflowSession(s.id)
	if err != nil {
		return err
	}
	switch row.Status {
	case models.SoloStatusClosed, models.SoloStatusError:
		_, err = s.solo.Restart(ctx, s.id, s.userID)
	case models.SoloStatusStopped:
		_, err = s.solo.Resume(ctx, s.id, s.userID)
	default:
	}
	return workflowSessionAdmissionError(err)
}

func workflowSessionAdmissionError(err error) error {
	if errors.Is(err, sandboxapi.ErrCapacity) {
		return engineapi.ErrSessionCapacity
	}
	return err
}

// workflowArtifactWriter stamps the MCP write using the active receipt. Human
// uploads use the regular Artifact API and never acquire Agent provenance.
type workflowArtifactWriter struct {
	artifactapi.Service
	active   func(context.Context, string) (models.WorkflowTurnScope, bool, error)
	expect   func(context.Context, models.WorkflowTurnScope, string) error
	sessions *solo.Records
	host     *mcp.Host
}

// Agent deliveries require a live turn. The engine writes system artifacts
// such as run_error.json after that turn has already settled.
func (w *workflowArtifactWriter) stores() (agent, engine mcp.WorkflowStore) {
	return mcp.NewArtifactStore(w), mcp.NewArtifactStore(w.Service)
}

func completionDigest(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func (w *workflowArtifactWriter) Save(ctx context.Context, runID, nodeID, name, kind, content string) (string, error) {
	scope, err := w.deliveryScope(ctx, runID)
	if err != nil {
		return "", err
	}
	if scope.TurnID != "" {
		if name == mcp.NodeOutcomeArtifactName {
			mark, recorded := w.host.PeekOutcome(runID, scope.NodeID)
			if !recorded || mcp.OutcomeJSON(mark) != content || w.expect == nil {
				return "", prompts.NewError(prompts.McpOutcomeNotAccepted, nil)
			}
			if err := w.expect(ctx, scope, completionDigest(content)); err != nil {
				return "", err
			}
		}
		return w.Service.Save(scope.WithContext(ctx), runID, nodeID, name, kind, content)
	}
	return w.Service.Save(ctx, runID, nodeID, name, kind, content)
}

func (w *workflowArtifactWriter) deliveryScope(ctx context.Context, runID string) (models.WorkflowTurnScope, error) {
	scope, active, err := w.active(ctx, runID)
	if err != nil || active {
		return scope, err
	}
	session, err := w.sessions.WorkflowSession(ctx, runID)
	if err != nil {
		return scope, err
	}
	if session != nil {
		return scope, prompts.NewError(prompts.StatusTurnStopped, nil)
	}
	return scope, nil
}

func (w *workflowArtifactWriter) workflowHasPreviewScope(runID string) bool {
	_, active, err := w.active(context.Background(), runID)
	return err == nil && active
}

func (w *workflowArtifactWriter) fileScope(ctx context.Context, runID, nodeID string) (context.Context, error) {
	scope, err := w.deliveryScope(ctx, runID)
	if err != nil || scope.TurnID == "" {
		return ctx, err
	}
	if scope.NodeID != nodeID {
		return ctx, prompts.NewError(prompts.StatusTurnStopped, nil)
	}
	return scope.WithContext(ctx), nil
}

func (w *workflowArtifactWriter) fileTurn(runID, nodeID string, currentSoloTurn func(string, string) (artifact.Turn, error)) (artifact.Turn, error) {
	scope, err := w.deliveryScope(context.Background(), runID)
	if err != nil {
		return artifact.Turn{}, err
	}
	if scope.TurnID == "" || scope.NodeID != nodeID {
		return artifact.Turn{}, prompts.NewError(prompts.StatusTurnStopped, nil)
	}
	turn, err := currentSoloTurn(runID, models.SoloNodeID)
	if err == nil && turn.TurnID != scope.TurnID {
		err = prompts.NewError(prompts.StatusTurnStopped, nil)
	}
	turn.StateRunID = scope.StateRunID
	return turn, err
}

type workflowMCP struct {
	*mcp.Host
	completion func(context.Context, string) (bool, bool, error)
	sessions   *solo.Records
}

func (m workflowMCP) BeginWorkflowTurn(runID, nodeID string, caps *models.AgentCapabilities, language lang.Tag, allowCompletion bool) {
	// Reset the in-memory mark before a new delivery without touching the
	// earlier turn's committed artifact revision.
	m.TakeOutcome(runID, nodeID)
	m.SetActiveNode(runID, nodeID, caps, language)
	m.SetOutcomeAllowed(runID, allowCompletion)
}

func (m workflowMCP) EndWorkflowTurn(runID string) { m.SetOutcomeAllowed(runID, false) }

func (m workflowMCP) OutcomePermission(runID string) (allowed, owned bool) {
	ctx := context.Background()
	allowed, active, err := m.completion(ctx, runID)
	if err != nil || active {
		return err == nil && allowed, true
	}
	row, err := m.sessions.WorkflowSession(ctx, runID)
	return false, err != nil || row != nil
}
