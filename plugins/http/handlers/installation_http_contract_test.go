package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	"github.com/cocofhu/grasp/plugins/identity/installation"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
)

func TestM4InstallationSettingsHTTPContract(t *testing.T) {
	hn := newHarness(t)
	contract := newM4HTTPContract(t, hn)
	const path = "/api/settings"
	for _, key := range []string{"GRASP_SANDBOX_MEMORY_MB", "GRASP_CHAT_IDLE_SEC"} {
		t.Setenv(key, "")
	}
	memoryLimit, idleTimeout := gateway.DefaultMemoryMB(), gateway.AgentIdleTimeout()
	t.Cleanup(func() {
		gateway.SetDefaultMemoryMB(memoryLimit)
		gateway.SetAgentIdleTimeout(idleTimeout)
	})
	cfg := &config.Config{
		Sandbox: config.SandboxConfig{IdleTTLMinutes: 60, MaxSandboxes: 15, MemoryMB: 8192, ChatIdleTimeoutSeconds: 1201},
	}
	hn.h.Settings = installation.NewSettingsService(hn.db, hn.sandboxService(), func() *config.Config { return cfg })
	anonymous := httptest.NewRecorder()
	hn.r.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, path, nil))
	contract.record("anonymous", anonymous, http.StatusUnauthorized)
	contract.request("defaults", http.MethodGet, path, nil, http.StatusOK)
	contract.request("unknown_field", http.MethodPut, path, map[string]any{"unknown": 1}, http.StatusBadRequest)
	contract.request("brand_requires_admin", http.MethodPut, path, map[string]any{"max_sandboxes": 4, "brand_product_name": "Denied"}, http.StatusForbidden)
	contract.request("null_brand_allows_scheduling", http.MethodPut, path, map[string]any{"max_sandboxes": 5, "brand_product_name": nil}, http.StatusOK)
	contract.request("memory_below_floor", http.MethodPut, path, map[string]any{"sandbox_memory_mb": 512}, http.StatusBadRequest)
	contract.request("idle_above_max", http.MethodPut, path, map[string]any{"agent_idle_timeout_minutes": 121}, http.StatusBadRequest)
	contract.request("sandbox_count_below_min", http.MethodPut, path, map[string]any{"max_sandboxes": 0}, http.StatusBadRequest)

	for name, body := range map[string]string{
		"trailing_json": `{"max_sandboxes":7} {}`,
		"body_limit":    `{"max_sandboxes":7,"brand_home_subtitle":"` + strings.Repeat("a", 16<<10) + `"}`,
	} {
		req := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
		w := httptest.NewRecorder()
		hn.r.ServeHTTP(w, req)
		contract.record(name, w, http.StatusBadRequest)
	}
	enableAdmin(t, hn.db)
	contract.request("overlong_brand_does_not_apply_scheduling", http.MethodPut, path, map[string]any{"max_sandboxes": 13, "brand_product_name": strings.Repeat("a", 41)}, http.StatusBadRequest)
	contract.request("before_brand", http.MethodGet, path, nil, http.StatusOK)
	if err := hn.db.Exec(`CREATE TRIGGER reject_subtitle BEFORE INSERT ON settings
		WHEN NEW.key = 'brand_home_subtitle' BEGIN SELECT RAISE(ABORT, 'fixture write failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	contract.request("failed_final_write_rolls_back", http.MethodPut, path, map[string]any{"max_sandboxes": 13, "brand_product_name": "Rolled back", "brand_home_subtitle": "Fail"}, http.StatusBadRequest)
	contract.request("after_rollback", http.MethodGet, path, nil, http.StatusOK)
	if err := hn.db.Exec("DROP TRIGGER reject_subtitle").Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRASP_CHAT_IDLE_SEC", "1201")
	contract.request("persist_and_ignore_locked", http.MethodPut, path, map[string]any{
		"max_sandboxes": 8, "agent_idle_timeout_minutes": 5, "sandbox_memory_mb": 0,
		"brand_product_name": " Acme ", "brand_home_subtitle": " Studio ",
	}, http.StatusOK)
	if idle := gateway.AgentIdleTimeout(); idle != 1201*time.Second || gateway.DefaultMemoryMB() != 0 {
		t.Fatalf("runtime defaults after settings update: idle=%s memory=%d", idle, gateway.DefaultMemoryMB())
	}
	var lockedRows int64
	if err := hn.db.Model(&installationschema.Setting{}).Where(map[string]any{"key": "agent_idle_timeout_minutes"}).Count(&lockedRows).Error; err != nil || lockedRows != 0 {
		t.Fatalf("env-locked value written: rows=%d err=%v", lockedRows, err)
	}
	t.Setenv("GRASP_CHAT_IDLE_SEC", "")
	contract.request("empty_brand_and_db_idle", http.MethodPut, path, map[string]any{"brand_product_name": "   ", "agent_idle_timeout_minutes": 25}, http.StatusOK)
	if idle := gateway.AgentIdleTimeout(); idle != 25*time.Minute {
		t.Fatalf("runtime DB idle timeout = %s", idle)
	}
	if err := hn.db.Model(&installationschema.Setting{}).Where(map[string]any{"key": "agent_idle_timeout_minutes"}).Update("value", "invalid db value").Error; err != nil {
		t.Fatal(err)
	}
	contract.request("invalid_db_value_falls_back", http.MethodGet, path, nil, http.StatusOK)
	contract.assertGolden("settings_m4_contract.json")
}
