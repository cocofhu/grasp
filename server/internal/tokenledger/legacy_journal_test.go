package tokenledger_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/tokenledger"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
)

func TestRecorderReplaysLegacyJournal(t *testing.T) {
	const reportID = "c0646babccc852305e8f85aabe04fcff5cc3e585916cd7bb00c65e53c824bc65"
	const report = `{
		"receipt": {"id":"` + reportID + `","createdAt":"2026-01-02T03:04:05Z","source":"workflow","phase":"production","status":"ok","runId":"legacy-run","nodeId":"node","reported":true,"partial":false,"total":14},
		"rows": [{"id":999,"createdAt":"2026-01-02T03:04:05Z","source":"workflow","phase":"production","status":"ok","runId":"legacy-run","nodeId":"node","modelKey":"model","modelSource":"upstream","inputTokens":2,"outputTokens":3,"cacheReadTokens":4,"cacheWriteTokens":5}]
	}`
	dir := t.TempDir()
	db, err := databasetest.OpenSQLite(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	if err := db.Create(&models.Run{
		ID: "legacy-run", WorkflowID: "legacy-workflow", WorkflowName: "Legacy workflow", Title: "Legacy run",
	}).Error; err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(dir, "journal")
	if err := os.Mkdir(journal, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(journal, reportID+".json")
	writeReport := func() {
		t.Helper()
		if err := os.WriteFile(path, []byte(report), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeReport()
	recorder, err := tokenledger.Start(db, journal)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(recorder.Close)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("journal remained after replay: %v", err)
	}
	writeReport()
	recorder.Flush()
	assertLedgerTotal(t, db, 1, 14)
	var row ledgertest.Event
	if err := ledgertest.FirstEvent(db, &row); err != nil {
		t.Fatal(err)
	}
	if row.ID != 1 || row.ReportID != reportID || row.WorkflowID != "legacy-workflow" ||
		row.WorkflowName != "Legacy workflow" || row.RunTitle != "Legacy run" || row.ModelSource != models.TokenUsageSourceUpstream {
		t.Fatalf("replayed row = %+v", row)
	}
}
