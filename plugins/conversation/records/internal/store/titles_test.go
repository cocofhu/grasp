package store_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/conversation/records/internal/store"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestConversationTitlePrecedence(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	records := store.NewRecords(db).WithTurnGuard(func(*gorm.DB, string, string, string) error { return nil })
	ctx := t.Context()
	start := func(id string, auto bool) *api.Session {
		t.Helper()
		row := &api.Session{ID: id, ProjectID: "project", SpaceID: "space", SandboxID: 1, AgentName: "Agent", ChatID: "chat-" + id, ChatVersion: 2, UserID: "alice", Title: "Initial", AutoTitle: auto, Status: sessionstate.Running}
		if err := records.CreateSession(row); err != nil {
			t.Fatal(err)
		}
		return row
	}
	check := func(id, title string) {
		t.Helper()
		got, err := records.SubscriptionVersion(ctx, id)
		if err != nil || got == nil || got.Title != title {
			t.Fatalf("session %s want %q, got %+v, %v", id, title, got, err)
		}
	}
	send := func(id, turnID, text string) {
		t.Helper()
		if _, err := records.SaveUserMessage(id, conversationturn.UserTurn{ID: turnID, Text: text}, time.Now(), nil); err != nil {
			t.Fatal(err)
		}
	}
	finish := func(id, turnID, title string, version uint64) {
		t.Helper()
		result := conversationturn.TurnResult{Text: "reply", Status: messageapi.ConversationMessageStatusOK, SessionTitle: title, ChatID: "chat-" + id, ChatVersion: version}
		if err := records.SaveTurnResult(id, turnID, time.Now(), result, func(context.Context, string, string) ([]attachments.ArtifactAttachment, error) { return nil, nil }); err != nil {
			t.Fatal(err)
		}
	}
	discovery := func(source *api.Session, target, want string) {
		t.Helper()
		group, err := records.ChatGroup(ctx, source.ID)
		if err != nil {
			t.Fatal(err)
		}
		candidates, err := records.HandoffCandidates(ctx, source, "", 20)
		if err != nil {
			t.Fatal(err)
		}
		for _, rows := range [][]api.Session{group, candidates} {
			found := false
			for _, row := range rows {
				if row.ID == target {
					found = true
					if row.Title != want {
						t.Fatalf("discovery returned %q, want %q", row.Title, want)
					}
				}
			}
			if !found {
				t.Fatalf("missing target %s", target)
			}
		}
	}
	peer := start("peer", false)
	start("main", true)
	send("main", "a", "  Check  v1.2 on example.com. Next task\nmore")
	check("main", "Check v1.2 on example.com.")
	discovery(peer, "main", "Agent")
	finish("main", "a", "Grasp", 2)
	send("main", "b", "Second message")
	finish("main", "b", "Stale binding", 1)
	check("main", "Check v1.2 on example.com.")
	send("main", "c", "Another message")
	finish("main", "c", "Native name", 2)
	check("main", "Native name")
	discovery(peer, "main", "Native name")
	send("main", "d", "Change subject")
	finish("main", "d", "Late replacement", 2)
	check("main", "Native name")

	start("manual", true)
	same := "First"
	send("manual", "m", same)
	if err := records.UpdatePresentation(ctx, "manual", "alice", api.SessionPatch{Title: &same}); err != nil {
		t.Fatal(err)
	}
	finish("manual", "m", "Agent title", 2)
	check("manual", same)
	discovery(peer, "manual", same)
	start("legacy", false)
	send("legacy", "l", "input")
	finish("legacy", "l", "Agent title", 2)
	check("legacy", "Initial")
	side := start("side", true)
	if err := records.SaveHandoffMessage(ctx, side, "s", "Investigate? Also verify"); err != nil {
		t.Fatal(err)
	}
	check("side", "Investigate?")
	if err := records.UpdatePresentation(ctx, "side", "bob", api.SessionPatch{Title: &same}); err != nil {
		t.Fatal(err)
	}
	finish("side", "s", "Side session", 2)
	check("side", "Side session")
	check("main", "Native name")

	start("empty", true)
	send("empty", "e", " \n ")
	finish("empty", "e", "New Chat", 2)
	check("empty", "Initial")
	send("empty", "f", "sk-"+strings.Repeat("x", 32))
	finish("empty", "f", "token=example", 2)
	check("empty", "Initial")
	send("empty", "g", strings.Repeat("🚀", 62))
	check("empty", strings.Repeat("🚀", 59)+"…")

	row := start("delete", true)
	if err := records.DeleteSessionRows(ctx, row, func(context.Context, *gorm.DB, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&conversationschema.ConversationAutoTitle{}).Where("session_id = ?", row.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("orphaned title %d %v", count, err)
	}
}
