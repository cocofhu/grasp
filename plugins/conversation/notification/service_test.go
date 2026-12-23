package notification_test

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/notification"
	"github.com/cocofhu/grasp/plugins/conversation/notification/api"
	notificationschema "github.com/cocofhu/grasp/plugins/conversation/notification/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func setupNotificationDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "notif.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&notificationschema.NotificationRead{},
		&notificationschema.NotificationBaseline{},
		&conversationschema.Conversation{},
	); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedTerminalSession(t *testing.T, db *gorm.DB, id string, status sessionstate.Status, title string, started time.Time, durSec int) {
	t.Helper()
	if err := db.Create(&conversationschema.Conversation{
		ID: id, UserID: "alice", Title: title, Status: status, CreatedAt: started, UpdatedAt: started.Add(time.Duration(durSec) * time.Second),
	}).Error; err != nil {
		t.Fatal(err)
	}
}

func listNotifications(svc *notification.Service, username string) ([]api.Item, error) {
	res, err := svc.ListPage(username, "all", 1, 1<<31-1)
	if err != nil {
		return nil, err
	}
	return res.Items, nil
}

func TestNotificationListFirstAccessHistoryRead(t *testing.T) {
	db := setupNotificationDB(t)
	svc := notification.New(db, conversation.NewRecords(db))
	past := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
	seedTerminalSession(t, db, "old-1", "closed", "历史完成", past, 60)
	seedTerminalSession(t, db, "old-2", "error", "历史失败", past.Add(time.Hour), 30)

	items, err := listNotifications(svc, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("items=%d", len(items))
	}
	for _, it := range items {
		if it.Unread {
			t.Fatalf("first GET must treat pool as history: %+v", it)
		}
		if !it.BeforeBaseline {
			t.Fatalf("expected beforeBaseline: %+v", it)
		}
	}

	again, err := listNotifications(svc, "alice")
	if err != nil {
		t.Fatal(err)
	}
	var b1, b2 notificationschema.NotificationBaseline
	if err := db.First(&b1, "username = ?", "alice").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&b2, "username = ?", "alice").Error; err != nil {
		t.Fatal(err)
	}
	if !b1.EnabledAt.Equal(b2.EnabledAt) {
		t.Fatalf("enabledAt mutated: %v vs %v", b1.EnabledAt, b2.EnabledAt)
	}
	if len(again) != 2 {
		t.Fatalf("again=%d", len(again))
	}
}

func TestNotificationMarkReadIdempotentAndIsolation(t *testing.T) {
	db := setupNotificationDB(t)
	svc := notification.New(db, conversation.NewRecords(db))
	start := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	seedTerminalSession(t, db, "a", "closed", "A", start, 1)
	seedTerminalSession(t, db, "b", "error", "B", start.Add(time.Hour), 1)

	if err := db.Create(&notificationschema.NotificationBaseline{
		Username:  "alice",
		EnabledAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		CreatedAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
	}).Error; err != nil {
		t.Fatal(err)
	}

	items, err := listNotifications(svc, "alice")
	if err != nil {
		t.Fatal(err)
	}
	unread := 0
	for _, it := range items {
		if it.Unread {
			unread++
		}
	}
	if unread != 2 {
		t.Fatalf("unread=%d items=%+v", unread, items)
	}

	if err := svc.MarkRead("alice", "a"); err != nil {
		t.Fatal(err)
	}
	if err := svc.MarkRead("alice", "a"); err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Model(&notificationschema.NotificationRead{}).Where("username = ? AND session_id = ?", "alice", "a").Count(&n)
	if n != 1 {
		t.Fatalf("idempotent insert grew rows: %d", n)
	}

	alice, err := listNotifications(svc, "alice")
	if err != nil {
		t.Fatal(err)
	}
	var aUnread, bUnread bool
	for _, it := range alice {
		if it.SessionID == "a" {
			aUnread = it.Unread
		}
		if it.SessionID == "b" {
			bUnread = it.Unread
		}
	}
	if aUnread || !bUnread {
		t.Fatalf("alice after mark a: %+v", alice)
	}

	bob, err := listNotifications(svc, "bob")
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range bob {
		if it.Unread {
			t.Fatalf("bob first GET must be history-read, got %+v", it)
		}
	}
	var bobReads int64
	db.Model(&notificationschema.NotificationRead{}).Where("username = ?", "bob").Count(&bobReads)
	if bobReads != 0 {
		t.Fatalf("bob inherited alice reads: %d", bobReads)
	}
}

