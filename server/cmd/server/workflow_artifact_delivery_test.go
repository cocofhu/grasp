package main

import (
	"testing"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/preview"
	"github.com/cocofhu/grasp/internal/preview/previewtest"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/solo"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

func TestWorkflowFileExportRequiresMatchingResidentAndRunningTurn(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	ctx := t.Context()
	runID := "file-export"
	sb := models.Sandbox{RunID: runID, ThreadID: "session", NodeID: models.SoloNodeID, Name: "test", Profile: "reviewer", Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusRunning}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	session := models.SoloSession{ID: sb.ThreadID, UserID: "alice", AgentName: sb.Profile, RunID: &runID, SandboxID: sb.ID, Status: models.SoloStatusRunning}
	if err := db.Create(&session).Error; err != nil {
		t.Fatal(err)
	}
	bridge := solosession.NewSoloService(db, nil, nil, nil)
	turns := newReviewTurns(t, db, runID, session.ID)
	writer := workflowArtifactWriter{active: turns.ActiveScope, sessions: solo.NewRecords(db)}
	if _, err := writer.fileScope(ctx, runID, "review"); err == nil {
		t.Fatal("idle workflow accepted an upload")
	}
	startReviewReceipt(t, turns, chatsession.WorkflowReceipt{ID: "current", SessionID: session.ID, RunID: runID, StateRunID: 42, NodeID: "review"})
	if _, err := writer.fileTurn(runID, "review", bridge.CurrentArtifactTurn); err == nil {
		t.Fatal("a running resident alone was sufficient to send a file")
	}
	active := func(id, node string) (artifact.Turn, error) {
		if id != runID || node != models.SoloNodeID {
			t.Fatalf("wrong session scope: %s / %s", id, node)
		}
		return artifact.Turn{TurnID: "current", SessionID: session.ID, SandboxID: sb.ID}, nil
	}
	if _, err := writer.fileScope(ctx, runID, "previous"); err == nil {
		t.Fatal("wrong node accepted a file")
	}
	if _, err := writer.fileTurn(runID, "review", func(string, string) (artifact.Turn, error) { return artifact.Turn{TurnID: "previous"}, nil }); err == nil {
		t.Fatal("wrong turn accepted a file")
	}
	scoped, err := writer.fileScope(ctx, runID, "review")
	if err != nil {
		t.Fatal(err)
	}
	scope := models.WorkflowTurnScopeFromContext(scoped)
	turn, err := writer.fileTurn(runID, "review", active)
	if err != nil || scope.RunID != runID || turn.TurnID != scope.TurnID || turn.StateRunID != 42 || scope.StateRunID != 42 {
		t.Fatalf("delivery identity: %+v %+v %v", turn, scope, err)
	}
	svc := previewtest.New(db, &sandbox.Manager{}, preview.Options{})
	if _, _, err := svc.OpenArtifactSource(ctx, "other", "review", "report.pdf"); err == nil || err.Error() != "authorized sandbox is not active" {
		t.Fatalf("other resident allowed: %v", err)
	}
	if _, _, err := svc.OpenArtifactSource(ctx, runID, "review", "report.pdf"); err == nil || err.Error() != "no gateway client" {
		t.Fatalf("workflow resident was not selected: %v", err)
	}
	if _, _, err := previewtest.New(db, nil, preview.Options{}).OpenArtifactSource(ctx, runID, "review", "report.pdf"); err == nil {
		t.Fatal("export succeeded without a manager")
	}
}
