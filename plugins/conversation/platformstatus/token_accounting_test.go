package platformstatus

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/conversation/platformstatus/api"
	pricingconfig "github.com/cocofhu/grasp/plugins/identity/installation/api/pricing"
	ledgerqueries "github.com/cocofhu/grasp/plugins/usage/api/queries"
	"github.com/cocofhu/grasp/plugins/usage/api/stats"
	"github.com/cocofhu/grasp/plugins/usage/api/statstime"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/usage/api/usageinput"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

func testStats(db *gorm.DB) *stats.Service {
	return &stats.Service{Ledger: ledgerqueries.ReaderFor(db), Pricing: pricingconfig.New(db)}
}

func TestTokenAccountingDistinguishesMissingZeroAndProvisionalReports(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "accounting.db"))
	if err != nil {
		t.Fatal(err)
	}
	w := testStats(db)
	d := testStatus(db)
	now := time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC)
	writer := ledgertest.Writer(db)
	entry := usageinput.Report{ID: "missing", At: now, Source: tokens.TokenLedgerSourceConversation}
	writer.Report(t.Context(), entry)
	assertStatus := func(wantTokens *int64, incomplete bool) {
		t.Helper()
		status, err := d.PlatformStatus(context.Background(), api.Query{Timezone: "UTC", Now: now})
		if err != nil {
			t.Fatal(err)
		}
		if (status.CumulativeTokens == nil) != (wantTokens == nil) || wantTokens != nil && *status.CumulativeTokens != *wantTokens || status.Accounting.Incomplete != incomplete {
			t.Fatalf("platform=%+v expected=%v incomplete=%v", status, wantTokens, incomplete)
		}
		global, err := w.GlobalTokenStats(context.Background(), stats.GlobalTokenStatsQuery{Window: stats.TokenStatsWindowAll, Timezone: "UTC", Now: now})
		if err != nil {
			t.Fatal(err)
		}
		if global.Accounting.Incomplete != incomplete {
			t.Fatalf("global=%+v", global.Accounting)
		}
	}
	assertStatus(nil, true)
	entry.Usage = &tokens.TokenUsage{}
	writer.Report(t.Context(), entry)
	zero := int64(0)
	assertStatus(&zero, false)
	entry.ID = "provisional"
	entry.Usage = &tokens.TokenUsage{InputTokens: 7}
	entry.Partial = true
	writer.Report(t.Context(), entry)
	seven := int64(7)
	assertStatus(&seven, true)
	entry.Usage = &tokens.TokenUsage{InputTokens: 19}
	entry.Partial = false
	writer.Report(t.Context(), entry)
	nineteen := int64(19)
	assertStatus(&nineteen, false)
}

func TestPlatformStatus_allLedgerSources(t *testing.T) {
	for _, tc := range []struct {
		name    string
		sources []tokens.TokenLedgerSource
		units   int64
	}{
		{name: "conversation_only", sources: []tokens.TokenLedgerSource{tokens.TokenLedgerSourceConversation}, units: 1},
		{name: "conversation_reported_zero", sources: []tokens.TokenLedgerSource{tokens.TokenLedgerSourceConversation}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "platform_sources.db"))
			if err != nil {
				t.Fatal(err)
			}
			reader := testStatus(db)
			loc := time.FixedZone("UTC+8", 8*3600)
			now := time.Date(2026, 8, 12, 0, 30, 0, 0, loc)
			midnight := statstime.StartOfDay(now)
			for _, source := range tc.sources {
				seedLedger(t, db,
					ledgertest.Event{
						CreatedAt: midnight.Add(-time.Second).UTC(), Source: source,
						Status: tokens.TokenLedgerStatusCancelled, InputTokens: 5 * tc.units,
					},
					ledgertest.Event{
						CreatedAt: now.Add(-time.Minute).UTC(), Source: source,
						Status:      tokens.TokenLedgerStatusFailed,
						InputTokens: 10 * tc.units, OutputTokens: 20 * tc.units,
						CacheReadTokens: 30 * tc.units, CacheWriteTokens: 40 * tc.units,
					},
				)
			}
			got, err := reader.PlatformStatus(context.Background(), api.Query{
				UTCOffsetMinutes: new(8 * 60), Now: now.UTC(),
			})
			if err != nil {
				t.Fatal(err)
			}
			wantTotal := int64(len(tc.sources)) * 105 * tc.units
			wantToday := int64(len(tc.sources)) * 100 * tc.units
			if got.CumulativeTokens == nil || *got.CumulativeTokens != wantTotal {
				t.Fatalf("cumulative=%v want %d", got.CumulativeTokens, wantTotal)
			}
			if got.TodayTokens == nil || *got.TodayTokens != wantToday {
				t.Fatalf("today=%v want %d", got.TodayTokens, wantToday)
			}
			global, err := testStats(db).GlobalTokenStats(context.Background(), stats.GlobalTokenStatsQuery{
				Window: stats.TokenStatsWindowAll, UTCOffsetMinutes: new(8 * 60), Now: now.UTC(),
			})
			if err != nil {
				t.Fatal(err)
			}
			if *got.CumulativeTokens != global.KPI.Total {
				t.Fatalf("platform total=%d global total=%d", *got.CumulativeTokens, global.KPI.Total)
			}
		})
	}
}
