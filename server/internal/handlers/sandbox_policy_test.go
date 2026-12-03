package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox"
	"github.com/cocofhu/grasp/internal/services"
)

func TestSettingsMemoryFollowsCreateGateway(t *testing.T) {
	h := newHarness(t)
	h.h.Settings = services.NewSettingsService(h.db, h.h.Eng, h.h.Sbx)
	t.Setenv("GRASP_SANDBOX_MEMORY_MB", "")
	prev := sandbox.DefaultMemoryMB()
	t.Cleanup(func() { sandbox.SetDefaultMemoryMB(prev) })

	memoryItem := func(w *httptest.ResponseRecorder) services.SettingItem {
		t.Helper()
		var body struct{ Items []services.SettingItem }
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK {
			t.Fatalf("settings response: %d %s", w.Code, w.Body)
		}
		for _, item := range body.Items {
			if item.Key == services.KeySandboxMemoryMB {
				return item
			}
		}
		t.Fatal("missing memory setting")
		return services.SettingItem{}
	}
	put := func(patch map[string]int) *httptest.ResponseRecorder {
		return h.do(http.MethodPut, "/api/settings", patch)
	}
	for _, driver := range []string{"docker", "kubernetes"} {
		h.fg.Driver = driver
		if item := memoryItem(put(map[string]int{services.KeySandboxMemoryMB: 4096})); item.Value != 4096 || item.Locked || item.LockReason != "" {
			t.Fatalf("%s memory: %+v", driver, item)
		}
	}
	for _, tc := range []struct {
		driver string
		reason sandbox.MemoryMode
		status int
	}{{"e2b", sandbox.MemoryTemplate, http.StatusBadRequest}, {"unknown", sandbox.MemoryUnavailable, http.StatusServiceUnavailable}} {
		h.fg.Driver = tc.driver
		for _, response := range []*httptest.ResponseRecorder{
			h.do(http.MethodGet, "/api/settings", nil),
			put(map[string]int{services.KeyMaxSandboxes: 4}),
		} {
			if item := memoryItem(response); !item.Locked || item.LockReason != tc.reason {
				t.Fatalf("%s memory: %+v", tc.driver, item)
			}
		}
		if w := put(map[string]int{services.KeySandboxMemoryMB: 8192, services.KeyMaxSandboxes: 9}); w.Code != tc.status || h.h.Sbx.MaxSandboxes() != 4 {
			t.Fatalf("%s mixed write: %d %s", tc.driver, w.Code, w.Body)
		}
	}
	h.fg.Driver = "docker"
	if item := memoryItem(h.do(http.MethodGet, "/api/settings", nil)); item.Locked || item.Value != 4096 {
		t.Fatalf("configured limit after switching back to Docker: %+v", item)
	}
}

func TestCapacityEndpointCountsAllPurposesAndUncertainCleanup(t *testing.T) {
	h := newHarness(t)
	for i, status := range []string{"creating", "running", "saving", "error", "stopped"} {
		row := models.Sandbox{Name: status, Status: status, Purpose: []string{"test", "solo", "run", "test", "solo"}[i]}
		if err := h.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	w := h.do(http.MethodGet, "/api/sandboxes/capacity", nil)
	var result services.SandboxCapacity
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || result.Used != 4 || result.Limit != 2 {
		t.Fatalf("unexpected shared capacity: %d %s", w.Code, w.Body)
	}
	if err := h.db.Migrator().DropTable(&models.Sandbox{}); err != nil {
		t.Fatal(err)
	}
	if w := h.do(http.MethodGet, "/api/sandboxes/capacity", nil); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed inventory reported success: %d %s", w.Code, w.Body)
	}
}

func TestSettingsRejectsRetiredPolicyKeysAtomically(t *testing.T) {
	h := newHarness(t)
	h.h.Settings = services.NewSettingsService(h.db, h.h.Eng, h.h.Sbx)
	for _, key := range []string{"max_test_sandboxes", "max_solo_sandboxes", "run_sandbox_ttl_minutes", "run_sandbox_max_retention_hours", "test_sandbox_ttl_minutes"} {
		w := h.do(http.MethodPut, "/api/settings", map[string]int{key: 20, services.KeyMaxSandboxes: 30})
		if w.Code != http.StatusBadRequest {
			t.Fatalf("retired %s accepted: %d", key, w.Code)
		}
		if h.h.Sbx.MaxSandboxes() != 2 {
			t.Fatal("invalid mixed patch partially applied")
		}
	}
	w := h.do(http.MethodPut, "/api/settings", map[string]int{services.KeySandboxIdleTTLMin: 90, services.KeyMaxSandboxes: 30})
	if w.Code != http.StatusOK || h.h.Sbx.MaxSandboxes() != 30 {
		t.Fatalf("unified policy rejected: %d %s", w.Code, w.Body)
	}
}
