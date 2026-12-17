package soloflow

import (
	"encoding/json"
	"testing"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
)

func TestWorkflowRestorePrivateAutomaticPrompt(t *testing.T) {
	row := chatsession.WorkflowReceipt{ID: "turn", SessionID: "session", RunID: "owner", NodeID: "step", StateRunID: 1, Status: models.WorkflowTurnQueued}
	scope := row.Scope()
	in := Turn{ID: row.ID, Workflow: &scope, AllowCompletion: true, Text: "private example", Images: []models.PromptImage{{Ref: "blob:private"}}}
	var err error
	row.Payload, err = json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var runtime Runtime[struct{}]
	got, err := runtime.workflowRestoreInput(t.Context(), row, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text == in.Text || got.Instruction != in.Text || len(got.Images) != 0 || len(got.InstructionImages) != 1 {
		t.Fatal("restored queue exposed instruction data")
	}
}
