package acp

import (
	"encoding/json"
	"fmt"
)

// ReplayTurn folds one persisted turn into a ChatResult with the same
// outcome rules as a live turn: a stuck stop is ErrAgentStuck and an empty
// timed-out turn is ErrSandboxTurnTimeout.
func (c *ACPClient) ReplayTurn(frames []json.RawMessage) (*ChatResult, error) {
	result := &ChatResult{language: c.language}
	done := false
	for _, raw := range frames {
		if c.dispatchEventData(raw, result) {
			done = true
		}
	}
	if !done {
		return result, fmt.Errorf("%w: turn has no prompt_done in the event log", ErrConnClosed)
	}
	return c.finishTurn(result)
}
