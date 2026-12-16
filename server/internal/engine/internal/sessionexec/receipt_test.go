package sessionexec

import (
	"context"
	"strconv"
	"testing"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

func TestTransferLegacyConfirmationTask(t *testing.T) {
	node := &models.Node{Language: "en"}
	suffix := prompts.Text(node.EffectiveLanguage(), prompts.SessionFlowConfirm, nil)
	for _, task := range []string{"", "original task", "embedded\n\n" + suffix} {
		text := suffix
		if task != "" {
			text = task + "\n\n" + suffix
		}
		turns := []models.RunSessionTurn{
			{Kind: models.RunSessionTurnConfirm, Instruction: text, Settled: true},
			{Kind: models.RunSessionTurnReply},
		}
		retainTask(&turns[0], node)
		passUndeliveredInstruction(turns, node)
		if hasInstruction(turns[0]) || deliveryInstruction(turns[1]) != task {
			t.Fatal("legacy confirmation lost its task or retained permission to complete")
		}
	}
}

func TestTransferTaskToQueuedLegacyConfirmation(t *testing.T) {
	node := &models.Node{Language: "en"}
	suffix := prompts.Text(node.EffectiveLanguage(), prompts.SessionFlowConfirm, nil)
	// An old outbox can contain a confirmation queued behind a reply
	// whose non-delivery is only discovered after an upgrade.
	turns := []models.RunSessionTurn{
		{Kind: models.RunSessionTurnReply, Settled: true, Instruction: "original task",
			InstructionImages: []models.PromptImage{{Ref: "blob:photo"}}},
		{Kind: models.RunSessionTurnConfirm, Instruction: suffix},
	}
	passUndeliveredInstruction(turns, node)
	if hasInstruction(turns[0]) || deliveryInstruction(turns[1]) != "original task\n\n"+suffix ||
		len(turns[1].InstructionImages) != 1 || turns[1].InstructionImages[0].Ref != "blob:photo" {
		t.Fatal("queued confirmation lost the undelivered task or its image")
	}
}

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
