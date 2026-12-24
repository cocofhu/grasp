package handlers_test

import (
	"encoding/json"
	"net/http"
	"testing"

	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestListConversationsReportsWorkspaceWideUsage(t *testing.T) {
	hn := newHarness(t)
	hn.h.Conversation = sessionapp.Open(sessiontest.Stores(hn.db, nil), nil, hn.h.Agents, nil)
	for _, row := range []sandboxschema.Sandbox{
		{Name: "own-usage", Status: "running", ProjectID: "own-project", ProjectOwner: "admin"},
		{Name: "other-usage", Status: "running", ProjectID: "other-project", ProjectOwner: "someone-else"},
	} {
		if err := hn.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []conversationschema.Conversation{
		{ID: "own-usage", UserID: "admin", Status: sessionstate.Running},
		{ID: "other-usage", UserID: "someone-else", Status: sessionstate.Running},
	} {
		if err := hn.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	res := hn.do(http.MethodGet, "/api/conversations?status=active", nil)
	if res.Code != http.StatusOK {
		t.Fatalf("list: %d %s", res.Code, res.Body.String())
	}
	var body struct {
		Sessions      []json.RawMessage `json:"sessions"`
		MaxSandboxes  int               `json:"maxSandboxes"`
		UsedSandboxes int               `json:"usedSandboxes"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Sessions) != 1 || body.UsedSandboxes != 2 || body.MaxSandboxes <= 0 {
		t.Fatalf("usage must count every owner while listing only the caller: %+v", body)
	}
}
