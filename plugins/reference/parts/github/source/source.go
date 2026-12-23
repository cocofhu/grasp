package source

import (
	"context"

	"github.com/cocofhu/grasp/plugins/reference/api"
)

func IssueOrPull(actions api.Actions) api.Entry {
	display := actions.DisplayReference
	actions.DisplayReference = func(ctx context.Context, req api.DisplayRequest) api.Display {
		result := display(ctx, req)
		result.GitHubGuide = true
		return result
	}
	return api.Entry{Lane: api.LaneGitHub, Source: actions, Key: api.GitHubKey}
}

func Discussion(actions api.Actions) api.Entry {
	return api.Entry{Lane: api.LaneDiscussion, Source: actions, Key: api.DiscussionKey}
}
