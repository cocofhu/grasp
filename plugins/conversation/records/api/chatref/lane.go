package chatref

// SearchLane selects the data source of a reference search.
//
//grasp:enum
type SearchLane string

const (
	SearchLaneConversation SearchLane = "conversation"
	SearchLaneGitHub       SearchLane = "github"
	SearchLaneDiscussion   SearchLane = "discussion"
	SearchLaneArtifact     SearchLane = "artifact"
)
