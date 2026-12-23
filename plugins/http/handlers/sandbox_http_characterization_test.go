package handlers_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestM4SandboxHTTPContract(t *testing.T) {
	hn := newHarness(t)
	c := newM4HTTPContract(t, hn)
	const sandboxes = "/api/sandboxes"
	c.request("list_empty", http.MethodGet, sandboxes, nil, http.StatusOK)
	stamp := time.Date(2025, time.January, 2, 11, 0, 0, 0, time.UTC)
	seedM4HTTPRows(t, hn,
		&sandboxschema.Sandbox{ID: 101, ProjectID: "project-101", ProjectOwner: "admin", Name: sandboxtest.LocalID("m4-live"), Status: sandboxstate.SandboxStatusRunning,
			SupportsACP: true, SupportsIDE: true, CreatedAt: stamp, UpdatedAt: stamp, LastActiveAt: &stamp},
		&sandboxschema.Sandbox{ID: 102, ProjectID: "project-102", ProjectOwner: "admin", Name: sandboxtest.LocalID("m4-archived"), Status: sandboxstate.SandboxStatusStopped,
			CreatedAt: stamp.Add(time.Hour), UpdatedAt: stamp.Add(time.Hour)},
		&sandboxschema.SandboxLog{Name: sandboxtest.LocalID("m4-archived"), Content: "archived line\n", CreatedAt: stamp, UpdatedAt: stamp},
	)
	hn.fg.Seed("m4-live")
	hn.fg.SetEndpoints("m4-live", map[string]string{
		"session": "127.0.0.1:4170", "ide": "127.0.0.1:4171", "ssh": "127.0.0.1:4172",
		"cdp": "127.0.0.1:9222", "novnc": "127.0.0.1:6080",
	})
	hn.fg.SetLogs("m4-live", "live line\n")
	c.request("list_observed_and_stopped", http.MethodGet, sandboxes, nil, http.StatusOK)
	c.request("capacity", http.MethodGet, sandboxes+"/capacity", nil, http.StatusOK)
	c.request("get_live", http.MethodGet, sandboxes+"/101", nil, http.StatusOK)
	c.request("get_stopped", http.MethodGet, sandboxes+"/102", nil, http.StatusOK)
	c.request("get_bad_id", http.MethodGet, sandboxes+"/invalid", nil, http.StatusBadRequest)
	c.request("get_missing", http.MethodGet, sandboxes+"/999", nil, http.StatusNotFound)
	c.request("log_live", http.MethodGet, sandboxes+"/101/log", nil, http.StatusOK)
	c.request("log_archived", http.MethodGet, sandboxes+"/102/log", nil, http.StatusOK)
	c.request("log_missing", http.MethodGet, sandboxes+"/999/log", nil, http.StatusNotFound)
	c.request("stop_missing", http.MethodPost, sandboxes+"/999/stop", nil, http.StatusNotFound)
	c.assertGolden("sandbox_m4_http_contract.json")
}

func TestSandboxLogDistinguishesEmptyAndUnavailable(t *testing.T) {
	hn := newHarness(t)
	name := sandboxtest.LocalID("no-archive")
	seedM4HTTPRows(t, hn, &sandboxschema.Sandbox{ID: 103, Name: name, ProjectID: "log-test", ProjectOwner: "admin", Status: sandboxstate.SandboxStatusStopped})
	fetch := func(status int) map[string]any {
		t.Helper()
		w := hn.do(http.MethodGet, "/api/sandboxes/103/log", nil)
		var got map[string]any
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &got) != nil {
			t.Fatalf("log status %d: %s", w.Code, w.Body)
		}
		return got
	}
	if empty := fetch(http.StatusOK); empty["found"] != false || empty["code"] != nil {
		t.Fatalf("missing archive = %v", empty)
	}
	checkFailure := func() {
		t.Helper()
		got := fetch(http.StatusBadGateway)
		if got["code"] != "sandbox_log_unavailable" || got["message"] != "sandbox log read failed" ||
			got["id"] != "Sandbox.SandboxLogUnavailable" || got["kind"] != "Unavailable" || len(got) != 4 {
			t.Fatalf("log failure = %v", got)
		}
	}
	hn.fg.FailStatus = true
	checkFailure()
	hn.fg.FailStatus = false
	if err := hn.db.Migrator().DropTable(&sandboxschema.SandboxLog{}); err != nil {
		t.Fatal(err)
	}
	checkFailure()
	hn.fg.Seed(name)
	hn.fg.FailLogs = true
	checkFailure()
}
