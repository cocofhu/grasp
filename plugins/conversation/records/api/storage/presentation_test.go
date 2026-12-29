package storage

import (
	"reflect"
	"testing"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

func TestPresentMessagesKeepsPinnedRevisionsAndInteractionFields(t *testing.T) {
	file := attachments.Attachment{DeliveryID: "delivery", ArtifactID: "report", Revision: 4, Name: "r.txt", Kind: "text", Caption: "draft", MimeType: "text/plain", SizeBytes: 13}
	rows := []conversationschema.ConversationMessage{{
		ID: "input", Images: []blob.PromptImage{{Ref: "blob:image"}},
		Annotations: []message.ReactAnnotation{{Selector: "#save"}, {JSONPath: "intro", Quote: "Hello", Note: "Edit", Truncated: true}},
		References:  []chatref.Reference{{ID: "pin", Kind: chatref.ReferenceKindArtifact, Target: "report", Anchor: "2", Access: chatref.ReferenceAccessOK, UserID: "private"}},
	}, {
		ID: "reply", Files: []attachments.ArtifactAttachment{file.Model()},
		Questions: []message.ReactQuestion{{ID: "q", Options: []message.ReactOption{{ID: "yes", Recommended: true}}}},
		Forms:     []message.ReactForm{{Fields: []message.ReactFormField{{Name: "site", Type: message.FormFieldTypeURL, Required: true}}}},
	}}
	want := []api.Message{{
		ID: "input", Images: []api.Image{{Ref: "blob:image"}},
		Annotations: []api.Annotation{{Selector: "#save"}, {JSONPath: "intro", Quote: "Hello", Note: "Edit", Truncated: true}},
		References:  []api.Reference{{ID: "pin", Kind: "artifact", Target: "report", Anchor: "2", Access: "ok"}},
	}, {
		ID: "reply", Files: []attachments.Attachment{file},
		Questions: []api.Question{{ID: "q", Options: []api.Option{{ID: "yes", Recommended: true}}}},
		Forms:     []api.Form{{Fields: []api.FormField{{Name: "site", Type: "url", Required: true}}}},
	}}
	if got := PresentMessages(rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("projected transcript = %+v, want %+v", got, want)
	}
}

func TestPresentMessagesPreservesAbsentAndEmptyCollections(t *testing.T) {
	if PresentMessages(nil) != nil || PresentMessages([]conversationschema.ConversationMessage{}) == nil {
		t.Fatal("absent and empty histories must remain distinct")
	}
	got := PresentMessages([]conversationschema.ConversationMessage{{Files: []attachments.ArtifactAttachment{}}})
	if len(got) != 1 || got[0].Files == nil || len(got[0].Files) != 0 || got[0].Images != nil {
		t.Fatalf("message collections changed: %#v", got)
	}
}
