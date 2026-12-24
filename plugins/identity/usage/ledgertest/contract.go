package ledgertest

import (
	"fmt"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/identity/usage/api"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
)

// Ledger is the recorded usage and read projection exercised by the contract.
type Ledger interface {
	api.Writer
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
	entry := api.Entry{ID: "operation", At: at, Source: api.SourceConversation, SessionID: writer, Partial: true}
	ledger.Record(ctx, entry)
	if rows := readEvents(t, ledger, api.EventFilter{}, api.EventCursor{}); len(rows) != 0 {
		t.Fatalf("unavailable report wrote events: %+v", rows)
	}
	requireAccounting(t, ledger, api.ReceiptFilter{}, 1)

	entry.Usage = &api.Usage{InputTokens: 12}
	ledger.Record(ctx, entry)
	ledger.Record(ctx, entry)
	partial := readEvents(t, ledger, api.EventFilter{}, api.EventCursor{})
	if len(partial) != 1 || partial[0].Total() != 12 || partial[0].Status != api.StatusOK {
		t.Fatalf("partial report = %+v", partial)
	}
	entry.Usage = &api.Usage{InputTokens: 15}
	ledger.Record(ctx, entry)
	if rows := readEvents(t, ledger, api.EventFilter{}, api.EventCursor{}); len(rows) != 1 || rows[0].Total() != 15 {
		t.Fatalf("larger partial report = %+v", rows)
	}

	final := entry
	final.Partial = false
	final.Usage = &api.Usage{InputTokens: 5, OutputTokens: 2}
	ledger.Record(ctx, final)
	settled := readEvents(t, ledger, api.EventFilter{}, api.EventCursor{})
	if len(settled) != 1 || settled[0].Total() != 7 || settled[0].ReportID != partial[0].ReportID {
		t.Fatalf("final report = %+v, partial = %+v", settled, partial)
	}
	ledger.Record(ctx, final)
	entry.Usage = &api.Usage{InputTokens: 90}
	ledger.Record(ctx, entry)
	if rows := readEvents(t, ledger, api.EventFilter{}, api.EventCursor{}); len(rows) != 1 ||
		rows[0].ID != settled[0].ID || rows[0].Total() != 7 {
		t.Fatalf("replay changed the settled report: %+v", rows)
	}
	requireAccounting(t, ledger, api.ReceiptFilter{}, 0)

	final.SessionID = reviewer
	ledger.Record(ctx, final)
	rows := readEvents(t, ledger, api.EventFilter{}, api.EventCursor{})
	if len(rows) != 2 || rows[0].SessionID != writer || rows[1].SessionID != reviewer ||
		rows[0].ReportID == rows[1].ReportID {
		t.Fatalf("operation IDs from different sessions: %+v", rows)
	}
}

func checkMeasuredZero(t *testing.T, ledger Ledger, at time.Time) {
	ctx := t.Context()
	const thread = "empty-then-zero"
	ledger.Record(ctx, api.Entry{})
	totals, err := ledger.PlatformTotals(ctx, at, at)
	if err != nil || totals != (api.Totals{}) {
		t.Fatalf("empty totals = %+v, %v", totals, err)
	}
	requireAccounting(t, ledger, api.ReceiptFilter{}, 0)

	missing := api.Entry{ID: "missing-measurement", Source: api.SourceConversation, At: at, SessionID: thread}
	ledger.Record(ctx, missing)
	if rows := readEvents(t, ledger, api.EventFilter{}, api.EventCursor{}); len(rows) != 0 {
		t.Fatalf("missing usage wrote events: %+v", rows)
	}
	missing.ID = "measured-zero"
	missing.Usage = &api.Usage{}
	ledger.Record(ctx, missing)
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
	missing.Usage = &api.Usage{InputTokens: -1}
	ledger.Record(ctx, missing)
	missing.ID = "already-recorded"
	missing.Usage = &api.Usage{InputTokens: 90, LedgerRecorded: true}
	ledger.Record(ctx, missing)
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
	for _, entry := range []api.Entry{
		{ID: "before", At: start.Add(-time.Second), Source: api.SourceConversation, Usage: &api.Usage{InputTokens: 3}},
		{
			ID: "start", At: start, Source: api.SourceConversation, Usage: &api.Usage{InputTokens: 9, OutputTokens: 5},
			ByModel: map[string]api.ModelUsage{" model-a ": {InputTokens: 4, OutputTokens: 5, Source: api.ModelSourceUpstream}},
		},
		{ID: "end", At: end, Source: api.SourceConversation, Usage: &api.Usage{InputTokens: 7}},
		{ID: "after", At: end.Add(time.Second), Source: api.SourceConversation, Usage: &api.Usage{InputTokens: 11}},
	} {
		ledger.Record(ctx, entry)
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
	entry := api.Entry{
		ID: "start-receipt", At: start, Source: api.SourceConversation, Phase: api.PhaseChat, Status: api.StatusFailed,
		SessionID: "target",
	}
	ledger.Record(ctx, entry)
	last := entry
	last.ID, last.At = "end-receipt", end
	ledger.Record(ctx, last)
	for i, change := range []func(*api.Entry){
		func(e *api.Entry) { e.At = start.Add(-time.Second) },
		func(e *api.Entry) { e.At = end.Add(time.Second) },
		func(e *api.Entry) { e.SessionID = "other-session" },
		func(e *api.Entry) { e.Phase = api.PhaseUnset },
		func(e *api.Entry) { e.Status = api.StatusCancelled },
		func(e *api.Entry) { e.Usage = &api.Usage{} },
	} {
		record := entry
		record.ID = fmt.Sprintf("excluded-%d", i)
		change(&record)
		ledger.Record(ctx, record)
	}
	requireAccounting(t, ledger, api.ReceiptFilter{
		Since: &start, Through: &end, Source: entry.Source, Phase: entry.Phase, Status: entry.Status,
		SessionID: entry.SessionID,
	}, 2)
}

func checkSessionUsage(t *testing.T, ledger Ledger, at time.Time) {
	ctx := t.Context()
	const thread = "target-thread"
	entries := []api.Entry{
		{
			ID: "case-one", At: at, Source: api.SourceConversation, SessionID: thread,
			ByModel: map[string]api.ModelUsage{"Model-X": {InputTokens: 4, OutputTokens: 2}},
		},
		{
			ID: "case-two", At: at, Source: api.SourceConversation, SessionID: thread, Partial: true,
			ByModel: map[string]api.ModelUsage{"Model-X": {InputTokens: 6, CacheReadTokens: 1, Source: api.ModelSourceBridge}},
		},
		{
			ID: "other-case", At: at, Source: api.SourceConversation, SessionID: thread,
			ByModel: map[string]api.ModelUsage{"model-x": {InputTokens: 11, CacheWriteTokens: 2}},
		},
		{ID: "unavailable-thread", At: at, Source: api.SourceConversation, SessionID: thread},
		{ID: "unrelated-thread", At: at, Source: api.SourceConversation, SessionID: "other-thread", Usage: &api.Usage{InputTokens: 99}},
	}
	for _, entry := range entries {
		ledger.Record(ctx, entry)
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
