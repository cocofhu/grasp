package tokenledger_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	tokenledger "github.com/cocofhu/grasp/plugins/identity/usage"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/usageinput"
	"github.com/cocofhu/grasp/plugins/identity/usage/ledgertest"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestSessionRecorderRequiresJournalBucket(t *testing.T) {
	dir := t.TempDir()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	module := tokenledger.New(db)
	journal := filepath.Join(dir, "journal")
	if err := os.WriteFile(journal, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := module.Start(nil); err == nil {
		t.Fatal("started without a journal bucket")
	}
	module.Stop()
	if err := os.Remove(journal); err != nil {
		t.Fatal(err)
	}
	if err := module.Start(databasetest.Bucket(journal)); err != nil {
		t.Fatal(err)
	}
	module.Stop()
}

func TestSessionTurnAccountingAfterRecorderRestart(t *testing.T) {
	dir := t.TempDir()
	entry := usageinput.Report{
		ID: "turn-3", Source: tokens.TokenLedgerSourceConversation, Phase: tokens.TokenLedgerPhaseChat,
		SessionID: "writer", SandboxID: 17,
		ByModel: tokens.TokenUsageByModel{"primary": {InputTokens: 9, OutputTokens: 4, CacheReadTokens: 2, Source: tokens.TokenUsageSourceUpstream}},
	}
	original := writeSessionTurn(t, dir, entry, 0)
	if original == 0 {
		t.Fatal("missing original event ID")
	}
	if replay := writeSessionTurn(t, dir, entry, original); replay != original {
		t.Fatalf("replay replaced event %d with %d", original, replay)
	}
}

func writeSessionTurn(t *testing.T, dir string, entry usageinput.Report, previousID uint) uint {
	t.Helper()
	db, err := databasetest.OpenSQLite(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	module := tokenledger.New(db)
	if err := module.Start(databasetest.Bucket(filepath.Join(dir, "journal"))); err != nil {
		t.Fatal(err)
	}
	defer module.Stop()
	if previousID != 0 {
		var persisted ledgertest.Event
		if err := ledgertest.FirstEvent(db, &persisted); err != nil || persisted.ID != previousID || persisted.Total() != 15 {
			t.Fatalf("missing original event after restart: %+v, err=%v", persisted, err)
		}
	}
	module.Report(t.Context(), entry)
	partial := entry
	partial.Partial = true
	partial.ByModel = tokens.TokenUsageByModel{"primary": {InputTokens: 1}}
	module.Report(t.Context(), partial)
	var rows []ledgertest.Event
	if err := ledgertest.FindEvents(db, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Total() != 15 || rows[0].ModelKey != "primary" ||
		rows[0].SandboxID != entry.SandboxID ||
		rows[0].SessionID != entry.SessionID || rows[0].ReportID == "" {
		t.Fatalf("lost or duplicated session usage: %+v", rows)
	}
	return rows[0].ID
}
