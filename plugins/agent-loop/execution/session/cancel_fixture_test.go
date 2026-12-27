package session

import (
	"testing"

	"github.com/google/uuid"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
)

func cancelFixtureTurn(t *testing.T, s *Service, id, user, turn string) error {
	t.Helper()
	_, err := s.Cancel(t.Context(), id, user, conversationopsapi.CancelInput{TurnID: turn, ControlID: uuid.NewString()})
	return err
}

// Capture the turn as a browser would at the time of the first click.
func fixtureTurnID(t *testing.T, s *Service, id string) string {
	t.Helper()
	rows, err := s.runtime.PendingStore().ReadQueue(t.Context(), id, false)
	if err != nil || len(rows) == 0 || !rows[0].Started {
		t.Fatal("missing active fixture turn", err)
	}
	return rows[0].ID
}
