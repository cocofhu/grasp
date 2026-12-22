package session

import (
	"context"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
)

// TurnStates checks acknowledged IDs in one session. Snapshot the FIFO first:
// a turn completing during the read must be seen either there or in storage.
func (s *Service) TurnStates(ctx context.Context, id, user string, ids []string) (map[string]conversationapi.TurnState, error) {
	_, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	if s.runtime.ConversationRecoveryPending(id) {
		states := make(map[string]conversationapi.TurnState, len(ids))
		for _, key := range ids {
			states[key] = conversationapi.TurnUnknown
		}
		return states, nil
	}
	pending, err := s.runtime.PendingStore().StartedByID(ctx, id, ids)
	if err != nil {
		return nil, err
	}
	states, err := s.SavedTurnStates(ctx, id, ids)
	if err != nil {
		return nil, err
	}
	for key, started := range pending {
		// A reply can commit between the FIFO and transcript reads.
		if states[key] != conversationapi.TurnAbsent && states[key] != conversationapi.TurnRecorded {
			continue
		}
		states[key] = conversationapi.TurnQueued
		if started {
			states[key] = conversationapi.TurnActive
		}
	}
	return states, nil
}
