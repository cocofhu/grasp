package session

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
)

func stoppedSolo(t *testing.T) (*SoloService, *SandboxService, *sandboxtest.FakeGateway, *gorm.DB, models.SoloSession, models.Sandbox) {
	t.Helper()
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	solo, residents, gateway, db := newSoloFixture(t, port, 4)
	gateway.Driver = sandboxgw.DriverE2B
	box := models.Sandbox{
		Name: "saved-guest", ThreadID: "saved-session", RunID: "solo-saved", Profile: "agentA",
		Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusStopped, RecoveryKind: models.SandboxRecoveryKindSnapshot,
	}
	if err := db.Create(&box).Error; err != nil {
		t.Fatal(err)
	}
	gateway.SetStatus(box.Name, "stopped")
	row := models.SoloSession{
		ID: box.ThreadID, UserID: "alice", AgentName: box.Profile, Status: models.SoloStatusStopped, SandboxID: box.ID,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	return solo, residents, gateway, db, row, box
}

// afterSoloRelease runs a competing operation once, after the actual gateway
// release and before the first request resumes its session writes.
type afterSoloRelease struct {
	SoloResidents
	next func()
}

func (r *afterSoloRelease) CancelSandbox(ctx context.Context, id uint) error {
	if err := r.SoloResidents.CancelSandbox(ctx, id); err != nil {
		return err
	}
	if next := r.next; next != nil {
		r.next = nil
		next()
	}
	return nil
}

func requireLifecycleConflict(t *testing.T, err error) {
	t.Helper()
	var coded *apperr.Error
	if !errors.As(err, &coded) || coded.Status != http.StatusConflict || coded.Code != apperr.RequestConflict {
		t.Fatalf("expected a stale request conflict, got %v", err)
	}
}

func TestSoloDeletePreservesRestartedSession(t *testing.T) {
	solo, residents, gateway, db, row, box := stoppedSolo(t)
	ctx := t.Context()
	message := models.SoloMessage{ID: "prior", SessionID: row.ID, Role: models.SoloMessageRoleUser, Content: "keep"}
	if err := db.Create(&message).Error; err != nil {
		t.Fatal(err)
	}
	var replacement uint
	solo.sbx = &afterSoloRelease{SoloResidents: solo.sbx, next: func() {
		view, err := solo.Restart(ctx, row.ID, row.UserID)
		if err != nil {
			t.Fatal(err)
		}
		replacement = view.SandboxID
		waitFor(t, "replacement running", func() bool {
			current, err := solo.Load(row.ID)
			return err == nil && current.Status == models.SoloStatusRunning && current.SandboxID == replacement
		})
	}}
	requireLifecycleConflict(t, solo.Delete(ctx, row.ID, row.UserID))
	current, err := solo.Require(row.ID, row.UserID)
	if err != nil || current.SandboxID != replacement || current.Restarts != 1 || current.Status != models.SoloStatusRunning {
		t.Fatalf("lost restarted session: %+v, %v", current, err)
	}
	fresh, err := residents.Get(replacement)
	if err != nil || replacement == box.ID || fresh.CleanupPending || !gateway.Has(fresh.Name) || gateway.Has(box.Name) {
		t.Fatalf("wrong resident after delete: %+v, %v", fresh, err)
	}
	if err := db.First(&models.SoloMessage{}, "id = ?", message.ID).Error; err != nil {
		t.Fatalf("lost transcript: %v", err)
	}
}

func TestSoloRestartRejectsDeletedSession(t *testing.T) {
	solo, residents, gateway, _, row, box := stoppedSolo(t)
	ctx := t.Context()
	solo.sbx = &afterSoloRelease{SoloResidents: solo.sbx, next: func() {
		if err := solo.Delete(ctx, row.ID, row.UserID); err != nil {
			t.Fatal(err)
		}
	}}
	_, err := solo.Restart(ctx, row.ID, row.UserID)
	requireLifecycleConflict(t, err)
	if rows, err := residents.List(ctx); err != nil || len(rows) != 0 || gateway.Has(box.Name) {
		t.Fatalf("restart left a resident: %+v, %v", rows, err)
	}
}

func TestSoloDeleteRequiresSameGeneration(t *testing.T) {
	solo, _, _, db, row, _ := stoppedSolo(t)
	// Two failed starts can have the same status and no resident.
	row.Status, row.SandboxID = models.SoloStatusError, 0
	if err := db.Model(&models.SoloSession{}).Where("id = ?", row.ID).Updates(map[string]any{
		"status": row.Status, "sandbox_id": row.SandboxID, "restarts": row.Restarts + 1,
	}).Error; err != nil {
		t.Fatal(err)
	}
	err := solo.DeleteSessionRows(t.Context(), &row, func(context.Context, *gorm.DB, string) error {
		t.Fatal("stale request reached workspace cleanup")
		return nil
	})
	requireLifecycleConflict(t, err)
}

func TestSoloSweepRetriesInterruptedClose(t *testing.T) {
	solo, residents, gateway, db, row, box := stoppedSolo(t)
	ctx := t.Context()
	if err := db.Exec("CREATE TRIGGER reject_cleanup BEFORE UPDATE OF cleanup_pending ON sandboxes BEGIN SELECT RAISE(ABORT, 'offline'); END").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := solo.Close(ctx, row.ID, row.UserID); err == nil {
		t.Fatal("acknowledged close without a durable cleanup intent")
	}
	residents.ReconcileOnStartup(ctx, nil)
	solo.ReconcileSandboxReferences()
	residents.RetryRecoveryCleanup(ctx)
	if live, err := residents.Get(box.ID); err != nil || live.CleanupPending || !gateway.Has(box.Name) {
		t.Fatalf("released before the cleanup intent was saved: %+v, %v", live, err)
	}
	if err := db.Exec("DROP TRIGGER reject_cleanup").Error; err != nil {
		t.Fatal(err)
	}
	gateway.FailDelete = true
	residents.RetryRecoveryCleanup(ctx)
	if live, err := residents.Get(box.ID); err != nil || !live.CleanupPending || !gateway.Has(box.Name) {
		t.Fatalf("gateway failure lost the retry: %+v, %v", live, err)
	}
	gateway.FailDelete = false
	residents.RetryRecoveryCleanup(ctx)
	if _, err := residents.Get(box.ID); err == nil || gateway.Has(box.Name) {
		t.Fatal("closed session retained its snapshot")
	}
	if closed, err := solo.Require(row.ID, row.UserID); err != nil || closed.Status != models.SoloStatusClosed {
		t.Fatalf("lost closed session: %+v, %v", closed, err)
	}
}

func TestSoloSweepRequiresExactClosedBinding(t *testing.T) {
	solo, residents, gateway, db, row, box := stoppedSolo(t)
	ctx := t.Context()
	if _, err := solo.Get(ctx, row.ID, "bob"); err == nil {
		t.Fatal("another user could read the session")
	}
	check := func() {
		t.Helper()
		residents.RetryRecoveryCleanup(ctx)
		if live, err := residents.Get(box.ID); err != nil || live.CleanupPending || !gateway.Has(box.Name) {
			t.Fatalf("sweep cancelled a saved guest without an exact close: %+v, %v", live, err)
		}
	}
	check()
	if err := db.Model(&row).Update("status", models.SoloStatusRunning).Error; err != nil {
		t.Fatal(err)
	}
	check()
	if err := db.Model(&row).Updates(map[string]any{"status": models.SoloStatusClosed, "sandbox_id": box.ID + 1}).Error; err != nil {
		t.Fatal(err)
	}
	check()
	other := models.SoloSession{ID: "other", UserID: "bob", Status: models.SoloStatusClosed, SandboxID: box.ID}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	check()
}

func TestSoloSweepDiscardsPartialCloseLookup(t *testing.T) {
	_, residents, gateway, db, row, box := stoppedSolo(t)
	if err := db.Model(&row).Update("status", models.SoloStatusClosed).Error; err != nil {
		t.Fatal(err)
	}
	// Fail after scanning the rows so a partial result contains a matching ID.
	failed := false
	if err := db.Callback().Query().After("gorm:query").Register("fail-close-lookup", func(tx *gorm.DB) {
		if rows, ok := tx.Statement.Dest.(*[]models.SoloSession); ok && len(*rows) > 0 && !failed {
			failed = true
			_ = tx.AddError(errors.New("interrupted close lookup"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	residents.RetryRecoveryCleanup(t.Context())
	if live, err := residents.Get(box.ID); !failed || err != nil || live.CleanupPending || !gateway.Has(box.Name) {
		t.Fatalf("partial lookup authorized cleanup: failed=%v, resident=%+v, err=%v", failed, live, err)
	}
	residents.RetryRecoveryCleanup(t.Context())
	if gateway.Has(box.Name) {
		t.Fatal("next successful lookup did not release the closed guest")
	}
}
