package session

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/soloflow"
	flowapi "github.com/cocofhu/grasp/internal/soloflow/api"
)

type WorkflowTools interface {
	BeginWorkflowTurn(string, string, *models.AgentCapabilities, lang.Tag, bool)
	EndWorkflowTurn(string)
	TakePendingQuestions(string, string) []models.ReactQuestion
	TakePendingForms(string, string) []models.ReactForm
}

func (s *SoloService) SetWorkflowTools(tools WorkflowTools) {
	s.workflowTools = tools
}

func (s *SoloService) lockWorkflowSession(runID string) func() {
	key := sha256.Sum256([]byte(runID))
	mu := &s.workflowLocks[int(key[0])%len(s.workflowLocks)]
	mu.Lock()
	return mu.Unlock
}

// WorkflowOwner returns the saved run link and owner of a workflow session.
func (s *SoloService) WorkflowOwner(id string) (runID, username string, err error) {
	row, err := s.Load(id)
	if err != nil || row.RunID == nil {
		return "", "", err
	}
	return *row.RunID, row.UserID, nil
}

// OpenWorkflow returns the same session for every opener of a run. The
// durable association precedes sandbox admission and survives a failed start.
func (s *SoloService) OpenWorkflow(ctx context.Context, in flowapi.WorkflowOpen) (string, error) {
	if in.RunID == "" || in.UserID == "" || s.sbx == nil || s.agents == nil {
		return "", errors.New("workflow session is missing its owner, run or sandbox service")
	}
	unlock := s.lockWorkflowSession(in.RunID)
	defer unlock()
	row, err := s.WorkflowSession(ctx, in.RunID)
	if err != nil {
		return "", err
	}
	if row == nil {
		row, err = s.createWorkflowSession(ctx, in)
		if err != nil {
			return "", err
		}
	}
	if row.UserID != in.UserID {
		return "", errors.New("workflow session belongs to another owner")
	}
	if row.SandboxID == 0 && row.Status == models.SoloStatusStarting {
		if err := s.openSandbox(ctx, row); err != nil {
			return "", err
		}
	}
	return row.ID, nil
}

func (s *SoloService) createWorkflowSession(ctx context.Context, in flowapi.WorkflowOpen) (*models.SoloSession, error) {
	agentName := strings.TrimSpace(in.AgentName)
	agent, ok := s.agents.Get(agentName)
	if !ok {
		return nil, agentNotFound(agentName)
	}
	if s.sbx.EffectiveAgent(agent).AcpBackend == modelrouting.BackendUnset {
		return nil, soloErrParams(http.StatusBadRequest, apperr.AgentNoBackend, "agent %q has no coding CLI configured",
			map[string]any{"agent": agentName}, agentName)
	}
	row, err := s.openingSession(in.UserID, SoloCreateInput{
		AgentName: agentName, Title: in.Title,
		InitialModelID: in.ModelID, InitialConfigurationID: in.ConfigurationID,
		ReasoningEffort: in.ReasoningEffort, ServiceTier: in.ServiceTier,
	}, agent, in.Repos)
	if err != nil {
		return nil, err
	}
	row.RunID = &in.RunID
	if in.Language != "" {
		row.AgentLanguage = string(lang.OrDefault(in.Language))
	}
	return s.OpenWorkflowSession(ctx, row)
}

// RequireWorkflowSession checks that the provider is operating on a workflow
// session. Its caller has already checked access to the owning run.
func (s *SoloService) RequireWorkflowSession(id string) (*models.SoloSession, error) {
	row, err := s.Load(id)
	if err != nil {
		return nil, err
	}
	if row.RunID == nil {
		return nil, errors.New("session has no owning workflow")
	}
	return row, nil
}

// ValidateWorkflowInput checks a new request without admitting it to either queue.
func (s *SoloService) ValidateWorkflowInput(agent string, in flowapi.WorkflowInput) error {
	return s.prepareSoloCommand(agent, &soloTurn{
		Text: strings.TrimSpace(in.Message.Text), Images: in.Message.Images,
		References: in.Message.References, Annotations: in.Annotations,
	}, false)
}

