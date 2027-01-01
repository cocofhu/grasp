package handlers_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/membership"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func sharedPreviewFixture(t *testing.T, h *harness) (projectapi.Project, *http.Cookie, func(bool)) {
	t.Helper()
	ctx := t.Context()
	authtest.SeedAccount(t, h.db, "developer", "fixture-password", false)
	s := h.h.Projects.(*projects.Service)
	s.SetMemberHooks(func(context.Context, string) error { return nil },
		func(context.Context, string, string, string, string) error { return nil })
	project, err := s.CreateProject(ctx, "admin", projectapi.ProjectInput{Name: "preview", RequestID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	member := func(execution bool) {
		t.Helper()
		roster, err := s.Members(ctx, "admin", project.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.ChangeMember(ctx, "admin", project.ID, "", membership.Change{
			Username: "developer", Role: membership.Developer, Revision: roster.Revision, Execution: execution,
		}); err != nil {
			t.Fatal(err)
		}
	}
	member(true)
	login := h.do(http.MethodPost, "/api/auth/login", map[string]string{"username": "developer", "password": "fixture-password"})
	var actor *http.Cookie
	for _, cookie := range login.Result().Cookies() {
		if cookie.Name == auth.CookieName {
			actor = cookie
		}
	}
	if actor == nil {
		t.Fatalf("login returned %d", login.Code)
	}
	return project, actor, member
}

func TestProjectPreviewSharesOnlyGrantedChats(t *testing.T) {
	h := newHarness(t)
	ctx := t.Context()
	project, actor, member := sharedPreviewFixture(t, h)
	var registrations []previewtypes.PreviewPort
	const shared = message.ProjectIDPrefix + "team"
	const private = "conversation-private"
	box := sandboxschema.Sandbox{Name: sandboxtest.LocalID("share"), ProjectID: project.ID, ProjectOwner: "admin", Status: "running"}
	seedM4HTTPRows(t, h, &box)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" {
			t.Error("forwarded a platform or grant cookie to the application")
		}
		w.Header().Set("Cache-Control", "public")
		_, _ = io.WriteString(w, "app")
	}))
	defer up.Close()
	seedPreviewRuntime(t, h, box.Name, up.Listener.Addr().String())
	svc := h.agentPreview()
	h.h.Preview = svc
	for _, id := range []string{shared, private} {
		seedM4HTTPRows(t, h, &conversationschema.Conversation{ID: id, Title: id, ProjectID: project.ID, SpaceID: project.DefaultSpaceID, UserID: "admin", SandboxID: box.ID, Status: sessionstate.Running})
		reg := previewtypes.PreviewPort{SessionID: id, Port: 5173, SandboxName: box.Name, Healthy: true, ProxyURL: "/preview/" + id + "/5173/"}
		if err := svc.ReplacePreview(ctx, reg); err != nil {
			t.Fatal(err)
		}
		registrations = append(registrations, reg)
	}
	root := "/api/projects/" + project.ID
	list := root + "/previews"
	if w := h.do(http.MethodGet, list, nil); w.Code != 200 || !strings.Contains(w.Body.String(), private) {
		t.Fatalf("owner: %d %s", w.Code, w.Body)
	}
	h.cookie = actor.Value
	var items struct {
		Total int
		Items []struct{ SessionID string }
	}
	w := h.do(http.MethodGet, list, nil)
	if json.Unmarshal(w.Body.Bytes(), &items) != nil || w.Code != 200 || items.Total != 1 || len(items.Items) != 1 || items.Items[0].SessionID != shared {
		t.Fatalf("member: %d %s", w.Code, w.Body)
	}
	if w := h.do(http.MethodPatch, root+"/preview-policy", map[string]bool{"enabled": false}); w.Code != 404 {
		t.Fatal("member must not change project policy", w.Code)
	}
	if w := h.do(http.MethodGet, "/api/conversations/"+private+"/preview", nil); w.Code != 404 {
		t.Fatal("private preview was visible to a member", w.Code)
	}
	if w := h.do(http.MethodGet, "/api/conversations/"+shared+"/preview", nil); w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("preview: %d %s", w.Code, w.Body)
	}

	path := registrations[0].ProxyURL
	get := func(cookie *http.Cookie, dest string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "http://localhost"+path+"entry", nil)
		req.Header.Set("Sec-Fetch-Dest", dest)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder(), notify: make(chan bool)}
		h.r.ServeHTTP(w, req)
		return w.ResponseRecorder
	}
	if w := get(nil, "document"); w.Code != 404 {
		t.Fatal("anonymous preview accepted", w.Code)
	}
	doc := get(actor, "document")
	grants := doc.Result().Cookies()
	if doc.Code != 200 || doc.Body.String() != "app" || len(grants) != 1 || doc.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("document %d %s", doc.Code, doc.Body)
	}
	grant := grants[0]
	if !grant.HttpOnly || !grant.Secure || grant.Path != path || grant.SameSite != http.SameSiteNoneMode {
		t.Fatal("wrong project cookie scope")
	}
	if w := get(grant, "script"); w.Code != 200 || w.Body.String() != "app" {
		t.Fatalf("asset: %d %s", w.Code, w.Body)
	}
	if w := get(grant, "iframe"); w.Code != 404 {
		t.Fatal("asset grant accepted for a document", w.Code)
	}
	if err := svc.ReplacePreview(ctx, registrations[0]); err != nil {
		t.Fatal(err)
	}
	if w := get(grant, "script"); w.Code != 404 {
		t.Fatal("obsolete grant still accepted", w.Code)
	}
	grant = get(actor, "document").Result().Cookies()[0]
	member(false)
	for _, req := range []struct {
		cookie *http.Cookie
		dest   string
	}{{actor, "document"}, {grant, "script"}} {
		if w := get(req.cookie, req.dest); w.Code != 404 {
			t.Fatal("revoked preview still active", req.dest, w.Code)
		}
	}
	if w := h.do(http.MethodGet, list, nil); w.Code != 404 {
		t.Fatal("revoked catalog still visible", w.Code)
	}
}

