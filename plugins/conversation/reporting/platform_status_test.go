package reporting

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	records "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/identity/installation/installationtest"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/identity/usage/ledgertest"
)

func testDashboard(db *gorm.DB) *Dashboard {
	sessions := records.NewRecords(db)
	queue := turnqueue.NewPendingStore(db)
	return NewDashboard(db, records.PlatformCounter(sessions, queue.StartedSessionIDs))
}

func TestPlatformStatus_emptyNullAndTrueZero(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "platform_status_empty.db"))
	if err != nil {
		t.Fatal(err)
	}
	dash := testDashboard(db)

	loc := time.FixedZone("UTC+8", 8*3600)
	now := time.Date(2026, 8, 12, 14, 7, 0, 0, loc)

	got, err := dash.PlatformStatus(context.Background(), PlatformStatusQuery{
		UTCOffsetMinutes: intPtr(8 * 60),
		Now:              now.UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.CumulativeTokens != nil || got.TodayTokens != nil {
		t.Fatalf("want null token fields, got cum=%v today=%v",
			got.CumulativeTokens, got.TodayTokens)
	}
	if got.RunningCount != 0 {
		t.Fatalf("want running 0, got %d", got.RunningCount)
	}

}

func TestPlatformStatus_todayTokensSum(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "platform_status_today.db"))
	if err != nil {
		t.Fatal(err)
	}
	dash := testDashboard(db)

	loc := time.FixedZone("UTC+8", 8*3600)
	now := time.Date(2026, 8, 12, 14, 7, 0, 0, loc)

	err = installationtest.SeedProfile(db, "P", "")
	if err != nil {
		t.Fatal(err)
	}

	morning := time.Date(2026, 8, 12, 11, 22, 0, 0, loc)
	srA := morning.UTC()
	seedLedger(t, db, ledgertest.Event{CreatedAt: srA, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session-a", ModelKey: tokens.TokenUsageModelUnknown, InputTokens: 12104})

	mid := time.Date(2026, 8, 12, 10, 1, 0, 0, loc)
	srB := mid.UTC()
	seedLedger(t, db, ledgertest.Event{CreatedAt: srB, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session-b", ModelKey: tokens.TokenUsageModelUnknown, InputTokens: 100})

	cur := time.Date(2026, 8, 12, 14, 6, 0, 0, loc)
	srC := cur.UTC()
	seedLedger(t, db, ledgertest.Event{CreatedAt: srC, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session-c", ModelKey: tokens.TokenUsageModelUnknown, InputTokens: 4812})

	// Yesterday must not enter todayTokens (g1.2/g1.3).
	yest := time.Date(2026, 8, 11, 15, 0, 0, 0, loc)
	srY := yest.UTC()
	seedLedger(t, db, ledgertest.Event{CreatedAt: srY, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session-yest", ModelKey: tokens.TokenUsageModelUnknown, InputTokens: 999999})

	got, err := dash.PlatformStatus(context.Background(), PlatformStatusQuery{
		UTCOffsetMinutes: intPtr(8 * 60),
		Now:              now.UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.CumulativeTokens == nil || *got.CumulativeTokens != 12104+100+4812+999999 {
		t.Fatalf("cumulative=%v", got.CumulativeTokens)
	}
	wantToday := int64(12104 + 100 + 4812)
	if got.TodayTokens == nil || *got.TodayTokens != wantToday {
		t.Fatalf("todayTokens=%v want %d", got.TodayTokens, wantToday)
	}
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
			dash := testDashboard(db)
			loc := time.FixedZone("UTC+8", 8*3600)
			now := time.Date(2026, 8, 12, 0, 30, 0, 0, loc)
			midnight := truncateLocalDay(now)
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
			got, err := dash.PlatformStatus(context.Background(), PlatformStatusQuery{
				UTCOffsetMinutes: intPtr(8 * 60), Now: now.UTC(),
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
			global, err := New(db).GlobalTokenStats(context.Background(), GlobalTokenStatsQuery{
				Window: TokenStatsWindowAll, UTCOffsetMinutes: intPtr(8 * 60), Now: now.UTC(),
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

func TestPlatformStatus_activeConversationCountsStayFresh(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "platform_conversation.db"))
	if err != nil {
		t.Fatal(err)
	}
	sessions := []conversationschema.Conversation{
		{ID: "conversation-starting", Status: sessionstate.Starting},
		{ID: "conversation-running-a", Status: sessionstate.Running},
		{ID: "conversation-running-b", Status: sessionstate.Running},
		{ID: "conversation-closed", Status: sessionstate.Closed},
		{ID: "conversation-error", Status: sessionstate.Error},
	}
	if err := db.Create(&sessions).Error; err != nil {
		t.Fatal(err)
	}
	turns := []turnqueueschema.ChatPendingTurn{
		{ID: "turn-a", SessionID: "conversation-running-a", Position: 0, Started: true},
		{ID: "turn-closed", SessionID: "conversation-closed", Position: 0, Started: true},
		{ID: "turn-waiting", SessionID: "conversation-running-b", Position: 1, Started: false},
	}
	if err := db.Create(&turns).Error; err != nil {
		t.Fatal(err)
	}
	dash := testDashboard(db)
	q := PlatformStatusQuery{Timezone: "UTC", Now: time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC)}
	assertCounts := func(running int64) {
		t.Helper()
		got, err := dash.PlatformStatus(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		if got.RunningCount != running {
			t.Fatalf("running=%d want %d", got.RunningCount, running)
		}
	}
	// Starting and busy running-a count; idle running-b with only a queued turn does not.
	assertCounts(2)
	if err := db.Create(&turnqueueschema.ChatPendingTurn{ID: "turn-b", SessionID: "conversation-running-b", Position: 0, Started: true}).Error; err != nil {
		t.Fatal(err)
	}
	assertCounts(3)
	if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", "conversation-starting").Update("status", sessionstate.Closed).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", "conversation-running-a").Update("status", sessionstate.Error).Error; err != nil {
		t.Fatal(err)
	}
	assertCounts(1)
}

func TestPlatformStatus_crossDayTodayReset(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "platform_status_day.db"))
	if err != nil {
		t.Fatal(err)
	}
	dash := testDashboard(db)
	loc := time.FixedZone("UTC+8", 8*3600)

	err = installationtest.SeedProfile(db, "P", "")
	if err != nil {
		t.Fatal(err)
	}

	day1 := time.Date(2026, 8, 11, 12, 2, 0, 0, loc)
	sr1 := day1.UTC()
	seedLedger(t, db, ledgertest.Event{CreatedAt: sr1, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session-d1", ModelKey: tokens.TokenUsageModelUnknown, InputTokens: 5000})

	// New day 00:07 — yesterday excluded; today zero while cumulative exists (g1.3).
	day2 := time.Date(2026, 8, 12, 0, 7, 0, 0, loc)
	got, err := dash.PlatformStatus(context.Background(), PlatformStatusQuery{
		UTCOffsetMinutes: intPtr(8 * 60),
		Now:              day2.UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.CumulativeTokens == nil || *got.CumulativeTokens != 5000 {
		t.Fatalf("cumulative=%v want 5000", got.CumulativeTokens)
	}
	if got.TodayTokens == nil || *got.TodayTokens != 0 {
		t.Fatalf("cross-day todayTokens want 0, got %v", got.TodayTokens)
	}
}

func TestPlatformStatus_readsNewUsageWithoutCache(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "platform_status_cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	dash := testDashboard(db)
	loc := time.FixedZone("UTC+8", 8*3600)
	now := time.Date(2026, 8, 12, 14, 7, 0, 0, loc)
	err = installationtest.SeedProfile(db, "P", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 8, 12, 14, 6, 0, 0, loc).UTC()
	seedLedger(t, db, ledgertest.Event{CreatedAt: ts, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session1", ModelKey: tokens.TokenUsageModelUnknown, InputTokens: 10})

	q := PlatformStatusQuery{UTCOffsetMinutes: intPtr(8 * 60), Now: now.UTC()}
	first, err := dash.PlatformStatus(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if first.TodayTokens == nil || *first.TodayTokens != 10 {
		t.Fatalf("first today=%v", first.TodayTokens)
	}

	// A later report must update cumulative and today together on the next poll.
	ts2 := time.Date(2026, 8, 12, 14, 6, 30, 0, loc).UTC()
	seedLedger(t, db, ledgertest.Event{CreatedAt: ts2, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session2", ModelKey: tokens.TokenUsageModelUnknown, InputTokens: 90})
	second, err := dash.PlatformStatus(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if second.TodayTokens == nil || *second.TodayTokens != 100 || second.CumulativeTokens == nil || *second.CumulativeTokens != 100 {
		t.Fatalf("stale totals: cumulative=%v today=%v want 100", second.CumulativeTokens, second.TodayTokens)
	}

}

func intPtr(v int) *int { return &v }

type activityTrace struct {
	logger.Interface
	statements int
}

func (trace *activityTrace) Trace(context.Context, time.Time, func() (string, int64), error) {
	trace.statements++
}

func TestActiveCountUsesOneStatement(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	if err := db.Create(&conversationschema.Conversation{ID: "chat", Status: sessionstate.Running}).Error; err != nil {
		t.Fatal(err)
	}
	turns := []turnqueueschema.ChatPendingTurn{
		{ID: "first", SessionID: "chat", Started: true},
		{ID: "second", SessionID: "chat", Started: true, Position: 1},
	}
	if err := db.Create(&turns).Error; err != nil {
		t.Fatal(err)
	}
	trace := &activityTrace{Interface: logger.Discard}
	db = db.Session(&gorm.Session{Logger: trace})
	got, err := testDashboard(db).countActive(t.Context())
	if err != nil || got != 1 || trace.statements != 1 {
		t.Fatalf("active=%d statements=%d error=%v", got, trace.statements, err)
	}
}
