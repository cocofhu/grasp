package models

// NodeTurnStatus is the HTTP acknowledgement for a workflow node reply or cancellation.
//
//grasp:enum
type NodeTurnStatus string

const (
	NodeTurnStatusOK       NodeTurnStatus = "ok"
	NodeTurnStatusAccepted NodeTurnStatus = "accepted"
)
