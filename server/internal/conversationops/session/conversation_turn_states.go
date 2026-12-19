package session

import (
	"context"

	"github.com/cocofhu/grasp/internal/conversation/api"
)

// TurnStates checks acknowledged IDs in one session. Snapshot the FIFO first:
// a turn completing during the read must be seen either there or in storage.
func (s *ConversationService) TurnStates(ctx context.Context, id, user string, ids []string) (map[string]api.TurnState, error) {
	_, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	if s.runtime.ConversationRecoveryPending(id) {
		states := make(map[string]api.TurnState, len(ids))
		for _, key := range ids {
			states[key] = api.TurnUnknown
		}
		return states, nil
	}
	live := make(map[string]api.TurnState)
	if q := s.findQueue(id); q != nil {
		snapshot := q.Snapshot()
		for _, item := range snapshot.Items {
			key, _ := item["id"].(string)
			live[key] = api.TurnQueued
		}
		if key, ok := snapshot.ActiveItem["id"].(string); ok {
			live[key] = api.TurnActive
		}
	}
	states, err := s.SavedTurnStates(ctx, id, ids)
	if err != nil {
		return nil, err
	}
	for key := range states {
		if state, ok := live[key]; ok {
			states[key] = state
		}
	}
	return states, nil
}
