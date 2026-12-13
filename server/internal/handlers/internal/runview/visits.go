// Package runview projects persisted runs into the existing HTTP detail view.
package runview

import (
	"maps"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/models"
)

// Visits returns the latest execution per node, the execution history and git details.
func Visits(version models.RunExecutionVersion, states []models.StateRun, projectEvents func([]models.AcpEvent) []models.AcpEvent) (gin.H, map[string][]gin.H, gin.H) {
	// nodeRuns holds each node's LATEST execution (canvas status / default view);
	// nodeExecutions holds the full per-node execution history (oldest→newest)
	// so the UI can offer an execution selector and every past run's output,
	// events, and duration stay traceable after loop-backs / gate revises.
	nodeRuns := gin.H{}
	nodeExecutions := map[string][]gin.H{}
	var git gin.H
	for _, s := range states {
		nr := gin.H{
			"nodeId": s.NodeID, "iteration": s.Iteration, "status": s.Status, "outputMd": s.OutputMd,
			// Keep each execution's *_json conclusion snapshots. The product
			// store has one live row per name and no iteration, so the panel
			// can only show the right visit when this payload still carries
			// that visit's JSON. Log events stay free of those bodies.
			"outputs": maps.Clone(s.Outputs), "varsSnapshot": s.VarsSnapshot, "events": projectEvents(s.Events), "mcpCalls": s.McpCalls, "durationSec": s.DurationSec,
			"mode": stateRunMode(s),
		}
		if version == models.RunExecutionSession {
			nr["visitId"] = s.ID
		}
		if s.TakenOverAt != nil {
			nr["takenOverAt"] = s.TakenOverAt
		}
		if len(s.Files) > 0 {
			nr["files"] = s.Files
		}
		// Nullable usage: omit when nil so clients treat missing as "—" (not 0).
		if s.Usage != nil {
			nr["usage"] = s.Usage
		}
		if s.Execution != nil {
			nr["execution"] = s.Execution
		}
		if s.Error != "" {
			nr["error"] = s.Error
		}
		if s.StartedAt != nil {
			nr["startedAt"] = *s.StartedAt
		}
		nodeRuns[s.NodeID] = nr // states are ordered, so the last row wins = latest
		nodeExecutions[s.NodeID] = append(nodeExecutions[s.NodeID], nr)
		if s.Outputs != nil {
			if sha, ok := s.Outputs["pushed_sha"]; ok {
				git = gin.H{"pushed": true, "pushedSha": sha, "branch": s.Outputs["branch"], "mrUrl": s.Outputs["mr_url"]}
			}
		}
	}

	return nodeRuns, nodeExecutions, git
}

// stateRunMode is the visit's auto|manual mode ("" on old rows = auto).
func stateRunMode(s models.StateRun) models.NodeMode {
	if s.IsManual() {
		return models.NodeModeManual
	}
	return models.NodeModeAuto
}
