package grants

// AgentModelMode identifies a model source supported by an Agent coding tool.
//
//grasp:enum
type AgentModelMode string

const (
	AgentModelModePlatform   AgentModelMode = "platform"
	AgentModelModeConnection AgentModelMode = "connection"
)
