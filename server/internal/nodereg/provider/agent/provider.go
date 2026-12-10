package agent

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg/api"
)

func New() api.Provider {
	return api.Provider{Spec: api.Spec{Type: models.NodeTypeAgent, Exec: api.ExecAgent}, Execute: execute}
}

func execute(ctx context.Context, visit api.Visit) {
	agent := visit.Agent
	if !agent.HasCapabilities(ctx) {
		agent.Missing(ctx)
		return
	}
	if agent.IsClarify(ctx) {
		agent.OpenClarify(ctx)
		return
	}
	// Only a passing first run opens the review. All other outcomes continue
	// through the engine's normal node completion path.
	if agent.RunAutomatic(ctx) && agent.ReviewEnabled(ctx) && agent.JudgeForReview(ctx) {
		agent.EnterReview(ctx)
	}
}
