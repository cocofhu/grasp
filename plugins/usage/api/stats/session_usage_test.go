package stats

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	pricingconfig "github.com/cocofhu/grasp/plugins/identity/installation/api/pricing"
	"github.com/cocofhu/grasp/plugins/usage/api/pricing"
	"github.com/cocofhu/grasp/plugins/usage/api/queries"
	"github.com/cocofhu/grasp/plugins/usage/api/statstime"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

func TestReadConversationTaskTotalsAcrossResidentsExcludeSiblingConversations(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	settings := pricingconfig.New(db)
	ledger := queries.ReaderFor(db)
	if _, err := pricing.Save(settings, pricing.Table{Currency: "USD", Models: map[string]pricing.ModelPrice{"priced": {Input: 2, CacheWrite: 4}}}); err != nil {
		t.Fatal(err)
	}
	seedLedger(t, db,
		ledgertest.Event{SessionID: "chat", SandboxID: 11, Source: "conversation", Status: "ok", Phase: "chat", ModelKey: "priced", InputTokens: 1_000_000, ModelFilled: true},
		ledgertest.Event{SessionID: "chat", SandboxID: 15, Source: "conversation", Status: "ok", Phase: "chat", ModelKey: "priced", CacheWriteTokens: 500_000},
		ledgertest.Event{SessionID: "chat", SandboxID: 15, Source: "conversation", Status: "failed", Phase: "chat", ModelKey: "unknown", OutputTokens: 50},
		ledgertest.Event{SessionID: "other", SandboxID: 15, Source: "conversation", Status: "ok", Phase: "chat", ModelKey: "priced", CacheWriteTokens: 200_000},
	)
	info, err := ReadConversationTask(t.Context(), ledger, settings, "chat")
	if err != nil {
		t.Fatal(err)
	}
	u := info.Usage
	if !u.Reported || u.Total != 1_500_050 || u.UnpricedTotal != 50 || u.Currency != "USD" || u.Cost == nil || !approxEqual(*u.Cost, 4) {
		t.Fatalf("usage across two residents: %+v", u)
	}
	if bucket := u.ByModel["priced"]; !bucket.Filled || bucket.Source != tokens.TokenUsageSourceBridge || bucket.Total() != 1_500_000 {
		t.Errorf("bridge attribution: %+v", bucket)
	}
	if bucket := u.ByModel[tokens.TokenUsageModelUnknown]; bucket.Source != tokens.TokenUsageSourceUnknown || bucket.OutputTokens != 50 {
		t.Errorf("unknown attribution: %+v", bucket)
	}
	empty, err := ReadConversationTask(t.Context(), ledger, settings, "empty")
	if err != nil || empty.Usage.Reported || empty.Usage.Cost != nil {
		t.Fatalf("empty session: %+v %v", empty, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ReadConversationTask(ctx, ledger, settings, "chat"); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled read: %v", err)
	}
}

func TestUsageBucketsWithoutAnExplicitStartIgnoreMalformedKeys(t *testing.T) {
	now := time.Date(2026, 1, 2, 1, 45, 0, 0, time.UTC)
	for _, tc := range []struct {
		width TokenStatsBucket
		start string
		want  []string
	}{
		{TokenStatsBucketHour, "2026-01-01T23", []string{"2026-01-01T23", "2026-01-02T00", "2026-01-02T01"}},
		{TokenStatsBucketDay, "2025-12-31", []string{"2025-12-31", "2026-01-01", "2026-01-02"}},
		{TokenStatsBucketWeek, "2025-W52", []string{"2025-W52", "2026-W01"}},
	} {
		keys := map[string]struct{}{tc.start: {}, "invalid": {}, "2025-W99": {}}
		got := fillBucketKeys(now, time.Time{}, false, tc.width, keys)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v want %v", tc.width, got, tc.want)
		}
	}
	spec, err := parseTokenStatsWindow(TokenStatsWindow90d)
	if err != nil || spec.days != 90 || spec.bucketWidth != TokenStatsBucketDay {
		t.Errorf("quarter: %+v %v", spec, err)
	}
	offset := 14*60 + 1
	if _, _, err := statstime.Location("", &offset); !errors.Is(err, statstime.ErrInvalidTimezone) {
		t.Errorf("offset beyond 14h accepted: %v", err)
	}
}
