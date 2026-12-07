package setvar

import (
	"context"
	"fmt"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

func New() api.Provider {
	return api.Provider{Spec: api.Spec{Type: models.NodeTypeSetVar, Exec: api.ExecSetVar}, Execute: execute}
}

func execute(ctx context.Context, visit api.Visit) {
	assignments, _ := visit.Config["assignments"].([]any)
	for _, a := range assignments {
		m, ok := a.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["var"].(string)
		expr, _ := m["expr"].(string)
		if name == "" {
			continue
		}
		v, err := visit.Evaluate(ctx, expr)
		if err != nil {
			v = expr
		}
		visit.Assign(ctx, name, v)
	}
	snap := map[string]any{}
	for k, v := range visit.Vars {
		snap[k] = v
	}
	visit.Complete(ctx, api.Result{
		Markdown: prompts.Text(visit.Language(ctx), prompts.NodeVarsAssigned, prompts.Args{"Vars": fmt.Sprint(snap)}),
		Outputs:  map[string]any{"vars": snap},
	})
}
