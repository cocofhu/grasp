package handlers_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestSandboxKeepAliveSharedAcrossProjectChats(t *testing.T) {
	h := newHarness(t)
	original := time.Now().Add(-time.Hour).Truncate(time.Second)
	row := sandboxschema.Sandbox{ProjectID: "project", ProjectOwner: "admin", Name: sandboxtest.LocalID("kept"), Status: sandboxstate.SandboxStatusStopped, ModelActiveAt: &original}
	foreign := sandboxschema.Sandbox{ProjectID: "foreign", ProjectOwner: "other", Name: sandboxtest.LocalID("private"), Status: sandboxstate.SandboxStatusStopped}
	seedM4HTTPRows(t, h, &row, &foreign)
	for _, id := range []string{"one", "two"} {
		seedM4HTTPRows(t, h, &conversationschema.Conversation{ID: id, ProjectID: "project", SpaceID: "root", UserID: "admin", Status: sessionstate.Running, SandboxID: row.ID})
	}
	base := fmt.Sprintf("/api/sandboxes/%d", row.ID)
	path := base + "/keep-alive"
	for _, body := range []any{map[string]any{}, map[string]any{"keepAlive": "yes"}} {
		if res := h.do(http.MethodPut, path, body); res.Code != http.StatusBadRequest {
			t.Fatalf("invalid policy accepted: %d %s", res.Code, res.Body)
		}
	}
	update := func(on bool) {
		t.Helper()
		res := h.do(http.MethodPut, path, map[string]bool{"keepAlive": on})
		var view struct {
			KeepAlive *bool
			Status    string
			ID        uint
		}
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &view) != nil || view.KeepAlive == nil || *view.KeepAlive != on || view.Status != "stopped" || view.ID != row.ID {
			t.Fatalf("policy update changed the environment: %d %s", res.Code, res.Body)
		}
	}
	update(true)
	for _, id := range []string{"one", "two"} {
		res := h.do(http.MethodGet, "/api/conversations/"+id, nil)
		var view struct {
			KeepAlive *bool
			Sandbox   *struct{ KeepAlive bool }
		}
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &view) != nil || view.KeepAlive != nil || view.Sandbox == nil || !view.Sandbox.KeepAlive {
			t.Fatalf("chat %s missing shared policy: %d %s", id, res.Code, res.Body)
		}
		if res := h.do(http.MethodPost, "/api/conversations/"+id+"/close", nil); res.Code != http.StatusOK {
			t.Fatalf("closing chat %s: %d %s", id, res.Code, res.Body)
		}
	}
	// The owner can change policy with all chats closed, without waking the sandbox.
	update(false)
	saved, err := h.sandboxService().Get(row.ID)
	if err != nil || saved.KeepAlive || saved.ModelActiveAt == nil || !saved.ModelActiveAt.After(original) {
		t.Fatalf("idle interval not restarted: %v", err)
	}
	update(false)
	retry, err := h.sandboxService().Get(row.ID)
	if err != nil || retry.ModelActiveAt == nil || !retry.ModelActiveAt.Equal(*saved.ModelActiveAt) {
		t.Fatal("idempotent update extended the idle interval")
	}
	for route, method := range map[string]string{"/wake": http.MethodPost, "/keep-alive": http.MethodPut} {
		if res := h.do(method, fmt.Sprintf("/api/sandboxes/%d", foreign.ID)+route, map[string]bool{"keepAlive": true}); res.Code != http.StatusNotFound {
			t.Fatalf("foreign sandbox %s: %d", route, res.Code)
		}
	}
}
