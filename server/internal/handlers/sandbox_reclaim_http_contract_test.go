package handlers_test

import (
	"net/http"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

func TestM4SandboxStopAndCleanupContract(t *testing.T) {
	hn := newHarness(t)
	c := newM4HTTPContract(t, hn)
	c.request("cleanup_empty", http.MethodPost, "/api/sandboxes/cleanup", nil, http.StatusOK)
	seedM4HTTPRows(t, hn, &models.Sandbox{
		ID: 302, ProjectID: new("project-302"), ProjectOwner: "admin", Name: "m4-already-stopped", Purpose: models.SandboxPurposeSolo,
		Status: models.SandboxStatusStopped,
	})
	c.request("stop_already_stopped", http.MethodPost, "/api/sandboxes/302/stop", nil, http.StatusOK)
	c.assertGolden("sandbox_m4_stop_cleanup_contract.json")
}