// WorkflowTranscript exposes only message ownership, never the queued prompts
// or raw receipts. Both identities are required even for a closed session.
func (s *SoloService) WorkflowTranscript(ctx context.Context, runID, sessionID string) ([]models.WorkflowTurnScope, error) {
	return s.workflowTurns.Transcript(ctx, runID, sessionID)
}

// CanSupplementWorkflow deliberately avoids queue recovery in the run transaction.
func (s *SoloService) CanSupplementWorkflow(ctx context.Context, id string, target models.WorkflowTurnScope) (bool, error) {
	return s.workflowTurns.CanSupplement(ctx, id, target)
}

// SubmittedWorkflowID only looks up an existing receipt, even after a lost acknowledgement.
func (s *SoloService) SubmittedWorkflowID(ctx context.Context, id, runID, requestID string) (string, error) {
	s.runtime.RetryWorkflowSettlement(id)
	row, err := s.workflowTurns.Find(ctx, id, models.WorkflowDeliveryID(runID, requestID))
	if err != nil || row == nil {
		return "", err
	}
	return row.ID, nil
}

// SubmitWorkflow uses a stable id in the same FIFO as ordinary Solo turns.
// The durable receipt handles retries before and after dispatch.
func (s *SoloService) SubmitWorkflow(ctx context.Context, id string, in flowapi.WorkflowInput) (string, error) {
	if in.RunID == "" || in.StateRunID == 0 || in.NodeID == "" || strings.TrimSpace(in.RequestID) == "" {
		return "", errors.New("workflow turn is missing its run, node execution or request id")
	}
	unlock := s.lockWorkflowSession(in.RunID)
	defer unlock()
	row, err := s.RequireWorkflowSession(id)
	if err != nil {
		return "", err
	}
	if *row.RunID != in.RunID {
		return "", errors.New("workflow turn belongs to another run")
	}
	turnID := models.WorkflowDeliveryID(in.RunID, in.RequestID)
	s.runtime.RetryWorkflowSettlement(id)
	prior, err := s.workflowTurns.Find(ctx, id, turnID)
	if err != nil {
		return "", err
	}
	if prior != nil {
		if prior.StateRunID != in.StateRunID || prior.NodeID != in.NodeID {
			return "", errors.New("workflow request id already names a different execution")
		}
		return turnID, nil
	}
	busy, err := s.workflowTurns.HasOtherVisit(ctx, id, in.StateRunID)
	if err != nil {
		return "", err
	}
	if busy {
		return "", workflowTurnsBusy()
	}
	q := &soloTurn{
		ClientMessageID: models.WorkflowReplyClientID(in.StateRunID, in.RequestID),
		ID:              turnID, Text: in.Message.Text, Images: in.Message.Images,
		Instruction: in.Instruction, InstructionImages: in.InstructionImages,
		WorkflowCaps: in.Capabilities, WorkflowLang: in.Language,
		AllowCompletion: in.AllowCompletion,
		References:      in.Message.References, Annotations: in.Annotations,
		Workflow: &models.WorkflowTurnScope{RunID: in.RunID, StateRunID: in.StateRunID, NodeID: in.NodeID, TurnID: turnID},
	}
	if _, err := s.sendSoloTurn(row, q, nil); err != nil {
		if !errors.Is(err, soloflow.ErrWorkflowTurnAccepted) {
			return "", err
		}
		saved, readErr := s.workflowTurns.Find(ctx, id, turnID)
		if readErr != nil {
			return "", readErr
		}
		if saved == nil || saved.StateRunID != in.StateRunID || saved.NodeID != in.NodeID {
			return "", errors.New("workflow request id already names a different execution")
		}
	}
	return turnID, nil
}

func (s *SoloService) WorkflowTurn(ctx context.Context, id, turnID string) (*chatsession.WorkflowReceipt, error) {
	s.runtime.RetryWorkflowSettlement(id)
	return s.workflowTurns.Find(ctx, id, turnID)
}

// WorkflowTurnStatuses applies the same deferred recovery as an individual read.
func (s *SoloService) WorkflowTurnStatuses(ctx context.Context, id, runID string, ids []string) ([]chatsession.WorkflowReceipt, error) {
	s.runtime.RetryWorkflowSettlement(id)
	return s.workflowTurns.Statuses(ctx, id, runID, ids)
}

