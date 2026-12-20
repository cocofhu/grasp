package handlers_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/gateway/sandboxtest"
	"github.com/cocofhu/grasp/internal/models"
	sandboxschema "github.com/cocofhu/grasp/internal/sandbox/schema"
)

func TestM4SandboxPasswordHTTPContract(t *testing.T) {
	h := newHarness(t)
	c := newM4HTTPContract(t, h)
	stamp := time.Date(2025, time.January, 2, 11, 0, 0, 0, time.UTC)
	seedM4HTTPRows(t, h, &sandboxschema.Sandbox{
		ID: 111, ProjectID: new("project-111"), ProjectOwner: "admin", Name: sandboxtest.LocalID("m4-password"), Profile: "fixture-agent",
		Status: models.SandboxStatusStopped,
		Host:   "private-host.example.test", ACPPort: 5170, CodeServerPort: 5171,
		Token: "fixture-value", CreatedAt: stamp, UpdatedAt: stamp,
	})
	c.request("list_password", http.MethodGet, "/api/sandboxes", nil, http.StatusOK)
	c.request("detail_password", http.MethodGet, "/api/sandboxes/111", nil, http.StatusOK)
	c.assertGolden("sandbox_m4_password_contract.json")
}
