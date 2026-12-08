package api

// AgentLanguageScope identifies the Agent language owner for a resident.
type AgentLanguageScope struct {
	Solo     bool
	ThreadID string
	RunID    string
	NodeID   string
}
