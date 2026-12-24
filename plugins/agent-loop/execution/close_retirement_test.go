package conversationops

import (
	"context"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

func TestCloseDuringTurnRetirement(t *testing.T) {
	for _, scenario := range []string{"drained", "successor", "missing-lease"} {
		t.Run(scenario, func(t *testing.T) { checkRetiringTurn(t, scenario) })
	}
}

func checkRetiringTurn(t *testing.T, scenario string) {
	t.Helper()
	db := databasetest.TemporarySQLite(t)
	owner := turnqueue.NewPendingStore(db)
	head := turnqueue.PendingTurn{ID: "A", Payload: []byte(`{"ID":"A","Claim":"first"}`), Started: true}
	if err := owner.Save("chat", []turnqueue.PendingTurn{head}); err != nil {
		t.Fatal(err)
	}
	rt := blockedAdmissionRuntime(turnqueue.NewPendingStore(db), "", func() { t.Fatal("unexpected worker") })
	// The closer has already decoded A when its execution lease is checked.
	var checked bool
	if err := db.Callback().Row().Before("gorm:row").Register("test:retire-during-close", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Model.(*turnqueueschema.ChatExecution); !ok || checked {
			return
		}
		checked = true
		if scenario == "missing-lease" {
			if err := db.Where("session_id = ?", "chat").Delete(&turnqueueschema.ChatExecution{}).Error; err != nil {
				t.Fatal(err)
			}
			return
		}
		if err := owner.Save("chat", nil); err != nil {
			t.Fatal(err)
		}
		if scenario == "successor" {
			next := turnqueue.PendingTurn{ID: "B", Payload: []byte(`{"ID":"B","Claim":"second"}`), Started: true}
			if err := owner.Save("chat", []turnqueue.PendingTurn{next}); err != nil {
				t.Fatal(err)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	guarded := false
	err := rt.StopClosing("chat", func(context.Context) error { guarded = true; return nil })
	if !checked {
		t.Fatal("lease check not reached")
	}
	rows, readErr := owner.ReadQueue(t.Context(), "chat", true)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if scenario == "drained" {
		if err != nil || !guarded || len(rows) != 0 {
			t.Fatalf("close drained queue: %v, guarded=%t, rows=%d", err, guarded, len(rows))
		}
		return
	}
	want := "A"
	if scenario == "successor" {
		want = "B"
	}
	if err == nil || len(rows) != 1 || rows[0].ID != want {
		t.Fatalf("unexpected close of %s: %v, rows=%v", want, err, rows)
	}
}
