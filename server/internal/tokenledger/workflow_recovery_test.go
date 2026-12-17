package tokenledger_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/tokenledger"
	"github.com/cocofhu/grasp/internal/tokenledger/api"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
)

func TestWorkflowRecorderRetriesInvalidJournalDirectory(t *testing.T) {
	dir := t.TempDir()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	module := tokenledger.New(db, nil)
	journal := filepath.Join(dir, "journal")
	if err := os.WriteFile(journal, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := module.Start(journal); err == nil {
		t.Fatal("started without a writable journal directory")
	}
	module.Stop()
	if err := os.Remove(journal); err != nil {
		t.Fatal(err)
	}
	if err := module.Start(journal); err != nil {
		t.Fatal(err)
	}
	module.Stop()
}

func TestWorkflowTurnAccountingAfterRecorderRestart(t *testing.T) {
	dir := t.TempDir()
	entry := api.Entry{
		ID: "run-1/state-2/turn-3", Source: api.SourceWorkflow, Phase: api.PhaseInteractive,
		WorkflowID: "wf", RunID: "run-1", NodeID: "implement", SandboxID: 17,
		ByModel: map[string]api.ModelUsage{"primary": {InputTokens: 9, OutputTokens: 4, CacheReadTokens: 2, Source: api.ModelSourceUpstream}},
	}
	original := writeWorkflowTurn(t, dir, entry, 0)
	if original == 0 {
		t.Fatal("missing original event ID")
	}
	if replay := writeWorkflowTurn(t, dir, entry, original); replay != original {
		t.Fatalf("replay replaced event %d with %d", original, replay)
	}
}

func writeWorkflowTurn(t *testing.T, dir string, entry api.Entry, previousID uint) uint {
	t.Helper()
	db, err := databasetest.OpenSQLite(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	module := tokenledger.New(db, nil)
	if err := module.Start(filepath.Join(dir, "journal")); err != nil {
		t.Fatal(err)
	}
	defer module.Stop()
	if previousID != 0 {
		var persisted ledgertest.Event
		if err := ledgertest.FirstEvent(db, &persisted); err != nil || persisted.ID != previousID || persisted.Total() != 15 {
			t.Fatalf("missing original event after restart: %+v, err=%v", persisted, err)
		}
	}
	module.Writer().Record(t.Context(), entry)
	partial := entry
	partial.Partial = true
	partial.ByModel = map[string]api.ModelUsage{"primary": {InputTokens: 1}}
	module.Writer().Record(t.Context(), partial)
	var rows []ledgertest.Event
	if err := ledgertest.FindEvents(db, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Total() != 15 || rows[0].ModelKey != "primary" ||
		rows[0].RunID != entry.RunID || rows[0].NodeID != entry.NodeID || rows[0].SandboxID != entry.SandboxID ||
		rows[0].WorkflowID != entry.WorkflowID || rows[0].ReportID == "" {
		t.Fatalf("lost or duplicated workflow usage: %+v", rows)
	}
	return rows[0].ID
}
