package app

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/kernel/i18n"
	conversationmsg "github.com/cocofhu/grasp/plugins/conversation/messages"
	recordsapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestArtifactReferenceMustBelongToThisChatAndContext(t *testing.T) {
	svc, db, sb := conversationHistoryFixture(t)
	saved := conversationschema.ConversationMessage{ID: "request", SessionID: sb.SessionID, Role: messageapi.ConversationMessageRoleUser,
		References: []chatref.Reference{
			{ID: "ref_%", Kind: chatref.ReferenceKindArtifact, Target: "file", Anchor: "4"},
			{ID: "invalid", Kind: chatref.ReferenceKindArtifact, Target: "file", Anchor: "0"},
		}}
	if err := db.Create(&saved).Error; err != nil {
		t.Fatal(err)
	}
	ref, err := svc.LookupAttached(t.Context(), i18n.EN, sb.SessionID, "ref_%")
	if err != nil || ref.Target != "file" || ref.Anchor != "4" {
		t.Fatalf("resolved %+v: %v", ref.Reference, err)
	}
	for _, key := range []string{"", "ref", "missing"} {
		if _, err := svc.LookupAttached(t.Context(), i18n.EN, sb.SessionID, key); !errors.Is(err, recordsapi.ErrReferenceTargetNotFound) {
			t.Fatalf("opened an unpinned reference %q", key)
		}
	}
	if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", sb.SessionID).Update("context_id", "new").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.LookupAttached(t.Context(), i18n.EN, sb.SessionID, "ref_%"); !errors.Is(err, recordsapi.ErrReferenceTargetNotFound) {
		t.Fatal("old context remained visible")
	}
}

func TestArtifactReferenceLookupHidesStorageErrors(t *testing.T) {
	for _, table := range []any{&conversationschema.ConversationMessage{}, &conversationschema.Conversation{}} {
		svc, db, sb := conversationHistoryFixture(t)
		if err := db.Migrator().DropTable(table); err != nil {
			t.Fatal(err)
		}
		want := i18n.Text(i18n.EN, conversationmsg.HistoryUnavailable, nil)
		ref, err := svc.LookupAttached(t.Context(), i18n.EN, sb.SessionID, "ref")
		if err == nil || err.Error() != want || ref.Target != "" || ref.Read != nil {
			t.Errorf("lookup without %T: %q, %v", table, ref.Target, err)
		}
	}
}
