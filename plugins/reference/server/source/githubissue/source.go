package githubissue

import (
	"context"

	"github.com/cocofhu/grasp/internal/reference/api"
)

func New(actions api.Actions) api.Entry {
	display := actions.DisplayReference
	actions.DisplayReference = func(ctx context.Context, req api.DisplayRequest) api.Display {
		result := display(ctx, req)
		result.GitHubGuide = true
		return result
	}
	return api.Entry{Lane: api.GitHubLane, Source: actions, Key: api.GitHubKey}
}
