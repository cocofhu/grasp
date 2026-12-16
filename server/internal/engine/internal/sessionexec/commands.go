package sessionexec

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

type Reply struct {
	NodeID, ClientID string
	VisitID          uint
	Input            models.CompositeText
	Annotations      []models.ReactAnnotation
	Confirm, Abort   bool
	UserConfirmation bool
}

const pendingReplyLimit = 16

// ErrClosePending means cancellation committed but the session still needs
// cleanup. The run's CloseQueued flag remains the durable retry request.
var ErrClosePending = errors.New("cancelled workflow session still needs cleanup")

// Reply saves the user request before waking the dispatcher. A confirm seals
// the visit's queue until the agent has finished the wrap-up turn.
func (e Engine) Reply(ctx context.Context, id string, reply Reply) error {
	before, visit, err := e.Records.Read(ctx, id)
	if err != nil {
		return err
	}
	node := before.Graph.FindNode(reply.NodeID)
	if node == nil || node.Type != models.NodeTypeAgent || (reply.VisitID != 0 && reply.VisitID != visit.ID) {
		return prompts.NewError(prompts.SessionFlowVisitChanged, nil)
	}
	if reply.duplicate(before.SessionFlow, visit.ID) {
		return nil
	}
	if !canReply(&before, &visit, node, reply) {
		return prompts.NewError(prompts.SessionFlowVisitChanged, nil)
	}
	if e.Sessions != nil {
		if err := e.Sessions.ValidateInput(models.AgentProfile(node.Config), api.Turn{Message: reply.Input, Annotations: reply.Annotations}); err != nil {
			return err
		}
	}
	var prompt models.CompositeText
	if node.Caps.Clarify() && needsInstruction(before.SessionFlow.Turns) {
		prompt, err = e.Prepare(before, node)
		if err != nil {
			return err
		}
	}
	run, changed, err := e.Records.Edit(ctx, id, func(tx context.Context, r *models.Run, v *models.StateRun) (bool, error) {
		if v.ID == visit.ID && reply.duplicate(r.SessionFlow, v.ID) {
			return false, nil
		}
		if v.ID != visit.ID || !canReply(r, v, node, reply) {
			return false, prompts.NewError(prompts.SessionFlowVisitChanged, nil)
		}
		if err := e.checkReplyTarget(tx, node, &before, r); err != nil {
			return false, err
		}
		// A concurrent reply may already have claimed the initial instruction.
		if !needsInstruction(r.SessionFlow.Turns) {
			prompt = models.CompositeText{}
		}
		command := makeReply(v.ID, len(r.SessionFlow.Turns), reply, prompt)
		if reply.Confirm {
			command.Confirmation = prompts.Text(node.EffectiveLanguage(), prompts.SessionFlowConfirm, nil)
		}
		changed, err := enqueueReply(r, v, command, reply.ClientID == "")
		if changed {
			passUndeliveredInstruction(r.SessionFlow.Turns, node)
		}
		return changed, err
	})
	if err == nil && changed {
		e.publish(run)
	}
	return err
}

func (reply Reply) duplicate(flow *models.RunSessionFlow, visitID uint) bool {
	return reply.ClientID != "" && findTurn(flow, models.WorkflowReplyRequest(visitID, reply.key(0))) != nil
}

func (reply Reply) key(index int) string {
	if reply.Confirm {
		if reply.ClientID == "" {
			return models.WorkflowConfirmKey(index)
		}
		return "confirm-" + reply.ClientID
	}
	if reply.ClientID == "" {
		return uuid.NewString()
	}
	return reply.ClientID
}

// Check the controlling delivery under the same transaction that appends the
// input. A retry may have replaced the automatic turn within the same visit.
func (e Engine) checkReplyTarget(ctx context.Context, node *models.Node, before, run *models.Run) error {
	if node.Caps.Clarify() {
		return nil
	}
	original, target := automaticTurn(before.SessionFlow), automaticTurn(run.SessionFlow)
	if e.Sessions == nil || original == nil || target == nil || original.RequestID != target.RequestID {
		return prompts.NewError(prompts.SessionFlowVisitChanged, nil)
	}
	open, err := e.Sessions.CanSupplement(ctx, run.SessionID, api.TurnScope{
		RunID: run.ID, StateRunID: run.SessionFlow.VisitID, NodeID: run.SessionFlow.NodeID, TurnID: target.DeliveryID(run.ID),
	})
	if err != nil {
		return err
	}
	if !open {
		return prompts.NewError(prompts.SessionFlowVisitChanged, nil)
	}
	return nil
}

