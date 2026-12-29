package resident

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

func TestColdRestoreFinalCommitFailureKeepsAllocatedCapacity(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	row := f.recovery(t)
	failed := false
	name := "test:fail_recovery_running_commit"
	if err := f.db.Callback().Update().Before("gorm:update").Register(name, func(tx *gorm.DB) {
		values, ok := tx.Statement.Dest.(map[string]any)
		if !failed && ok && tx.Statement.Table == "sandboxes" && fmt.Sprint(values["status"]) == "running" {
			failed = true
			tx.AddError(errors.New("database unavailable after guest restore"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.db.Callback().Update().Remove(name) })
	if err := f.sbx.EnsureRunningByName(t.Context(), row.Name); err == nil || !failed {
		t.Fatal("test did not interrupt final running commit")
	}
	if observed, err := f.sbx.mgr.ProbeStatus(context.Background(), row.Name); err != nil || observed != "running" {
		t.Fatalf("guest=%s %v", observed, err)
	}
	if capacity, err := f.sbx.Capacity(); err != nil || capacity.Used != 1 {
		t.Fatalf("allocated guest lost its slot: %+v %v", capacity, err)
	}
	if saved := f.recovery(t); (saved.Status != "resuming" && saved.Status != "error") || len(saved.RecoveryPoints) != 1 {
		t.Fatalf("failed commit lost recovery intent: %+v", saved)
	}
}

func TestColdConversationBridgeRetryDoesNotOverwriteRestoredWorkspace(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	row := f.recovery(t)
	// An idle-saved Conversation stays open and wakes on its next message.
	f.db.Model(&conversationschema.Conversation{}).Where("id = ?", f.id).Update("status", sessionstate.Running)
	f.sbx.conversationBridgeReady = func(context.Context, *gateway.Sandbox) error {
		return errors.New("bridge connection delayed")
	}
	if err := f.sbx.Wake(context.Background(), row.ID); err == nil {
		t.Fatal("bridge failure was hidden")
	}
	if fresh := f.recovery(t); fresh.Status != "running" || len(f.exec.restoredArchives()) != 1 {
		t.Fatal("completed restore was not retained for a delayed bridge")
	}
	f.sbx.conversationBridgeReady = func(context.Context, *gateway.Sandbox) error { return nil }
	if err := f.sbx.Wake(context.Background(), row.ID); err != nil {
		t.Fatal(err)
	}
	if len(f.exec.restoredArchives()) != 1 {
		t.Fatal("bridge retry overwrote the live workspace with its old archive")
	}
}

func TestColdRestoreRetriesMissingWorkloadWithoutDiscardingGatewaySpec(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	row := f.recovery(t)
	key := row.RecoveryPoints[0].Key
	// The gateway retains the original spec after a failed Create, while the
	// driver's live observation correctly reports that no workload exists.
	f.fg.SetStatus(row.Name, "not_found")
	f.fg.FailStart = true
	if err := f.sbx.EnsureRunningByName(t.Context(), row.Name); err == nil {
		t.Fatal("failed recreate reported success")
	}
	if saved := f.recovery(t); len(saved.RecoveryPoints) != 1 || saved.RecoveryPoints[0].Key != key {
		t.Fatal("failed recreate lost its latest archive")
	}
	f.fg.FailStart = false
	sb, warm, err := f.sbx.ensureObserved(t.Context(), f.observedByName(t, row.Name))
	if err != nil || warm || sb.ID != row.Name || len(f.exec.restoredArchives()) != 1 {
		t.Fatalf("explicit retry failed: sb=%+v warm=%v err=%v", sb, warm, err)
	}
}

type restoreGate struct {
	conversationapi.ProjectSessions
	calledFor uint
}

func (g *restoreGate) PrepareRestoredSessions(_ context.Context, id uint) error {
	g.calledFor = id
	return errors.New("conversation recovery unavailable")
}

func TestColdRestoreWaitsForInjectedConversationPreparation(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	row := f.recovery(t)
	gate := &restoreGate{ProjectSessions: f.sbx.sessions}
	f.sbx.sessions = gate
	if err := f.sbx.EnsureRunningByName(t.Context(), row.Name); err == nil || gate.calledFor != row.ID {
		t.Fatalf("restore bypassed conversation preparation: id=%d err=%v", gate.calledFor, err)
	}
	if current := f.recovery(t); current.Status == "running" || len(current.RecoveryPoints) != 1 || current.RecoveryPoints[0].Key != row.RecoveryPoints[0].Key {
		t.Fatalf("failed preparation exposed a guest or dropped its archive: %+v", current)
	}
}
