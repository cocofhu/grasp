package handlers_test

import (
	"net/http"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

func TestM4SandboxDestroyContract(t *testing.T) {
	hn := newHarness(t)
	c := newM4HTTPContract(t, hn)
	seedM4HTTPRows(t, hn, &models.Sandbox{
		ID: 301, Name: "m4-destroyed", Purpose: models.SandboxPurposeSolo,
		Status: models.SandboxStatusStopped,
	})
	const path = "/api/sandboxes/301"
	c.request("destroy_success", http.MethodDelete, path, nil, http.StatusOK)
	c.request("get_after_destroy", http.MethodGet, path, nil, http.StatusNotFound)
	c.request("destroy_again", http.MethodDelete, path, nil, http.StatusConflict)
	c.assertGolden("sandbox_m4_destroy_contract.json")
}
