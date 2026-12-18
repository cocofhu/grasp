package acp

import (
	"encoding/json"
	"fmt"

	"github.com/cocofhu/grasp/internal/prompts"
)

// ReplayTurn folds one persisted turn (frames from its prompt_begin through
// prompt_done, as returned by FirstTurnFrames) into a ChatResult with the same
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
	if result.StopReason == stopReasonStuck {
		if result.ErrorText == "" {
			result.appendErrorText(prompts.Text(c.language, prompts.TurnAgentIdle, nil))
		}
		return result, fmt.Errorf("%w: %s", ErrAgentStuck, result.ErrorText)
	}
	if result.StopReason == stopReasonTimeout {
		if result.ErrorText == "" {
			result.appendErrorText(prompts.Text(c.language, prompts.TurnSandboxTimeout, nil))
		}
		if !hasContent(result) {
			return result, fmt.Errorf("%w: %s", ErrSandboxTurnTimeout, result.ErrorText)
		}
	}
	return result, nil
}
