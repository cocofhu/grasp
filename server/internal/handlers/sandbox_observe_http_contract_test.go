package handlers_test

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/gateway/sandboxtest"
	"github.com/cocofhu/grasp/internal/models"
	sandboxschema "github.com/cocofhu/grasp/internal/sandbox/schema"
)

func m4DesktopBridge(t *testing.T, statusResponse string) string {
	t.Helper()
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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

func seedM4Desktop(t *testing.T, hn *harness, id uint, state models.SandboxStatus, address string) {
	t.Helper()
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	acpPort, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	hn.fg.SeedSession("m4-desktop-"+strconv.FormatUint(uint64(id), 10), address)
	seedM4HTTPRows(t, hn, &sandboxschema.Sandbox{
		ID: id, ProjectID: new("desktop-" + strconv.Itoa(int(id))), ProjectOwner: "admin", Name: sandboxtest.LocalID("m4-desktop-" + strconv.FormatUint(uint64(id), 10)), Host: host, ACPPort: acpPort,
		Status: state, Token: "m4-desktop-fixture-password",
	})
}

func TestM4SandboxDesktopHTTPContract(t *testing.T) {
	hn := newHarness(t)
	c := newM4HTTPContract(t, hn)
	bridge := m4DesktopBridge(t, `{"mode":"desktop","shellReady":true,"agentActive":true,"holder":"agent","apps":null}`)
	seedM4Desktop(t, hn, 511, models.SandboxStatusRunning, bridge)
	seedM4Desktop(t, hn, 512, models.SandboxStatusRunning, m4DesktopBridge(t, ""))
	seedM4Desktop(t, hn, 513, models.SandboxStatusStopped, bridge)
	seedM4Desktop(t, hn, 514, models.SandboxStatusRunning, m4DesktopBridge(t, `{`))
	c.request("status", http.MethodGet, "/api/sandboxes/511/desktop", nil, http.StatusOK)
	c.request("control", http.MethodPut, "/api/sandboxes/511/desktop/control", map[string]any{"holder": " user ", "client": " tab1 "}, http.StatusOK)
	c.request("missing_status_endpoint", http.MethodGet, "/api/sandboxes/512/desktop", nil, http.StatusBadGateway)
	c.request("not_running", http.MethodGet, "/api/sandboxes/513/desktop", nil, http.StatusConflict)
	c.request("bridge_failure", http.MethodGet, "/api/sandboxes/514/desktop", nil, http.StatusBadGateway)
	c.request("invalid_id", http.MethodPut, "/api/sandboxes/missing/desktop/control", map[string]any{"holder": "other"}, http.StatusBadRequest)
	c.assertGolden("sandbox_m4_desktop_contract.json")
}
