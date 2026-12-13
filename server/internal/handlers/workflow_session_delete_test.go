package handlers_test

import (
	"errors"
	"net/http"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxops/resident"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
	wc "github.com/cocofhu/grasp/internal/workspacechanges/workspacechangestest"
)

func TestWorkflowSessionDeletionAtomicAndScoped(t *testing.T) {
	for _, scope := range []string{"runs", "workflows"} {
		t.Run(scope, func(t *testing.T) {
			hn, r := workflowDeletionFixture(t)
			id, table := r.ID, "runs"
			if scope == "workflows" {
				id, table = r.WorkflowID, "workflow_defs"
			}
			path := "/api/" + scope + "/" + id
			box := attachWorkflowResident(t, hn, r)
			verifyChanges := seedSessionChanges(t, hn, r.SessionID)
			verify := func(want int64) {
				t.Helper()
				verifyChanges(want)
				assertWorkflowRecords(t, hn, r, box, want)
			}
			inject := true
			reached := false
			if err := hn.db.Callback().Delete().Before("gorm:delete").Register("test:reject_final_delete", func(tx *gorm.DB) {
				if inject && tx.Statement.Table == table {
					reached = true
					_ = tx.AddError(errors.New("reject final delete"))
				}
			}); err != nil {
				t.Fatal(err)
			}
			if w := hn.do(http.MethodDelete, path, nil); w.Code < 400 || !reached {
				t.Fatalf("expected failed final delete, got %d", w.Code)
			}
			verify(1)
			inject = false
			if w := hn.do(http.MethodDelete, path, nil); w.Code != http.StatusOK {
				t.Fatalf("delete status %d", w.Code)
			}
			verify(0)
		})
	}
}

func workflowDeletionFixture(t *testing.T) (*harness, *models.Run) {
	t.Helper()
	hn := newHarness(t)
	const wf = "workflow-delete"
	seedPublishedWorkflow(t, hn, wf)
	r := &models.Run{ID: "target", WorkflowID: wf, Status: models.RunStatusCompleted, ExecutionVersion: models.RunExecutionSession, SessionID: "workflow-session", SessionFlow: &models.RunSessionFlow{Owner: "admin", NodeID: "agent"}}
	other := "unrelated"
	for _, x := range []any{
		r,
		&models.SoloSession{ID: r.SessionID, RunID: &r.ID, UserID: "admin", Status: models.SoloStatusClosed},
		&models.SoloMessage{ID: "message", SessionID: r.SessionID, Role: models.SoloMessageRoleUser, Content: "workflow"},
		&models.WorkflowTurn{ID: "delivery", StateRunID: 1, NodeID: "agent", RunID: r.ID, SessionID: r.SessionID, Status: models.WorkflowTurnSucceeded},
		&models.SoloSession{ID: "personal", UserID: "admin", Status: models.SoloStatusClosed},
		&models.SoloMessage{ID: "separate", SessionID: "personal", Role: models.SoloMessageRoleUser, Content: "personal"},
		&models.SoloSession{ID: "other", UserID: "admin", RunID: &other},
		&models.SoloMessage{ID: "other-message", SessionID: "other", Role: models.SoloMessageRoleUser},
		&models.WorkflowTurn{ID: "other-turn", RunID: other, SessionID: "other", Status: models.WorkflowTurnSucceeded},
	} {
		if err := hn.db.Create(x).Error; err != nil {
			t.Fatal(err)
		}
	}
	return hn, r
}

func attachWorkflowResident(t *testing.T, h *harness, run *models.Run) *models.Sandbox {
	t.Helper()
	box := &models.Sandbox{Name: "active-workspace", RunID: run.ID, ThreadID: run.SessionID, Profile: "fixture",
		Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusRunning}
	if err := h.db.Create(box).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.db.Model(&models.SoloSession{ID: run.SessionID}).Updates(map[string]any{
		"sandbox_id": box.ID, "status": models.SoloStatusRunning,
	}).Error; err != nil {
		t.Fatal(err)
	}
	h.fg.Seed(box.Name)
	return box
}

