package input

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

func New() api.Provider {
	return api.Provider{Spec: api.Spec{Type: models.NodeTypeInput, Exec: api.ExecInput}, Execute: execute}
}

func execute(ctx context.Context, visit api.Visit) {
	out := map[string]any{"validated": true}
	for k, v := range visit.Vars {
		out[k] = v
	}
	visit.Complete(ctx, api.Result{Markdown: prompts.Text(visit.Language(ctx), prompts.NodeInputValidated, nil), Outputs: out})
}
