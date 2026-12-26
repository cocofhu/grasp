package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

// The first subtest releases the database pool, plugins and transport before
// the second opens the same SQLite file and object store.
func TestPreviewRestartAndIsolation(t *testing.T) {
	cfg := compiledServiceConfig(t)
	fg := sandboxtest.New(t)
	var port *previewtypes.PreviewPort
	var issue previewapi.Issue
	if !t.Run("register", func(t *testing.T) {
		core := openPreviewInstallation(t, cfg)
		project := openPreviewTestProject(t, core, fg)
		call := seedPreviewApp(t, core, fg)
		call.Arguments["path"] = "/orders/a%2Fb?tab=1&tab=2"
		if text, failed := mcptest.Call(t, core.Mcp.Host, grants.ToolSetPreview, call); failed {
			t.Fatal(text)
		}
		var err error
		port, err = project.preview.ActivePreview(call.SessionID)
		if err != nil || port == nil || port.RegistrationID == 0 || port.ProxyURL != "/preview/chat/3080/orders/a%2Fb?tab=1&tab=2" {
			t.Fatalf("registered port: %+v", port)
		}
		request := previewRequests(t, cfg, core, project)
		request(http.MethodPost, "chat/preview-issues", `{"body":"missing order","selector":"#order","port":3080}`, &issue)
		if issue.ID == "" || issue.SessionID != call.SessionID {
			t.Fatalf("created issue: %+v", issue)
		}
	}) {
		return
	}

	core := openPreviewInstallation(t, cfg)
	project, err := startProjectServices(t.Context(), t.Context(), core, fg.Client(), sandboxtest.InstallationID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(project.close)
	checkSiblingPreview(t, core, project.preview)
	if got, err := project.preview.ActivePreview(port.SessionID); err != nil || got == nil || got.RegistrationID != port.RegistrationID || got.Port != port.Port || got.ProxyURL != port.ProxyURL {
		t.Fatalf("registration changed after restart or sibling write: %+v", got)
	}
	request := previewRequests(t, cfg, core, project)
	var list struct{ Issues []previewapi.Issue }
	request(http.MethodGet, "sibling/preview-issues", "", &list)
	if len(list.Issues) != 0 {
		t.Fatalf("sibling read feedback: %+v", list.Issues)
	}
	request(http.MethodDelete, "sibling/preview-issues/"+issue.ID, "", nil)
	request(http.MethodGet, "chat/preview-issues", "", &list)
	if len(list.Issues) != 1 || list.Issues[0].ID != issue.ID || list.Issues[0].Body != "missing order" || list.Issues[0].Port != port.Port || list.Issues[0].Selector != "#order" {
		t.Fatalf("feedback after restart and sibling delete: %+v", list.Issues)
	}
}

func checkSiblingPreview(t *testing.T, core *installationServices, previews previewapi.Access) {
	t.Helper()
	var sibling conversationschema.Conversation
	db := core.Storage.DB
	if err := db.First(&sibling, "id = ?", "chat").Error; err != nil {
		t.Fatal(err)
	}
	sibling.ID, sibling.ChatID, sibling.ToolToken = "sibling", "other-chat", mcp.NewToken()
	if err := db.Create(&sibling).Error; err != nil {
		t.Fatal(err)
	}
	host := core.Mcp.Host
	call := toolapi.Invocation{SessionID: "chat", Token: sibling.ToolToken, Arguments: map[string]any{"url": "https://other.example.test/"}}
	if _, failed := mcptest.Call(t, host, grants.ToolSetPreview, call); !failed {
		t.Fatal("sibling token replaced the original registration")
	}
	call.SessionID = sibling.ID
	if text, failed := mcptest.Call(t, host, grants.ToolSetPreview, call); failed {
		t.Fatal(text)
	}
	if got, err := previews.ActivePreview(sibling.ID); err != nil || got == nil || got.URL != "https://other.example.test/" {
		t.Fatalf("sibling registration: %+v", got)
	}
}

func previewRequests(t *testing.T, cfg *config.Config, core *installationServices, project *projectServices) func(string, string, string, any) {
	t.Helper()
	runtime := project.httpRuntime(cfg, lifecycle.NewCoordinator(shutdownHTTPTimeout), core.Identity.Service.SSHKeys, nil)
	router, err := core.Http.Router(runtime)
	if err != nil {
		t.Fatal(err)
	}
	login, err := core.Identity.Auth.Sessions.Login(t.Context(), "alice", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	return func(method, path, body string, out any) {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), method, "/api/conversations/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: login.Token})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
}
