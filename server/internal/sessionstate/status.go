// Package sessionstate defines the lifecycle shared by a conversation and its persisted row.
package sessionstate

// Status records the current availability of a conversation.
//
//grasp:enum
type Status string

const (
	Starting Status = "starting"
	Running  Status = "running"
	Closed   Status = "closed"
	Error    Status = "error"
	// Stopping revokes this chat's grants while its worker is released.
	// Stopped chats can resume without disturbing the rest of the project.
	Stopping Status = "stopping"
	Stopped  Status = "stopped"
)
