package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func m4DesktopBridge(t *testing.T, statusResponse string) string {
	t.Helper()
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !plugintest.Selected("desktop-browser") {
			t.Errorf("unexpected bridge request without desktop-browser: %s %s", r.Method, r.URL.Path)
		}
		switch r.URL.Path {
		case "/api/login":
			http.SetCookie(w, &http.Cookie{Name: "agentchat_session", Value: "m4-fixture", Path: "/"})
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/api/desktop/status":
			if statusResponse == "" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(statusResponse))
		case "/api/desktop/control":
			var update map[string]string
			if err := json.NewDecoder(r.Body).Decode(&update); err != nil || update["holder"] != "user" || !strings.HasSuffix(update["client"], ":tab1") {
				http.Error(w, "control input", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"mode":"desktop","holder":"user","apps":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(bridge.Close)
	return bridge.Listener.Addr().String()
}

func seedM4Desktop(t *testing.T, hn *harness, id uint, state sandboxstate.SandboxStatus, address string) {
	t.Helper()
	hn.fg.SeedSession("m4-desktop-"+strconv.FormatUint(uint64(id), 10), address)
	seedM4HTTPRows(t, hn, &sandboxschema.Sandbox{
		ID: id, ProjectID: "desktop-" + strconv.Itoa(int(id)), ProjectOwner: "admin", Name: sandboxtest.LocalID("m4-desktop-" + strconv.FormatUint(uint64(id), 10)), SupportsACP: true,
		Status: state, Token: "m4-desktop-fixture-password",
	})
}

func TestM4SandboxDesktopHTTPContract(t *testing.T) {
	hn := newHarness(t)
	c := newM4HTTPContract(t, hn)
	bridge := m4DesktopBridge(t, `{"mode":"desktop","shellReady":true,"agentActive":true,"holder":"agent","apps":null}`)
	seedM4Desktop(t, hn, 511, sandboxstate.SandboxStatusRunning, bridge)
	seedM4Desktop(t, hn, 512, sandboxstate.SandboxStatusRunning, m4DesktopBridge(t, ""))
	seedM4Desktop(t, hn, 513, sandboxstate.SandboxStatusStopped, bridge)
	seedM4Desktop(t, hn, 514, sandboxstate.SandboxStatusRunning, m4DesktopBridge(t, `{`))
	selected := plugintest.Selected("desktop-browser")
	for _, tc := range []struct {
		name, method, path string
		body               any
		status             int
	}{
		{"status", http.MethodGet, "/api/sandboxes/511/desktop", nil, http.StatusOK},
		{"control", http.MethodPut, "/api/sandboxes/511/desktop/control", map[string]any{"holder": " user ", "client": " tab1 "}, http.StatusOK},
		{"missing_status_endpoint", http.MethodGet, "/api/sandboxes/512/desktop", nil, http.StatusBadGateway},
		{"not_running", http.MethodGet, "/api/sandboxes/513/desktop", nil, http.StatusConflict},
		{"bridge_failure", http.MethodGet, "/api/sandboxes/514/desktop", nil, http.StatusBadGateway},
		{"invalid_id", http.MethodPut, "/api/sandboxes/missing/desktop/control", map[string]any{"holder": "other"}, http.StatusBadRequest},
	} {
		if selected {
			c.request(tc.name, tc.method, tc.path, tc.body, tc.status)
		} else {
			assertDesktopRouteAbsent(t, hn.do(tc.method, tc.path, tc.body), tc.path)
		}
	}
	if selected {
		c.assertGolden("sandbox_m4_desktop_contract.json")
	}
}
