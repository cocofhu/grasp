package handlers_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

func TestM4SandboxHTTPContract(t *testing.T) {
	hn := newHarness(t)
	c := newM4HTTPContract(t, hn)
	const sandboxes = "/api/sandboxes"
	c.request("list_empty", http.MethodGet, sandboxes, nil, http.StatusOK)
	stamp := time.Date(2025, time.January, 2, 11, 0, 0, 0, time.UTC)
	seedM4HTTPRows(t, hn,
		&models.Sandbox{ID: 101, Name: "m4-live", Profile: "fixture-agent", Purpose: models.SandboxPurposeRun, Status: models.SandboxStatusRunning,
			RunID: "run-live", NodeID: "step", WorkflowID: "fixture-workflow", WorkflowName: "Fixture workflow",
			ACPPort: 4170, CodeServerPort: 4171, CreatedAt: stamp, UpdatedAt: stamp, LastActiveAt: &stamp},
		&models.Sandbox{ID: 102, Name: "m4-archived", Profile: "fixture-agent", Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusStopped,
			ThreadID: "solo-archived", CreatedAt: stamp.Add(time.Hour), UpdatedAt: stamp.Add(time.Hour)},
		&models.SandboxLog{Name: "m4-archived", Content: "archived line\n", CreatedAt: stamp, UpdatedAt: stamp},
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
	c.request("log_missing", http.MethodGet, sandboxes+"/999/log", nil, http.StatusOK)
	c.request("stop_missing", http.MethodPost, sandboxes+"/999/stop", nil, http.StatusConflict)
	c.request("destroy_missing", http.MethodDelete, sandboxes+"/999", nil, http.StatusConflict)
	c.assertGolden("sandbox_m4_http_contract.json")
}
