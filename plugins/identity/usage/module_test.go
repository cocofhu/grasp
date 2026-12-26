package tokenledger_test

import (
	"context"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	tokenledger "github.com/cocofhu/grasp/plugins/identity/usage"
	"github.com/cocofhu/grasp/plugins/identity/usage/api"
	ledgerqueries "github.com/cocofhu/grasp/plugins/identity/usage/api/queries"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/usageinput"
)

func TestReportPreservesOperationOnCancelledContext(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	var reporter usageinput.Reporter = tokenledger.New(db)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	at := time.Unix(123, 0).UTC()
	report := usageinput.Report{
		ID: "operation", Partial: true, At: at, Source: tokens.TokenLedgerSourceConversation,
		Phase: tokens.TokenLedgerPhaseChat, Status: tokens.TokenLedgerStatusFailed, SessionID: "chat", SandboxID: 42,
		Usage: &tokens.TokenUsage{InputTokens: 10, OutputTokens: 20, CacheReadTokens: 30, CacheWriteTokens: 40},
		ByModel: tokens.TokenUsageByModel{
			"m": {InputTokens: 1, OutputTokens: 2, CacheReadTokens: 3, CacheWriteTokens: 4, Source: tokens.TokenUsageSourceBridge, Filled: true},
		},
	}
	reporter.Report(ctx, report)
	reader := ledgerqueries.ReaderFor(db)
	rows, err := reader.Events(t.Context(), api.EventFilter{}, api.EventCursor{})
	if err != nil || len(rows) != 2 || rows[0].ReportID == "" || rows[0].ReportID != rows[1].ReportID {
		t.Fatalf("events = %+v, %v", rows, err)
	}
	want := map[string]tokens.ModelTokenUsage{
		"m":                           report.ByModel["m"],
		tokens.TokenUsageModelUnknown: {InputTokens: 9, OutputTokens: 18, CacheReadTokens: 27, CacheWriteTokens: 36, Source: tokens.TokenUsageSourceUnknown},
	}
	for _, row := range rows {
		bucket, ok := want[row.ModelKey]
		if !ok || !row.CreatedAt.Equal(at) || row.Source != api.SourceConversation || row.Phase != api.PhaseChat || row.Status != api.StatusFailed ||
			row.SessionID != report.SessionID || row.SandboxID != report.SandboxID || row.ModelSource != api.ModelSource(bucket.Source) || row.ModelFilled != bucket.Filled ||
			row.InputTokens != bucket.InputTokens || row.OutputTokens != bucket.OutputTokens || row.CacheReadTokens != bucket.CacheReadTokens || row.CacheWriteTokens != bucket.CacheWriteTokens {
			t.Fatalf("event = %+v, want bucket %+v", row, bucket)
		}
		delete(want, row.ModelKey)
	}
	if status, err := reader.Accounting(t.Context(), api.ReceiptFilter{SessionID: report.SessionID}); err != nil || status.IncompleteTurns != 1 {
		t.Fatalf("partial report = %+v, %v", status, err)
	}
}