func TestNotificationFollowsEachCompletion(t *testing.T) {
	db := setupNotificationDB(t)
	svc := notification.New(db, conversation.NewRecords(db))
	before := time.Now().Add(-time.Hour)
	row := conversationschema.Conversation{ID: "again", UserID: "alice", Status: sessionstate.Closed, ClosedAt: &before}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	check := func(unread, historical bool) {
		t.Helper()
		items, err := listNotifications(svc, "alice")
		if err != nil || len(items) != 1 || items[0].Unread != unread || items[0].BeforeBaseline != historical {
			t.Fatalf("notifications %+v %v", items, err)
		}
	}
	check(false, true)
	if err := db.Model(&row).Update("title", "edited").Error; err != nil {
		t.Fatal(err)
	}
	check(false, true)
	if err := svc.MarkRead("alice", row.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&row).Updates(map[string]any{"status": sessionstate.Running, "closed_at": nil}).Error; err != nil {
		t.Fatal(err)
	}
	if items, err := listNotifications(svc, "alice"); err != nil || len(items) != 0 {
		t.Fatalf("running %+v %v", items, err)
	}
	if err := db.Model(&row).Updates(map[string]any{"status": sessionstate.Closed, "closed_at": time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	check(true, false)
	if err := svc.MarkAllRead("alice"); err != nil {
		t.Fatal(err)
	}
	check(false, false)
}

func TestNotificationMarkAllReadScansPool(t *testing.T) {
	db := setupNotificationDB(t)
	svc := notification.New(db, conversation.NewRecords(db))
	start := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	seedTerminalSession(t, db, "a", "closed", "A", start, 1)
	seedTerminalSession(t, db, "b", "error", "B", start.Add(time.Minute), 1)
	if err := db.Create(&notificationschema.NotificationBaseline{
		Username:  "alice",
		EnabledAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		CreatedAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
	}).Error; err != nil {
		t.Fatal(err)
	}

	if err := svc.MarkAllRead("alice"); err != nil {
		t.Fatal(err)
	}
	items, err := listNotifications(svc, "alice")
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Unread {
			t.Fatalf("mark-all left unread: %+v", it)
		}
	}
	var n int64
	db.Model(&notificationschema.NotificationRead{}).Where("username = ?", "alice").Count(&n)
	if n != 2 {
		t.Fatalf("expected 2 read rows, got %d", n)
	}

	// Empty-pool mark-all must not delete existing rows.
	if err := db.Where("1 = 1").Delete(&conversationschema.Conversation{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.MarkAllRead("alice"); err != nil {
		t.Fatal(err)
	}
	db.Model(&notificationschema.NotificationRead{}).Where("username = ?", "alice").Count(&n)
	if n != 2 {
		t.Fatalf("empty mark-all cleared rows: %d", n)
	}
}

func TestNotificationSurviveReopen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "notif.db")
	db1, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db1.AutoMigrate(&notificationschema.NotificationRead{}, &notificationschema.NotificationBaseline{}, &conversationschema.Conversation{}); err != nil {
		t.Fatal(err)
	}
	svc1 := notification.New(db1, conversation.NewRecords(db1))
	seedTerminalSession(t, db1, "persist-me", sessionstate.Closed, "Persistent", time.Now(), 1)
	if err := svc1.MarkRead("alice", "persist-me"); err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db1.DB()
	_ = sqlDB.Close()

	db2, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db2.AutoMigrate(&notificationschema.NotificationRead{}, &notificationschema.NotificationBaseline{}, &conversationschema.Conversation{}); err != nil {
		t.Fatal(err)
	}
	var n int64
	db2.Model(&notificationschema.NotificationRead{}).Where("username = ? AND session_id = ?", "alice", "persist-me").Count(&n)
	if n != 1 {
		t.Fatalf("after reopen rows=%d", n)
	}
}

func TestNotificationValidation(t *testing.T) {
	db := setupNotificationDB(t)
	svc := notification.New(db, conversation.NewRecords(db))
	if _, err := listNotifications(svc, "  "); err == nil {
		t.Fatal("expected username required")
	}
	if err := svc.MarkRead("alice", "  "); err == nil {
		t.Fatal("expected sessionId required")
	}
}

func TestNotificationListPageBeyondFifty(t *testing.T) {
	db := setupNotificationDB(t)
	svc := notification.New(db, conversation.NewRecords(db))
	start := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 55; i++ {
		seedTerminalSession(t, db, fmt.Sprintf("session-%02d", i), "closed", fmt.Sprintf("N%d", i),
			start.Add(time.Duration(i)*time.Minute), 30)
	}
	if err := db.Create(&notificationschema.NotificationBaseline{
		Username:  "alice",
		EnabledAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		CreatedAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
	}).Error; err != nil {
		t.Fatal(err)
	}

	res, err := svc.ListPage("alice", "all", 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if res.AllCount != 55 || res.UnreadCount != 55 || res.ReadCount != 0 {
		t.Fatalf("counts=%d/%d/%d", res.AllCount, res.UnreadCount, res.ReadCount)
	}
	if res.Total != 55 || len(res.Items) != 20 {
		t.Fatalf("page1 total=%d items=%d", res.Total, len(res.Items))
	}

	page3, err := svc.ListPage("alice", "all", 3, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(page3.Items) != 15 {
		t.Fatalf("page3 items=%d", len(page3.Items))
	}
	// Oldest notification appears on the last page.
	last := page3.Items[len(page3.Items)-1]
	if last.SessionID != "session-00" {
		t.Fatalf("expected oldest session-00 on page3 tail, got %s", last.SessionID)
	}
}

func TestNotificationListPageFilterAndCounts(t *testing.T) {
	db := setupNotificationDB(t)
	svc := notification.New(db, conversation.NewRecords(db))
	start := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	seedTerminalSession(t, db, "a", "closed", "A", start, 1)
	seedTerminalSession(t, db, "b", "error", "B", start.Add(time.Minute), 1)
	seedTerminalSession(t, db, "c", "closed", "C", start.Add(2*time.Minute), 1)
	if err := db.Create(&notificationschema.NotificationBaseline{
		Username:  "alice",
		EnabledAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		CreatedAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.MarkRead("alice", "a"); err != nil {
		t.Fatal(err)
	}

	unread, err := svc.ListPage("alice", "unread", 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if unread.AllCount != 3 || unread.UnreadCount != 2 || unread.ReadCount != 1 {
		t.Fatalf("global counts=%d/%d/%d", unread.AllCount, unread.UnreadCount, unread.ReadCount)
	}
	if unread.Total != 2 || len(unread.Items) != 2 {
		t.Fatalf("unread filter total=%d items=%d", unread.Total, len(unread.Items))
	}
	for _, it := range unread.Items {
		if !it.Unread {
			t.Fatalf("unread filter leaked read item %+v", it)
		}
	}
}

func TestNotificationMarkAllReadBeyondPool(t *testing.T) {
	db := setupNotificationDB(t)
	svc := notification.New(db, conversation.NewRecords(db))
	start := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 60; i++ {
		seedTerminalSession(t, db, fmt.Sprintf("session-%02d", i), "closed", fmt.Sprintf("N%d", i),
			start.Add(time.Duration(i)*time.Minute), 30)
	}
	if err := db.Create(&notificationschema.NotificationBaseline{
		Username:  "alice",
		EnabledAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		CreatedAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
	}).Error; err != nil {
		t.Fatal(err)
	}

	if err := svc.MarkAllRead("alice"); err != nil {
		t.Fatal(err)
	}
	res, err := svc.ListPage("alice", "all", 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if res.UnreadCount != 0 {
		t.Fatalf("unread after mark-all=%d", res.UnreadCount)
	}
	page3, err := svc.ListPage("alice", "all", 3, 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range page3.Items {
		if it.Unread {
			t.Fatalf("page3 still unread %+v", it)
		}
	}
	var n int64
	db.Model(&notificationschema.NotificationRead{}).Where("username = ?", "alice").Count(&n)
	if n != 60 {
		t.Fatalf("read rows=%d want 60", n)
	}
}

func TestNotificationListSortsByFinishedDesc(t *testing.T) {
	db := setupNotificationDB(t)
	svc := notification.New(db, conversation.NewRecords(db))
	// a starts earlier but finishes later (1h); b finishes 1 min after its start.
	aStart := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	bStart := time.Date(2026, 8, 10, 13, 0, 0, 0, time.UTC)
	seedTerminalSession(t, db, "a", "closed", "A", aStart, 3600)
	seedTerminalSession(t, db, "b", "error", "B", bStart, 60)
	if err := db.Create(&notificationschema.NotificationBaseline{
		Username:  "alice",
		EnabledAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		CreatedAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
	}).Error; err != nil {
		t.Fatal(err)
	}
	items, err := listNotifications(svc, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].SessionID != "b" || items[1].SessionID != "a" {
		t.Fatalf("order=%+v", items)
	}
}
