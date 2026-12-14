package sessionexec

import (
	"net/url"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

const (
	defaultMaxRollbacks = 3
	passOutlet          = "pass"
	failOutlet          = "fail"
)

func trace(run *models.Run, entry models.TraceEntry, at time.Time) {
	entry.At = at.Format(time.RFC3339)
	run.Trace = append(run.Trace, entry)
	run.LastActivityAt = &at
}

func advance(run *models.Run, visit *models.StateRun, node *models.Node, outlet, failure string, rollback bool) {
	now := time.Now()
	flow := run.SessionFlow
	var edge *models.Edge
	if failure == "" && node.Type != models.NodeTypeOutput {
		edge = targetEdge(run.Graph, node.ID, models.EdgeSuccess, outlet)
		if edge == nil {
			failure = prompts.Text(run.Graph.AgreedLanguage(), prompts.GraphSuccessMissing, prompts.Args{"Node": node.ID})
		} else if flow.SuccessSteps >= len(run.Graph.Nodes)-1 {
			// A simple path can use at most N-1 edges, even across restarts.
			edge = nil
			failure = prompts.Text(run.Graph.AgreedLanguage(), prompts.GraphSuccessCycle, nil)
		}
	}
	complete := failure == ""
	visit.Status = models.NodeRunStatusCompleted
	if complete {
		if flow.Completed == nil {
			flow.Completed = make(map[string]bool)
		}
		flow.Completed[node.ID] = true
		run.Progress = float64(len(flow.Completed)) / float64(len(run.Graph.Nodes))
	} else {
		visit.Status = models.NodeRunStatusFailed
		visit.Error = failure
	}
	if visit.StartedAt != nil {
		visit.DurationSec = int(now.Sub(*visit.StartedAt).Seconds())
	}
	trace(run, models.TraceEntry{NodeID: node.ID, Event: models.TraceEventExit, Detail: failure, Iteration: visit.Iteration}, now)
	if rollback && !complete {
		edge = rollbackEdge(run, node, outlet, failure, now)
	}
	if edge == nil {
		status := models.RunStatusCompleted
		if !complete {
			status = models.RunStatusFailed
		}
		endRun(run, status, now)
		return
	}
	trace(run, models.TraceEntry{
		NodeID: node.ID, Event: models.TraceEventTransition, Kind: edge.KindOrDefault(), To: edge.Target, Iteration: visit.Iteration,
	}, now)
	if edge.KindOrDefault() == models.EdgeRollback {
		flow.SuccessSteps = 0
	} else {
		flow.SuccessSteps++
	}
	resetVisit(run, edge.Target)
}

func rollbackEdge(run *models.Run, node *models.Node, outlet, failure string, now time.Time) *models.Edge {
	edge := targetEdge(run.Graph, node.ID, models.EdgeRollback, outlet)
	if edge == nil {
		return nil
	}
	flow := run.SessionFlow
	key := rollbackKey(edge.Source, edge.Target)
	if legacy := edge.Source + ":" + edge.Target; legacy != key && flow.Rollbacks[legacy] > 0 {
		migrateRollbackCounts(run, legacy)
	}
	limit := edge.MaxAttempts
	if limit == 0 {
		limit = defaultMaxRollbacks
	}
	if flow.Rollbacks[key] >= limit {
		return nil
	}
	if flow.Rollbacks == nil {
		flow.Rollbacks = make(map[string]int)
	}
	flow.Rollbacks[key]++
	run.Attempt++
	flow.Handoff = strings.TrimSpace(strings.Join([]string{flow.Handoff, failure}, "\n\n"))
	trace(run, models.TraceEntry{
		NodeID: node.ID, Event: models.TraceEventRollback, Kind: models.EdgeRollback, To: edge.Target,
		Detail: prompts.Text(run.Graph.AgreedLanguage(), prompts.SessionFlowRollback, prompts.Args{"Detail": failure}),
	}, now)
	return edge
}

// Retain the original keys for simple IDs. Escaped pairs contain no
// colon, so they can never collide with an existing persisted key.
func rollbackKey(source, target string) string {
	if !strings.Contains(source, ":") && !strings.Contains(target, ":") {
		return source + ":" + target
	}
	return url.QueryEscape(source) + "/" + url.QueryEscape(target)
}

func migrateRollbackCounts(run *models.Run, legacy string) {
	counts := run.SessionFlow.Rollbacks
	remaining := counts[legacy]
	restored := make(map[string]int)
	// Only the last N matching events belong to the current budget. An
	// explicit retry resets counts but keeps the earlier trace.
	for i := len(run.Trace) - 1; i >= 0 && remaining > 0; i-- {
		event := run.Trace[i]
		if event.Event == models.TraceEventRollback && event.NodeID+":"+event.To == legacy {
			restored[rollbackKey(event.NodeID, event.To)]++
			remaining--
		}
	}
	for _, edge := range run.Graph.Edges {
		if edge.KindOrDefault() == models.EdgeRollback && edge.Source+":"+edge.Target == legacy {
			key := rollbackKey(edge.Source, edge.Target)
			// Charge untraceable uses conservatively to every possible pair.
			counts[key] = restored[key] + remaining
		}
	}
	delete(counts, legacy)
}

func targetEdge(graph models.Graph, nodeID string, kind models.EdgeKind, outlet string) *models.Edge {
	var fallback *models.Edge
	for _, edge := range graph.OutEdges(nodeID) {
		if edge.KindOrDefault() != kind {
			continue
		}
		if edge.SourceHandle == outlet && outlet != "" {
			return &edge
		}
		if edge.SourceHandle == "" && fallback == nil {
			fallback = &edge
		}
	}
	return fallback
}

func resetVisit(run *models.Run, nodeID string) {
	flow := run.SessionFlow
	if len(flow.Turns) != 0 {
		if flow.ControlTurns == nil {
			flow.ControlTurns = make(map[uint][]string)
		}
		var controls []string
		for _, turn := range flow.Turns {
			if turn.IsControl() && turn.Failure == "" {
				controls = append(controls, turn.DeliveryID(run.ID))
			}
		}
		flow.ControlTurns[flow.VisitID] = controls
	}
	flow.VisitID, flow.NodeID = 0, nodeID
	flow.AgentReady = false
	flow.AgentElapsed = 0
	flow.Turns, flow.Products = nil, nil
	flow.Nudges, flow.Retries = 0, 0
}

func endRun(run *models.Run, status models.RunStatus, now time.Time) {
	for i := range run.SessionFlow.Turns {
		clearInput(&run.SessionFlow.Turns[i])
	}
	run.Status = status
	run.LastActivityAt = &now
	if status == models.RunStatusCompleted {
		run.Progress = 1
	}
	if !run.StartedAt.IsZero() {
		run.DurationSec = max(0, int(now.Sub(run.StartedAt).Seconds()))
	}
}
