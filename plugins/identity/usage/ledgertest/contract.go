package ledgertest

import (
	"fmt"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/identity/usage/api"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/usageinput"
)

// Ledger is the recorded usage and read projection exercised by the contract.
type Ledger interface {
	usageinput.Reporter
	api.Reader
}

// RunContractTests runs the same recording and query cases on a fresh ledger.
func RunContractTests(t *testing.T, open func(*testing.T) Ledger) {
	t.Helper()
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	for _, fixture := range []struct {
		name string
		test func(*testing.T, Ledger, time.Time)
	}{
		{"deduplication_and_finalization", checkFinalization},
		{"unavailable_and_reported_zero", checkMeasuredZero},
		{"event_cursor_and_inclusive_totals", checkEventBounds},
		{"receipt_dimensions_and_bounds", checkReceiptFilters},
		{"case_sensitive_thread_usage", checkSessionUsage},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			fixture.test(t, open(t), at)
		})
	}
}

func readEvents(t *testing.T, ledger api.Reader, filter api.EventFilter, cursor api.EventCursor) []api.Event {
	t.Helper()
	events, err := ledger.Events(t.Context(), filter, cursor)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func requireAccounting(t *testing.T, ledger api.Reader, filter api.ReceiptFilter, incomplete int64) {
	t.Helper()
	got, err := ledger.Accounting(t.Context(), filter)
	want := api.AccountingStatus{Incomplete: incomplete > 0, IncompleteTurns: incomplete}
	if err != nil || got != want {
		t.Fatalf("Accounting = %+v, %v, want %+v", got, err, want)
	}
}

func checkFinalization(t *testing.T, ledger Ledger, at time.Time) {
	ctx := t.Context()
	const writer, reviewer = "writer", "reviewer"
	entry := usageinput.Report{ID: "operation", At: at, Source: tokens.TokenLedgerSourceConversation, SessionID: writer, Partial: true}
	ledger.Report(ctx, entry)
	if rows := readEvents(t, ledger, api.EventFilter{}, api.EventCursor{}); len(rows) != 0 {
		t.Fatalf("unavailable report wrote events: %+v", rows)
	}
	requireAccounting(t, ledger, api.ReceiptFilter{}, 1)

	entry.Usage = &tokens.TokenUsage{InputTokens: 12}
	ledger.Report(ctx, entry)
	ledger.Report(ctx, entry)
	partial := readEvents(t, ledger, api.EventFilter{}, api.EventCursor{})
	if len(partial) != 1 || partial[0].Total() != 12 || partial[0].Status != api.StatusOK {
		t.Fatalf("partial report = %+v", partial)
	}
	entry.Usage = &tokens.TokenUsage{InputTokens: 15}
	ledger.Report(ctx, entry)
	if rows := readEvents(t, ledger, api.EventFilter{}, api.EventCursor{}); len(rows) != 1 || rows[0].Total() != 15 {
		t.Fatalf("larger partial report = %+v", rows)
	}

	final := entry
	final.Partial = false
	final.Usage = &tokens.TokenUsage{InputTokens: 5, OutputTokens: 2}
	ledger.Report(ctx, final)
	settled := readEvents(t, ledger, api.EventFilter{}, api.EventCursor{})
	if len(settled) != 1 || settled[0].Total() != 7 || settled[0].ReportID != partial[0].ReportID {
		t.Fatalf("final report = %+v, partial = %+v", settled, partial)
	}
	ledger.Report(ctx, final)
	entry.Usage = &tokens.TokenUsage{InputTokens: 90}
	ledger.Report(ctx, entry)
	if rows := readEvents(t, ledger, api.EventFilter{}, api.EventCursor{}); len(rows) != 1 ||
		rows[0].ID != settled[0].ID || rows[0].Total() != 7 {
		t.Fatalf("replay changed the settled report: %+v", rows)
	}
	requireAccounting(t, ledger, api.ReceiptFilter{}, 0)

	final.SessionID = reviewer
	ledger.Report(ctx, final)
	rows := readEvents(t, ledger, api.EventFilter{}, api.EventCursor{})
	if len(rows) != 2 || rows[0].SessionID != writer || rows[1].SessionID != reviewer ||
		rows[0].ReportID == rows[1].ReportID {
		t.Fatalf("operation IDs from different sessions: %+v", rows)
	}
}

func checkMeasuredZero(t *testing.T, ledger Ledger, at time.Time) {
	ctx := t.Context()
	const thread = "empty-then-zero"
	ledger.Report(ctx, usageinput.Report{})
	totals, err := ledger.PlatformTotals(ctx, at, at)
	if err != nil || totals != (api.Totals{}) {
		t.Fatalf("empty totals = %+v, %v", totals, err)
	}
	requireAccounting(t, ledger, api.ReceiptFilter{}, 0)

	missing := usageinput.Report{ID: "missing-measurement", Source: tokens.TokenLedgerSourceConversation, At: at, SessionID: thread}
	ledger.Report(ctx, missing)
	if rows := readEvents(t, ledger, api.EventFilter{}, api.EventCursor{}); len(rows) != 0 {
		t.Fatalf("missing usage wrote events: %+v", rows)
	}
	missing.ID = "measured-zero"
	missing.Usage = &tokens.TokenUsage{}
	ledger.Report(ctx, missing)
	rows := readEvents(t, ledger, api.EventFilter{}, api.EventCursor{})
	if len(rows) != 1 || rows[0].Total() != 0 || rows[0].ModelKey != tokens.TokenUsageModelUnknown ||
		rows[0].ModelSource != api.ModelSourceUnknown {
		t.Fatalf("reported-zero events = %+v", rows)
	}
	totals, err = ledger.PlatformTotals(ctx, at, at)
	if err != nil || totals != (api.Totals{Reports: 1}) {
		t.Fatalf("reported-zero totals = %+v, %v", totals, err)
	}

	missing.ID = "invalid-measurement"
	missing.Usage = &tokens.TokenUsage{InputTokens: -1}
	ledger.Report(ctx, missing)
	missing.ID = "already-recorded"
	missing.Usage = &tokens.TokenUsage{InputTokens: 90, LedgerRecorded: true}
	ledger.Report(ctx, missing)
	requireAccounting(t, ledger, api.ReceiptFilter{}, 2)
	if rows = readEvents(t, ledger, api.EventFilter{}, api.EventCursor{}); len(rows) != 1 || rows[0].Total() != 0 {
		t.Fatalf("invalid or already-recorded usage changed events: %+v", rows)
	}
	usage, err := ledger.SessionUsage(ctx, thread)
	if err != nil || usage.Reported != 1 || usage.Incomplete != 2 || len(usage.Buckets) != 1 {
		t.Fatalf("reported-zero thread usage = %+v, %v", usage, err)
	}
}

func checkEventBounds(t *testing.T, ledger Ledger, start time.Time) {
	ctx := t.Context()
	end := start.Add(2 * time.Second)
	for _, entry := range []usageinput.Report{
		{ID: "before", At: start.Add(-time.Second), Source: tokens.TokenLedgerSourceConversation, Usage: &tokens.TokenUsage{InputTokens: 3}},
		{
			ID: "start", At: start, Source: tokens.TokenLedgerSourceConversation, Usage: &tokens.TokenUsage{InputTokens: 9, OutputTokens: 5},
			ByModel: tokens.TokenUsageByModel{" model-a ": {InputTokens: 4, OutputTokens: 5, Source: tokens.TokenUsageSourceUpstream}},
		},
		{ID: "end", At: end, Source: tokens.TokenLedgerSourceConversation, Usage: &tokens.TokenUsage{InputTokens: 7}},
		{ID: "after", At: end.Add(time.Second), Source: tokens.TokenLedgerSourceConversation, Usage: &tokens.TokenUsage{InputTokens: 11}},
	} {
		ledger.Report(ctx, entry)
	}
	filter := api.EventFilter{Since: &start, Sources: []api.Source{api.SourceConversation}}
	rows := readEvents(t, ledger, filter, api.EventCursor{})
	if len(rows) != 4 || !rows[0].CreatedAt.Equal(start) || !rows[1].CreatedAt.Equal(start) ||
		rows[2].Source != api.SourceConversation || rows[2].ID <= rows[1].ID || rows[1].ID <= rows[0].ID {
		t.Fatalf("filtered events = %+v", rows)
	}
	byModel := map[string]int64{rows[0].ModelKey: rows[0].Total(), rows[1].ModelKey: rows[1].Total()}
	if byModel["model-a"] != 9 || byModel[tokens.TokenUsageModelUnknown] != 5 {
		t.Fatalf("model bucket remainder = %+v", byModel)
	}
	next := readEvents(t, ledger, filter, api.EventCursor{AfterID: rows[0].ID})
	if len(next) != 3 || next[0].ID != rows[1].ID || next[1].ID != rows[2].ID {
		t.Fatalf("events after %d = %+v", rows[0].ID, next)
	}
	totals, err := ledger.PlatformTotals(ctx, start, end)
	if err != nil || totals != (api.Totals{Reports: 5, Cumulative: 35, Today: 21}) {
		t.Fatalf("inclusive platform totals = %+v, %v", totals, err)
	}
	sources, err := ledger.SourceTotals(ctx)
	bySource := make(map[api.Source]int64, len(sources))
	for _, source := range sources {
		bySource[source.Source] = source.Total
	}
	if err != nil || len(sources) != 1 || bySource[api.SourceConversation] != 35 {
		t.Fatalf("totals by source = %+v, %v", sources, err)
	}
}

func checkReceiptFilters(t *testing.T, ledger Ledger, start time.Time) {
	ctx := t.Context()
	end := start.Add(2 * time.Second)
	entry := usageinput.Report{
		ID: "start-receipt", At: start, Source: tokens.TokenLedgerSourceConversation, Phase: tokens.TokenLedgerPhaseChat, Status: tokens.TokenLedgerStatusFailed,
		SessionID: "target",
	}
	ledger.Report(ctx, entry)
	last := entry
	last.ID, last.At = "end-receipt", end
	ledger.Report(ctx, last)
	for i, change := range []func(*usageinput.Report){
		func(e *usageinput.Report) { e.At = start.Add(-time.Second) },
		func(e *usageinput.Report) { e.At = end.Add(time.Second) },
		func(e *usageinput.Report) { e.SessionID = "other-session" },
		func(e *usageinput.Report) { e.Phase = tokens.TokenLedgerPhaseUnset },
		func(e *usageinput.Report) { e.Status = tokens.TokenLedgerStatusCancelled },
		func(e *usageinput.Report) { e.Usage = &tokens.TokenUsage{} },
	} {
		record := entry
		record.ID = fmt.Sprintf("excluded-%d", i)
		change(&record)
		ledger.Report(ctx, record)
	}
	requireAccounting(t, ledger, api.ReceiptFilter{
		Since: &start, Through: &end, Source: api.Source(entry.Source), Phase: api.Phase(entry.Phase), Status: api.Status(entry.Status),
		SessionID: entry.SessionID,
	}, 2)
}

func checkSessionUsage(t *testing.T, ledger Ledger, at time.Time) {
	ctx := t.Context()
	const thread = "target-thread"
	entries := []usageinput.Report{
		{
			ID: "case-one", At: at, Source: tokens.TokenLedgerSourceConversation, SessionID: thread,
			ByModel: tokens.TokenUsageByModel{"Model-X": {InputTokens: 4, OutputTokens: 2}},
		},
		{
			ID: "case-two", At: at, Source: tokens.TokenLedgerSourceConversation, SessionID: thread, Partial: true,
			ByModel: tokens.TokenUsageByModel{"Model-X": {InputTokens: 6, CacheReadTokens: 1, Source: tokens.TokenUsageSourceBridge}},
		},
		{
			ID: "other-case", At: at, Source: tokens.TokenLedgerSourceConversation, SessionID: thread,
			ByModel: tokens.TokenUsageByModel{"model-x": {InputTokens: 11, CacheWriteTokens: 2}},
		},
		{ID: "unavailable-thread", At: at, Source: tokens.TokenLedgerSourceConversation, SessionID: thread},
		{ID: "unrelated-thread", At: at, Source: tokens.TokenLedgerSourceConversation, SessionID: "other-thread", Usage: &tokens.TokenUsage{InputTokens: 99}},
	}
	for _, entry := range entries {
		ledger.Report(ctx, entry)
	}
	got, err := ledger.SessionUsage(ctx, thread)
	if err != nil || got.Reported != 3 || got.Incomplete != 2 || len(got.Buckets) != 2 {
		t.Fatalf("thread usage = %+v, %v", got, err)
	}
	buckets := make(map[string]api.ModelUsage, len(got.Buckets))
	for _, bucket := range got.Buckets {
		buckets[bucket.ModelKey] = bucket.ModelUsage
	}
	if buckets["Model-X"] != (api.ModelUsage{InputTokens: 10, OutputTokens: 2, CacheReadTokens: 1, Filled: true}) ||
		buckets["model-x"] != (api.ModelUsage{InputTokens: 11, CacheWriteTokens: 2}) {
		t.Fatalf("case-sensitive thread buckets = %+v", buckets)
	}
}