func canReply(run *models.Run, visit *models.StateRun, node *models.Node, reply Reply) bool {
	flow := run.SessionFlow
	if run.Status.IsTerminal() || visit.ID == 0 || visit.NodeID != node.ID || flow.NodeID != node.ID || !flow.AgentReady {
		return false
	}
	if node.Caps.Clarify() {
		// Older clients cannot distinguish repeated visits to the same node.
		return !reply.Confirm || reply.VisitID != 0 || visit.Iteration <= 1
	}
	// Only an active automatic visit may take supplemental input. It never
	// delegates the authority to finish or interrupt the controlling turn.
	if reply.Confirm || reply.Abort || run.Status != models.RunStatusRunning {
		return false
	}
	return automaticTurn(flow) != nil
}

func automaticTurn(flow *models.RunSessionFlow) *models.RunSessionTurn {
	for i := range flow.Turns {
		turn := &flow.Turns[i]
		if turn.Kind == models.RunSessionTurnAutomatic && !turn.Settled && !turn.VerdictPending {
			return turn
		}
	}
	return nil
}

func pendingSupplement(flow *models.RunSessionFlow) bool {
	for _, t := range flow.Turns {
		if t.Kind == models.RunSessionTurnReply && !t.Settled {
			return true
		}
	}
	return false
}

func needsInstruction(turns []models.RunSessionTurn) bool {
	for _, turn := range turns {
		if turn.Failure == "" || hasInstruction(turn) {
			return false
		}
	}
	return true
}

func deliveryInstruction(turn models.RunSessionTurn) string {
	if turn.Instruction == "" || turn.Confirmation == "" {
		return turn.Instruction + turn.Confirmation
	}
	return turn.Instruction + "\n\n" + turn.Confirmation
}

func makeReply(visitID uint, index int, reply Reply, instruction models.CompositeText) models.RunSessionTurn {
	kind := models.RunSessionTurnReply
	if reply.Confirm {
		kind = models.RunSessionTurnConfirm
	}
	return models.RunSessionTurn{
		RequestID: models.WorkflowReplyRequest(visitID, reply.key(index)), UserConfirmation: reply.UserConfirmation,
		Kind: kind, Input: &reply.Input, Annotations: reply.Annotations,
		Instruction: instruction.Text, InstructionImages: instruction.Images, Abort: reply.Confirm && reply.Abort,
	}
}

func enqueueReply(run *models.Run, visit *models.StateRun, command models.RunSessionTurn, unkeyed bool) (bool, error) {
	flow := run.SessionFlow
	pending := 0
	for _, turn := range flow.Turns {
		if turn.RequestID == command.RequestID {
			return false, nil
		}
		if turn.Settled {
			continue
		}
		if turn.Kind == models.RunSessionTurnConfirm {
			// Acknowledge a legacy double click. A different keyed intent
			// cannot be acknowledged unless it is durably recorded.
			if unkeyed && command.Kind == models.RunSessionTurnConfirm {
				return false, nil
			}
			return false, prompts.NewError(prompts.SessionFlowConfirming, nil)
		}
		pending++
	}
	if pending >= pendingReplyLimit {
		return false, prompts.NewError(prompts.SessionFlowQueueFull, nil)
	}
	flow.Turns = append(flow.Turns, command)
	if command.Kind == models.RunSessionTurnConfirm {
		flow.Nudges, flow.Retries = 0, 0
	}
	visit.Error = ""
	if run.Status == models.RunStatusWaitingHuman {
		run.Status, visit.Status = models.RunStatusQueued, models.NodeRunStatusRunning
		now := time.Now()
		trace(run, models.TraceEntry{NodeID: visit.NodeID, Event: models.TraceEventResume, Iteration: visit.Iteration}, now)
	}
	return true, nil
}

func (e Engine) Cancel(ctx context.Context, id string) error {
	run, changed, err := e.editVisit(ctx, id, func(_ context.Context, r *models.Run, v *models.StateRun) (bool, error) {
		if r.Status == models.RunStatusCompleted {
			return false, prompts.NewError(prompts.SessionFlowVisitChanged, nil)
		}
		if r.Status.IsTerminal() {
			return false, nil
		}
		endRun(r, models.RunStatusCancelled, time.Now())
		if v.ID != 0 {
			v.Status = models.NodeRunStatusCancelled
			v.Error = prompts.Text(r.Graph.AgreedLanguage(), prompts.NodeCancelledUnfinished, nil)
		}
		// Open can already own a resident even if the run binding failed.
		r.SessionFlow.CloseQueued = true
		return true, nil
	})
	if err != nil {
		return err
	}
	if changed {
		e.publish(run)
		if e.Terminal != nil {
			e.Terminal(run)
		}
	}
	// A control plane without an attached provider can still accept
	// cancellation. Leave the durable intent for the next recovery scan.
	if run.SessionFlow.CloseQueued && e.Sessions != nil {
		return e.CloseCancelled(ctx, run)
	}
	return nil
}

