package store_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/conversation/records/internal/store"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestSharedHistoryPairsEachProjectWithItsExecutionOwnerBeforePaging(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	records := store.NewRecords(db)
	const team = messageapi.ProjectIDPrefix
	now := time.Now()
	rows := []conversationschema.Conversation{
		{ID: "mine", UserID: "member", Status: sessionstate.Running},
		{ID: team + "live", UserID: "alice", ProjectID: "one", Status: sessionstate.Running},
		{ID: team + "archive", UserID: "bob", ProjectID: "two", Status: sessionstate.Closed, UpdatedAt: now.Add(-time.Hour)},
		{ID: "private", UserID: "alice", ProjectID: "one", Status: sessionstate.Running},
		{ID: team + "internal", ProjectID: "three", Status: sessionstate.Running},
		{ID: team + "unassigned", UserID: "alice", Status: sessionstate.Running},
	}
	// Both keys appear in the grants, but never as this pair. Filtering after
	// the 200-row limit would hide the member's older shared conversation.
	for i := range 200 {
		rows = append(rows, conversationschema.Conversation{
			ID: fmt.Sprintf("%swrong-%03d", team, i), UserID: "bob", ProjectID: "one", Status: sessionstate.Closed, UpdatedAt: now,
		})
	}
	if err := db.CreateInBatches(&rows, 20).Error; err != nil {
		t.Fatal(err)
	}
	grants := map[string]string{"one": "alice", "two": "bob", "three": "", "": "alice"}
	for _, tc := range []struct {
		active bool
		shared map[string]string
		want   []string
	}{
		{false, grants, []string{team + "archive", team + "live", "mine"}},
		{true, grants, []string{team + "live", "mine"}},
		{false, map[string]string{"three": "", "": "alice"}, []string{"mine"}},
	} {
		got, err := records.ListVisible(t.Context(), "member", tc.active, tc.shared)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, row := range got {
			ids = append(ids, row.ID)
		}
		slices.Sort(ids)
		if !slices.Equal(ids, tc.want) {
			t.Fatalf("active=%t grants=%v: got %v, want %v", tc.active, tc.shared, ids, tc.want)
		}
	}
}

func TestProjectMentionsIncludeEarlierChatsWithoutChangingOtherRelations(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	records := store.NewRecords(db)
	const main, side = messageapi.ProjectIDPrefix + "main", messageapi.ProjectIDPrefix + "side"
	var rows []conversationschema.Conversation
	for _, id := range []string{main, side, "private", messageapi.ProjectIDPrefix + "other", messageapi.ProjectIDPrefix + "foreign"} {
		rows = append(rows, conversationschema.Conversation{ID: id, UserID: "owner", ProjectID: "p", SpaceID: "space",
			ChatID: "chat-" + id, SandboxID: 1, Status: sessionstate.Running})
	}
	rows[1].SourceSessionID, rows[3].ProjectID, rows[4].UserID = main, "other", "peer"
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	source := api.Session(rows[0])
	ctx := chatref.ReferenceScope{SharedProjectID: source.ProjectID}.WithinProject(t.Context())
	if _, err := records.ReadReferenceTarget(ctx, source.UserID, rows[2].ID); err != nil {
		t.Fatalf("old chat in the same project: %v", err)
	}
	for _, hidden := range []string{rows[3].ID, rows[4].ID} {
		if _, err := records.ReadReferenceTarget(ctx, source.UserID, hidden); !errors.Is(err, api.ErrReferenceTargetNotFound) {
			t.Fatalf("reference to %q: %v", hidden, err)
		}
	}
	candidates, err := store.NewReferenceIndex(records).ReferenceCandidates(ctx, source.UserID, main, "", 1)
	if err != nil || len(candidates) != 2 ||
		!slices.ContainsFunc(candidates, func(c api.ReferenceCandidate) bool { return c.ID == side }) ||
		!slices.ContainsFunc(candidates, func(c api.ReferenceCandidate) bool { return c.ID == rows[2].ID }) {
		t.Fatalf("references: %v %v", candidates, err)
	}
	for name, scope := range map[string]any{
		"artifact": records.ArtifactSessions(ctx, source.UserID),
		"preview":  records.PreviewSessions(messageapi.ProjectChatsOnly(ctx), source.UserID, source.ProjectID, source.SpaceID),
		"usage":    records.SharedSessionIDs(ctx, source.UserID, source.ProjectID),
	} {
		var ids []string
		if err := db.Raw("SELECT id FROM ? AS visible ORDER BY id", scope).Scan(&ids).Error; err != nil || !slices.Equal(ids, []string{main, side}) {
			t.Fatalf("%s sessions: %v %v", name, ids, err)
		}
	}
	for _, tc := range []struct {
		from string
		want []string
	}{
		{main, []string{main, side}},
		{side, []string{main, side}},
		{"private", []string{"private"}},
	} {
		chats, err := records.ChatGroup(ctx, tc.from)
		var ids []string
		for _, chat := range chats {
			ids = append(ids, chat.ID)
		}
		if err != nil || !slices.Equal(ids, tc.want) {
			t.Fatalf("chat group for %q: %v %v", tc.from, ids, err)
		}
	}
	group, err := records.DeletionGroup(ctx, &source)
	if err != nil || len(group) != 2 || group[0].ID != main || group[1].ID != side {
		t.Fatalf("deletion group: %v %v", group, err)
	}
	source.ID = messageapi.ProjectIDPrefix + "removed"
	if group, err := records.DeletionGroup(ctx, &source); err == nil || len(group) != 0 {
		t.Fatalf("stale source selected surviving siblings: %v %v", group, err)
	}
}