type workflowAgentSwitcher interface {
	UseSoloAgent(context.Context, uint, string, lang.Tag) (bool, error)
}

// UseWorkflowAgent exchanges the Agent only after every accepted delivery
// belonging to the previous visit has settled.
func (s *SoloService) UseWorkflowAgent(ctx context.Context, id, agent string, language lang.Tag) error {
	row, err := s.RequireWorkflowSession(id)
	if err != nil {
		return err
	}
	unlock := s.lockWorkflowSession(*row.RunID)
	defer unlock()
	row, err = s.RequireWorkflowSession(id)
	if err != nil {
		return err
	}
	if err := soloflow.CheckSessionStatus(row.Status); err != nil {
		return err
	}
	if row.AgentName == agent {
		return nil
	}
	unfinished, err := s.workflowTurns.HasUnfinished(ctx, id)
	if err != nil {
		return err
	}
	queue := s.findQueue(id)
	if unfinished || (queue != nil && !queue.Ready()) {
		return workflowTurnsBusy()
	}
	switcher, ok := s.sbx.(workflowAgentSwitcher)
	if !ok || row.SandboxID == 0 {
		return errors.New("workflow Agent switching is unavailable")
	}
	if err := s.sbx.EnsureSoloRunning(ctx, row.SandboxID); err != nil {
		return err
	}
	if err := s.sbx.WaitReady(ctx, row.SandboxID, nil); err != nil {
		return err
	}
	_, err = switcher.UseSoloAgent(ctx, row.SandboxID, agent, language)
	return err
}

func workflowTurnsBusy() error {
	return apperr.New(http.StatusConflict, apperr.SandboxBusy, "workflow session has unfinished turns", nil)
}

func (s *SoloService) CancelWorkflow(ctx context.Context, id string) error {
	row, err := s.RequireWorkflowSession(id)
	if err != nil {
		return err
	}
	unlock := s.lockWorkflowSession(*row.RunID)
	defer unlock()
	return s.cancelWorkflowSession(ctx, id)
}

// CancelWorkflowTurn keeps the rest of the workflow queue when requested.
func (s *SoloService) CancelWorkflowTurn(ctx context.Context, id string, clearQueue bool) error {
	if clearQueue {
		return s.CancelWorkflow(ctx, id)
	}
	if _, err := s.RequireWorkflowSession(id); err != nil {
		return err
	}
	target := models.WorkflowTurnScopeFromContext(ctx)
	if queue := s.findQueue(id); queue != nil {
		if active, ok := queue.Active(); ok && active != nil {
			if target.RunID != "" && (active.Workflow == nil || target.RunID != active.Workflow.RunID || target.NodeID != active.Workflow.NodeID || target.StateRunID != active.Workflow.StateRunID || target.TurnID != "" && target.TurnID != active.ID) {
				return prompts.NewError(prompts.SessionFlowVisitChanged, nil)
			}
			if err := s.workflowTurns.RequestStop(ctx, id, active.ID); err != nil {
				return err
			}
			if queue.CancelActive(active.ID, false) {
				return nil
			}
		}
	}
	if target.TurnID != "" {
		return prompts.NewError(prompts.SessionFlowVisitChanged, nil)
	}
	return nil
}

func (s *SoloService) cancelWorkflowSession(ctx context.Context, id string) error {
	if err := s.runtime.CancelDeferredWorkflow(ctx, id); err != nil {
		return err
	}
	if queue := s.findQueue(id); queue != nil {
		if err := queue.CancelChecked(true); err != nil {
			return err
		}
	}
	// A paused session can still have recovered receipts waiting on disk.
	return s.workflowTurns.DropQueuedSession(ctx, id)
}

func (s *SoloService) CloseWorkflow(ctx context.Context, id string) error {
	row, err := s.RequireWorkflowSession(id)
	if err != nil {
		return err
	}
	unlock := s.lockWorkflowSession(*row.RunID)
	defer unlock()
	if err := s.cancelWorkflowSession(ctx, id); err != nil {
		return err
	}
	_, err = s.Close(ctx, id, row.UserID)
	return err
}
