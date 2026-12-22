package resident

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestSnapshotWakeUsesNativeRecoveryWithoutAnotherSave(t *testing.T) {
	for _, tc := range []struct {
		name, status, kind, providerStatus string
	}{
		{name: "saved", status: "stopped", kind: "snapshot", providerStatus: "stopped"},
		{name: "provider-autopause", status: "running", providerStatus: "stopped"},
		{name: "interrupted-resume", status: "resuming", kind: "snapshot", providerStatus: "pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newStopFixture(t)
			row := f.recovery(t)
			f.fg.Driver, f.fg.FailStop = "e2b", true
			f.fg.SetStatus(row.Name, tc.providerStatus)
			if err := f.db.Model(&sandboxschema.Sandbox{}).Where("id = ?", row.ID).Updates(map[string]any{
				"status": tc.status, "recovery_kind": tc.kind,
			}).Error; err != nil {
				t.Fatal(err)
			}
			var stops, starts atomic.Int32
			f.fg.OnStop = func() { stops.Add(1) }
			f.fg.OnStart = func(gateway.GWStartOptions) { starts.Add(1) }
			sb, warm, err := f.sbx.EnsureRunning(context.Background(), row.ID)
			if err != nil || !warm || sb == nil || sb.ID != row.Name || sb.Password != row.Token {
				t.Fatalf("snapshot recovery changed identity or failed: sandbox=%+v warm=%v err=%v", sb, warm, err)
			}
			if stops.Load() != 0 || starts.Load() != 1 {
				t.Fatalf("wake created another recovery point: stops=%d starts=%d", stops.Load(), starts.Load())
			}
			if fresh := f.recovery(t); fresh.Status != "running" || fresh.Name != row.Name || len(fresh.RecoveryPoints) != 0 {
				t.Fatalf("unexpected recovered state: %+v", fresh)
			}
			if f.exec.archives != 0 || len(f.exec.restoredArchives()) != 0 {
				t.Fatal("native snapshot recovery copied workspace archives")
			}
		})
	}
}

func TestInterruptedSnapshotResumeObservesPauseWithoutCreatingSnapshot(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	f.fg.Driver, f.fg.FailStop = "e2b", true
	f.fg.SetStatus(row.Name, "stopped")
	if err := f.db.Model(&sandboxschema.Sandbox{}).Where("id = ?", row.ID).Updates(map[string]any{
		"status": "resuming", "recovery_kind": "snapshot",
	}).Error; err != nil {
		t.Fatal(err)
	}
	var stops atomic.Int32
	f.fg.OnStop = func() { stops.Add(1) }
	f.sbx.RetryRecoveryCleanup(context.Background())
	if fresh := f.recovery(t); fresh.Status != "stopped" || fresh.RecoveryPhase != "" || stops.Load() != 0 {
		t.Fatalf("restart replayed a save: status=%s phase=%s stops=%d", fresh.Status, fresh.RecoveryPhase, stops.Load())
	}
	if capacity, err := f.sbx.Capacity(); err != nil || capacity.Used != 0 {
		t.Fatalf("paused snapshot consumed capacity after restart: %+v %v", capacity, err)
	}
}

func TestConfirmedPendingPauseKeepsConversationSaving(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	f.fg.Driver, f.fg.PausePending = "e2b", true
	if err := f.db.Model(&conversationschema.Conversation{}).Where("id = ?", f.id).Update("status", models.ConversationStatusClosing).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.sbx.Reclaim(t.Context(), row.ID); err == nil {
		t.Fatal("unfinished pause reported success")
	}
	waitFor(t, "release intent recorded", func() bool { return f.recovery(t).RecoveryPhase == "releasing" })
	// Reclaim records the intent before calling the gateway. Wait for that
	// attempt to process the pending response before changing the fake.
	unlock, err := f.sbx.LockRecovery(t.Context(), row.ID)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	if fresh := f.recovery(t); fresh.Status != "saving" || fresh.RecoveryPhase != "releasing" || fresh.Error != "" {
		t.Fatalf("pending pause lost its save intent: status=%s phase=%s error=%q", fresh.Status, fresh.RecoveryPhase, fresh.Error)
	}
	if session := f.row(t); session.Status != models.ConversationStatusClosing || session.SandboxID != row.ID || session.Error != "" {
		t.Fatalf("pending pause reported a failure or changed the session: status=%s sandbox=%d error=%q", session.Status, session.SandboxID, session.Error)
	}
	f.fg.SetPausePending(false)
	f.sbx.RetryRecoveryCleanup(t.Context())
	if session := f.row(t); session.Status != models.ConversationStatusClosing || session.SandboxID != row.ID {
		t.Fatalf("completed pause changed the session: status=%s sandbox=%d", session.Status, session.SandboxID)
	}
}

func TestSnapshotReleaseRetryDoesNotAnnounceSuccessfulManualStopEarly(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	f.fg.Driver, f.fg.FailStop = "e2b", true
	f.fg.OnStop = func() { f.fg.SetStatus(row.Name, "stopped") }
	if err := f.db.Model(&conversationschema.Conversation{}).Where("id = ?", f.id).Update("status", models.ConversationStatusClosing).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.sbx.Reclaim(t.Context(), row.ID); err == nil {
		t.Fatal("unfinished pause reported success")
	}
	for range 2 {
		if fresh := f.recovery(t); fresh.Status != "stopped" || fresh.RecoveryPhase != "releasing" {
			t.Fatalf("release intent lost: status=%s phase=%s", fresh.Status, fresh.RecoveryPhase)
		}
		if session := f.row(t); session.Status != models.ConversationStatusClosing {
			t.Fatalf("pending release announced completion: status=%s error=%q", session.Status, session.Error)
		}
		if capacity, err := f.sbx.Capacity(); err != nil || capacity.Used != 0 {
			t.Fatalf("paused guest consumed capacity: %+v %v", capacity, err)
		}
		f.sbx.RetryRecoveryCleanup(context.Background())
	}
	f.fg.FailStop = false
	f.sbx.RetryRecoveryCleanup(context.Background())
	if fresh := f.recovery(t); fresh.Status != "stopped" || fresh.RecoveryPhase != "" {
		t.Fatalf("retry did not complete release: status=%s phase=%s", fresh.Status, fresh.RecoveryPhase)
	}
	if session := f.row(t); session.Status != models.ConversationStatusClosing || session.Error != "" {
		t.Fatalf("completed release did not finish manual stop: status=%s error=%q", session.Status, session.Error)
	}
}

func TestStoppedReleaseIntentStillRetriesExplicitReclaim(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	f.fg.Driver, f.fg.FailStop = "e2b", true
	f.fg.OnStop = func() { f.fg.SetStatus(row.Name, "stopped") }
	if err := f.sbx.Reclaim(context.Background(), row.ID); err == nil {
		t.Fatal("incomplete release reported success")
	}
	if err := f.sbx.Reclaim(context.Background(), row.ID); err == nil {
		t.Fatal("stopped allocation hid its unfinished release")
	}
	f.fg.FailStop = false
	if err := f.sbx.Reclaim(context.Background(), row.ID); err != nil {
		t.Fatal(err)
	}
	if fresh := f.recovery(t); fresh.RecoveryPhase != "" || fresh.Status != "stopped" {
		t.Fatalf("explicit retry did not finish release: %+v", fresh)
	}
}
