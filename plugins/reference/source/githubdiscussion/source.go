package githubdiscussion

import (
	"github.com/cocofhu/grasp/internal/reference/api"
)

func New(actions api.Actions) api.Entry {
	return api.Entry{Lane: api.DiscussionLane, Source: actions, Key: api.DiscussionKey}
}
