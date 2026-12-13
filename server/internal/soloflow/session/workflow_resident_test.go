package session

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lifecycle"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/soloflow"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"
)

func TestWorkflowResidentGoneThenRestart(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, sbx, _, _ := newSoloFixture(t, port, 3)
	chat := newGateChat(false)
	solo.SetChatterForTest(chat)
	row := openReadyWorkflow(t, solo, "lost-resident")
	ctx := t.Context()
	if err := sbx.CancelSandbox(ctx, row.SandboxID); err != nil {
		t.Fatal(err)
	}
	input := workflowMessage(row, "after-loss")
	check := func(err error) {
		t.Helper()
		var coded *apperr.Error
		if !errors.As(err, &coded) || coded.Code != apperr.SessionError {
			t.Fatalf("expected unavailable session, got %v", err)
		}
	}
	check(solo.UseWorkflowAgent(ctx, row.ID, row.AgentName))
	_, err := solo.SubmitWorkflow(ctx, row.ID, input)
	check(err)
	if _, err := solo.Restart(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "replacement resident", func() bool {
		current, err := solo.Load(row.ID)
		return err == nil && current.Status == models.SoloStatusRunning && current.SandboxID != 0 && current.SandboxID != row.SandboxID
	})
	if err := solo.UseWorkflowAgent(ctx, row.ID, row.AgentName); err != nil {
		t.Fatal(err)
	}
	turn := submitWorkflowTestTurn(t, solo, row.ID, input)
	waitForWorkflowStatus(t, solo, row.ID, turn, models.WorkflowTurnSucceeded)
	if submitWorkflowTestTurn(t, solo, row.ID, input) != turn || len(chat.snapshot()) != 1 {
		t.Fatal("expected one delivery in the original session")
	}
}

func TestWorkflowDeletionReleasesLiveResident(t *testing.T) {
	for _, target := range []string{"run", "workflow"} {
		t.Run(target, func(t *testing.T) {
			acp, port := fakeACPServer(t)
			defer acp.Close()
			solo, sbx, fg, db := newSoloFixture(t, port, 3)
			row := openReadyWorkflow(t, solo, "completed-with-resident")
			const wf = "live-delete"
			if err := db.Create(&workflowtest.Definition{ID: wf, Name: wf, Version: 1, PublishedVersion: 1}).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&models.Run{ID: *row.RunID}).Updates(map[string]any{
				"workflow_id": wf, "session_id": row.ID, "execution_version": models.RunExecutionSession, "status": models.RunStatusCompleted,
			}).Error; err != nil {
				t.Fatal(err)
			}
			box, err := sbx.Get(row.SandboxID)
			if err != nil || !fg.Has(box.Name) || box.RunID != *row.RunID {
				t.Fatalf("expected an online workflow sandbox, got %v", err)
			}
			fg.SetLogs(box.Name, "synthetic tail")
			if err := db.Create(&models.SandboxLog{Name: box.Name, RunID: *row.RunID, Content: "old archive"}).Error; err != nil {
				t.Fatal(err)
			}
			cleanup := lifecycle.WithSessionCleanup(soloflow.WorkflowTurnDeletion(db), WorkflowSessionDeletion(db), sbx.CancelSandbox)
			if target == "run" {
				err = lifecycle.NewRunService(db, cleanup).Delete(*row.RunID)
			} else {
				err = workflowtest.NewSessionRemoval(db, cleanup).RemoveWorkflow(t.Context(), wf)
			}
			if err != nil || fg.Has(box.Name) {
				t.Fatalf("delete error=%v resident still live=%v", err, fg.Has(box.Name))
			}
			for _, model := range []any{&models.Sandbox{}, &models.SandboxLog{}, &models.SoloSession{}} {
				var count int64
				if err := db.Model(model).Where("run_id = ?", *row.RunID).Count(&count).Error; err != nil || count != 0 {
					t.Fatalf("unexpected %T rows=%d err=%v", model, count, err)
				}
			}
		})
	}
}

func TestWorkflowDeletionAfterSessionCloseRemovesOnlyOwnLogs(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, sbx, fg, db := newSoloFixture(t, port, 3)
	ctx := t.Context()
	const target = "closed-workflow"
	for _, wf := range []string{target, "other-workflow"} {
		row := openReadyWorkflow(t, solo, "run-"+wf)
		if err := db.Create(&workflowtest.Definition{ID: wf, Name: wf, Version: 1, PublishedVersion: 1}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&models.Run{ID: *row.RunID}).Updates(map[string]any{
			"workflow_id": wf, "session_id": row.ID, "execution_version": models.RunExecutionSession, "status": models.RunStatusCompleted,
		}).Error; err != nil {
			t.Fatal(err)
		}
		box, err := sbx.Get(row.SandboxID)
		if err != nil {
			t.Fatal(err)
		}
		fg.SetLogs(box.Name, "archived "+wf)
		if err := solo.CloseWorkflow(ctx, row.ID); err != nil {
			t.Fatal(err)
		}
		if fg.Has(box.Name) {
			t.Fatalf("sandbox still online for %s", wf)
		}
	}
	check := func(wf string, want int64) {
		t.Helper()
		var n int64
		if err := db.Model(&models.SandboxLog{}).Where("run_id = ?", "run-"+wf).Count(&n).Error; err != nil || n != want {
			t.Fatalf("workflow %s has %d logs, want %d, err=%v", wf, n, want, err)
		}
	}
	check(target, 1)
	check("other-workflow", 1)
	cleanup := lifecycle.WithSessionCleanup(soloflow.WorkflowTurnDeletion(db), WorkflowSessionDeletion(db), sbx.CancelSandbox)
	if err := workflowtest.NewSessionRemoval(db, cleanup).RemoveWorkflow(ctx, target); err != nil {
		t.Fatal(err)
	}
	check(target, 0)
	check("other-workflow", 1)
}
