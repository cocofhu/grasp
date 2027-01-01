package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
)

func TestCompiledTurnLimitReload(t *testing.T) {
	t.Setenv("GRASP_MAX_CONCURRENT_TURNS", "")
	defer config.StoreConfig(config.GetConfig())
	path := filepath.Join(t.TempDir(), "config.yaml")
	write := func(limit int) {
		t.Helper()
		data := fmt.Appendf(nil, "engine:\n  max_concurrent_turns: %d\n", limit)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	reload := func(limit int) {
		t.Helper()
		write(limit)
		if _, err := config.Reload(path); err != nil {
			t.Fatal(err)
		}
	}
	write(0)
	if err := config.Load(path); err != nil {
		t.Fatal(err)
	}

	cfg := compiledIntegrationConfig(t)
	cfg.Engine = config.GetConfig().Engine
	components, _ := openConfiguredServices(t, cfg)
	store := components.Conversation.Queues
	a, b, c := store.Fenced(), store.Fenced(), store.Fenced()
	start := func(writer *turnqueue.PendingStore, id string, wantStart bool) {
		t.Helper()
		payload := fmt.Appendf(nil, `{"ID":%q,"Claim":%q}`, id, id)
		err := writer.Save(id, []turnqueue.PendingTurn{{ID: id, Started: true, Payload: payload}})
		if wantStart && err != nil {
			t.Fatalf("start %s: %v", id, err)
		}
		if !wantStart && (err == nil || err.Error() != "all execution slots are occupied") {
			t.Fatalf("expected %s to wait for capacity, got %v", id, err)
		}
	}
	start(a, "a", true)
	reload(1)
	start(b, "b", false)
	reload(2)
	start(b, "b", true)
	reload(1)
	start(c, "c", false)
	for _, id := range []string{"a", "b"} {
		if _, err := store.ActiveEpoch(t.Context(), id, id, id); err != nil {
			t.Fatalf("lowering the limit interrupted %s: %v", id, err)
		}
	}
	if err := a.Save("a", nil); err != nil {
		t.Fatal(err)
	}
	write(-1)
	if _, err := config.Reload(path); err == nil {
		t.Fatal("accepted negative turn limit")
	}
	start(c, "c", false)
	reload(0)
	start(c, "c", true)
}
