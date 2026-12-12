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

func TestWorkflowTurnAccountingAfterRecorderRestart(t *testing.T) {
	dir := t.TempDir()
	path, journal := filepath.Join(dir, "ledger.db"), filepath.Join(dir, "journal")
	entry := api.Entry{
		ID: "run-1/state-2/turn-3", Source: api.SourceWorkflow, Phase: api.PhaseInteractive,
		WorkflowID: "wf", RunID: "run-1", NodeID: "implement", SandboxID: 17,
		ByModel: map[string]api.ModelUsage{"primary": {InputTokens: 9, OutputTokens: 4, CacheReadTokens: 2, Source: api.ModelSourceUpstream}},
	}
	var savedID uint
	for _, step := range []string{"record", "replay"} {
		t.Run(step, func(t *testing.T) {
			db, err := databasetest.OpenSQLite(path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = database.Close(db) }()
			module := tokenledger.New(db, nil)
			if step == "record" {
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
			}
			if err := module.Start(journal); err != nil {
				t.Fatal(err)
			}
			defer module.Stop()
			if step == "replay" {
				var persisted ledgertest.Event
				if err := ledgertest.FirstEvent(db, &persisted); err != nil || persisted.ID != savedID || persisted.Total() != 15 {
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
			if step == "record" {
				savedID = rows[0].ID
			} else if rows[0].ID != savedID {
				t.Fatalf("replay replaced event %d with %d", savedID, rows[0].ID)
			}
		})
	}
}
