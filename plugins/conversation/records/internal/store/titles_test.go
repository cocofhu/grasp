package store_test

import (
	"context"
	"slices"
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
	start := func(id string, state sessionstate.TitleState) *api.Session {
		t.Helper()
		row := &api.Session{ID: id, ProjectID: "project", SpaceID: "space", SandboxID: 1, AgentName: "Agent", ChatID: "chat-" + id, ChatVersion: 2, UserID: "alice", Title: "Initial", TitleState: state, Status: sessionstate.Running}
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
	peer := start("peer", sessionstate.TitleFixed)
	start("main", sessionstate.TitlePending)
	send("main", "a", "  Check  v1.2 on example.com. Next task\nmore")
	check("main", "Check v1.2 on example.com.")
	checkDiscoveredTitle(t, records, peer, "main", "Agent")
	finish("main", "a", "Grasp", 2)
	send("main", "b", "Second message")
	finish("main", "b", "Stale binding", 1)
	check("main", "Check v1.2 on example.com.")
	send("main", "c", "Another message")
	finish("main", "c", "Native name", 2)
	check("main", "Native name")
	checkDiscoveredTitle(t, records, peer, "main", "Native name")
	send("main", "d", "Change subject")
	finish("main", "d", "Late replacement", 2)
	check("main", "Native name")

	start("manual", sessionstate.TitlePending)
	same := "First"
	send("manual", "m", same)
	if err := records.UpdatePresentation(ctx, "manual", "alice", api.SessionPatch{Title: &same}); err != nil {
		t.Fatal(err)
	}
	finish("manual", "m", "Agent title", 2)
	check("manual", same)
	checkDiscoveredTitle(t, records, peer, "manual", same)
	start("explicit", sessionstate.TitleFixed)
	send("explicit", "l", "input")
	finish("explicit", "l", "Agent title", 2)
	check("explicit", "Initial")
	side := start("side", sessionstate.TitlePending)
	input := conversationturn.UserTurn{ID: "s", Text: "Investigate? Also verify", Admitted: true}
	if err := admitProjectInput(t, db, records, side.ID, input); err != nil {
		t.Fatal(err)
	}
	check("side", "Initial")
	if _, err := records.SaveUserMessage(side.ID, input, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	check("side", "Investigate?")
	checkDiscoveredTitle(t, records, peer, side.ID, "Agent")
	if err := records.UpdatePresentation(ctx, "side", "bob", api.SessionPatch{Title: &same}); err != nil {
		t.Fatal(err)
	}
	finish("side", "s", "Side session", 2)
	check("side", "Side session")
	checkDiscoveredTitle(t, records, peer, side.ID, "Side session")
	check("main", "Native name")

	start("empty", sessionstate.TitlePending)
	send("empty", "e", " \n ")
	finish("empty", "e", "New Chat", 2)
	check("empty", "Initial")
	send("empty", "f", "sk-"+strings.Repeat("x", 32))
	finish("empty", "f", "token=example", 2)
	check("empty", "Initial")
	send("empty", "g", strings.Repeat("🚀", 62))
	check("empty", strings.Repeat("🚀", 59)+"…")
}

func TestDeleteSessionClearsAutoTitle(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	records := store.NewRecords(db)
	row := &api.Session{ID: "delete", UserID: "alice", TitleState: sessionstate.TitlePending, Status: sessionstate.Running}
	if err := records.CreateSession(row); err != nil {
		t.Fatal(err)
	}
	if err := db.Take(&conversationschema.Conversation{}, "id = ? AND title_state = ?", row.ID, sessionstate.TitlePending).Error; err != nil {
		t.Fatal(err)
	}
	if err := records.DeleteSessionRows(t.Context(), row, func(context.Context, *gorm.DB, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", row.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("orphaned title %d %v", count, err)
	}
}

func checkDiscoveredTitle(t *testing.T, records *store.Records, source *api.Session, target, want string) {
	t.Helper()
	for _, id := range []string{source.ID, target} {
		rows, err := records.ChatGroup(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(rows, func(row api.Session) bool { return row.ID == target })
		if i < 0 {
			t.Fatalf("missing target %s in group for %s", target, id)
		}
		if got := rows[i].Title; got != want {
			t.Fatalf("discovery from %s returned %q, want %q", id, got, want)
		}
	}
}

// A saved result can bypass the live worker on replay. Recheck it against
// the current first sentence before retiring the discovery marker.
func TestPendingTitleReplay(t *testing.T) {
	records := store.NewRecords(databasetest.TemporarySQLite(t)).WithTurnGuard(func(*gorm.DB, string, string, string) error { return nil })
	row := api.Session{ID: "main", ProjectID: "project", SpaceID: "space", SandboxID: 1, AgentName: "Agent", ChatID: "one", ChatVersion: 2, UserID: "alice", Title: "Initial", TitleState: sessionstate.TitlePending, Status: sessionstate.Running}
	if err := records.CreateSession(&row); err != nil {
		t.Fatal(err)
	}
	peer := row
	peer.ID, peer.ChatID, peer.TitleState = "peer", "two", sessionstate.TitleFixed
	if err := records.CreateSession(&peer); err != nil {
		t.Fatal(err)
	}
	const first = "Check the build."
	for _, tc := range []struct{ id, text, native, want string }{
		{"a", "Check  the build. More details.", "", "Agent"},
		{"b", "Continue", " check  THE build…", "Agent"},
		{"c", "Follow up", "Build review", "Build review"},
	} {
		if _, err := records.SaveUserMessage(row.ID, conversationturn.UserTurn{ID: tc.id, Text: tc.text}, time.Now(), nil); err != nil {
			t.Fatal(err)
		}
		result := conversationturn.TurnResult{Text: "reply", Status: messageapi.ConversationMessageStatusOK, SessionTitle: tc.native, ChatID: row.ChatID, ChatVersion: row.ChatVersion}
		if err := records.SaveTurnResult(row.ID, tc.id, time.Now(), result, func(context.Context, string, string) ([]attachments.ArtifactAttachment, error) { return nil, nil }); err != nil {
			t.Fatal(err)
		}
		checkDiscoveredTitle(t, records, &peer, row.ID, tc.want)
		if current, err := records.Load(row.ID); err != nil || tc.want == "Agent" && current.Title != first {
			t.Fatalf("after %s: %+v %v", tc.id, current, err)
		}
	}
}
