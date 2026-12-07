package humangate

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

func New() api.Provider {
	return api.Provider{Spec: api.Spec{Type: models.NodeTypeHumanGate, Exec: api.ExecHumanGate}, Execute: execute}
}

func execute(ctx context.Context, visit api.Visit) {
	resolved, err := visit.Gate.Lookup(ctx)
	if err == nil && resolved {
		visit.Complete(ctx, api.Result{
			Markdown: prompts.Text(visit.Language(ctx), prompts.NodeGateResolved, nil),
			Outputs:  map[string]any{"resolved": true},
		})
		return
	}
	if err != nil {
		visit.Gate.Create(ctx)
	}
	visit.Complete(ctx, api.Result{Markdown: prompts.Text(visit.Language(ctx), prompts.NodeGateWaiting, nil), Paused: true})
}