func seedSessionChanges(t *testing.T, h *harness, session string) func(int64) {
	t.Helper()
	const archive = "4cbd3539-918a-4945-b14f-e00e6aa76658"
	const snapshot = "24fe4e50-7912-423c-a998-59159ec2ef4e"
	for _, id := range []string{session, "personal", "other"} {
		base := &wc.Baseline{OwnerKind: models.WorkspaceChangesSolo, OwnerID: id}
		if id == session {
			base.ArchiveID = archive
		}
		if err := wc.CreateBaseline(h.db, base); err != nil {
			t.Fatal(err)
		}
	}
	if err := wc.CreateSnapshot(h.db, &wc.Snapshot{ID: snapshot, OwnerKind: models.WorkspaceChangesSolo, OwnerID: session}); err != nil {
		t.Fatal(err)
	}
	if err := wc.CreateContent(h.db, &wc.Content{SnapshotID: snapshot, FileID: "file", After: []byte("synthetic file")}); err != nil {
		t.Fatal(err)
	}
	return func(want int64) {
		t.Helper()
		check := func(table, key, value string, n int64) {
			t.Helper()
			var got int64
			if err := h.db.Table(table).Where(key+" = ?", value).Count(&got).Error; err != nil || got != n {
				t.Fatalf("%s rows=%d want=%d err=%v", table, got, n, err)
			}
		}
		check("workspace_change_baselines", "owner_id", session, want)
		check("workspace_change_snapshots", "owner_id", session, want)
		check("workspace_change_contents", "snapshot_id", snapshot, want)
		for _, id := range []string{archive, snapshot} {
			check("workspace_change_garbages", "id", id, 1-want)
		}
		for _, id := range []string{"personal", "other"} {
			check("workspace_change_baselines", "owner_id", id, 1)
		}
	}
}

func TestWorkflowDeletionRetriesResidentCleanupAfterRestart(t *testing.T) {
	for _, scope := range []string{"runs", "workflows"} {
		t.Run(scope, func(t *testing.T) {
			h, run := workflowDeletionFixture(t)
			box := attachWorkflowResident(t, h, run)
			id := run.ID
			if scope == "workflows" {
				id = run.WorkflowID
			}
			h.fg.FailDelete = true
			w := h.do(http.MethodDelete, "/api/"+scope+"/"+id, nil)
			if w.Code != http.StatusOK || !h.fg.Has(box.Name) {
				t.Fatalf("delete status=%d live=%v", w.Code, h.fg.Has(box.Name))
			}
			var pending models.Sandbox
			if err := h.db.Take(&pending, box.ID).Error; err != nil || !pending.CleanupPending || pending.Name != box.Name {
				t.Fatalf("missing durable cleanup, err=%v", err)
			}
			h.fg.FailDelete = false
			fresh := resident.New(h.db, h.mgr, h.agents, h.host, resident.Options{}, ledgertest.Writer(h.db))
			fresh.ReconcileOnStartup(t.Context(), nil)
			fresh.RetryRecoveryCleanup(t.Context())
			fresh.RetryRecoveryCleanup(t.Context())
			var count int64
			if err := h.db.Model(box).Count(&count).Error; err != nil || count != 0 || h.fg.Has(box.Name) {
				t.Fatalf("cleanup after restart rows=%d live=%v err=%v", count, h.fg.Has(box.Name), err)
			}
		})
	}
}

func assertWorkflowRecords(t *testing.T, hn *harness, r *models.Run, box *models.Sandbox, want int64) {
	t.Helper()
	assertCount := func(model any, where, id string, want int64) {
		t.Helper()
		var n int64
		if err := hn.db.Model(model).Where(where, id).Count(&n).Error; err != nil || n != want {
			t.Fatalf("%T %s rows=%d want=%d err=%v", model, id, n, want, err)
		}
	}
	assertCount(&models.Sandbox{}, "name = ? AND NOT cleanup_pending", box.Name, want)
	if hn.fg.Has(box.Name) != (want == 1) {
		t.Fatal("gateway release must follow the final commit")
	}
	assertCount(&models.Run{}, "id = ?", r.ID, want)
	assertCount(&models.SoloSession{}, "run_id = ?", r.ID, want)
	assertCount(&models.SoloMessage{}, "session_id = ?", r.SessionID, want)
	assertCount(&models.WorkflowTurn{}, "run_id = ?", r.ID, want)
	for _, sid := range []string{"personal", "other"} {
		assertCount(&models.SoloSession{}, "id = ?", sid, 1)
		assertCount(&models.SoloMessage{}, "session_id = ?", sid, 1)
	}
	assertCount(&models.WorkflowTurn{}, "run_id = ?", "unrelated", 1)
}
