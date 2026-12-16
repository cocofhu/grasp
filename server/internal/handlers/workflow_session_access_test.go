package handlers_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/internal/authtest"
	"github.com/cocofhu/grasp/internal/browser"
	"github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/models"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

func TestWorkflowRunSessionReaderAndAdministrator(t *testing.T) {
	hn := newHarness(t)
	solo := solosession.NewSoloService(hn.db, hn.sandboxService(), hn.h.Agents, nil)
	hn.h.Solo = solo
	const workflowID = "wf-session-permissions"
	const runID = "run-session-permissions"
	const sessionID = "session-permissions"
	const owner = "admin" // The harness authenticates this account as a regular member.
	seedPublishedWorkflow(t, hn, workflowID)
	run := models.Run{
		ID: runID, WorkflowID: workflowID, Status: models.RunStatusWaitingHuman,
		ExecutionVersion: models.RunExecutionSession, SessionID: sessionID,
		SessionFlow: &models.RunSessionFlow{Owner: owner, NodeID: "clarify", AgentReady: true},
		Graph: models.Graph{Nodes: []models.Node{{
			ID: "clarify", Type: models.NodeTypeAgent,
			Caps: &models.AgentCapabilities{Interaction: models.InteractionClarify},
		}}},
	}
	sandbox := models.Sandbox{Purpose: models.SandboxPurposeSolo, RunID: runID, ThreadID: sessionID, Name: "workflow-resident"}
	for _, row := range []any{
		&run, &sandbox,
		&models.SoloSession{ID: sessionID, RunID: &run.ID, UserID: owner, Status: models.SoloStatusRunning},
		&models.SoloMessage{ID: "message-permissions", SessionID: sessionID, Role: "user", Content: "opening requirement"},
	} {
		if err := hn.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	hn.h.WorkflowSessionLink = func(id string) (models.Run, string, error) {
		linked, user, err := solo.WorkflowOwner(id)
		if linked != run.ID {
			return models.Run{}, "", err
		}
		return run, user, err
	}
	artifactID, err := hn.h.Arts.Save(t.Context(), runID, "clarify", "plan.json", "json", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	reader := workflowMemberCookie(t, hn, "viewer", false)
	admin := workflowMemberCookie(t, hn, "operator", true)
	base := "/api/solo/sessions/" + sessionID
	runPath := "/api/runs/" + runID
	for _, test := range []struct {
		cookie string
		write  bool
	}{{reader, false}, {hn.cookie, true}, {admin, true}} {
		w := hn.doWithCookie(http.MethodGet, runPath, nil, test.cookie)
		var dto struct {
			Session struct {
				ID          string `json:"id"`
				CanWrite    bool   `json:"canWrite"`
				ConfirmNode string `json:"confirmNodeId"`
			} `json:"workflowSession"`
		}
		var page struct {
			Items []struct {
				Session struct {
					ID       string `json:"id"`
					CanWrite bool   `json:"canWrite"`
				} `json:"workflowSession"`
			} `json:"items"`
		}
		list := hn.doWithCookie(http.MethodGet, "/api/runs?wf="+workflowID, nil, test.cookie)
		if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil || list.Code != http.StatusOK || len(page.Items) != 1 || page.Items[0].Session.ID != sessionID || page.Items[0].Session.CanWrite != test.write {
			t.Fatalf("run list (%t): %d %s", test.write, list.Code, list.Body.String())
		}
		if err := json.Unmarshal(w.Body.Bytes(), &dto); err != nil || w.Code != http.StatusOK || dto.Session.ID != sessionID || dto.Session.CanWrite != test.write || (dto.Session.ConfirmNode == "clarify") != test.write {
			t.Fatalf("run details (%t): %d %s", test.write, w.Code, w.Body.String())
		}
	}
	if w := hn.doWithCookie(http.MethodGet, base+"/messages", nil, reader); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "opening requirement") {
		t.Fatalf("member transcript: %d %s", w.Code, w.Body.String())
	}
	if w := hn.do(http.MethodGet, base+"/resources", nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "plan.json") {
		t.Fatalf("workflow session did not list the run artifact: %d %s", w.Code, w.Body.String())
	}
	if w := hn.do(http.MethodDelete, base, nil); w.Code != http.StatusConflict {
		t.Fatalf("workflow session can be removed in isolation: %d %s", w.Code, w.Body.String())
	}
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, base + "/turns"}, {http.MethodPut, base + "/keep-alive"},
		{http.MethodPost, runPath + "/nodes/clarify/reply"}, {http.MethodDelete, "/api/artifacts/" + artifactID},
		{http.MethodGet, fmt.Sprintf("/api/sandboxes/%d/terminal", sandbox.ID)},
	} {
		if w := hn.doWithCookie(route.method, route.path, nil, reader); w.Code != http.StatusForbidden {
			t.Fatalf("read-only member could use %s %s: %d %s", route.method, route.path, w.Code, w.Body.String())
		}
	}
	w := hn.doWithCookie(http.MethodPut, base+"/keep-alive", map[string]bool{"keepAlive": true}, admin)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"keepAlive":true`) {
		t.Fatalf("admin session controls: %d %s", w.Code, w.Body.String())
	}
	assertRunListKeepAlive(t, hn, runPath, workflowID)
	var event models.AuditEvent
	if err := hn.db.Take(&event, "run_id = ? AND action = ?", runID, models.AuditActionRunSession).Error; err != nil || event.Actor != "operator" {
		t.Fatalf("admin edit audit: %+v (%v)", event, err)
	}
}

func assertRunListKeepAlive(t *testing.T, hn *harness, runPath, workflowID string) {
	t.Helper()
	for _, on := range []bool{true, false} {
		if w := hn.do(http.MethodPut, runPath+"/keep-alive", map[string]bool{"keepAlive": on}); w.Code != http.StatusOK {
			t.Fatal(w.Body.String())
		}
		list := hn.do(http.MethodGet, "/api/runs?wf="+workflowID, nil)
		var page struct {
			Items []struct {
				KeepAlive *bool `json:"keepAlive"`
			} `json:"items"`
		}
		if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil || len(page.Items) != 1 || page.Items[0].KeepAlive == nil || *page.Items[0].KeepAlive != on {
			t.Fatalf("expected keepAlive=%t in run list: %s", on, list.Body.String())
		}
	}
}

func workflowMemberCookie(t *testing.T, hn *harness, user string, admin bool) string {
	t.Helper()
	const password = "fixture-password"
	authtest.SeedAccount(t, hn.db, user, password, admin)
	w := hn.do(http.MethodPost, "/api/auth/login", map[string]string{"username": user, "password": password})
	if w.Code != http.StatusOK {
		t.Fatalf("sign-in failed: %d %s", w.Code, w.Body.String())
	}
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == httpapi.CookieName {
			return cookie.Value
		}
	}
	t.Fatal("sign-in returned no session cookie")
	return ""
}

func TestWorkflowDesktopSocketSession(t *testing.T) {
	h := newHarness(t)
	desktop := browser.New(h.mgr, browser.Config{})
	h.h.Browser = desktop
	defer desktop.Stop()
	box := models.Sandbox{Purpose: models.SandboxPurposeSolo, RunID: "live", ThreadID: "workflow", Name: "workflow-desktop", Status: models.SandboxStatusRunning}
	if err := h.db.Create(&box).Error; err != nil {
		t.Fatal(err)
	}
	h.fg.Seed(box.Name)
	h.h.WorkflowSessionLink = func(id string) (models.Run, string, error) {
		if id != box.ThreadID {
			return models.Run{}, "", fmt.Errorf("unexpected session %q", id)
		}
		return models.Run{ID: box.RunID, SessionID: id, ExecutionVersion: models.RunExecutionSession}, "admin", nil
	}
	member := workflowMemberCookie(t, h, "viewer", false)
	operator := workflowMemberCookie(t, h, "operator", true)
	platform := httptest.NewServer(h.r)
	defer platform.Close()
	for _, tc := range []struct {
		name, cookie string
		want         int
	}{
		{"anonymous", "", http.StatusUnauthorized},
		{"reader", member, http.StatusForbidden},
		{"owner", h.cookie, http.StatusSwitchingProtocols},
		{"administrator", operator, http.StatusSwitchingProtocols},
	} {
		t.Run(tc.name, func(t *testing.T) {
			header := http.Header{"Origin": {platform.URL}}
			if tc.cookie != "" {
				header.Set("Cookie", httpapi.CookieName+"="+tc.cookie)
			}
			url := fmt.Sprintf("ws%s/sandbox-vnc/%d/ws", strings.TrimPrefix(platform.URL, "http"), box.ID)
			conn, res, err := websocket.DefaultDialer.DialContext(t.Context(), url, header)
			if conn != nil {
				defer func() { _ = conn.Close() }()
			}
			if res == nil {
				t.Fatal(err)
			}
			defer func() { _ = res.Body.Close() }()
			if res.StatusCode != tc.want || (conn != nil) != (tc.want == http.StatusSwitchingProtocols) {
				t.Fatalf("upgrade status=%d want=%d err=%v", res.StatusCode, tc.want, err)
			}
		})
	}
}
