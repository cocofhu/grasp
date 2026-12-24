package app

import (
	"testing"

	"github.com/cocofhu/grasp/kernel/i18n"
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
	id, revision, err := svc.ResolveArtifactReference(t.Context(), i18n.EN, sb.SessionID, "ref_%")
	if err != nil || id != "file" || revision != 4 {
		t.Fatalf("resolved %q revision %d: %v", id, revision, err)
	}
	for _, key := range []string{"", "ref", "invalid", "missing"} {
		if _, _, err := svc.ResolveArtifactReference(t.Context(), i18n.EN, sb.SessionID, key); err == nil {
			t.Fatalf("opened an unpinned reference %q", key)
		}
	}
	if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", sb.SessionID).Update("context_id", "new").Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.ResolveArtifactReference(t.Context(), i18n.EN, sb.SessionID, "ref_%"); err == nil {
		t.Fatal("old context remained visible")
	}
}
