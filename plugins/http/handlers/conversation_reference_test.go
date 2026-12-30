package handlers_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/plugintest"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
)

func TestConversationReferenceEndpoints(t *testing.T) {
	plugintest.Requires(t, "reference/conversation")
	hn := newHarness(t)
	conversation := sessionapp.Open(sessiontest.Stores(hn.db, repositories.New(hn.db, nil, nil)), nil, hn.agents, nil)
	conversation.References.UseReferences(hn.features.References)
	hn.h.Conversation = conversation
	for _, row := range []conversationschema.Conversation{
		{ID: "cur", UserID: "admin", Title: "当前", Status: sessionstate.Running},
		{ID: "old", UserID: "admin", Title: "登录重构", Status: sessionstate.Closed},
		{ID: "bob", UserID: "bob", Title: "登录 bob", Status: sessionstate.Closed},
	} {
		if err := hn.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}

	res := hn.do(http.MethodGet, "/api/conversations/cur/references/search?lane=conversation&q=%E7%99%BB%E5%BD%95&page=1", nil)
	if res.Code != http.StatusOK {
		t.Fatalf("search: %d %s", res.Code, res.Body)
	}
	var body struct {
		Lane  string `json:"lane"`
		Items []struct {
			Target string `json:"target"`
			Title  string `json:"title"`
		} `json:"items"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil || body.Lane != "conversation" || len(body.Items) != 1 || body.Items[0].Target != "old" {
		t.Fatalf("search body: %s %v", res.Body, err)
	}
	githubStatus := http.StatusBadRequest
	if plugintest.Selected("reference/github") {
		githubStatus = http.StatusOK
	}
	if res := hn.do(http.MethodGet, "/api/conversations/cur/references/search?lane=github&kind=github_pr", nil); res.Code != githubStatus {
		t.Fatalf("github lane answers in-lane: %d %s", res.Code, res.Body)
	}
	if res := hn.do(http.MethodGet, "/api/conversations/cur/references/search?lane=nope", nil); res.Code != http.StatusBadRequest {
		t.Fatalf("bad lane: %d", res.Code)
	}
	if res := hn.do(http.MethodGet, "/api/conversations/bob/references/search?lane=conversation", nil); res.Code != http.StatusNotFound {
		t.Fatalf("foreign session: %d", res.Code)
	}

	if res := hn.do(http.MethodGet, "/api/conversations/references/search?lane=conversation&agent=Conversation", nil); res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"target":"cur"`) || strings.Contains(res.Body.String(), `"target":"bob"`) {
		t.Fatalf("launch search: %d %s", res.Code, res.Body)
	}
	res = hn.do(http.MethodGet, "/api/conversations/references/search?lane=conversation&targets=old&targets=bob&targets=missing", nil)
	if err := json.Unmarshal(res.Body.Bytes(), &body); res.Code != http.StatusOK || err != nil || len(body.Items) != 1 || body.Items[0].Target != "old" {
		t.Fatalf("launch must return only selected, visible chats: %d %s", res.Code, res.Body)
	}
	if res := hn.do(http.MethodGet, "/api/conversations/references/search?lane=conversation"+strings.Repeat("&targets=old", 6), nil); res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), "reference_limit") {
		t.Fatalf("too many targets: %d %s", res.Code, res.Body)
	}
	if res := hn.do(http.MethodGet, "/api/conversations/references/search?lane=conversation&projectId=unknown", nil); res.Code == http.StatusOK {
		t.Fatal("unknown project fell back to account-wide search")
	}
	if res := hn.do(http.MethodGet, "/api/conversations/references/search?lane=github&repositories=missing,", nil); res.Code != http.StatusNotFound {
		t.Fatalf("launch search unknown repository: %d %s", res.Code, res.Body)
	}

	for target, code := range map[string]string{"cur": "self_reference", "bob": "reference_session_not_found"} {
		res := hn.do(http.MethodPost, "/api/conversations/cur/turns", map[string]any{"clientMessageId": uuid.NewString(), "text": "x", "references": []map[string]string{{"kind": "conversation", "target": target}}})
		var failure map[string]string
		_ = json.Unmarshal(res.Body.Bytes(), &failure)
		if res.Code/100 != 4 || failure["code"] != code {
			t.Fatalf("%s: %d %s", target, res.Code, res.Body)
		}
	}
}
