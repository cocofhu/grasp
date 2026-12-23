package resident

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestInterruptedReleaseRetriesPendingGatewayBeforeRestore(t *testing.T) {
	for _, driver := range []string{"docker", "kubernetes", "e2b"} {
		t.Run(driver, func(t *testing.T) {
			f := newStopFixture(t)
			row := f.recovery(t)
			f.fg.Driver, f.fg.FailStop = gateway.Driver(driver), true
			stops := 0
			f.fg.OnStop = func() { stops++; f.fg.SetStatus(row.Name, "pending") }
			if err := f.sbx.Reclaim(context.Background(), row.ID); err == nil {
				t.Fatal("partial release reported success")
			}
			fresh := f.recovery(t)
			if fresh.Status != "saving" || fresh.RecoveryPhase != "releasing" {
				t.Fatalf("release intent lost: %+v", fresh)
			}
			if capacity, _ := f.sbx.Capacity(); capacity.Used != 1 {
				t.Fatal("unconfirmed release freed quota")
			}
			f.fg.FailStop = false
			// Simulate process-local connection state disappearing. Only the DB
			// intent and the gateway's pending state survive.
			f.sbx.teardownLive(row.ID)
			f.sbx.RetryRecoveryCleanup(context.Background())
			fresh = f.recovery(t)
			if fresh.Status != "stopped" || fresh.RecoveryPhase != "" || stops != 2 {
				t.Fatalf("retry did not finish release: status=%s phase=%s stops=%d", fresh.Status, fresh.RecoveryPhase, stops)
			}
			if _, _, err := f.sbx.EnsureRunning(context.Background(), row.ID); err != nil {
				t.Fatal(err)
			}
			if driver != "e2b" && len(f.exec.restoredArchives()) != 1 {
				t.Fatal("file restore did not follow completed release")
			}
		})
	}
}

func TestInterruptedArchiveCannotUseOlderPointToAuthorizeRelease(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	row := f.recovery(t)
	// There is a valid older backup, but a newer archive did not finish.
	f.db.Model(&sandboxschema.Sandbox{}).Where("id = ?", row.ID).Updates(map[string]any{"status": "saving", "recovery_phase": "archiving"})
	f.fg.SetStatus(row.Name, "pending")
	stops := 0
	f.fg.OnStop = func() { stops++ }
	f.sbx.RetryRecoveryCleanup(context.Background())
	if fresh := f.recovery(t); fresh.Status != "saving" || stops != 0 {
		t.Fatal("old point authorized a destructive stop")
	}
	f.fg.SetStatus(row.Name, "running")
	f.sbx.RetryRecoveryCleanup(context.Background())
	if fresh := f.recovery(t); fresh.Status != "running" || stops != 0 || len(f.exec.restoredArchives()) != 0 {
		t.Fatal("original running workspace was replaced")
	}
}

func TestConversationWakeFailureKeepsReleaseIntentRetryable(t *testing.T) {
	for _, driver := range []string{"docker", "kubernetes", "e2b"} {
		t.Run(driver, func(t *testing.T) {
			f := newStopFixture(t)
			row := f.recovery(t)
			f.fg.Driver, f.fg.FailStop = gateway.Driver(driver), true
			stops := 0
			f.fg.OnStop = func() { stops++; f.fg.SetStatus(row.Name, "pending") }
			if err := f.sbx.Reclaim(context.Background(), row.ID); err == nil {
				t.Fatal("partial release reported success")
			}
			if err := f.sbx.Wake(context.Background(), row.ID); err == nil {
				t.Fatal("uncompleted release reported a running Conversation environment")
			}
			if fresh := f.recovery(t); fresh.Status != "saving" || fresh.RecoveryPhase != "releasing" || stops != 2 {
				t.Fatalf("Conversation error erased pending release: status=%s phase=%s stops=%d", fresh.Status, fresh.RecoveryPhase, stops)
			}
			f.fg.FailStop = false
			if err := f.sbx.Wake(context.Background(), row.ID); err != nil {
				t.Fatal(err)
			}
			if fresh := f.recovery(t); fresh.Status != "running" || fresh.RecoveryPhase != "" || stops < 3 {
				t.Fatalf("Conversation could not finish release and restore: status=%s phase=%s stops=%d", fresh.Status, fresh.RecoveryPhase, stops)
			}
			if driver != "e2b" && len(f.exec.restoredArchives()) != 1 {
				t.Fatal("Conversation did not restore its saved workspace")
			}
		})
	}
}

func TestReleaseIntentSurvivesErrorStatus(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	f.fg.FailStop = true
	f.fg.OnStop = func() { f.fg.SetStatus(row.Name, "pending") }
	if err := f.sbx.Reclaim(context.Background(), row.ID); err == nil {
		t.Fatal("partial release reported success")
	}
	// A failed stop can change presentation state without changing the durable
	// release phase. A restart must still finish that exact operation.
	if err := f.db.Model(&sandboxschema.Sandbox{}).Where("id = ?", row.ID).Update("status", "error").Error; err != nil {
		t.Fatal(err)
	}
	f.fg.FailStop = false
	f.sbx.RetryRecoveryCleanup(context.Background())
	if fresh := f.recovery(t); fresh.Status != "stopped" || fresh.RecoveryPhase != "" {
		t.Fatalf("error status lost release retry: status=%s phase=%s", fresh.Status, fresh.RecoveryPhase)
	}
}

func TestRecoveryDoesNotSuspendProjectForOneClosingSession(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	if err := f.db.Model(&conversationschema.Conversation{}).Where("id = ?", f.id).Update("status", sessionstate.Closing).Error; err != nil {
		t.Fatal(err)
	}
	f.sbx.RetryRecoveryCleanup(t.Context())
	if fresh := f.recovery(t); fresh.Status != sandboxstate.SandboxStatusRunning || fresh.Name != row.Name {
		t.Fatal("session transition suspended a shared project")
	}
}

func TestRetryWaitsForStatusAndKeepsBusyGuest(t *testing.T) {
	f := newStopFixture(t)
	ctx := t.Context()
	id := f.recovery(t).ID
	f.fg.FailStop = true
	if err := f.sbx.Stop(ctx, id); err == nil {
		t.Fatal("expected failed stop")
	}
	f.fg.FailStop = false
	f.fg.FailStatus = true
	f.sbx.RetryRecoveryCleanup(ctx)
	row := f.recovery(t)
	if row.Status != sandboxstate.SandboxStatusSaving || row.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseReleasing {
		t.Fatalf("unconfirmed stop advanced: %s %s", row.Status, row.RecoveryPhase)
	}
	f.fg.FailStatus = false
	f.exec.mu.Lock()
	f.exec.guestBusy = true
	f.exec.mu.Unlock()
	f.sbx.RetryRecoveryCleanup(ctx)
	row = f.recovery(t)
	if row.Status != sandboxstate.SandboxStatusRunning || row.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseUnset ||
		f.sbx.Manager().Status(ctx, row.Name) != string(sandboxstate.SandboxObservationRunning) {
		t.Fatal("released the guest while a new task was running")
	}
}