// Follow the last incoming transition, including through control nodes that
// pass the Agent's handoff unchanged. A retry is not an incoming edge.
func (e Engine) retryHandoff(ctx context.Context, run *models.Run, target string) (string, error) {
	for i := len(run.Trace) - 1; i >= 0; i-- {
		edge := run.Trace[i]
		if edge.Event != models.TraceEventTransition || edge.To != target {
			continue
		}
		source := run.Graph.FindNode(edge.NodeID)
		if source == nil || source.Type != models.NodeTypeAgent {
			target = edge.NodeID
			continue
		}
		text, failure, err := e.Records.VisitHandoff(ctx, run.ID, edge.NodeID, edge.Iteration)
		if edge.Kind == models.EdgeRollback {
			text = strings.TrimSpace(strings.Join([]string{text, failure}, "\n\n"))
		}
		return text, err
	}
	return "", nil
}

// Retry puts a failed or cancelled run back into admission at a fresh visit.
func (e Engine) Retry(ctx context.Context, id, nodeID string) error {
	run, changed, err := e.Records.Edit(ctx, id, func(tx context.Context, r *models.Run, _ *models.StateRun) (bool, error) {
		if r.Status != models.RunStatusFailed && r.Status != models.RunStatusCancelled {
			return false, apperr.New(http.StatusConflict, apperr.ResumeStatusInvalid, "a run in status "+string(r.Status)+" cannot be resumed", map[string]any{"status": string(r.Status)})
		}
		flow := r.SessionFlow
		if flow.CloseQueued {
			return false, prompts.NewError(prompts.SessionFlowCleanup, nil)
		}
		if nodeID == "" {
			nodeID = flow.NodeID
		}
		if nodeID == "" {
			return false, apperr.New(http.StatusConflict, apperr.ResumeNoHistory, "the run has no node history to resume from", nil)
		}
		if r.Graph.FindNode(nodeID) == nil {
			return false, apperr.New(http.StatusBadRequest, apperr.ResumeNodeMissing, "node "+nodeID+" is not in this run's graph", map[string]any{"node": nodeID})
		}
		handoff, err := e.retryHandoff(tx, r, nodeID)
		if err != nil {
			return false, err
		}
		flow.Handoff = handoff
		flow.Reopen = r.SessionID != ""
		// Only an explicit retry after a terminal result grants a fresh
		// rollback budget. Automatic retries and recovery keep the counters.
		flow.Rollbacks = nil
		flow.SuccessSteps = 0
		resetVisit(r, nodeID)
		r.Status = models.RunStatusQueued
		r.Attempt++
		trace(r, models.TraceEntry{NodeID: nodeID, Event: models.TraceEventResume}, time.Now())
		return true, nil
	})
	if err == nil && changed {
		e.publish(run)
	}
	return err
}

func (e Engine) CloseCancelled(ctx context.Context, run models.Run) error {
	defer e.LockSession(run.ID)()
	current, _, err := e.Records.Read(ctx, run.ID)
	if err != nil || current.Status != models.RunStatusCancelled || !current.SessionFlow.CloseQueued {
		return err
	}
	var session api.Session
	if current.SessionID == "" {
		session, err = e.Sessions.ByRun(ctx, run.ID)
	} else {
		session, err = e.Sessions.Get(ctx, current.SessionID)
	}
	if err != nil {
		return err
	}
	if session != nil {
		if err := session.Close(ctx); err != nil {
			return errors.Join(ErrClosePending, err)
		}
	}
	_, _, err = e.Records.Edit(ctx, run.ID, func(_ context.Context, r *models.Run, _ *models.StateRun) (bool, error) {
		if !r.SessionFlow.CloseQueued || r.Status != models.RunStatusCancelled {
			return false, nil
		}
		if session != nil {
			r.SessionID = session.ID()
		}
		r.SessionFlow.CloseQueued = false
		return true, nil
	})
	return err
}
