package api

import conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"

// CancelInput identifies one stop intent across transports and retries.
type CancelInput struct {
	TurnID    string `json:"turnId"`
	ControlID string `json:"controlId"`
}

// CancelResult records the state at the decision. Active acknowledges a
// stop request; only the worker can publish its eventual terminal status.
type CancelResult struct {
	CancelInput
	OK    bool                      `json:"ok"`
	State conversationapi.TurnState `json:"state"`
}
