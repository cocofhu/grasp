package session

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/solo/api"
)

type replayCompactor struct {
	SoloResidents
	lookups int
}

func (c *replayCompactor) CompactSolo(_ context.Context, box uint, session, id string, replay bool) (*sandbox.ChatResult, bool, error) {
	c.lookups++
	if !replay || box != 41 || session != "test" || id != "cmd" {
		return nil, false, nil
	}
	return &sandbox.ChatResult{RawEvents: []json.RawMessage{
		json.RawMessage(`{"type":"context_command","command":"/compact","opId":"other","compaction":{"state":"completed"}}`),
		json.RawMessage(`{"type":"context_command","command":"/compact","opId":"cmd","compaction":{"state":"running"}}`),
		json.RawMessage(`{"type":"context_command","command":"/compact","opId":"cmd","compaction":{"state":"failed"}}`),
	}}, true, nil
}

func TestCompactCrashRestoresOnlyTheOriginalOperation(t *testing.T) {
	db := newTestDB(t)
	if err := db.Create(&models.SoloSession{ID: "test", Status: models.SoloStatusRunning, SandboxID: 41}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.SoloMessage{ID: "seed", SessionID: "test", Role: models.SoloMessageRoleUser, Content: "first"}).Error; err != nil {
		t.Fatal(err)
	}
	records := newSoloRows(db)
	for i := range 2 {
		_, send, err := records.BeginCompaction(t.Context(), "test", api.ContextChange{TurnID: "cmd", Text: "/compact"}, time.Now())
		if err != nil || send != (i == 0) {
			t.Fatalf("attempt %d: dispatch=%t err=%v", i, send, err)
		}
	}
	check := func(want api.TurnState) {
		t.Helper()
		states, err := records.SavedTurnStates(t.Context(), "test", []string{"cmd"})
		if err != nil || states["cmd"] != want {
			t.Fatalf("states=%v want=%s err=%v", states, want, err)
		}
	}
	check(api.TurnActive)
	stub := &replayCompactor{}
	restored := &SoloService{soloRows: newSoloRows(db), sbx: stub}
	for range 2 {
		if ok, err := restored.settleSoloTurn("test", "cmd"); err != nil || !ok {
			t.Fatalf("settled=%t err=%v", ok, err)
		}
		check(api.TurnFailed)
	}
	if stub.lookups != 1 {
		t.Fatal("already settled operation was replayed")
	}
}
