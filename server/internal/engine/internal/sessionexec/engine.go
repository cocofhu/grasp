// Package sessionexec drives the durable workflow cursor through the engine's
// session port.
package sessionexec

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Records owns the transaction that edits the run and its current visit.
type Records interface {
	Read(context.Context, string) (models.Run, models.StateRun, error)
	VisitHandoff(context.Context, string, string, int) (string, string, error)
	Edit(context.Context, string, func(context.Context, *models.Run, *models.StateRun) (bool, error)) (models.Run, bool, error)
}

type Product struct {
	Name, OutputKey, JSONKey string
	Required                 bool
	Render                   func(string) string
	Verdict                  func(string) (bool, string)
}

type Engine struct {
	Records     Records
	Sessions    api.Sessions
	LockSession func(string) func()
	Prepare     func(models.Run, *models.Node) (models.CompositeText, error)
	Control     func(models.Run, *models.Node) (string, map[string]any, error)
	Products    func(context.Context, models.Run, *models.Node) ([]Product, error)
	PendingPlan func(context.Context, string) ([]string, error)
	VisitCalls  func(string, string) ([]models.McpCall, func())
	Changed     func(models.Run)
	Terminal    func(models.Run)
	Halted      func() bool
	Retries     int
	HardCap     time.Duration
}

const resultPollInterval = 250 * time.Millisecond

// Compatible matches the graph elements accepted by the editor and launcher.
func Compatible(graph models.Graph) bool { return graph.ValidateElements() == nil }

// Drive runs until it reaches a human wait, a terminal state or shutdown.
// Each step reads the stored cursor. A receipt is always queried by id, even
// when progress events were lost.
func (e Engine) Drive(ctx context.Context, id string) error {
	checked := false
	for ctx.Err() == nil {
		if e.Halted != nil && e.Halted() {
			return context.Canceled
		}
		run, visit, err := e.Records.Read(ctx, id)
		if err != nil {
			return err
		}
		if run.Status != models.RunStatusRunning {
			return nil
		}
		// Validate the frozen snapshot before resuming even a partially
		// executed visit. The graph is immutable for the rest of this drive.
		if !checked {
			if err := run.Graph.ValidateElements(); err != nil {
				return e.failInvalidGraph(ctx, run, visit, err)
			}
			if err := run.Graph.ValidateTransitions(); err != nil {
				return e.failInvalidGraph(ctx, run, visit, err)
			}
			checked = true
		}
		wait, err := e.step(ctx, run, visit)
		if err != nil {
			return err
		}
		if wait {
			poll := time.NewTimer(resultPollInterval)
			select {
			case <-ctx.Done():
				poll.Stop()
			case <-poll.C:
			}
		}
	}
	return ctx.Err()
}

func (e Engine) failInvalidGraph(ctx context.Context, run models.Run, visit models.StateRun, cause error) error {
	return e.withVisit(ctx, run, visit, func(r *models.Run, v *models.StateRun) (bool, error) {
		now := time.Now()
		reason := prompts.StoredFailureText(r.Graph.AgreedLanguage(), cause)
		if v.ID != 0 {
			v.Status, v.Error = models.NodeRunStatusFailed, reason
		}
		trace(r, models.TraceEntry{NodeID: r.SessionFlow.NodeID, Event: models.TraceEventExit, Detail: reason}, now)
		endRun(r, models.RunStatusFailed, now)
		return true, nil
	})
}

func (e Engine) step(ctx context.Context, run models.Run, visit models.StateRun) (bool, error) {
	node := run.Graph.FindNode(run.SessionFlow.NodeID)
	if node == nil {
		return false, fmt.Errorf("session cursor refers to a missing node %q", run.SessionFlow.NodeID)
	}
	if visit.ID == 0 {
		return false, e.withVisit(ctx, run, visit, func(r *models.Run, v *models.StateRun) (bool, error) {
			now := time.Now()
			*v = models.StateRun{
				RunID: r.ID, NodeID: node.ID, NodeType: node.Type, Status: models.NodeRunStatusRunning,
				Attempt: r.Attempt, StartedAt: &now,
			}
			trace(r, models.TraceEntry{NodeID: node.ID, Event: models.TraceEventEnter}, now)
			return true, nil
		})
	}
	if node.Type != models.NodeTypeAgent {
		md, outputs, err := e.Control(run, node)
		if err != nil {
			return false, err
		}
		return false, e.withVisit(ctx, run, visit, func(r *models.Run, v *models.StateRun) (bool, error) {
			v.OutputMd, v.Outputs = md, outputs
			advance(r, v, node, "", "", false)
			return true, nil
		})
	}
	return e.stepAgent(ctx, run, visit, node)
}

// editVisit includes the MCP trace in the same write that closes a visit.
// If the write fails the next settlement can still collect the same calls.
func (e Engine) editVisit(ctx context.Context, id string, apply func(context.Context, *models.Run, *models.StateRun) (bool, error)) (models.Run, bool, error) {
	var ack func()
	run, changed, err := e.Records.Edit(ctx, id, func(tx context.Context, r *models.Run, v *models.StateRun) (bool, error) {
		wasTerminal := v.Status.IsTerminal()
		ok, err := apply(tx, r, v)
		if err == nil && ok && !wasTerminal && v.Status.IsTerminal() && v.ID != 0 && e.VisitCalls != nil {
			calls, done := e.VisitCalls(id, v.NodeID)
			v.McpCalls = append(v.McpCalls, calls...)
			ack = done
		}
		return ok, err
	})
	if err == nil && changed && ack != nil {
		ack()
	}
	return run, changed, err
}

func (e Engine) withVisit(ctx context.Context, before models.Run, visit models.StateRun, apply func(*models.Run, *models.StateRun) (bool, error)) error {
	after, changed, err := e.editVisit(ctx, before.ID, func(_ context.Context, r *models.Run, v *models.StateRun) (bool, error) {
		if r.Status != models.RunStatusRunning || r.SessionFlow.NodeID != before.SessionFlow.NodeID || v.ID != visit.ID {
			return false, nil
		}
		return apply(r, v)
	})
	if err == nil && changed {
		e.publish(after)
		if after.Status.IsTerminal() && e.Terminal != nil {
			e.Terminal(after)
		}
	}
	return err
}

func (e Engine) publish(run models.Run) {
	if e.Changed != nil {
		e.Changed(run)
	}
}

func (e Engine) session(ctx context.Context, run models.Run, node *models.Node) (api.Session, error) {
	if e.Sessions == nil {
		return nil, errors.New("workflow session provider is unavailable")
	}
	if run.SessionID != "" {
		return e.Sessions.Get(ctx, run.SessionID)
	}
	// A cancellation that found no session must fence a late opener.
	defer e.LockSession(run.ID)()
	current, _, err := e.Records.Read(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	if current.Status != models.RunStatusRunning || current.Attempt != run.Attempt {
		return nil, context.Canceled
	}
	spec := api.SessionSpec{
		RunID: run.ID, UserID: run.SessionFlow.Owner, Title: run.Title, AgentName: models.AgentProfile(node.Config),
		Language: run.Graph.LanguageOf(node), Repos: run.Repos,
	}
	if run.LaunchModelSet && node.Caps.Clarify() {
		spec.ConfigurationID, spec.ModelID = run.LaunchConfigurationID, run.LaunchModelID
		spec.ReasoningEffort, spec.ServiceTier = run.LaunchReasoningEffort, run.LaunchServiceTier
	}
	return e.Sessions.Open(ctx, spec)
}
