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
	visit.Agent(ctx)
}
