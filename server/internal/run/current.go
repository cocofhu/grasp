package run

import (
	"time"

	workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"

	"github.com/cocofhu/grasp/internal/models"
)

// CurrentNode describes the active session visit on the run list and canvas.
type CurrentNode struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Iteration int              `json:"iteration"`
	Kind      CurrentKind      `json:"kind"`
	Mode      models.NodeMode  `json:"mode"`
	State     models.NodeState `json:"state"`
	// Task is the node's task preview; only the run detail sets it (Agent
	// nodes with a non-blank prompt).
	Task string `json:"task,omitempty"`
}

// RunLastActivity is the effective last-activity time of a run: the stamped
// column, else started_at (created_at while still queued).
func RunLastActivity(r models.Run) time.Time {
	if r.LastActivityAt != nil && !r.LastActivityAt.IsZero() {
		return *r.LastActivityAt
	}
	if r.Status == models.RunStatusQueued || r.StartedAt.IsZero() {
		return r.CreatedAt
	}
	return r.StartedAt
}

// CurrentNodes projects persisted visits without a query per run. A session
// cursor identifies the exact visit, including a rollback to the same node.
func (s *Service) CurrentNodes(runs []models.Run) map[string]CurrentNode {
	byID := make(map[string]models.Run)
	ids := make([]string, 0, len(runs))
	for _, r := range runs {
		if r.Status.IsActive() {
			byID[r.ID] = r
			ids = append(ids, r.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var visits []models.StateRun
	s.db.Select("id", "run_id", "node_id", "iteration", "status").Where("run_id IN ? AND status IN ?", ids, []models.NodeRunStatus{models.NodeRunStatusRunning, models.NodeRunStatusWaitingHuman}).Order("id desc").Find(&visits)
	out := make(map[string]CurrentNode)
	for _, v := range visits {
		r := byID[v.RunID]
		if _, ok := out[v.RunID]; ok {
			continue
		}
		if flow := r.SessionFlow; flow != nil && (v.NodeID != flow.NodeID || (flow.VisitID != 0 && flow.VisitID != v.ID)) {
			continue
		}
		n := CurrentNode{ID: v.NodeID, Name: workflowgraph.GraphNodeLabel(r.Graph, v.NodeID), Iteration: v.Iteration, Kind: CurrentKindAgent, Mode: models.NodeModeAuto, State: models.NodeStateRunning}
		if node := r.Graph.FindNode(v.NodeID); node != nil && node.Caps.Clarify() {
			n.Kind = CurrentKindClarify
			n.Mode = models.NodeModeManual
		}
		if v.Status == models.NodeRunStatusWaitingHuman {
			n.State = models.NodeStateWaitingHuman
		} else if n.Kind == CurrentKindClarify && awaitingReply(r.SessionFlow) {
			n.State = models.NodeStateBusy
		}
		out[v.RunID] = n
	}
	return out
}

// A queued input alone does not mean the Agent is generating a reply.
func awaitingReply(flow *models.RunSessionFlow) bool {
	if flow == nil || !flow.AgentReady {
		return false
	}
	for _, turn := range flow.Turns {
		if turn.TurnID != "" && !turn.Settled {
			return true
		}
	}
	return false
}
