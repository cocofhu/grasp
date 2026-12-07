package output

import (
	"context"
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

func New() api.Provider {
	return api.Provider{Spec: api.Spec{Type: models.NodeTypeOutput, Exec: api.ExecOutput}, Execute: execute}
}

func resolveOutputResults(cfg map[string]any) []string {
	raw, _ := cfg["results"].([]any)
	var out []string
	for _, item := range raw {
		if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func execute(ctx context.Context, visit api.Visit) {
	templates := resolveOutputResults(visit.Config)
	cards := make([]map[string]any, 0, len(templates))
	for _, tmpl := range templates {
		card, include := visit.OutputCard(ctx, len(cards)+1, tmpl)
		if !include {
			continue
		}
		cards = append(cards, card)
	}
	outputs := map[string]any{
		"outputCards": cards,
		"results":     templates,
	}
	visit.Complete(ctx, api.Result{Markdown: prompts.Text(visit.Language(ctx), prompts.OutputComplete, nil), Outputs: outputs})
}
