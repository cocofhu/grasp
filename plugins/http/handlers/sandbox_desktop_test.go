package handlers

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	"github.com/cocofhu/grasp/plugins/identity/usage/ledgertest"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

type desktopFixture struct {
	fg        *sandboxtest.FakeGateway
	db        *gorm.DB
	r         *gin.Engine
	h         *Handlers
	control   []map[string]string
	clipboard chan string
	fail      bool
}

func newDesktopFixture(t *testing.T) *desktopFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := databasetest.OpenSQLiteTest(t.TempDir() + "/desktop.db")
	if err != nil {
		t.Fatal(err)
	}
	fg := sandboxtest.New(t)
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	agents := agentcatalogtest.New(t.TempDir())
	sbx := resident.New(sandboxtest.ResidentStores(db), mgr, agents, mcptest.NewHost(artifacttest.New(t, db, 0).API()), resident.Options{Max: 2, IdleTTL: time.Minute}, ledgertest.Writer(db))
	f := &desktopFixture{fg: fg, db: db, clipboard: make(chan string, 1)}
	f.h = &Handlers{Sbx: sbx, Agents: agents, Conversation: sessionapp.Open(sessiontest.Stores(db, nil), nil, agents, nil)}
	f.r = gin.New()
	f.r.Use(func(c *gin.Context) {
		if u := c.GetHeader("X-Test-User"); u != "" {
			c.Set("auth_session", &identityapi.Session{Username: u})
		}
	})
	f.r.GET("/api/mcp-presets", f.h.ListMCPPresets)
	f.r.GET("/api/sandboxes/:id/desktop", f.h.SandboxDesktopStatus)
	f.r.PUT("/api/sandboxes/:id/desktop/control", f.h.SandboxDesktopControl)
	return f
}

