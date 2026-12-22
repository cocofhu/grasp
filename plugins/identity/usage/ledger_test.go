package tokenledger_test

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/plugins/identity/usage/internal/app"
	"github.com/cocofhu/grasp/plugins/identity/usage/internal/store"
)

func sumRows(rows []store.TokenUsageEvent) int64 {
	var n int64
	for _, r := range rows {
		n += r.Total()
	}
	return n
}

func TestRowsAttributesUncoveredRemainderToUnknown(t *testing.T) {
	rows := app.Rows(app.UsageReport{
		Source: models.TokenLedgerSourceConversation,
		Usage:  &models.TokenUsage{InputTokens: 100, OutputTokens: 40},
		ByModel: models.TokenUsageByModel{
			"gpt-x": {InputTokens: 70, OutputTokens: 40, Source: models.TokenUsageSourceUpstream},
		},
	})
	if len(rows) != 2 {
		t.Fatalf("rows=%d want 2: %+v", len(rows), rows)
	}
	if sumRows(rows) != 140 {
		t.Fatalf("sum=%d want 140", sumRows(rows))
	}
	for _, r := range rows {
		if r.ModelKey == models.TokenUsageModelUnknown && r.InputTokens != 30 {
			t.Fatalf("unknown remainder input=%d want 30", r.InputTokens)
		}
		if r.Status != models.TokenLedgerStatusOK {
			t.Fatalf("default status=%q", r.Status)
		}
	}
}

func TestRowsLegacyFlatUsageAndExplicitZero(t *testing.T) {
	rows := app.Rows(app.UsageReport{Usage: &models.TokenUsage{InputTokens: 5}})
	if len(rows) != 1 || rows[0].ModelKey != models.TokenUsageModelUnknown || rows[0].Total() != 5 {
		t.Fatalf("legacy rows=%+v", rows)
	}
	zero := app.Rows(app.UsageReport{Usage: &models.TokenUsage{}})
	if len(zero) != 1 || zero[0].Total() != 0 {
		t.Fatalf("explicit zero should keep one marker row, got %+v", zero)
	}
	if got := app.Rows(app.UsageReport{}); len(got) != 0 {
		t.Fatalf("nil usage should produce no rows, got %+v", got)
	}
}

func TestRecordThreadEvent(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "ledger_thread.db"))
	if err != nil {
		t.Fatal(err)
	}
	app.Record(db, app.UsageReport{Source: models.TokenLedgerSourceConversation, SessionID: "th1",
		Status: models.TokenLedgerStatusCancelled, Usage: &models.TokenUsage{OutputTokens: 9}})
	var r store.TokenUsageEvent
	if err := db.First(&r).Error; err != nil {
		t.Fatal(err)
	}
	if r.SessionID != "th1" || r.Status != models.TokenLedgerStatusCancelled {
		t.Fatalf("row=%+v", r)
	}
}
