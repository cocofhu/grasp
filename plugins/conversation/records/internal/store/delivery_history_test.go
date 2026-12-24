package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/transcript"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/conversation/records/internal/store"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestPinnedHistoryExcludesLiveDeliveryAndLateWriters(t *testing.T) {
	db, r := historyFixture(t)
	index := store.NewReferenceIndex(r)
	ctx := t.Context()
	delivery := store.NewFileDeliveryReplies(db)
	target := attachments.DeliveryTarget{SessionID: "chat", TurnID: "first"}
	appendFile := func(id string) error {
		return db.Transaction(func(tx *gorm.DB) error {
			c := database.WithTx(ctx, tx)
			if err := delivery.LockReply(c, target); err != nil {
				return err
			}
			return delivery.AppendDeliveryToReply(c, "chat", "first", "", attachments.Attachment{ArtifactID: id, Name: id})
		})
	}
	if err := appendFile("one"); err != nil {
		t.Fatal(err)
	}
	if anchor, count, err := index.PinnedReferenceAnchor(t.Context(), "chat"); err != nil || count != 1 || anchor != "first" {
		t.Fatalf("unstable anchor: %q %d %v", anchor, count, err)
	}
	// Steering can persist a user message before the pending tool result settles.
	addMessage := func(id string) {
		t.Helper()
		if err := db.Create(&conversationschema.ConversationMessage{ID: id, SessionID: "chat", Role: messageapi.ConversationMessageRoleUser, Content: id, CreatedAt: time.Unix(1, 0)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	addMessage("steer")
	anchor, count, err := index.PinnedReferenceAnchor(t.Context(), "chat")
	if err != nil || count != 2 || anchor != "steer" {
		t.Fatalf("anchor: %q %d %v", anchor, count, err)
	}
	out := conversationturn.TurnResult{Text: "settled", Status: messageapi.ConversationMessageStatusOK}
	err = r.SaveTurnResult("chat", "first", time.Now(), out, func(context.Context, string, string) ([]attachments.ArtifactAttachment, error) {
		// The initial receipt query races another controller's delivery.
		return nil, appendFile("two")
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := appendFile("late"); err == nil {
		t.Fatal("accepted a delivery after settlement")
	}
	addMessage("earlier-clock")
	page, err := r.HistoryPage(ctx, transcript.Query{SessionID: "chat", SnapshotID: anchor, Limit: 10, IncludeInstructions: true})
	if err != nil || len(page.Messages) != count || len(page.Instructions) != count || page.Messages[0].ID != anchor {
		t.Fatalf("pinned history changed: %+v %v", page, err)
	}
	msgs, err := r.Messages("chat", "alice")
	if err != nil || len(msgs) != 4 || msgs[2].Content != "settled" || len(msgs[2].Files) != 2 || msgs[2].Files[1].ArtifactID != "two" {
		t.Fatalf("delivery or reply lost: %+v %v", msgs, err)
	}
}

func TestInlineAttachmentsSurviveUntilLastSessionAndRetryCollection(t *testing.T) {
	_, r := historyFixture(t)
	ctx := t.Context()
	other := api.Session{ID: "second", UserID: "alice", Status: sessionstate.Closed}
	if err := r.CreateSessionWithKey(ctx, "other", &other); err != nil {
		t.Fatal(err)
	}
	if err := r.PinAttachments(ctx, "chat", "first", map[string]bool{"shared": true, "external": false}); err != nil {
		t.Fatal(err)
	}
	if err := r.PinAttachments(ctx, "second", "another", map[string]bool{"shared": false}); err != nil {
		t.Fatal(err)
	}
	remove := func(row *api.Session) {
		t.Helper()
		if err := r.DeleteSessionRows(ctx, row, func(context.Context, *gorm.DB, string) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	remove(&api.Session{ID: "chat", UserID: "alice", Status: sessionstate.Running})
	if err := r.CollectAttachments(ctx, func(string) error { t.Fatal("removed shared or external file"); return nil }); err != nil {
		t.Fatal(err)
	}
	remove(&other)
	retry := errors.New("storage down")
	if err := r.CollectAttachments(ctx, func(string) error { return retry }); !errors.Is(err, retry) {
		t.Fatal(err)
	}
	calls := 0
	for range 2 {
		if err := r.CollectAttachments(ctx, func(ref string) error {
			if ref != "shared" {
				t.Fatalf("unexpected collection %q", ref)
			}
			calls++
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("collected %d times", calls)
	}
}

func TestDraftExpiryKeepsHistoryAndResubmittedAttachments(t *testing.T) {
	db, r := historyFixture(t)
	ctx := t.Context()
	for turn, refs := range map[string]map[string]bool{
		"first": {"history": true},
		"draft": {"expired": true, "resubmitted": true},
	} {
		if err := r.PinAttachments(ctx, "chat", turn, refs); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.StopDiscardedInputs(ctx, "chat", []string{"first", "draft"}); err != nil {
		t.Fatal(err)
	}
	if err := r.CollectAttachments(ctx, func(ref string) error {
		t.Fatalf("file %q removed before draft expiry", ref)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.PinAttachments(ctx, "chat", "resent", map[string]bool{"resubmitted": false}); err != nil {
		t.Fatal(err)
	}
	aged := db.Model(&conversationschema.ConversationAttachment{}).Where("release_at IS NOT NULL").
		Update("release_at", time.Now().Add(-time.Minute))
	if aged.Error != nil || aged.RowsAffected != 2 {
		t.Fatalf("expired %d pins, want only the two drafts: %v", aged.RowsAffected, aged.Error)
	}
	var dropped []string
	if err := r.CollectAttachments(ctx, func(ref string) error {
		dropped = append(dropped, ref)
		return nil
	}); err != nil || len(dropped) != 1 || dropped[0] != "expired" {
		t.Fatalf("dropped %v, want [expired]: %v", dropped, err)
	}
}

func TestMessageAttachmentRequiresExactSessionMessageAndBlob(t *testing.T) {
	db, records := historyFixture(t)
	row := conversationschema.ConversationMessage{
		ID: "upload", SessionID: "chat", Role: messageapi.ConversationMessageRoleUser,
		Images: []blob.PromptImage{{Ref: "blob:first"}, {Ref: "blob:second"}},
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if !records.MessageHasAttachment("chat", "upload", "blob:second") {
		t.Fatal("second image missing from its message")
	}
	if records.MessageHasAttachment("other", "upload", "blob:second") ||
		records.MessageHasAttachment("chat", "first", "blob:second") ||
		records.MessageHasAttachment("chat", "upload", "blob:sec") {
		t.Fatal("attachment visible outside its exact binding")
	}
}
