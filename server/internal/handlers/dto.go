package handlers

import (
	"context"
	"sort"
	"strconv"
	"time"

	runmodule "github.com/cocofhu/grasp/internal/run"

	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/handlers/internal/runview"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/workspace"

	"github.com/gin-gonic/gin"
)

func runTagsDTO(tags []string) []string {
	if len(tags) == 0 {
		return []string{}
	}
	out := make([]string, len(tags))
	copy(out, tags)
	return out
}

// effectiveRunDuration reports a run's elapsed seconds for display. In-flight
// runs (running / waiting_human) tick live from their start; terminal runs use
// the duration stamped at finish(). This keeps the 耗时 column honest instead of
// showing 00:00 for a run that clearly took time.
func effectiveRunDuration(r models.Run) int {
	if !r.Status.IsTerminal() && !r.StartedAt.IsZero() {
		return int(time.Since(r.StartedAt).Seconds())
	}
	return r.DurationSec
}

// workflowDTO shapes a workflow for the frontend. nodes/edges stay the latest
// saved head so the editor is unchanged. When published is the row for
// wf.PublishedVersion, publishedSnapshot carries that version's name,
// description, nodes, and edges for the home page.
func workflowDTO(wf workflowapi.Definition, published ...*workflowapi.Version) gin.H {
	out := gin.H{
		"id": wf.ID, "name": wf.Name, "description": wf.Description,
		"status": wf.Status(), "version": wf.Version, "publishedVersion": wf.PublishedVersion,
		"defaults":   maskedWorkflowDefaults(wf.Defaults),
		"needsRepo":  wf.NeedsRepo,
		"showOnHome": wf.ShowOnHome,
		"updatedAt":  wf.UpdatedAt, "lastRunAt": wf.LastRunAt,
		"nodes": runview.GraphNodes(wf.Graph, false), "edges": wf.Graph.Edges, "variables": wf.Graph.Variables,
		"language": wf.Graph.Language,
	}
	if snap := runview.PublishedSnapshot(wf, published); snap != nil {
		out["publishedSnapshot"] = snap
	}
	return out
}

func graphDTO(g models.Graph) gin.H {
	return gin.H{
		"nodes": runview.GraphNodes(g, false), "edges": g.Edges, "variables": g.Variables, "language": g.Language,
	}
}

// artifactMetaDTO shapes one artifact's metadata for list/run/inbox responses
// (content is loaded on demand via GET /api/artifacts/:id/content).
func artifactMetaDTO(a api.Artifact) gin.H {
	rev := a.Revision
	if rev < 1 {
		rev = 1
	}
	out := gin.H{
		"id": a.ID, "name": a.Name, "kind": a.Kind, "nodeId": a.NodeID,
		"runId": a.RunID, "workflowId": a.WorkflowID, "workflowName": a.WorkflowName, "sizeBytes": a.SizeBytes,
		"createdAt": a.CreatedAt, "revision": rev,
		"mimeType": a.MimeType, "sha256": a.SHA256,
	}
	if !a.UpdatedAt.IsZero() {
		out["updatedAt"] = a.UpdatedAt
	}
	return out
}

func visitKeyOf(nodeID string, iter int) string {
	if iter < 1 {
		iter = 1
	}
	return nodeID + "#" + strconv.Itoa(iter)
}