func (f *desktopFixture) bridge(t *testing.T) (string, int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/login":
			http.SetCookie(w, &http.Cookie{Name: "agentchat_session", Value: "c", Path: "/"})
			_, _ = w.Write([]byte(`{"ok":true}`))
		case f.fail:
			w.WriteHeader(http.StatusInternalServerError)
		case r.URL.Path == "/api/desktop/status":
			_, _ = w.Write([]byte(`{"mode":"desktop","shellReady":true,"agentActive":true,"holder":"agent","apps":[]}`))
		case r.URL.Path == "/api/desktop/control":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.control = append(f.control, body)
			_, _ = w.Write([]byte(`{"mode":"desktop","holder":"` + body["holder"] + `","apps":[]}`))
		case r.URL.Path == "/api/desktop/clipboard" && r.Method == http.MethodPut:
			var body struct {
				Text string `json:"text"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			f.clipboard <- body.Text
			_, _ = w.Write([]byte(`{"generation":"x11","revision":8,"owned":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	host, portStr, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	port, _ := strconv.Atoi(portStr)
	return host, port
}

func (f *desktopFixture) sandbox(t *testing.T, row sandboxschema.Sandbox) uint {
	t.Helper()
	host, port := f.bridge(t)
	row.ProjectOwner, row.ProjectID = "alice", "desktop-"+strconv.Itoa(port)
	row.Name, row.SupportsACP, row.Token = sandboxtest.LocalID("sb-desktop-"+strconv.Itoa(port)), true, "pw"
	f.fg.SeedSession(row.Name, net.JoinHostPort(host, strconv.Itoa(port)))
	if row.Status == "" {
		row.Status = "running"
	}
	if err := f.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	return row.ID
}

func (f *desktopFixture) do(method, path, user, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if user != "" {
		req.Header.Set("X-Test-User", user)
	}
	w := httptest.NewRecorder()
	f.r.ServeHTTP(w, req)
	return w
}

func TestListMCPPresets(t *testing.T) {
	f := newDesktopFixture(t)
	w := f.do(http.MethodGet, "/api/mcp-presets", "", "")
	var out struct {
		Presets []agentapi.MCPPreset `json:"presets"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Presets) != 4 {
		t.Fatalf("presets %d %s", w.Code, w.Body.String())
	}
}

func TestSandboxDesktopStatusAndControl(t *testing.T) {
	f := newDesktopFixture(t)
	id := utoa(f.sandbox(t, sandboxschema.Sandbox{}))

	w := f.do(http.MethodGet, "/api/sandboxes/"+id+"/desktop", "alice", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"mode":"desktop"`) {
		t.Fatalf("status %d %s", w.Code, w.Body.String())
	}
	w = f.do(http.MethodPut, "/api/sandboxes/"+id+"/desktop/control", "alice", `{"holder":"user","client":"tab1"}`)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"holder":"user"`) {
		t.Fatalf("control %d %s", w.Code, w.Body.String())
	}
	if len(f.control) != 1 || f.control[0]["client"] != "alice:tab1" || f.control[0]["holder"] != "user" {
		t.Fatalf("forwarded %+v", f.control)
	}

	f.fail = true
	if w := f.do(http.MethodGet, "/api/sandboxes/"+id+"/desktop", "alice", ""); w.Code != http.StatusBadGateway {
		t.Fatalf("bridge failure status %d", w.Code)
	}
	if w := f.do(http.MethodPut, "/api/sandboxes/"+id+"/desktop/control", "alice", `{"holder":"agent"}`); w.Code != http.StatusBadGateway {
		t.Fatalf("bridge failure control %d", w.Code)
	}
}

func TestSandboxDesktopRejects(t *testing.T) {
	f := newDesktopFixture(t)
	stopped := utoa(f.sandbox(t, sandboxschema.Sandbox{Status: "stopped"}))
	running := utoa(f.sandbox(t, sandboxschema.Sandbox{}))
	cases := []struct {
		method, path, body string
		code               int
	}{
		{http.MethodGet, "/api/sandboxes/bad/desktop", "", http.StatusBadRequest},
		{http.MethodGet, "/api/sandboxes/999/desktop", "", http.StatusNotFound},
		{http.MethodGet, "/api/sandboxes/" + stopped + "/desktop", "", http.StatusConflict},
		{http.MethodPut, "/api/sandboxes/" + running + "/desktop/control", `{`, http.StatusBadRequest},
		{http.MethodPut, "/api/sandboxes/" + running + "/desktop/control", `{"holder":"root"}`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		if w := f.do(tc.method, tc.path, "alice", tc.body); w.Code != tc.code {
			t.Fatalf("%s %s: %d %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
	if len(f.control) != 0 {
		t.Fatalf("rejected requests reached the sandbox: %+v", f.control)
	}

	nilSbx := &Handlers{}
	r := gin.New()
	r.GET("/d/:id", nilSbx.SandboxDesktopStatus)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/d/1", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil sbx %d", w.Code)
	}
}

func desktopViewerSession(username string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set("auth_session", &identityapi.Session{Username: username})
	}
}

func TestSandboxDesktopProjectOwnerOnly(t *testing.T) {
	f := newDesktopFixture(t)

	id := utoa(f.sandbox(t, sandboxschema.Sandbox{}))

	if w := f.do(http.MethodGet, "/api/sandboxes/"+id+"/desktop", "bob", ""); w.Code != http.StatusNotFound {
		t.Fatalf("other user status %d", w.Code)
	}
	if w := f.do(http.MethodPut, "/api/sandboxes/"+id+"/desktop/control", "bob", `{"holder":"user"}`); w.Code != http.StatusNotFound {
		t.Fatalf("other user control %d", w.Code)
	}
	if len(f.control) != 0 {
		t.Fatalf("non-owner reached the sandbox: %+v", f.control)
	}
	if w := f.do(http.MethodPut, "/api/sandboxes/"+id+"/desktop/control", "alice", `{"holder":"user"}`); w.Code != http.StatusOK {
		t.Fatalf("owner control %d %s", w.Code, w.Body.String())
	}
}

func TestDesktopClipboardWriterRequiresProjectOwner(t *testing.T) {
	f := newDesktopFixture(t)

	id := f.sandbox(t, sandboxschema.Sandbox{})
	row, err := f.h.Sbx.ConnectionRecord(t.Context(), id, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if opts := f.h.desktopClipboardOptions(t.Context(), row, "bob"); opts.setClipboard != nil || opts.clipboardState != nil {
		t.Fatal("non-owner received a VNC clipboard writer")
	}
	opts := f.h.desktopClipboardOptions(t.Context(), row, "alice")
	write := opts.setClipboard
	if write == nil {
		t.Fatal("owner did not receive a VNC clipboard writer")
	}
	state, err := write(t.Context(), "沙箱 🙂")
	if err != nil || state != (gateway.DesktopClipboardState{Generation: "x11", Revision: 8, Owned: true}) {
		t.Fatalf("clipboard write: %+v, %v", state, err)
	}
	select {
	case got := <-f.clipboard:
		if got != "沙箱 🙂" {
			t.Fatalf("unexpected clipboard text %q", got)
		}
	default:
		t.Fatal("owner's write did not reach the sandbox")
	}
	if err := f.db.Model(&sandboxschema.Sandbox{}).Where("id = ?", id).Update("project_owner", "bob").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := write(t.Context(), "expired ownership"); err == nil || len(f.clipboard) != 0 {
		t.Fatalf("writer must reject after the project owner changes, got %v", err)
	}
	if _, err := opts.clipboardState(t.Context(), gateway.DesktopClipboardState{}); err == nil {
		t.Fatal("clipboard state must reject after the project owner changes")
	}
	if f.h.desktopClipboardOptions(t.Context(), &sandboxapi.ConnectionRecord{}, "alice").setClipboard != nil {
		t.Fatal("Sandbox without an owner received a clipboard writer")
	}
}
