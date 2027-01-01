package handlers_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/transcript"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestConversationMessageSearchAndPreview(t *testing.T) {
	hn := newHarness(t)
	const endpoint = "/api/conversations/search"
	for _, query := range []string{"", "  ", strings.Repeat("x", 129)} {
		if res := hn.do(http.MethodPost, endpoint, map[string]string{"projectId": "p", "query": query}); res.Code != http.StatusBadRequest {
			t.Fatalf("invalid query: %d %s", res.Code, res.Body.String())
		}
	}
	const match = "Δelta 100%_"
	u, a := message.ConversationMessageRoleUser, message.ConversationMessageRoleAssistant
	seedM4HTTPRows(t, hn,
		&conversationschema.Conversation{ID: "mine", ProjectID: "p", UserID: "admin", Status: sessionstate.Closed},
		&conversationschema.Conversation{ID: "another", ProjectID: "x", UserID: "admin", Status: sessionstate.Closed},
		&conversationschema.Conversation{ID: "private", ProjectID: "p", UserID: "other", Status: sessionstate.Closed},
		&conversationschema.ConversationMessage{ID: "old", SessionID: "mine", Role: u, Content: match},
		&conversationschema.ConversationMessage{ID: "hidden", SessionID: "private", Role: u, Content: match},
		&conversationschema.ConversationMessage{ID: "elsewhere", SessionID: "another", Role: u, Content: match},
		&conversationschema.ConversationMessage{ID: "pending", SessionID: "mine", Role: u, Content: match, Status: message.ConversationMessageStatusQueued},
		&conversationschema.ConversationMessage{ID: "restart", SessionID: "mine", Role: message.ConversationMessageRoleSystem, Content: match},
	)
	for i := range 100 {
		content := "ordinary"
		if i == 3 {
			content = strings.Repeat("世", 66) + match + strings.Repeat("界", 128)
		}
		seedM4HTTPRows(t, hn, &conversationschema.ConversationMessage{
			ID: fmt.Sprintf("m%d", i), SessionID: "mine", Role: []message.ConversationMessageRole{u, a}[i%2], Content: content,
		})
	}
	search := func(cursor, query string) transcript.SearchPage {
		t.Helper()
		res := hn.do(http.MethodPost, endpoint, map[string]string{"projectId": "p", "query": query, "cursor": cursor})
		var page transcript.SearchPage
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &page) != nil || page.Matches == nil {
			t.Fatalf("search: %d %s", res.Code, res.Body.String())
		}
		return page
	}
	page := search("", " 100%_  δELTA ")
	if len(page.Matches) != 1 || page.NextCursor != "m0" || page.Matches[0].MessageID != "m3" ||
		!strings.Contains(page.Matches[0].Snippet, match) || !strings.HasSuffix(page.Matches[0].Snippet, "…") {
		t.Fatalf("first page = %+v", page)
	}
	if older := search(page.NextCursor, match); older.NextCursor != "" || len(older.Matches) != 1 || older.Matches[0].MessageID != "old" {
		t.Fatalf("older page = %+v", older)
	}
	if empty := search("", "absent"); len(empty.Matches) != 0 || empty.NextCursor != "m0" {
		t.Fatalf("empty page = %+v", empty)
	}
	if hidden := search("hidden", match); len(hidden.Matches) != 0 || hidden.NextCursor != "" {
		t.Fatalf("hidden cursor = %+v", hidden)
	}
	preview := func(around string) []conversationapi.Message {
		t.Helper()
		res := hn.do(http.MethodGet, "/api/conversations/mine/messages?limit=6&around="+around, nil)
		var history conversationapi.MessagePage
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &history) != nil {
			t.Fatalf("preview: %d %s", res.Code, res.Body.String())
		}
		return history.Messages
	}
	if rows := preview("m3"); len(rows) != 6 || rows[3].ID != "m3" || rows[5].ID != "m5" {
		t.Fatalf("preview = %+v", rows)
	}
	for _, id := range []string{"hidden", "pending", "elsewhere"} {
		if len(preview(id)) != 0 {
			t.Fatalf("unexpected preview for %s", id)
		}
	}
}
