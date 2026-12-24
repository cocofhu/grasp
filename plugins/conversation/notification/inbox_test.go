package notification_test

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/conversation/notification"
	notificationschema "github.com/cocofhu/grasp/plugins/conversation/notification/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestNotificationPageBeyondSQLiteVariableLimit(t *testing.T) {
	db := setupNotificationDB(t)
	svc := notification.New(db, conversation.NewRecords(db))
	if _, err := svc.ListPage("alice", "all", 1, 5); err != nil {
		t.Fatal(err)
	}
	// One bind per ID plus the account used to exceed SQLite's limit.
	const count = 32767
	at := time.Now().UTC().Add(time.Hour)
	err := db.Exec(`WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n + 1 FROM seq WHERE n < ?)
		INSERT INTO conversations (id, project_id, space_id, tenant_id, user_id, status, updated_at, created_at)
		SELECT printf('s%05d', n), '', '', 'test', 'alice', ?, ?, ? FROM seq`, count, sessionstate.Closed, at, at).Error
	if err != nil {
		t.Fatal(err)
	}
	page, err := svc.ListPage("alice", "unread", 1, 5)
	if err != nil || page.UnreadCount != count || len(page.Items) != 5 || page.Items[4].SessionID != "s32763" {
		t.Fatalf("first slice: %+v, %v", page, err)
	}
	if err := svc.MarkAllRead("alice"); err != nil {
		t.Fatal(err)
	}
	page, err = svc.ListPage("alice", "read", 6554, 5)
	if err != nil || page.Total != count || page.UnreadCount != 0 || len(page.Items) != 2 || page.Items[1].SessionID != "s00001" {
		t.Fatalf("last slice: %+v, %v", page, err)
	}
}

func TestNotificationCompletionMarkers(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) {
		checkCompletions(t, setupNotificationDB(t))
	})
	for driver, dsn := range map[config.DatabaseDriver]func(*testing.T) string{
		config.DatabaseDriverMySQL:    databasetest.MySQLDSN,
		config.DatabaseDriverPostgres: databasetest.PostgresDSN,
	} {
		t.Run(string(driver), func(t *testing.T) {
			db, err := databasetest.OpenWithFiles(config.DatabaseConfig{Driver: driver, DSN: dsn(t)}, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := database.Close(db); err != nil {
					t.Error(err)
				}
			})
			checkCompletions(t, db)
		})
	}
}

func checkCompletions(t *testing.T, db *gorm.DB) {
	t.Helper()

	svc := notification.New(db, conversation.NewRecords(db))
	at := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	if err := db.Create(&notificationschema.NotificationBaseline{Username: "alice", EnabledAt: at}).Error; err != nil {
		t.Fatal(err)
	}
	first := at.Add(time.Minute)
	later := at.Add(time.Hour)
	for _, row := range []conversationschema.Conversation{
		{ID: "old", UserID: "alice", Status: sessionstate.Closed, ClosedAt: &at, UpdatedAt: later},
		{ID: "a", UserID: "alice", Status: sessionstate.Error, UpdatedAt: first},
		{ID: "b", UserID: "alice", Status: sessionstate.Closed, ClosedAt: &first, UpdatedAt: later},
		{ID: "private", UserID: "bob", Status: sessionstate.Error, UpdatedAt: later},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	page, err := svc.ListPage("alice", "unread", 2, 1)
	if err != nil || page.Total != 2 || page.AllCount != 3 || len(page.Items) != 1 || page.Items[0].SessionID != "a" {
		t.Fatalf("tied completions: %+v, %v", page, err)
	}
	if err := svc.MarkRead("alice", "private"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := svc.MarkAllRead("alice"); err != nil {
			t.Fatal(err)
		}
	}
	var markers []notificationschema.NotificationRead
	if err := db.Order("session_id").Find(&markers).Error; err != nil || len(markers) != 2 || markers[0].SessionID != "a" || markers[1].SessionID != "b" || !markers[1].ReadAt.Equal(first) {
		t.Fatalf("initial markers: %+v, %v", markers, err)
	}
	change := func(stamp time.Time) {
		t.Helper()
		if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", "b").UpdateColumn("closed_at", stamp).Error; err != nil {
			t.Fatal(err)
		}
	}
	change(later)
	page, err = svc.ListPage("alice", "unread", 1, 1)
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].SessionID != "b" {
		t.Fatalf("new completion: %+v, %v", page, err)
	}
	if err := svc.MarkRead("alice", "b"); err != nil {
		t.Fatal(err)
	}
	change(first)
	if err := svc.MarkAllRead("alice"); err != nil {
		t.Fatal(err)
	}
	var marker notificationschema.NotificationRead
	if err := db.First(&marker, "session_id = ?", "b").Error; err != nil || !marker.ReadAt.Equal(later) {
		t.Fatalf("marker regressed: %+v, %v", marker, err)
	}
	checkRestartedCompletions(t, db)
}

