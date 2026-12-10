package gateshare

import (
	"time"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/models"
)

// PreviewReplyExecution is the execution summary visible to share visitors.
type PreviewReplyExecution struct {
	AgentName       string             `json:"agentName"`
	Backend         clicatalog.Backend `json:"backend"`
	ModelID         string             `json:"modelId,omitempty"`
	ReasoningEffort string             `json:"reasoningEffort,omitempty"`
	StartedAt       string             `json:"startedAt,omitempty"`
}

// PreviewExecution projects the fields shown on a shared reply.
func PreviewExecution(source *models.ChatExecution) *PreviewReplyExecution {
	if source == nil {
		return nil
	}
	out := &PreviewReplyExecution{AgentName: source.AgentName, Backend: source.Backend,
		ModelID: source.ModelID, ReasoningEffort: source.ReasoningEffort}
	if !source.StartedAt.IsZero() {
		out.StartedAt = source.StartedAt.Format(time.RFC3339Nano)
	}
	return out
}
