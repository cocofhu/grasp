package api

// SessionBinding identifies the authorized chat incarnation without its credentials.
type SessionBinding struct {
	SessionID, UserID, ProjectID, AgentName, ChatID string
	SandboxID                                       uint
	ChatVersion                                     uint64
}