func sharedSenderSession(t *testing.T) (*gorm.DB, *store.Records, api.Session) {
	t.Helper()
	db := databasetest.TemporarySQLite(t)
	records := store.NewRecords(db).WithTurnGuard(func(_ *gorm.DB, _, _, claim string) error {
		if claim != "current" {
			return gorm.ErrInvalidData
		}
		return nil
	})
	session := api.Session{ID: messageapi.ProjectIDPrefix + "one", UserID: "owner", ProjectID: "project"}
	if err := records.CreateSessionWithKey(t.Context(), "request", &session); err != nil {
		t.Fatal(err)
	}
	return db, records, session
}

func admitProjectInput(t *testing.T, db *gorm.DB, records *store.Records, id string, input conversationturn.UserTurn) error {
	t.Helper()
	return db.Transaction(func(tx *gorm.DB) error {
		return records.SaveQueuedUser(database.WithTx(t.Context(), tx), id, input)
	})
}

func TestSharedSenderFollowsDraftPublicationAndRemoval(t *testing.T) {
	db, records, session := sharedSenderSession(t)
	ctx := t.Context()
	sent := conversationturn.UserTurn{ID: "sent", Text: "hello", Sender: "alice", Admitted: true, Claim: "current"}
	draft := conversationturn.UserTurn{ID: "draft", Text: "withdraw", Sender: "bob", Admitted: true, Claim: "current"}
	for _, input := range []conversationturn.UserTurn{sent, draft} {
		if err := admitProjectInput(t, db, records, session.ID, input); err != nil {
			t.Fatal(err)
		}
	}
	// A worker can lose its commit acknowledgement before a withdrawal arrives.
	for range 2 {
		if _, err := records.SaveUserMessage(session.ID, sent, time.Now(), nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return records.DeleteQueuedUsers(database.WithTx(ctx, tx), session.ID, []string{sent.ID, draft.ID})
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := records.SaveUserMessage(session.ID, draft, time.Now(), nil); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("a late worker republished a withdrawn input: %v", err)
	}
	var authors []conversationschema.ConversationSender
	if err := db.Find(&authors).Error; err != nil || len(authors) != 1 || authors[0].MessageID != sent.ID || authors[0].Username != sent.Sender {
		t.Fatalf("authors after withdrawal: %v %v", authors, err)
	}
	if err := records.StopClaimedTurn(session.ID, sent.ID, "expired"); !errors.Is(err, gorm.ErrInvalidData) {
		t.Fatalf("a stale worker settled the published input: %v", err)
	}
	for range 2 {
		if err := records.StopClaimedTurn(session.ID, sent.ID, sent.Claim); err != nil {
			t.Fatal(err)
		}
	}
	page, more, err := records.ReadMessagePage(session.ID, session.UserID, "", 10)
	if err != nil || more || len(page) != 1 || page[0].Sender != sent.Sender || page[0].Status != messageapi.ConversationMessageStatusStopped {
		t.Fatalf("stopped input: %v %v", page, err)
	}
	if err := records.DeleteSessionRows(ctx, &session, func(context.Context, *gorm.DB, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := db.Find(&authors).Error; err != nil || len(authors) != 0 {
		t.Fatalf("orphaned authors: %v %v", authors, err)
	}
	if _, err := records.CreationSessionID(ctx, "request", ""); err == nil {
		t.Fatal("deleting a shared transcript released its creation key")
	}
}

func TestSharedSenderStorageFailureLeavesTranscriptAndKeyIntact(t *testing.T) {
	db, records, session := sharedSenderSession(t)
	ctx := t.Context()
	// A rejected payload still leaves a system marker for its receipt.
	if err := records.StopClaimedTurn(session.ID, "marker", "current"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"published", "queued"} {
		if err := admitProjectInput(t, db, records, session.ID, conversationturn.UserTurn{ID: id, Sender: "alice"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := records.StopClaimedTurn(session.ID, "published", "current"); err != nil {
		t.Fatal(err)
	}

	unavailable := errors.New("sender storage unavailable")
	reject := func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "ConversationSender" {
			_ = tx.AddError(unavailable)
		}
	}
	if err := db.Callback().Query().Before("gorm:query").Register("test:sender-read", reject); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Create().Before("gorm:create").Register("test:sender-create", reject); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Delete().Before("gorm:delete").Register("test:sender-delete", reject); err != nil {
		t.Fatal(err)
	}

	// Reading a page without user messages needs no sender lookup. A page
	// with messages cannot silently discard authorship during an outage.
	page, more, err := records.ReadMessagePage(session.ID, session.UserID, "published", 2)
	if err != nil || more || len(page) != 1 || page[0].ID != "marker" || page[0].Role != messageapi.ConversationMessageRoleSystem {
		t.Fatalf("marker page: %v %v", page, err)
	}
	if page, more, err := records.ReadMessagePage(session.ID, session.UserID, "", 2); !errors.Is(err, unavailable) || more || len(page) != 0 {
		t.Fatalf("partially attributed transcript: %v %v", page, err)
	}
	err = admitProjectInput(t, db, records, session.ID, conversationturn.UserTurn{ID: "rejected", Sender: "bob"})
	if !errors.Is(err, unavailable) {
		t.Fatalf("admission: %v", err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return records.StopDiscardedInputs(database.WithTx(ctx, tx), session.ID, []string{"queued"})
	}); !errors.Is(err, unavailable) {
		t.Fatalf("withdrawal: %v", err)
	}
	err = records.DeleteSessionRows(ctx, &session, func(context.Context, *gorm.DB, string) error { return nil })
	if !errors.Is(err, unavailable) {
		t.Fatalf("deletion: %v", err)
	}
	if id, err := records.CreationSessionID(ctx, "request", ""); err != nil || id != session.ID {
		t.Fatalf("failed deletion detached the receipt: %q %v", id, err)
	}
	if _, err := records.Require(session.ID, session.UserID); err != nil {
		t.Fatal(err)
	}
	var ids []string
	if err := db.Model(&conversationschema.ConversationMessage{}).Where("session_id = ?", session.ID).Order("sequence").Pluck("id", &ids).Error; err != nil ||
		!slices.Equal(ids, []string{"marker", "published", "queued"}) {
		t.Fatalf("failed operations changed the transcript: %v %v", ids, err)
	}
}

func TestSharedDialogueCursorRequiresPublishedMessageInSameChat(t *testing.T) {
	db, records, session := sharedSenderSession(t)
	const user = messageapi.ConversationMessageRoleUser
	rows := []conversationschema.ConversationMessage{
		{ID: "first", SessionID: session.ID, Role: user},
		{ID: "waiting", SessionID: session.ID, Role: user, Status: messageapi.ConversationMessageStatusQueued},
		{ID: "foreign", SessionID: messageapi.ProjectIDPrefix + "other", Role: user},
		{ID: "reset", SessionID: session.ID, Role: messageapi.ConversationMessageRoleSystem},
		{ID: "reply", SessionID: session.ID, Role: messageapi.ConversationMessageRoleAssistant, TurnID: "first"},
		{ID: "next", SessionID: session.ID, Role: user},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	page, err := records.DialogueAfter(t.Context(), session.ID, "", 2)
	if err != nil || len(page) != 2 || page[0].ID != "first" || page[1].ID != "reply" {
		t.Fatalf("first dialogue page: %v %v", page, err)
	}
	next, err := records.DialogueAfter(t.Context(), session.ID, page[1].ID, 2)
	if err != nil || len(next) != 1 || next[0].ID != "next" {
		t.Fatalf("next dialogue page: %v %v", next, err)
	}
	// Every excluded row has a real sequence between the visible messages.
	// Accepting one as a cursor would expose its position in the transcript.
	for _, cursor := range []string{"waiting", "foreign", "reset"} {
		got, err := records.DialogueAfter(t.Context(), session.ID, cursor, 2)
		if !errors.Is(err, gorm.ErrRecordNotFound) || len(got) != 0 {
			t.Fatalf("accepted hidden cursor %q: %v %v", cursor, got, err)
		}
	}
}
