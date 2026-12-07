package githubdiscussion

import (
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/reference/api"
)

func New(actions api.Actions) api.Entry {
	return api.Entry{Lane: conversationwire.DiscussionLane, Source: actions, Key: api.DiscussionKey}
}
