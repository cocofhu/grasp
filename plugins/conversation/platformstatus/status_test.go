package platformstatus

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/conversation/platformstatus/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	records "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	ledgerqueries "github.com/cocofhu/grasp/plugins/identity/usage/api/queries"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/identity/usage/ledgertest"
)

func seedLedger(t *testing.T, db *gorm.DB, rows ...ledgertest.Event) {
	t.Helper()
	if err := ledgertest.CreateEvents(db, rows); err != nil {
		t.Fatal(err)
	}
}

func testStatus(db *gorm.DB) *Service {
	sessions := records.NewRecords(db)
	queue := turnqueue.NewPendingStore(db)
	return New(ledgerqueries.ReaderFor(db), records.PlatformCounter(sessions, queue.StartedSessionIDs))
}

func TestPlatformStatus_emptyNullAndTrueZero(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "platform_status_empty.db"))
	if err != nil {
		t.Fatal(err)
	}
	reader := testStatus(db)

	loc := time.FixedZone("UTC+8", 8*3600)
	now := time.Date(2026, 8, 12, 14, 7, 0, 0, loc)

	got, err := reader.PlatformStatus(context.Background(), api.Query{
		UTCOffsetMinutes: new(8 * 60),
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
	reader := testStatus(db)

	loc := time.FixedZone("UTC+8", 8*3600)
	now := time.Date(2026, 8, 12, 14, 7, 0, 0, loc)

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

	got, err := reader.PlatformStatus(context.Background(), api.Query{
		UTCOffsetMinutes: new(8 * 60),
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
	reader := testStatus(db)
	q := api.Query{Timezone: "UTC", Now: time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC)}
	assertCounts := func(running int64) {
		t.Helper()
		got, err := reader.PlatformStatus(context.Background(), q)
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
	reader := testStatus(db)
	loc := time.FixedZone("UTC+8", 8*3600)

	day1 := time.Date(2026, 8, 11, 12, 2, 0, 0, loc)
	sr1 := day1.UTC()
	seedLedger(t, db, ledgertest.Event{CreatedAt: sr1, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session-d1", ModelKey: tokens.TokenUsageModelUnknown, InputTokens: 5000})

	// New day 00:07 — yesterday excluded; today zero while cumulative exists (g1.3).
	day2 := time.Date(2026, 8, 12, 0, 7, 0, 0, loc)
	got, err := reader.PlatformStatus(context.Background(), api.Query{
		UTCOffsetMinutes: new(8 * 60),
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
	reader := testStatus(db)
	loc := time.FixedZone("UTC+8", 8*3600)
	now := time.Date(2026, 8, 12, 14, 7, 0, 0, loc)
	ts := time.Date(2026, 8, 12, 14, 6, 0, 0, loc).UTC()
	seedLedger(t, db, ledgertest.Event{CreatedAt: ts, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session1", ModelKey: tokens.TokenUsageModelUnknown, InputTokens: 10})

	q := api.Query{UTCOffsetMinutes: new(8 * 60), Now: now.UTC()}
	first, err := reader.PlatformStatus(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if first.TodayTokens == nil || *first.TodayTokens != 10 {
		t.Fatalf("first today=%v", first.TodayTokens)
	}

	// A later report must update cumulative and today together on the next poll.
	ts2 := time.Date(2026, 8, 12, 14, 6, 30, 0, loc).UTC()
	seedLedger(t, db, ledgertest.Event{CreatedAt: ts2, Source: "conversation", Phase: "chat", Status: "ok", SessionID: "session2", ModelKey: tokens.TokenUsageModelUnknown, InputTokens: 90})
	second, err := reader.PlatformStatus(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if second.TodayTokens == nil || *second.TodayTokens != 100 || second.CumulativeTokens == nil || *second.CumulativeTokens != 100 {
		t.Fatalf("stale totals: cumulative=%v today=%v want 100", second.CumulativeTokens, second.TodayTokens)
	}
}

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
	got, err := testStatus(db).countActive(t.Context())
	if err != nil || got != 1 || trace.statements != 1 {
		t.Fatalf("active=%d statements=%d error=%v", got, trace.statements, err)
	}
}

func TestPlatformStatusReturnsDatabaseError(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "closed.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := testStatus(db).PlatformStatus(context.Background(), api.Query{}); err == nil {
		t.Fatal("database failure must not become zero activity or missing token values")
	}
}