func TestNotificationSQLiteComparesInstantsAcrossOffsets(t *testing.T) {
	db := setupNotificationDB(t)
	svc := notification.New(db, conversation.NewRecords(db))
	at := time.Date(2026, 12, 1, 1, 0, 0, 999999997, time.UTC)
	if err := db.Create(&notificationschema.NotificationBaseline{Username: "alice", EnabledAt: at}).Error; err != nil {
		t.Fatal(err)
	}
	past := at.Add(-time.Hour).In(time.FixedZone("east", 8*3600))
	first := at.Add(time.Nanosecond).In(time.FixedZone("west", -7*3600))
	for _, row := range []conversationschema.Conversation{
		{ID: "past", UserID: "alice", Status: sessionstate.Closed, ClosedAt: &past},
		{ID: "current", UserID: "alice", Status: sessionstate.Closed, ClosedAt: &first},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	assertCurrent := func(unread int64) {
		t.Helper()
		page, err := svc.ListPage("alice", "all", 1, 1)
		if err != nil || page.UnreadCount != unread || len(page.Items) != 1 || page.Items[0].SessionID != "current" || page.Items[0].BeforeBaseline {
			t.Fatalf("inconsistent completion: %+v, %v", page, err)
		}
	}
	assertCurrent(1)
	if err := svc.MarkAllRead("alice"); err != nil {
		t.Fatal(err)
	}
	assertCurrent(0)
	update := func(stamp time.Time) {
		t.Helper()
		if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", "current").UpdateColumn("closed_at", stamp).Error; err != nil {
			t.Fatal(err)
		}
	}
	update(first.UTC())
	assertCurrent(0)
	update(first.UTC().Add(time.Nanosecond))
	assertCurrent(1)
	if err := svc.MarkRead("alice", "current"); err != nil {
		t.Fatal(err)
	}
	assertCurrent(0)
}

// A restart issues a new run even when the finishing controller reports
// exactly the previous timestamp or an earlier time. Workspace retirement
// alone increments chat_version without issuing another run.
func checkRestartedCompletions(t *testing.T, db *gorm.DB) {
	t.Helper()
	svc := notification.New(db, conversation.NewRecords(db))
	const username = "runner"
	base := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	if err := db.Create(&notificationschema.NotificationBaseline{Username: username, EnabledAt: base}).Error; err != nil {
		t.Fatal(err)
	}
	first := base.Add(time.Hour)
	row := conversationschema.Conversation{ID: "resumed", UserID: username, Status: sessionstate.Error, ClosedAt: &first}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	assertUnread := func(n int64) {
		t.Helper()
		page, err := svc.ListPage(username, "unread", 1, 5)
		if err != nil || page.UnreadCount != n || page.Total != n || int64(len(page.Items)) != n {
			t.Fatalf("want %d unread, got %+v %v", n, page, err)
		}
		if n != 0 && (!page.Items[0].Unread || page.Items[0].BeforeBaseline) {
			t.Fatalf("new run reported as history: %+v", page)
		}
	}
	change := func(run, version int, at time.Time) {
		t.Helper()
		if err := db.Model(&row).UpdateColumns(map[string]any{"restarts": run, "chat_version": version, "closed_at": at}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.MarkRead(username, row.ID); err != nil {
		t.Fatal(err)
	}
	change(0, 1, first)
	assertUnread(0)
	for i, at := range []time.Time{first, first.Add(-30 * time.Second), base.Add(-time.Second)} {
		change(i+1, i+2, at)
		assertUnread(1)
		if err := svc.MarkAllRead(username); err != nil {
			t.Fatal(err)
		}
		assertUnread(0)
		// Simulate a writer that observed the previous version before this read.
		change(i, i+1, first.Add(time.Hour))
		if err := svc.MarkRead(username, row.ID); err != nil {
			t.Fatal(err)
		}
		var marker notificationschema.NotificationRead
		if err := db.Where("username = ?", username).Take(&marker).Error; err != nil || marker.Restarts != i+1 || !marker.ReadAt.Equal(at) {
			t.Fatalf("stale read overwrote run %d: %+v %v", i+1, marker, err)
		}
		change(i+1, i+2, at)
		assertUnread(0)
	}
}
