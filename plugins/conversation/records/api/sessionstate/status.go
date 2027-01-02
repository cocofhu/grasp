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
	// Closing keeps the release intent until the guest acknowledges it.
	Closing Status = "closing"
)

// TitleState tracks which source can still name a conversation.
type TitleState uint8

const (
	TitleFixed TitleState = iota
	TitlePending
	TitleFromPrompt
)
