package api

import turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"

// QueueAcknowledged is the existing acknowledgement for a queue edit.
type QueueAcknowledged struct {
	OK bool `json:"ok"`
}

// QueueOrder carries the caller's ordering of waiting turn IDs.
type QueueOrder struct {
	IDs []string `json:"ids"`
}

// QueueSteered reports how the active worker handled the requested turn.
type QueueSteered struct {
	Steer turnqueue.SteerOutcome `json:"steer"`
}
