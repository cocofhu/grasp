package branch

import (
	"context"
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

const elseOutlet = "else"

func New() api.Provider {
	return api.Provider{Spec: api.Spec{Type: models.NodeTypeBranch, Exec: api.ExecBranch}, Execute: execute}
}

func execute(ctx context.Context, visit api.Visit) {
	cases, _ := visit.Config["cases"].([]any)
	passes := visit.Guards(ctx)
	for i, ci := range cases {
		m, ok := ci.(map[string]any)
		if !ok || m["id"] == nil {
			continue
		}
		id := strings.TrimSpace(fmt.Sprint(m["id"]))
		when, _ := m["when"].(string)
		if id != "" && passes(when) {
			visit.Complete(ctx, api.Result{
				Markdown: prompts.Text(visit.Language(ctx), prompts.NodeBranchMatched, prompts.Args{"N": i + 1, "Case": id}),
				Outputs:  map[string]any{"matched": id},
				Outlet:   id,
			})
			return
		}
	}
	visit.Complete(ctx, api.Result{
		Markdown: prompts.Text(visit.Language(ctx), prompts.NodeBranchElse, nil),
		Outputs:  map[string]any{"matched": elseOutlet},
		Outlet:   elseOutlet,
	})
}
