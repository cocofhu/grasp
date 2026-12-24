package handlers_test

import (
	"net/http"
	"testing"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestM4SandboxStopAndCleanupContract(t *testing.T) {
	hn := newHarness(t)
	c := newM4HTTPContract(t, hn)
	c.request("cleanup_empty", http.MethodPost, "/api/sandboxes/cleanup", nil, http.StatusOK)
	seedM4HTTPRows(t, hn, &sandboxschema.Sandbox{
		ID: 302, ProjectID: "project-302", ProjectOwner: "admin", Name: sandboxtest.LocalID("m4-already-stopped"),
		Status: sandboxstate.SandboxStatusStopped,
	})
	c.request("stop_already_stopped", http.MethodPost, "/api/sandboxes/302/stop", nil, http.StatusOK)
	c.assertGolden("sandbox_m4_stop_cleanup_contract.json")
}
