package api

// RouteSelection is the pinned next-turn selection when changing a resident's tool.
type RouteSelection struct {
	ConfigurationID string
	ModelID         string
	ReasoningEffort string
	ServiceTier     string
}
