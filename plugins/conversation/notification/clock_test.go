package notification_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/conversation/notification"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestNotificationAfterControllerClockChange(t *testing.T) {
	for _, skew := range []time.Duration{0, 30 * time.Second} {
		t.Run(skew.String(), func(t *testing.T) {
			checkControllerClockChange(t, skew)
		})
	}
}

func checkControllerClockChange(t *testing.T, skew time.Duration) {
	t.Helper()
	db := databasetest.TemporarySQLite(t)
	a, b := conversation.NewRecords(db), conversation.NewRecords(db)
	inbox := notification.New(db, b)
	if _, err := inbox.ListPage("alice", "all", 1, 10); err != nil {
		t.Fatal(err)
	}
	row := conversationapi.Session{ID: "example", UserID: "alice", ChatID: "chat-A", ChatVersion: 1, Status: sessionstate.Starting}
	if err := db.Create((*conversationschema.Conversation)(&row)).Error; err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(time.Second)
	finish := func(at time.Time, repo conversation.Records, msg string) {
		synctest.Test(t, func(t *testing.T) {
			time.Sleep(at.Sub(time.Now()))
			if ok, err := repo.CompleteStartup(t.Context(), &row, sessionstate.Error, msg); err != nil || !ok {
				t.Fatalf("complete %s: %t %v", msg, ok, err)
			}
		})
		if err := repo.ReloadSession(&row); err != nil {
			t.Fatal(err)
		}
	}
	finish(base.Add(skew), a, "first")
	p, err := inbox.ListPage("alice", "unread", 1, 10)
	if err != nil || p.UnreadCount != 1 {
		t.Fatalf("first %+v %v", p, err)
	}
	if err := inbox.MarkRead("alice", row.ID); err != nil {
		t.Fatal(err)
	}
	next := row
	next.ChatID = "chat-B"
	next.Status = sessionstate.Starting
	next.Restarts++
	if ok, e := b.TransitionChat(t.Context(), &row, &next); e != nil || !ok {
		t.Fatalf("restart %v %v", ok, e)
	}
	row = next
	finish(base.Add(5*time.Second), b, "second")
	p, err = inbox.ListPage("alice", "all", 1, 10)
	if err != nil || len(p.Items) != 1 || row.Error != "second" || row.ChatVersion != 2 || p.Items[0].BeforeBaseline {
		t.Fatalf("fixture %+v %v", p, err)
	}
	t.Logf("A fast by %s, chat version=%d, new completion beforeBaseline=%t unread=%d", skew, row.ChatVersion, p.Items[0].BeforeBaseline, p.UnreadCount)
	if p.UnreadCount != 1 || !p.Items[0].Unread {
		t.Error("a new terminal run was treated as already read")
	}
}
