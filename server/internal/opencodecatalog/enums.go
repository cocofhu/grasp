package opencodecatalog

// catalogModelStatus identifies the models.dev statuses excluded by OpenCode defaults.
//
//grasp:enum
type catalogModelStatus string

const (
	catalogStatusDeprecated catalogModelStatus = "deprecated"
	catalogStatusAlpha      catalogModelStatus = "alpha"
)
