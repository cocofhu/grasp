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
	check(solo.UseWorkflowAgent(ctx, row.ID, row.AgentName, row.Language()))
	_, err := solo.SubmitWorkflow(ctx, row.ID, input)
	check(err)
	if _, err := solo.Restart(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "replacement resident", func() bool {
		current, err := solo.Load(row.ID)
		return err == nil && current.Status == models.SoloStatusRunning && current.SandboxID != 0 && current.SandboxID != row.SandboxID
	})
	if err := solo.UseWorkflowAgent(ctx, row.ID, row.AgentName, row.Language()); err != nil {
		t.Fatal(err)
	}
	turn := submitWorkflowTestTurn(t, solo, row.ID, input)
	waitForWorkflowStatus(t, solo, row.ID, turn, models.WorkflowTurnSucceeded)
	if submitWorkflowTestTurn(t, solo, row.ID, input) != turn || len(chat.snapshot()) != 1 {
		t.Fatal("expected one delivery in the original session")
	}
}

func TestWorkflowCloseRetriesFailedWrites(t *testing.T) {
	const (
		closeSession = "UPDATE OF closed_at ON solo_sessions WHEN NEW.closed_at IS NOT NULL"
		markCleanup  = "UPDATE OF cleanup_pending ON sandboxes WHEN NEW.cleanup_pending = 1"
		beginRelease = "UPDATE OF status ON sandboxes WHEN OLD.cleanup_pending = 1"
		failWrite    = "RAISE(ABORT, 'close write failed')"
	)
	for _, tc := range []struct{ name, write, fault string }{
		{"session", closeSession, failWrite},
		{"cleanup", markCleanup, failWrite},
		{"session unchanged", closeSession, "RAISE(IGNORE)"},
		{"cleanup unchanged", markCleanup, "RAISE(IGNORE)"},
		{"release", beginRelease, failWrite},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkWorkflowCloseRetry(t, tc.write, tc.fault, tc.write == beginRelease)
		})
	}
}

func checkWorkflowCloseRetry(t *testing.T, write, fault string, marked bool) {
	t.Helper()
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, sbx, gateway, db := newSoloFixture(t, port, 1)
	row := openReadyWorkflow(t, solo, "retry-close")
	box, err := sbx.Get(row.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TRIGGER reject_close BEFORE " + write + " BEGIN SELECT " + fault + "; END").Error; err != nil {
		t.Fatal(err)
	}
	if err := solo.CloseWorkflow(t.Context(), row.ID); err == nil {
		t.Fatal("acknowledged close while the resident still occupied a slot")
	}
	if !gateway.Has(box.Name) {
		t.Fatal("released the resident without persisting the transition")
	}
	if marked {
		pending, err := sbx.Get(row.SandboxID)
		if err != nil || !pending.CleanupPending || pending.Status != models.SandboxStatusRunning {
			t.Fatalf("expected a live resident marked for cleanup: %+v, %v", pending, err)
		}
		// Model an unchanged write on retry without suppressing the
		// subsequent transition to deleting.
		if err := db.Exec(`CREATE TRIGGER unchanged_cleanup BEFORE UPDATE OF cleanup_pending ON sandboxes
		WHEN OLD.cleanup_pending = 1 AND NEW.status = OLD.status BEGIN SELECT RAISE(IGNORE); END`).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec("DROP TRIGGER reject_close").Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := solo.CloseWorkflow(t.Context(), row.ID); err != nil {
			t.Fatal(err)
		}
	}
	closed, err := solo.Load(row.ID)
	if err != nil || closed.Status != models.SoloStatusClosed || gateway.Has(box.Name) {
		t.Fatalf("close did not converge: %+v, %v", closed, err)
	}
	if capacity, err := sbx.Capacity(); err != nil || capacity.Used != 0 {
		t.Fatalf("cleanup retained capacity: %+v, %v", capacity, err)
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
