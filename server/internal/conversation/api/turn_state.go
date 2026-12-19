package api

// TurnState is the observed state of a server-assigned user message ID. A
// missing transcript row alone cannot prove that a queued message was removed.
//
//grasp:enum
type TurnState string

const (
	TurnUnknown TurnState = "unknown" // Recovery has not resolved this queue.

	TurnQueued    TurnState = "queued"
	TurnActive    TurnState = "active"
	TurnRecorded  TurnState = "recorded" // Saved input or file delivery without a final reply.
	TurnSucceeded TurnState = "succeeded"
	TurnFailed    TurnState = "failed"
	TurnStopped   TurnState = "stopped"

	TurnAbsent TurnState = "absent" // No current queue entry or saved row. Not a retry authorization.
)
