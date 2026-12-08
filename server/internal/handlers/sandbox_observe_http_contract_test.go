package handlers_test

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

func TestM4RunNodeSandboxHTTPContract(t *testing.T) {
	hn := newHarness(t)
	c := newM4HTTPContract(t, hn)
	fixed := time.Date(2026, time.November, 2, 11, 0, 0, 0, time.UTC)
	seedM4HTTPRows(t, hn,
		&models.Sandbox{ID: 501, Name: "m4-node-creating", RunID: "m4-observe", NodeID: "creating", Profile: "agent",
			Purpose: models.SandboxPurposeRun, Status: models.SandboxStatusCreating, CreatedAt: fixed, UpdatedAt: fixed},
		&models.Sandbox{ID: 502, Name: "m4-node-live", RunID: "m4-observe", NodeID: "live", Profile: "agent",
			Purpose: models.SandboxPurposeRun, Status: models.SandboxStatusRunning, CreatedAt: fixed, UpdatedAt: fixed,
			Token: "m4-node-fixture-password"},
		&models.Sandbox{ID: 503, Name: "m4-node-shared", RunID: "m4-shared", NodeID: "source", Profile: "agent", Shared: true,
			Purpose: models.SandboxPurposeRun, Status: models.SandboxStatusStopped, CreatedAt: fixed, UpdatedAt: fixed},
		&models.SandboxLog{Name: "m4-node-shared", RunID: "m4-shared", NodeID: "source", Profile: "agent",
			Content: "shared archive\n", UpdatedAt: fixed},
	)
	hn.fg.SetStatus("m4-node-live", string(models.SandboxObservationRunning))
	hn.fg.SetLogs("m4-node-live", "live line\n")
	c.request("absent", http.MethodGet, "/api/runs/m4-observe/nodes/missing/sandbox", nil, http.StatusOK)
	c.request("creating", http.MethodGet, "/api/runs/m4-observe/nodes/creating/sandbox", nil, http.StatusOK)
	c.request("running", http.MethodGet, "/api/runs/m4-observe/nodes/live/sandbox", nil, http.StatusOK)
	c.request("shared_stopped", http.MethodGet, "/api/runs/m4-shared/nodes/other/sandbox", nil, http.StatusOK)
	c.request("log_absent", http.MethodGet, "/api/runs/m4-observe/nodes/missing/sandbox-log", nil, http.StatusOK)
	c.request("log_live", http.MethodGet, "/api/runs/m4-observe/nodes/live/sandbox-log", nil, http.StatusOK)
	c.request("log_shared_archive", http.MethodGet, "/api/runs/m4-shared/nodes/other/sandbox-log", nil, http.StatusOK)
	hn.fg.FailLogs = true
	c.request("log_live_read_error", http.MethodGet, "/api/runs/m4-observe/nodes/live/sandbox-log", nil, http.StatusOK)
	c.assertGolden("sandbox_m4_run_node_contract.json")
}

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
	seedM4HTTPRows(t, hn, &models.Sandbox{
		ID: id, Name: "m4-desktop-" + strconv.FormatUint(uint64(id), 10), Host: host, ACPPort: acpPort,
		Purpose: models.SandboxPurposeRun, Status: state, Token: "m4-desktop-fixture-password",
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
	c.request("browser_fallback", http.MethodGet, "/api/sandboxes/512/desktop", nil, http.StatusOK)
	c.request("not_running", http.MethodGet, "/api/sandboxes/513/desktop", nil, http.StatusConflict)
	c.request("bridge_failure", http.MethodGet, "/api/sandboxes/514/desktop", nil, http.StatusBadGateway)
	c.request("invalid_holder_precedes_lookup", http.MethodPut, "/api/sandboxes/missing/desktop/control", map[string]any{"holder": "other"}, http.StatusBadRequest)
	c.assertGolden("sandbox_m4_desktop_contract.json")
}
