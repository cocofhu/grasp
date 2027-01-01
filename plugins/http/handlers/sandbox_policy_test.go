package handlers_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/cocofhu/grasp/plugins/identity/installation"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestCapacityEndpointCountsAllProjectsAndUncertainCleanup(t *testing.T) {
	h := newHarness(t)
	for _, status := range []sandboxstate.SandboxStatus{"creating", "running", "saving", "error", "stopped"} {
		row := sandboxschema.Sandbox{Name: string(status), Status: status, ProjectID: string(status), ProjectOwner: "admin"}
		if err := h.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	w := h.do(http.MethodGet, "/api/sandboxes/capacity", nil)
	var result sandboxapi.Capacity
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || result.Used != 4 || result.Limit != 2 {
		t.Fatalf("unexpected shared capacity: %d %s", w.Code, w.Body)
	}
	if err := h.db.Migrator().DropTable(&sandboxschema.Sandbox{}); err != nil {
		t.Fatal(err)
	}
	if w := h.do(http.MethodGet, "/api/sandboxes/capacity", nil); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed inventory reported success: %d %s", w.Code, w.Body)
	}
	w = h.do(http.MethodPost, "/api/sandboxes/cleanup", nil)
	var failure struct {
		Code string `json:"code"`
	}
	if w.Code != http.StatusServiceUnavailable || json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Code != "sandbox_service_unavailable" {
		t.Fatalf("cleanup should report inventory failure: %d %s", w.Code, w.Body)
	}
}

func TestSettingsRejectsRetiredPolicyKeysAtomically(t *testing.T) {
	h := newHarness(t)
	h.h.Settings = installation.NewSettingsService(h.db, config.Config{MaxSandboxes: 2})
	enableAdmin(t, h.db)
	for _, key := range []string{installationapi.KeyMaxSandboxes, installationapi.KeySandboxIdleTTLMin, installationapi.KeyAgentIdleMin, installationapi.KeySandboxMemoryMB} {
		w := h.do(http.MethodPut, "/api/settings", map[string]any{key: 20, installationapi.KeyBrandProductName: "Unexpected"})
		if w.Code != http.StatusBadRequest {
			t.Fatalf("read-only %s accepted: %d", key, w.Code)
		}
		settings, err := h.h.Settings.Read()
		if err != nil || settings.Brand.ProductName != "" || h.sandboxService().MaxSandboxes() != 2 {
			t.Fatalf("invalid mixed patch partially applied: %+v %v", settings, err)
		}
	}
}
