package sessionexec

import (
	"context"
	"strconv"
	"testing"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
)

type pollingSession struct {
	api.Session
	batches, singles int
}

func (s *pollingSession) TurnStatuses(_ context.Context, ids []string) (map[string]*api.TurnResult, error) {
	s.batches++
	rows := make(map[string]*api.TurnResult, len(ids))
	for _, id := range ids {
		rows[id] = &api.TurnResult{Status: string(models.WorkflowTurnQueued)}
	}
	rows["15"].Status = string(models.WorkflowTurnSucceeded)
	return rows, nil
}

func (s *pollingSession) Result(_ context.Context, id string) (*api.TurnResult, error) {
	s.singles++
	return &api.TurnResult{Scope: api.TurnScope{TurnID: id}, Reply: &api.TurnReply{Text: "saved"}}, nil
}

func TestBatchOnlyHydratesTerminalReceipt(t *testing.T) {
	ctx := t.Context()
	session := &pollingSession{}
	var turns []models.RunSessionTurn
	for i := range 16 {
		turns = append(turns, models.RunSessionTurn{TurnID: strconv.Itoa(i)})
	}
	read, err := receiptReader(ctx, session, turns)
	if err != nil {
		t.Fatal(err)
	}
	for _, turn := range turns {
		r, err := read(ctx, turn.TurnID)
		if err != nil || r == nil || (turn.TurnID == "15") != (r.Reply != nil) {
			t.Fatalf("receipt %v: %v", r, err)
		}
	}
	if session.batches != 1 || session.singles != 1 {
		t.Fatalf("batches=%d details=%d", session.batches, session.singles)
	}
}