// visitTasks returns the task preview of each Agent visit in want (keyed by
// visitKeyOf), the single rule shared by the run
// detail currentNode, the node events endpoint and #850's chain segments:
// engine.SegmentTasks (read-only interpolation of node.config.prompt with
// the visit's vars and the outputs before it, secret vars masked as •••,
// trimmed, 280 runes + "…"). Non-Agent nodes and blank prompts have
// no entry.
func (h *Handlers) visitTasks(r models.Run, states []models.StateRun, want map[string]bool) map[string]string {
	if len(want) == 0 || h.Eng == nil {
		return nil
	}
	// SegmentTasks needs execution order (StateRun id); States is per-node.
	ordered := append([]models.StateRun(nil), states...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	isAgent := func(nodeID string) bool {
		n := r.Graph.FindNode(nodeID)
		return n != nil && n.Type == models.NodeTypeAgent
	}
	byID := h.Eng.SegmentTasks(r, ordered, func(sr models.StateRun) bool {
		return want[visitKeyOf(sr.NodeID, sr.Iteration)] && isAgent(sr.NodeID)
	})
	out := make(map[string]string, len(byID))
	for _, sr := range ordered {
		if t, ok := byID[sr.ID]; ok {
			out[visitKeyOf(sr.NodeID, sr.Iteration)] = t
		}
	}
	return out
}

// latestVisitTask is the task preview of nodeID's latest visit ("" when the
// node never ran, is not an Agent, or has a blank prompt).
func (h *Handlers) latestVisitTask(r models.Run, states []models.StateRun, nodeID string) string {
	iter := 0
	for _, sr := range states {
		if sr.NodeID == nodeID && sr.Iteration > iter {
			iter = sr.Iteration
		}
	}
	if iter == 0 {
		return ""
	}
	k := visitKeyOf(nodeID, iter)
	return h.visitTasks(r, states, map[string]bool{k: true})[k]
}

func runSummaryDTO(r models.Run, currentNodeLabel string) gin.H {
	out := gin.H{
		"id": r.ID, "workflowId": r.WorkflowID, "workflowName": r.WorkflowName,
		"workflowVersion": r.WorkflowVersion,
		"status":          r.Status, "trigger": r.Trigger, "startedAt": r.StartedAt,
		"createdAt":   r.CreatedAt,
		"durationSec": effectiveRunDuration(r), "progress": r.Progress, "branch": r.Branch,
		"title":     r.Title,
		"priority":  models.PriorityLabelOf(r.Priority),
		"tags":      runTagsDTO(r.Tags),
		"keepAlive": r.KeepAlive,
	}
	if currentNodeLabel != "" {
		out["currentNodeLabel"] = currentNodeLabel
	}
	return out
}

// runDetailDTO assembles the full run view (nodeRuns, gate, clarify,
// artifacts, vars, trace, git) in the frontend's Run shape.
func (h *Handlers) runDetailDTO(r models.Run) gin.H {
	states := h.Runs.States(r.ID)
	nodeRuns, nodeExecutions, git := runview.Visits(r.ExecutionVersion, states, previewPromptEvents)

	// vars
	vars := make([]gin.H, 0)
	for _, v := range h.Runs.Variables(r.ID) {
		vars = append(vars, gin.H{"name": v.Name, "type": v.Type, "value": v.Value})
	}

	// artifacts (metadata only — content via /api/artifacts/:id/content)
	arts := make([]gin.H, 0)
	for _, a := range h.Arts.ByRun(context.Background(), r.ID) {
		arts = append(arts, artifactMetaDTO(a))
	}

	out := gin.H{
		"id": r.ID, "workflowId": r.WorkflowID, "workflowName": r.WorkflowName,
		"workflowVersion": r.WorkflowVersion,
		"status":          r.Status, "trigger": r.Trigger, "startedAt": r.StartedAt,
		"durationSec": effectiveRunDuration(r), "progress": r.Progress, "branch": r.Branch,
		"attempt": r.Attempt, "nodeRuns": nodeRuns, "nodeExecutions": nodeExecutions, "artifacts": arts,
		"vars": vars, "trace": r.Trace,
		// Same run-level title as ListRuns (runSummaryDTO). Keep it on the
		// run object.
		"title":      r.Title,
		"priority":   models.PriorityLabelOf(r.Priority),
		"tags":       runTagsDTO(r.Tags),
		"sandboxEnv": workspace.MaskedSandboxEnv(r.SandboxEnv),
		// The graph snapshot this run executed (pinned at start). The run detail
		// canvas renders against this rather than the live workflow definition,
		// so details survive the workflow being edited, re-published, or deleted.
		"nodes": runview.GraphNodes(r.Graph, true), "edges": r.Graph.Edges,
	}
	if git != nil {
		out["git"] = git
	}
	if len(r.Repos) > 0 {
		out["repos"] = r.Repos
	}
	// Lift a Run-level failure reason for any failed run so the Web detail banner
	// (and clients) can read a human message without opening a node. Successful
	// runs omit these fields entirely.
	if r.Status == models.RunStatusFailed && h.Runs != nil {
		info := h.Runs.AggregateRunFailure(r.ID, "")
		reason := info.DisplayReason()
		out["error"] = reason
		out["failedReason"] = reason
		if info.FailedNode != "" {
			out["failedNode"] = info.FailedNode
		}
		if info.NoSandboxLog {
			out["noSandboxLog"] = true
		}
		if info.NeedsCredentials {
			out["failureNeedsCredentials"] = true
		}
		if info.LogSummaryOrRef != "" {
			out["logSummaryOrRef"] = info.LogSummaryOrRef
		}
	}
	// Same derivation as the run list summary (ListRuns).
	out["lastActivityAt"] = runmodule.RunLastActivity(r)
	if cn, ok := h.runCurrentNodes([]models.Run{r})[r.ID]; ok {
		k := visitKeyOf(cn.ID, cn.Iteration)
		cn.Task = h.visitTasks(r, states, map[string]bool{k: true})[k]
		out["currentNode"] = cn
	}
	return out
}

func maskedWorkflowDefaults(d *models.WorkflowDefaults) *models.WorkflowDefaults {
	if d == nil {
		return nil
	}
	cp := *d
	cp.Variables = workspace.MaskedWorkspaceVars(d.Variables)
	return &cp
}
