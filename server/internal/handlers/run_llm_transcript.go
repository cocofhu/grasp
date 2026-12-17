package handlers

import (
	"net/http"

	"github.com/cocofhu/grasp/internal/handlers/internal/workflowchat"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/gin-gonic/gin"
)

// promptPreviewRunes bounds prompt text on payloads that are refetched often
// (run detail, node events). The full text is served by RunLlmTranscript.
const promptPreviewRunes = 300

// previewPromptEvents returns events with every prompt Text cut to a short
// preview. The input slice is never mutated.
func previewPromptEvents(events []models.AcpEvent) []models.AcpEvent {
	var out []models.AcpEvent
	for i, ev := range events {
		if ev.Kind != models.AcpKindPrompt {
			continue
		}
		r := []rune(ev.Text)
		if len(r) <= promptPreviewRunes {
			continue
		}
		if out == nil {
			out = append([]models.AcpEvent(nil), events...)
		}
		out[i].Text = string(r[:promptPreviewRunes])
		out[i].Truncated = true
	}
	if out == nil {
		return events
	}
	return out
}

// RunLlmTranscript returns every node execution of a run (oldest first) with
// its full event log — prompts included — plus the prompts of turns still
// streaming, for the run detail "LLM 过程" view.
func (h *Handlers) RunLlmTranscript(c *gin.Context) {
	runID := c.Param("id")
	run, ok := h.Runs.Get(runID)
	if !ok {
		writeError(c, errRunNotFound)
		return
	}
	states := h.Runs.States(runID)
	if err := workflowchat.LLMEvents(c.Request.Context(), run, states, h.WorkflowTranscript, h.Solo); err != nil {
		writeError(c, err)
		return
	}
	execs := make([]gin.H, 0, len(states))
	for _, s := range states {
		events := s.Events
		ex := gin.H{
			"id": s.ID, "nodeId": s.NodeID, "nodeType": s.NodeType, "iteration": s.Iteration,
			"status": s.Status, "durationSec": s.DurationSec, "events": events, "mcpCalls": s.McpCalls,
		}
		if s.StartedAt != nil {
			ex["startedAt"] = *s.StartedAt
		}
		if s.Usage != nil {
			ex["usage"] = s.Usage
		}
		if len(s.UsageByModel) > 0 {
			ex["usageByModel"] = s.UsageByModel
		}
		if s.Error != "" {
			ex["error"] = s.Error
		}
		execs = append(execs, ex)
	}
	out := gin.H{"executions": execs}
	c.JSON(http.StatusOK, out)
}
