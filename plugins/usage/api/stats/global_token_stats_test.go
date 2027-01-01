package stats

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/installation"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/identity/installation/installationtest"
	"github.com/cocofhu/grasp/plugins/usage/api"
	"github.com/cocofhu/grasp/plugins/usage/api/pricing"
	"github.com/cocofhu/grasp/plugins/usage/api/queries"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

func TestGlobalTokenStatsEmpty(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "global_token_empty.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := testStats(db)
	now := time.Date(2026, 7, 25, 12, 0, 0, 0, time.UTC)

	res, err := s.GlobalTokenStats(context.Background(), GlobalTokenStatsQuery{
		Window:   TokenStatsWindow30d,
		Timezone: "Asia/Shanghai",
		Now:      now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Empty {
		t.Fatalf("expected empty, got total=%d", res.KPI.Total)
	}
}

func TestGlobalTokenStatsAggregation(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "global_token_agg.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := testStats(db)

	now := time.Date(2026, 7, 25, 12, 0, 0, 0, time.UTC)
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}

	err = installationtest.SeedProfile(db, "GlobalStats", "")
	if err != nil {
		t.Fatal(err)
	}
	dayIn := time.Date(2026, 7, 24, 10, 0, 0, 0, loc).UTC()
	seedLedger(t, db, ledgertest.Event{CreatedAt: dayIn, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session-g1", ModelKey: tokens.TokenUsageModelUnknown, InputTokens: 100, OutputTokens: 50, CacheReadTokens: 10, CacheWriteTokens: 5})

	res, err := s.GlobalTokenStats(context.Background(), GlobalTokenStatsQuery{
		Window:   TokenStatsWindow7d,
		Timezone: "Asia/Shanghai",
		Now:      now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Empty {
		t.Fatal("expected non-empty global stats")
	}
	if res.KPI.ThreadCount != 1 || res.KPI.Total != 165 {
		t.Fatalf("expected positive total, got %d", res.KPI.Total)
	}
	if len(res.Trend) == 0 {
		t.Fatal("expected trend buckets")
	}
	if res.KPI.CacheReadTokens != 10 || res.KPI.CacheWriteTokens != 5 {
		t.Fatalf("expected cache tokens 10/5, got %d/%d", res.KPI.CacheReadTokens, res.KPI.CacheWriteTokens)
	}
}

func TestGlobalTokenStatsModelRebucketByDefaultModel(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "global_token_rebucket.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := testStats(db)

	now := time.Date(2026, 7, 25, 12, 0, 0, 0, time.UTC)
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}

	err = installationtest.SeedProfile(db, "Grasp", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := installation.New(db).Update(installationapi.InstallationPatch{UnknownModelDisplayName: new("kimi-k3")}); err != nil {
		t.Fatal(err)
	}
	dayIn := time.Date(2026, 7, 24, 10, 0, 0, 0, loc).UTC()
	seedLedger(t, db, ledgertest.Event{CreatedAt: dayIn, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session-rb1", ModelKey: tokens.TokenUsageModelUnknown, InputTokens: 60, OutputTokens: 40})
	seedLedger(t, db, ledgertest.Event{CreatedAt: dayIn, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session-rb1", ModelKey: "kimi-k3", InputTokens: 100, OutputTokens: 50})

	res, err := s.GlobalTokenStats(context.Background(), GlobalTokenStatsQuery{
		Window:   TokenStatsWindow7d,
		Timezone: "Asia/Shanghai",
		Now:      now,
	})
	if err != nil {
		t.Fatal(err)
	}
	var kimiTotal int64
	var hasUnknown bool
	for _, m := range res.ModelRanking {
		if m.ModelKey == "kimi-k3" {
			kimiTotal = m.Total
		}
		if m.ModelKey == tokens.TokenUsageModelUnknown {
			hasUnknown = true
		}
	}
	if kimiTotal != 250 {
		t.Fatalf("expected kimi-k3 total 250 after rebucket, got %d", kimiTotal)
	}
	if hasUnknown {
		t.Fatal("expected no unknown bucket when default model is configured")
	}
	if res.KPI.Total != 250 {
		t.Fatalf("expected KPI total unchanged at 250, got %d", res.KPI.Total)
	}
}

func TestUnknownModelMappingPricesReportsWithoutChangingTheLedger(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	reports := testStats(db)
	ledger := queries.ReaderFor(db)
	profile := installation.New(db)
	if _, err := pricing.Save(reports.Pricing, pricing.Table{
		Currency: "USD", Models: map[string]pricing.ModelPrice{"priced": {Input: 2}},
	}); err != nil {
		t.Fatal(err)
	}
	const unknown = tokens.TokenUsageModelUnknown
	now := time.Date(2026, 7, 25, 12, 0, 0, 0, time.UTC)
	seedLedger(t, db,
		ledgertest.Event{CreatedAt: now.Add(-time.Hour), Source: "conversation", SessionID: "chat", ModelKey: unknown, InputTokens: 1_000_000},
		ledgertest.Event{CreatedAt: now.Add(-time.Hour), Source: "conversation", SessionID: "chat", ModelKey: "priced", InputTokens: 2_000_000},
	)
	global := func(t *testing.T, key string) GlobalTokenStatsResult {
		t.Helper()
		result, err := reports.GlobalTokenStats(t.Context(), GlobalTokenStatsQuery{
			Window: TokenStatsWindow7d, Timezone: "UTC", Now: now, ModelKey: key,
		})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	for _, tc := range []struct {
		name           string
		alias          *string
		key            string
		filteredTokens int64
		wantRows       int
		cost           float64
		unpriced       int64
	}{
		{"unset", nil, unknown, 1_000_000, 2, 4, 1_000_000},
		{"same model", new(" priced "), "priced", 3_000_000, 1, 6, 0},
		{"missing price", new("unpriced"), "unpriced", 1_000_000, 2, 4, 1_000_000},
		{"cleared", new(""), unknown, 1_000_000, 2, 4, 1_000_000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.alias != nil {
				if _, err := profile.Update(installationapi.InstallationPatch{UnknownModelDisplayName: tc.alias}); err != nil {
					t.Fatal(err)
				}
			}
			all := global(t, "")
			if len(all.ModelRanking) != tc.wantRows || all.KPI.Total != 3_000_000 ||
				all.KPI.UnpricedTotal != tc.unpriced || !approxEqual(all.KPI.Cost, tc.cost) {
				t.Fatalf("global: %+v, ranking: %+v", all.KPI, all.ModelRanking)
			}
			checkUnknownModelFilters(t, global, tc.key, tc.filteredTokens)
			checkOriginalUsage(t, ledger, reports.Pricing, tc.unpriced, tc.cost)
		})
	}
}

func checkUnknownModelFilters(t *testing.T, global func(*testing.T, string) GlobalTokenStatsResult, key string, filteredTokens int64) {
	const unknown = tokens.TokenUsageModelUnknown
	t.Helper()
	raw := global(t, unknown)
	if raw.KPI.Total != 1_000_000 || len(raw.ModelRanking) != 1 {
		t.Fatalf("original filter: %+v", raw)
	}
	model := raw.ModelRanking[0]
	if model.ModelKey != key {
		t.Fatalf("original filter returned %+v, want model key %q", model, key)
	}
	if key == unknown {
		if !model.Unknown || model.Name != "" {
			t.Fatalf("unmapped: %+v", model)
		}
		return
	}
	if got := global(t, key).KPI.Total; got != filteredTokens {
		t.Fatalf("filter %q: got %d tokens, want %d", key, got, filteredTokens)
	}
}

func checkOriginalUsage(t *testing.T, ledger *queries.Reader, settings pricing.Settings, unpriced int64, cost float64) {
	t.Helper()
	const unknown = tokens.TokenUsageModelUnknown
	info, err := ReadConversationTask(t.Context(), ledger, settings, "chat")
	if err != nil {
		t.Fatal(err)
	}
	u := info.Usage
	if len(u.ByModel) != 2 || u.ByModel[unknown].InputTokens != 1_000_000 || u.ByModel["priced"].InputTokens != 2_000_000 ||
		u.Total != 3_000_000 || u.UnpricedTotal != unpriced || u.Cost == nil || !approxEqual(*u.Cost, cost) {
		t.Fatalf("session: %+v", u)
	}
	rows, err := ledger.Events(t.Context(), api.EventFilter{}, api.EventCursor{})
	if err != nil || len(rows) != 2 || rows[0].ModelKey != unknown || rows[1].ModelKey != "priced" {
		t.Fatalf("stored rows changed: %+v %v", rows, err)
	}
}

func TestGlobalTokenStatsModelFilterAfterRebucket(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "global_token_rebucket_filter.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := testStats(db)

	now := time.Date(2026, 7, 25, 12, 0, 0, 0, time.UTC)
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}

	err = installationtest.SeedProfile(db, "Grasp", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := installation.New(db).Update(installationapi.InstallationPatch{UnknownModelDisplayName: new("kimi-k3")}); err != nil {
		t.Fatal(err)
	}
	dayIn := time.Date(2026, 7, 24, 10, 0, 0, 0, loc).UTC()
	seedLedger(t, db, ledgertest.Event{CreatedAt: dayIn, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session-rbf1", ModelKey: tokens.TokenUsageModelUnknown, InputTokens: 60, OutputTokens: 40})
	seedLedger(t, db, ledgertest.Event{CreatedAt: dayIn, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session-rbf1", ModelKey: "kimi-k3", InputTokens: 100, OutputTokens: 50})

	unfiltered, err := s.GlobalTokenStats(context.Background(), GlobalTokenStatsQuery{
		Window:   TokenStatsWindow7d,
		Timezone: "Asia/Shanghai",
		Now:      now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if unfiltered.KPI.Total != 250 {
		t.Fatalf("expected unfiltered KPI total 250, got %d", unfiltered.KPI.Total)
	}

	filtered, err := s.GlobalTokenStats(context.Background(), GlobalTokenStatsQuery{
		Window:   TokenStatsWindow7d,
		Timezone: "Asia/Shanghai",
		ModelKey: "kimi-k3",
		Now:      now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if filtered.KPI.Total != 250 {
		t.Fatalf("expected filtered kimi-k3 KPI total 250, got %d", filtered.KPI.Total)
	}
	var kimiTotal int64
	for _, m := range filtered.ModelRanking {
		if m.ModelKey == "kimi-k3" {
			kimiTotal = m.Total
		}
	}
	if kimiTotal != 250 {
		t.Fatalf("expected filtered kimi-k3 ranking total 250, got %d", kimiTotal)
	}
}

func TestGlobalTokenStats24hPrevWindowDelta(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "global_token_24h.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := testStats(db)
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 7, 25, 12, 0, 0, 0, time.UTC) // 20:00 Shanghai
	err = installationtest.SeedProfile(db, "G24h", "")
	if err != nil {
		t.Fatal(err)
	}

	// Previous 24h: [Jul 23 20:00, Jul 24 20:00) Shanghai — 100 tokens at Jul 24 10:00.
	prevTS := time.Date(2026, 7, 24, 10, 0, 0, 0, loc).UTC()
	seedLedger(t, db, ledgertest.Event{CreatedAt: prevTS, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session-prev", ModelKey: tokens.TokenUsageModelUnknown, InputTokens: 100})
	// Current 24h: [Jul 24 20:00, Jul 25 20:00] — 200 tokens at Jul 25 08:00.
	curTS := time.Date(2026, 7, 25, 8, 0, 0, 0, loc).UTC()
	seedLedger(t, db, ledgertest.Event{CreatedAt: curTS, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session-cur", ModelKey: tokens.TokenUsageModelUnknown, InputTokens: 200})

	res, err := s.GlobalTokenStats(context.Background(), GlobalTokenStatsQuery{
		Window:   TokenStatsWindow24h,
		Timezone: "Asia/Shanghai",
		Now:      now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Empty {
		t.Fatal("expected non-empty")
	}
	if res.Window != TokenStatsWindow24h || res.BucketWidth != TokenStatsBucketHour {
		t.Fatalf("window=%s bucketWidth=%s", res.Window, res.BucketWidth)
	}
	if res.KPI.Total != 200 {
		t.Fatalf("kpi.total=%d want 200", res.KPI.Total)
	}
	if res.KPI.PrevTotal == nil || *res.KPI.PrevTotal != 100 {
		t.Fatalf("kpi.prevTotal=%v want 100", res.KPI.PrevTotal)
	}
	if res.KPI.DeltaPct == nil || *res.KPI.DeltaPct != 100 {
		t.Fatalf("kpi.deltaPct=%v want 100", res.KPI.DeltaPct)
	}
	if len(res.Trend) != 25 {
		t.Fatalf("trend len=%d want 25 hour buckets", len(res.Trend))
	}
	if len(res.PrevTrend) != 25 {
		t.Fatalf("prevTrend len=%d want 25", len(res.PrevTrend))
	}
}

func TestGlobalTokenStats24hEmptyWindow(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "global_token_24h_empty.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := testStats(db)
	now := time.Date(2026, 7, 25, 12, 0, 0, 0, time.UTC)
	if err := installationtest.SeedProfile(db, "EmptyG24h", ""); err != nil {
		t.Fatal(err)
	}
	res, err := s.GlobalTokenStats(context.Background(), GlobalTokenStatsQuery{
		Window:   TokenStatsWindow24h,
		Timezone: "Asia/Shanghai",
		Now:      now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Empty {
		t.Fatalf("expected empty, got total=%d", res.KPI.Total)
	}
}

func TestGlobalTokenStatsOmitsWindowDefaultsAll(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "global_token_omit_window.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := testStats(db)
	now := time.Date(2026, 7, 25, 12, 0, 0, 0, time.UTC)
	res, err := s.GlobalTokenStats(context.Background(), GlobalTokenStatsQuery{
		Timezone: "UTC",
		Now:      now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Window != TokenStatsWindowAll {
		t.Fatalf("omitted window want all, got %s", res.Window)
	}
	if res.BucketWidth != TokenStatsBucketWeek {
		t.Fatalf("all should use week buckets, got %s", res.BucketWidth)
	}
}

func TestGlobalTokenStatsRankRowsIncludeTokenParts(t *testing.T) {
	cur := &globalAgg{
		models:       map[string]*tokenModelAgg{},
		modelBuckets: map[string]map[string]*tokenBucketAgg{},
	}
	for i := 0; i < 11; i++ {
		key := fmt.Sprintf("model-%02d", i)
		input := int64(100 - i)
		output := int64(i + 1)
		cacheRead := int64(i + 2)
		cacheWrite := int64(i + 3)
		total := input + output + cacheRead + cacheWrite
		cur.models[key] = &tokenModelAgg{total: total}
		cur.modelBuckets[key] = map[string]*tokenBucketAgg{
			"2026-07-25": {
				input: input, output: output,
				cacheRead: cacheRead, cacheWrite: cacheWrite,
			},
		}

	}

	modelRows, _ := buildGlobalModelStats(cur)
	assertTokenPartsMatchModelTotals(t, modelRows)
	if len(modelRows) != 11 || !modelRows[len(modelRows)-1].Other {
		t.Fatalf("expected model Top10 + other, got %+v", modelRows)
	}

}

func assertTokenPartsMatchModelTotals(t *testing.T, rows []TokenStatsModel) {
	t.Helper()
	for _, row := range rows {
		parts := row.InputTokens + row.OutputTokens + row.CacheReadTokens + row.CacheWriteTokens
		if parts != row.Total {
			t.Fatalf("model %q parts=%d total=%d row=%+v", row.Name, parts, row.Total, row)
		}
	}
}

func TestGlobalTokenStatsHourTrendAcrossOffsetTransitions(t *testing.T) {
	for _, tc := range []struct {
		zone, day string
		events    map[time.Time]int64
	}{
		// Clocks go back two hours, so 01:00 and 02:00 both repeat.
		{"Antarctica/Troll", "2026-10-25", map[time.Time]int64{
			time.Date(2026, 10, 24, 23, 30, 0, 0, time.UTC): 10,
			time.Date(2026, 10, 25, 1, 30, 0, 0, time.UTC):  20,
		}},
		// Clocks shift by 30 minutes; the events fall in local hour 23.
		{"Australia/Lord_Howe", "2026-04-05", map[time.Time]int64{
			time.Date(2026, 4, 5, 13, 0, 0, 0, time.UTC): 30,
		}},
		{"Australia/Lord_Howe", "2026-10-04", map[time.Time]int64{
			time.Date(2026, 10, 4, 12, 30, 0, 0, time.UTC): 30,
		}},
	} {
		t.Run(tc.zone+"/"+tc.day, func(t *testing.T) {
			db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "global_token_dst.db"))
			if err != nil {
				t.Fatal(err)
			}
			s := testStats(db)
			if err := installationtest.SeedProfile(db, "GDst", ""); err != nil {
				t.Fatal(err)
			}
			for at, input := range tc.events {
				seedLedger(t, db, ledgertest.Event{CreatedAt: at, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session-dst", ModelKey: tokens.TokenUsageModelUnknown, InputTokens: input})
			}

			res, err := s.GlobalTokenStats(context.Background(), GlobalTokenStatsQuery{
				From:     tc.day,
				To:       tc.day,
				Timezone: tc.zone,
				Now:      time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
			})
			if err != nil {
				t.Fatal(err)
			}
			if res.BucketWidth != TokenStatsBucketHour || res.KPI.Total != 30 {
				t.Fatalf("bucketWidth=%s kpi.total=%d want hour/30", res.BucketWidth, res.KPI.Total)
			}
			var sum int64
			got := make([]string, 0, len(res.Trend))
			for _, b := range res.Trend {
				got = append(got, b.Bucket)
				sum += b.Total
			}
			want := make([]string, 24)
			for h := range want {
				want[h] = fmt.Sprintf("%sT%02d", tc.day, h)
			}
			if !slices.Equal(got, want) {
				t.Errorf("hour keys=%v want %v", got, want)
			}
			if sum != res.KPI.Total {
				t.Errorf("trend sum=%d want %d", sum, res.KPI.Total)
			}
		})
	}
}
