package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"

	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/membership"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// The HTTP harness signs in as admin. That name carries no project rights.
// A separate controller edits the actual project roster in the same database.
func sharedShellFixture(t *testing.T) (*harness, sandboxschema.Sandbox, func(bool)) {
	t.Helper()
	h := newHarness(t)
	ctx := t.Context()
	a := h.h.Projects.(*projects.Service)
	b := projects.New(h.db, nil, nil, nil)
	t.Cleanup(b.Stop)
	for _, node := range []*projects.Service{a, b} {
		node.SetMemberHooks(func(context.Context, string) error { return nil }, func(context.Context, string, string, string, string) error { return nil })
	}
	p, err := a.CreateProject(ctx, "owner", projectapi.ProjectInput{Name: "shop", RequestID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	sb := sandboxschema.Sandbox{Name: sandboxtest.LocalID("member-guest"), ProjectID: p.ID, ProjectOwner: "owner", Status: sandboxstate.SandboxStatusRunning, Error: "owner-only-message"}
	seedM4HTTPRows(t, h, &sb)
	h.fg.Seed(sb.Name)
	h.fg.ServeSSH(t, sb.Name, &ssh.ServerConfig{NoClientAuth: true})
	return h, sb, func(enabled bool) {
		t.Helper()
		r, err := b.Members(ctx, "owner", p.ID)
		if err != nil {
			t.Fatal(err)
		}
		change := membership.Change{Username: "admin", Role: membership.Developer, Revision: r.Revision, Execution: enabled}
		if _, err := b.ChangeMember(ctx, "owner", p.ID, "", change); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSharedTerminalScope(t *testing.T) {
	h, sb, grant := sharedShellFixture(t)
	second := sandboxschema.Sandbox{Name: sandboxtest.LocalID("other-guest"), ProjectID: "another", ProjectOwner: sb.ProjectOwner, Status: sandboxstate.SandboxStatusRunning}
	seedM4HTTPRows(t, h, &second)
	suffix := "?projectId=" + sb.ProjectID
	route := "/api/sandboxes/" + uintToStr(sb.ID)
	grant(false)
	for _, p := range []string{"/api/sandboxes" + suffix, route + "/terminal" + suffix} {
		if got := h.do(http.MethodGet, p, nil); got.Code != http.StatusNotFound {
			t.Fatalf("unapproved developer at %s: %d", p, got.Code)
		}
	}
	grant(true)
	if got := h.do(http.MethodGet, "/api/sandboxes", nil); got.Code != http.StatusOK || got.Body.String() != "[]" {
		t.Fatalf("owner list: %s", got.Body.String())
	}
	result := h.do(http.MethodGet, "/api/sandboxes"+suffix, nil)
	var targets []sandboxapi.View
	if result.Code != http.StatusOK || json.Unmarshal(result.Body.Bytes(), &targets) != nil || len(targets) != 1 || targets[0].ID != sb.ID || targets[0].ProjectID != sb.ProjectID || targets[0].Name != "" || targets[0].Error != "" {
		t.Fatalf("scoped inventory: %d %s", result.Code, result.Body)
	}
	for _, p := range []string{route + suffix, route + "/log" + suffix, route + "/terminal", route + "/terminal?projectId=another", "/api/sandboxes/" + uintToStr(second.ID) + "/terminal" + suffix} {
		if got := h.do(http.MethodGet, p, nil); got.Code != http.StatusNotFound {
			t.Fatalf("unexpected access at %s: %d", p, got.Code)
		}
	}
	for _, op := range []string{"/stop", "/wake"} {
		if got := h.do(http.MethodPost, route+op+suffix, nil); got.Code != http.StatusNotFound {
			t.Errorf("member control %s: %d", op, got.Code)
		}
	}
	if got := h.do(http.MethodPut, route+"/keep-alive"+suffix, map[string]any{"keepAlive": true}); got.Code != http.StatusNotFound {
		t.Fatal(got.Code)
	}
}

func TestSharedTerminalRevalidatesMembership(t *testing.T) {
	for _, idle := range []bool{false, true} {
		name := "input"
		if idle {
			name = "idle"
		}
		t.Run(name, func(t *testing.T) {
			h, sb, grant := sharedShellFixture(t)
			grant(true)
			server := httptest.NewServer(h.r)
			defer server.Close()
			route := "/api/sandboxes/" + uintToStr(sb.ID) + "/terminal?projectId=" + sb.ProjectID
			conn, res, err := websocket.DefaultDialer.DialContext(t.Context(), wsURL(server.URL, route), h.wsHeader())
			if err != nil {
				t.Fatal(res, err)
			}
			defer func() { _ = conn.Close() }()
			if err := conn.SetReadDeadline(time.Now().Add(12 * time.Second)); err != nil {
				t.Fatal(err)
			}
			if err := conn.WriteJSON(map[string]any{"type": "input", "data": "hello"}); err != nil {
				t.Fatal(err)
			}
			if kind, data, err := conn.ReadMessage(); err != nil || kind != websocket.BinaryMessage || string(data) != "hello" {
				t.Fatalf("PTY did not echo: %d %s %v", kind, data, err)
			}
			if got := h.sandboxService().ExternalSessions(sb.ID); got != 1 {
				t.Fatalf("active leases %d", got)
			}
			grant(false)
			if !idle {
				_ = conn.WriteJSON(map[string]any{"type": "input", "data": "late"})
			}
			if _, data, err := conn.ReadMessage(); err == nil || strings.Contains(err.Error(), "timeout") {
				t.Fatalf("shell remained active: %s %v", data, err)
			}
			sandboxtest.WaitFor(t, "member PTY release", func() bool { return h.sandboxService().ExternalSessions(sb.ID) == 0 })
			if r := h.do(http.MethodGet, route, nil); r.Code != http.StatusNotFound {
				t.Fatal(r.Code)
			}
		})
	}
}

func TestSharedServiceControls(t *testing.T) {
	h, sb, grant := sharedShellFixture(t)
	ctx := t.Context()
	store := sandboxrecords.NewServices(h.db)
	def := sandboxrecords.ServiceRecord{ProjectService: sandboxapi.ProjectService{ID: "service", Name: "web", Directory: ".", Command: "serve-private", SpaceID: "root", Shared: true, EnvironmentRef: sandboxapi.SandboxModeEnvironment}}
	if err := store.Save(ctx, "owner", sb.ProjectID, &def, false); err != nil {
		t.Fatal(err)
	}
	private := sandboxrecords.ServiceRecord{ProjectService: sandboxapi.ProjectService{ID: "other", Name: "old-private", Directory: ".", Command: "unpublished"}}
	if err := store.Save(ctx, "owner", sb.ProjectID, &private, false); err != nil {
		t.Fatal(err)
	}
	route := "/api/projects/" + sb.ProjectID + "/services"
	grant(false)
	if r := h.do(http.MethodGet, route, nil); r.Code != http.StatusNotFound {
		t.Fatal(r.Code)
	}
	grant(true)
	r := h.do(http.MethodGet, route, nil)
	var services []sandboxapi.ProjectService
	if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &services) != nil || len(services) != 1 || services[0].Name != "web" || services[0].Command != "" || services[0].EnvironmentRef != "" || !services[0].Shared {
		t.Fatalf("service listing: %d %s", r.Code, r.Body)
	}
	forged := private.ProjectService
	forged.Shared = true
	for _, action := range []sandboxapi.ServiceAction{sandboxapi.ServiceStatus, sandboxapi.ServiceStart, sandboxapi.ServiceStop, sandboxapi.ServiceLogs} {
		if got := h.do(http.MethodPost, route, map[string]any{"actor": "owner", "service": forged, "action": action}); got.Code != http.StatusNotFound {
			t.Fatalf("unpublished service accessible via %s: %d", action, got.Code)
		}
	}
	for _, action := range []sandboxapi.ServiceAction{sandboxapi.ServiceSave, sandboxapi.ServiceRemove} {
		r := h.do(http.MethodPost, route, map[string]any{"actor": "owner", "action": action, "service": def.ProjectService})
		if r.Code != http.StatusNotFound {
			t.Fatalf("definition modified by member: %d", r.Code)
		}
	}
	if r := h.do(http.MethodPost, route, sandboxapi.ServiceInput{Action: sandboxapi.ServiceStatus, Service: services[0]}); r.Code != http.StatusOK || strings.Contains(r.Body.String(), def.Command) {
		t.Fatalf("status: %d %s", r.Code, r.Body)
	}
	def.Shared = false
	if err := store.Save(ctx, "owner", sb.ProjectID, &def, false); err != nil {
		t.Fatal(err)
	}
	if r := h.do(http.MethodGet, route, nil); r.Code != http.StatusOK || r.Body.String() != "[]" {
		t.Fatalf("unpublished service remained visible: %s", r.Body)
	}
	if r := h.do(http.MethodPost, route, sandboxapi.ServiceInput{Action: sandboxapi.ServiceLogs, Service: services[0]}); r.Code != http.StatusNotFound {
		t.Fatal(r.Code)
	}
	grant(false)
	if r := h.do(http.MethodPost, route, sandboxapi.ServiceInput{Action: sandboxapi.ServiceLogs, Service: services[0]}); r.Code != http.StatusNotFound {
		t.Fatal(r.Code)
	}
}