func TestDeleteSessionPreviewChecksGrantAndRegistration(t *testing.T) {
	h := newHarness(t)
	project, actor, member := sharedPreviewFixture(t, h)
	const shared = message.ProjectIDPrefix + "preview"
	const private = "conversation-private"
	box := sandboxschema.Sandbox{Name: sandboxtest.LocalID("stop"), ProjectID: project.ID, ProjectOwner: "admin", Status: "running"}
	seedM4HTTPRows(t, h, &box)
	seedPreviewRuntime(t, h, box.Name, "127.0.0.1:5173")
	svc := h.agentPreview()
	h.h.Preview = svc
	register := func(id string, port int) string {
		t.Helper()
		seedM4HTTPRows(t, h, &conversationschema.Conversation{
			ID: id, ProjectID: project.ID, SpaceID: project.DefaultSpaceID, UserID: "admin", SandboxID: box.ID, Status: sessionstate.Running,
		})
		if err := svc.ReplacePreview(t.Context(), previewtypes.PreviewPort{
			SessionID: id, Port: port, SandboxName: box.Name, KeepalivePID: port + 1, RegisteredAt: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
		reg, err := svc.ActivePreview(id)
		if err != nil || reg == nil {
			t.Fatal(err)
		}
		return strconv.FormatUint(uint64(reg.RegistrationID), 10)
	}
	a, b := register(shared, 5173), register(private, 3000)
	commands := 0
	out := "unknown"
	t.Cleanup(h.fg.Commands.Set(func(_ context.Context, _ string, r io.Reader) ([]byte, error) {
		script, err := io.ReadAll(r)
		if err != nil || !strings.Contains(string(script), "port=5173\n") || !strings.Contains(string(script), " 5174 ") {
			t.Error("did not target the stored listener", err)
		}
		commands++
		return []byte(out), nil
	}))
	h.cookie = actor.Value
	remove := func(session, reg string, want int) string {
		t.Helper()
		path := "/api/conversations/" + session + "/preview?registration=" + reg + "&stop=true&port=3000&pid=3001"
		w := h.do(http.MethodDelete, path, nil)
		if w.Code != want {
			t.Fatalf("delete %s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	remove(private, b, http.StatusNotFound)
	for _, invalid := range []string{"", "0", "-1", "bad", b} {
		remove(shared, invalid, http.StatusNotFound)
	}
	member(false)
	remove(shared, a, http.StatusNotFound)
	member(true)
	remove(shared, a, http.StatusConflict)
	out = "STOPPED"
	if !strings.Contains(remove(shared, a, http.StatusOK), `"result":"stopped"`) || commands != 2 {
		t.Fatal("unexpected stop result", commands)
	}
	remove(shared, a, http.StatusNotFound)
	if w := h.do(http.MethodGet, "/api/conversations/"+shared+"/preview", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"preview":null`) {
		t.Fatal("session still has a preview", w.Code, w.Body)
	}
	if p, err := svc.ActivePreview(private); err != nil || p == nil || p.Port != 3000 {
		t.Fatal("changed another preview", p, err)
	}
	const managed = message.ProjectIDPrefix + "managed"
	seedM4HTTPRows(t, h, &sandboxschema.SandboxProjectService{
		ID: "web", ProjectID: project.ID, SpaceID: project.DefaultSpaceID, Name: "web",
		Definition: []byte(`{"port":8080,"runId":"managed-run"}`),
	})
	if got := remove(managed, register(managed, 8080), http.StatusOK); !strings.Contains(got, `"result":"removed"`) || commands != 2 {
		t.Fatal("preview removal tried to stop a managed service", got, commands)
	}
}
