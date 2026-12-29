package conversationops

import "encoding/json"

// A 6.0 RC1 queue may contain a user message already written to history
// before its first dispatch. Keep that information in the stored payload
// across ownership changes, including an explicitly empty context ID.
// New admissions never set it. Dispatched clears it before contacting the agent.
type turnFields Turn

type storedTurn struct {
	*turnFields
	RecordedContext *string `json:"HandoffContextID,omitempty"`
}

func (q *Turn) UnmarshalJSON(data []byte) error {
	payload := storedTurn{turnFields: (*turnFields)(q)}
	if err := json.Unmarshal(data, &payload); err != nil {
		return err
	}
	q.recordedContext = payload.RecordedContext
	return nil
}

func (q Turn) MarshalJSON() ([]byte, error) {
	return json.Marshal(storedTurn{turnFields: (*turnFields)(&q), RecordedContext: q.recordedContext})
}

// RecordedInput returns the immutable identity of a previously saved user row.
func (q *Turn) RecordedInput() (SavedTurn, bool) {
	if q.recordedContext == nil {
		return SavedTurn{}, false
	}
	return SavedTurn{ID: q.ID, ContextID: *q.recordedContext}, true
}
