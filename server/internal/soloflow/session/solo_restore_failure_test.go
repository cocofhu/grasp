package session

import (
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
)

func TestSoloRestoreKeepsUnreadableWork(t *testing.T) {
	for _, failure := range []string{"scan", "session", "transcript", "settlement", "clear"} {
		t.Run(failure, func(t *testing.T) { checkSoloRestoreFailure(t, failure) })
	}
}

// Only a confirmed absence of the user's row allows a started turn to run
// again. A failed read must never release dispatch or discard the old FIFO.
func checkSoloRestoreFailure(t *testing.T, failure string) {
	t.Helper()
	old, _, _, db := newSoloFixture(t, 0, 3)
	row := models.SoloSession{ID: "solo-failure", UserID: "alice", AgentName: "agentA", Status: models.SoloStatusRunning}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	const id = "accepted"
	payload, _ := json.Marshal(&soloTurn{ID: id, Text: "first"})
	if err := old.runtime.PendingStore().Save(soloPendingSurface, row.ID, []chatsession.PendingTurn{{ID: id, Started: true, Payload: payload}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.SoloMessage{ID: id, SessionID: row.ID, Role: models.SoloMessageRoleUser, Content: "first"}).Error; err != nil {
		t.Fatal(err)
	}
	recoverStorage := injectSoloRestoreFailure(t, db, failure)
	svc := NewSoloService(db, old.sbx, old.agents, old.repositories)
	svc.SetChatterForTest(newRestoreChat(false))
	if failure == "clear" {
		if err := svc.Cancel(row.ID, row.UserID); err == nil {
			t.Fatal("failed deferred cancellation reported success")
		}
	} else {
		svc.RestoreQueuedTurns()
	}
	if failure == "scan" {
		if svc.runtime.Deferred("idle-session") {
			t.Fatal("a global scan failure would wake an unrelated idle sandbox")
		}
		if _, err := svc.SendWithReferences(row.ID, row.UserID, "later", nil, nil); err == nil {
			t.Fatal("accepted input before the first successful startup scan")
		}
		states, err := svc.TurnStates(t.Context(), row.ID, row.UserID, []string{id})
		if err != nil || states[id] != api.TurnUnknown {
			t.Fatalf("lost recovery state: %v %v", states, err)
		}
	}
	recoverStorage()
	if n, _ := pendingTurnCount(t, svc, row.ID); n != 1 || !svc.runtime.SoloRecoveryPending(row.ID) || svc.lookup(row.ID) != nil {
		t.Fatalf("storage failure lost pending work or started a worker, pending=%d", n)
	}
	if failure == "clear" {
		if err := svc.Cancel(row.ID, row.UserID); err != nil {
			t.Fatal(err)
		}
	} else {
		svc.RestoreQueuedTurns()
		svc.RestoreQueuedTurns()
		states, err := svc.TurnStates(t.Context(), row.ID, row.UserID, []string{id})
		if err != nil || states[id] != api.TurnStopped {
			t.Fatalf("interrupted turn did not settle: %v %v", states, err)
		}
	}
	if n, _ := pendingTurnCount(t, svc, row.ID); n != 0 || svc.runtime.SoloRecoveryPending(row.ID) || svc.lookup(row.ID) != nil {
		t.Fatalf("restart replayed an accepted input or kept the old FIFO, pending=%d", n)
	}
}

func injectSoloRestoreFailure(t *testing.T, db *gorm.DB, failure string) func() {
	t.Helper()
	var broken atomic.Bool
	broken.Store(true)
	fault := errors.New("temporary storage failure")
	fail := func(tx *gorm.DB) {
		if !broken.Load() {
			return
		}
		switch tx.Statement.Dest.(type) {
		case *[]models.ChatPendingTurn:
			if failure == "scan" {
				_ = tx.AddError(fault)
			}
		case *models.SoloSession:
			if failure == "session" {
				_ = tx.AddError(fault)
			}
		case *models.SoloMessage:
			if failure == "transcript" {
				_ = tx.AddError(fault)
			}
		}
	}
	if err := db.Callback().Query().Before("gorm:query").Register("test:read-queue", fail); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Create().Before("gorm:create").Register("test:settle-queue", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*models.SoloMessage); ok && broken.Load() && failure == "settlement" {
			_ = tx.AddError(fault)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("test:stop-input", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "SoloMessage" && broken.Load() && failure == "stop" {
			_ = tx.AddError(fault)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Delete().Before("gorm:delete").Register("test:clear-queue", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "ChatPendingTurn" && broken.Load() && failure == "clear" {
			_ = tx.AddError(fault)
		}
	}); err != nil {
		t.Fatal(err)
	}
	return func() { broken.Store(false) }
}
