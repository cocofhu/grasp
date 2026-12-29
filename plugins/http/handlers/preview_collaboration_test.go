package handlers_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
