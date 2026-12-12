package artifact_test

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

func TestWorkflowFileDeliveryVersionsBelongToTheReply(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	arts := artifact.NewWithFileSave(db, 0, sandboxops.NewArtifactFileSave(db)).Legacy()
	delivery := artifact.NewLegacyDelivery(db, arts, func(context.Context, string, string, string) (io.ReadCloser, string, error) {
		return io.NopCloser(strings.NewReader("%PDF-1.7\nreport")), "workflow-session", nil
	}, sandboxops.NewFileDelivery(db))
	turn := artifact.Turn{SessionID: "workflow-session", TurnID: "workflow-first", StateRunID: 11, Iteration: 1}
	delivery.CurrentTurn = func(string, string) (artifact.Turn, error) { return turn, nil }
	delivery.FileScope = func(ctx context.Context, runID, nodeID string) (context.Context, error) {
		return (models.WorkflowTurnScope{RunID: runID, NodeID: nodeID, StateRunID: turn.StateRunID, TurnID: turn.TurnID}).WithContext(ctx), nil
	}
	for _, step := range []struct {
		id        string
		visit     uint
		iteration int
	}{{"workflow-first", 11, 1}, {"workflow-second", 12, 2}} {
		turn.TurnID, turn.StateRunID, turn.Iteration = step.id, step.visit, step.iteration
		file, err := delivery.SendFile(t.Context(), "workflow-run", "review", "report.pdf", "", "")
		if err != nil || file.Revision != step.iteration {
			t.Fatalf("workflow file version: %+v (%v)", file, err)
		}
		if retry, err := delivery.SendFile(t.Context(), "workflow-run", "review", "report.pdf", "", ""); err != nil || retry != file {
			t.Fatalf("workflow retry: %+v (%v)", retry, err)
		}
		var receipt models.ArtifactDelivery
		if err := db.Take(&receipt, "turn_id = ?", step.id).Error; err != nil || receipt.StateRunID != step.visit {
			t.Fatalf("workflow delivery: %+v (%v)", receipt, err)
		}
		var message models.SoloMessage
		if err := db.Take(&message, "id = ?", "reply:"+step.id).Error; err != nil || len(message.Files) != 1 || message.Files[0] != file {
			t.Fatalf("workflow reply attachment: %+v (%v)", message.Files, err)
		}
	}
	var current models.Artifact
	if err := db.Take(&current, "run_id = ?", "workflow-run").Error; err != nil || current.WorkflowTurnID != "workflow-second" {
		t.Fatalf("latest file owner: %+v (%v)", current, err)
	}
	var first models.ArtifactVersion
	if err := db.Take(&first, "run_id = ?", "workflow-run").Error; err != nil || first.WorkflowTurnID != "workflow-first" {
		t.Fatalf("archived file owner: %+v (%v)", first, err)
	}

	if _, err := delivery.SendExisting(t.Context(), "other-run", "review", current.ID, 1, ""); err == nil {
		t.Fatal("cross-run delivery accepted")
	}
	if _, err := delivery.SendExisting(t.Context(), "workflow-run", "review", current.ID, 3, ""); err == nil {
		t.Fatal("missing version accepted")
	}
	turn.TurnID = "workflow-third"
	turn.StateRunID = 13
	replay, err := delivery.SendExisting(t.Context(), "workflow-run", "review", current.ID, 1, "first report")
	if err != nil || replay.Revision != 1 || replay.Caption != "first report" {
		t.Fatalf("archived version: %+v (%v)", replay, err)
	}
	var receipt models.ArtifactDelivery
	if err := db.Take(&receipt, "turn_id = ?", turn.TurnID).Error; err != nil || receipt.StateRunID != turn.StateRunID {
		t.Fatalf("archived version delivered outside current turn: %+v (%v)", receipt, err)
	}
}
