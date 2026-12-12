package sessionexec

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

type Reply struct {
	NodeID, ClientID string
	Input            models.CompositeText
	Annotations      []models.ReactAnnotation
	Confirm, Abort   bool
}

const pendingReplyLimit = 16

// Reply saves the user request before waking the dispatcher. A confirm seals
// the visit's queue until the agent has finished the wrap-up turn.
func (e Engine) Reply(ctx context.Context, id string, reply Reply) error {
	before, visit, err := e.Records.Read(ctx, id)
	if err != nil {
		return err
	}
	node := before.Graph.FindNode(reply.NodeID)
	if node == nil || !node.Caps.Clarify() {
		return prompts.NewError(prompts.SessionFlowVisitChanged, nil)
	}
	var instruction string
	if len(before.SessionFlow.Turns) == 0 {
		prompt, err := e.Prepare(before, node)
		if err != nil {
			return err
		}
		instruction = prompt.Text
	}
	if reply.Confirm {
		instruction = prompts.Text(node.EffectiveLanguage(), prompts.SessionFlowConfirm, nil)
	}
	run, changed, err := e.Records.Edit(ctx, id, func(r *models.Run, v *models.StateRun) (bool, error) {
		if v.ID != visit.ID || !canReply(r, v, node) {
			return false, prompts.NewError(prompts.SessionFlowVisitChanged, nil)
		}
		command := makeReply(v.ID, len(r.SessionFlow.Turns), reply, instruction)
		return enqueueReply(r, v, command)
	})
	if err == nil && changed {
		e.publish(run)
	}
	return err
}

func canReply(run *models.Run, visit *models.StateRun, node *models.Node) bool {
	flow := run.SessionFlow
	return !run.Status.IsTerminal() && visit.ID != 0 && visit.NodeID == node.ID && flow.AgentReady &&
		node.Caps.Clarify()
}

func makeReply(visitID uint, index int, reply Reply, instruction string) models.RunSessionTurn {
	key := reply.ClientID
	if key == "" {
		key = uuid.NewString()
	}
	kind := models.RunSessionTurnReply
	if reply.Confirm {
		key = fmt.Sprintf("confirm-%d", index)
		kind = models.RunSessionTurnConfirm
	}
	return models.RunSessionTurn{
		RequestID: fmt.Sprintf("visit-%d-user-%s", visitID, key),
		Kind:      kind, Input: &reply.Input, Annotations: reply.Annotations,
		Instruction: instruction, Abort: reply.Confirm && reply.Abort,
	}
}

func enqueueReply(run *models.Run, visit *models.StateRun, command models.RunSessionTurn) (bool, error) {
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
			if command.Kind == models.RunSessionTurnConfirm {
				return false, nil
			}
			return false, prompts.NewError(prompts.SessionFlowConfirming, nil)
		}
		pending++
	}
	if pending >= pendingReplyLimit {
		return false, prompts.NewError(prompts.SessionFlowQueueFull, nil)
	}
	if len(flow.Turns) != 0 && command.Kind == models.RunSessionTurnReply {
		command.Instruction = ""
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
	run, changed, err := e.Records.Edit(ctx, id, func(r *models.Run, v *models.StateRun) (bool, error) {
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
		r.SessionFlow.CloseQueued = r.SessionID != ""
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
	if run.SessionFlow.CloseQueued {
		return e.CloseCancelled(ctx, run)
	}
	return nil
}

// Retry puts a failed or cancelled run back into admission at a fresh visit.
func (e Engine) Retry(ctx context.Context, id, nodeID string) error {
	run, changed, err := e.Records.Edit(ctx, id, func(r *models.Run, _ *models.StateRun) (bool, error) {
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
		flow.Reopen = r.SessionID != ""
		resetVisit(flow, nodeID)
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
	session, err := e.Sessions.Get(ctx, run.SessionID)
	if err != nil {
		return err
	}
	if err := session.Close(ctx); err != nil {
		return err
	}
	_, _, err = e.Records.Edit(ctx, run.ID, func(r *models.Run, _ *models.StateRun) (bool, error) {
		if !r.SessionFlow.CloseQueued || r.SessionID != run.SessionID {
			return false, nil
		}
		r.SessionFlow.CloseQueued = false
		return true, nil
	})
	return err
}
