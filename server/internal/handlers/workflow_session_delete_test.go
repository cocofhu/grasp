package handlers_test

import (
	"errors"
	"net/http"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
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
			assertCount := func(model any, where, id string, want int64) {
				t.Helper()
				var n int64
				if err := hn.db.Model(model).Where(where, id).Count(&n).Error; err != nil || n != want {
					t.Fatalf("%T %s rows=%d want=%d err=%v", model, id, n, want, err)
				}
			}
			verify := func(want int64) {
				t.Helper()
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
