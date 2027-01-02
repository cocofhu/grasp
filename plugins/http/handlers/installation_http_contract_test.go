package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	"github.com/cocofhu/grasp/plugins/identity/installation"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
)

func TestM4InstallationSettingsHTTPContract(t *testing.T) {
	hn := newHarness(t)
	contract := newM4HTTPContract(t, hn)
	const path = "/api/settings"
	hn.h.Settings = installation.NewSettingsService(hn.db, config.Config{
		IdleTTLMinutes: 60, MaxSandboxes: 15, MemoryMB: 8192, ChatIdleTimeoutSeconds: 1201,
	})
	anonymous := httptest.NewRecorder()
	hn.r.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, path, nil))
	contract.record("anonymous", anonymous, http.StatusUnauthorized)
	contract.request("defaults", http.MethodGet, path, nil, http.StatusOK)
	contract.request("unknown_field", http.MethodPut, path, map[string]any{"unknown": 1}, http.StatusBadRequest)
	contract.request("brand_requires_admin", http.MethodPut, path, map[string]any{"brand_product_name": "Denied"}, http.StatusForbidden)

	for name, body := range map[string]string{
		"trailing_json": `{"brand_product_name":"Foo"} {}`,
		"body_limit":    `{"brand_home_subtitle":"` + strings.Repeat("a", 16<<10) + `"}`,
	} {
		req := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
		w := httptest.NewRecorder()
		hn.r.ServeHTTP(w, req)
		contract.record(name, w, http.StatusBadRequest)
	}
	enableAdmin(t, hn.db)
	contract.request("overlong_brand", http.MethodPut, path, map[string]any{"brand_product_name": strings.Repeat("a", 41)}, http.StatusBadRequest)
	contract.request("read_only_rejects_whole_patch", http.MethodPut, path, map[string]any{"max_sandboxes": 13, "brand_product_name": "Rejected"}, http.StatusBadRequest)
	contract.request("before_brand", http.MethodGet, path, nil, http.StatusOK)
	if err := hn.db.Exec(`CREATE TRIGGER reject_subtitle BEFORE INSERT ON settings
		WHEN NEW.key = 'brand_home_subtitle' BEGIN SELECT RAISE(ABORT, 'fixture write failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	contract.request("failed_final_write_rolls_back", http.MethodPut, path, map[string]any{"brand_product_name": "Rolled back", "brand_home_subtitle": "Fail"}, http.StatusInternalServerError)
	contract.request("after_rollback", http.MethodGet, path, nil, http.StatusOK)
	if err := hn.db.Exec("DROP TRIGGER reject_subtitle").Error; err != nil {
		t.Fatal(err)
	}
	contract.request("save_brand", http.MethodPut, path, map[string]any{
		"brand_product_name": " Acme ", "brand_home_subtitle": " Studio ",
	}, http.StatusOK)
	contract.request("clear_product_name", http.MethodPut, path, map[string]any{"brand_product_name": "   "}, http.StatusOK)
	var persisted int64
	keys := []string{"max_sandboxes", "agent_idle_timeout_minutes", "sandbox_memory_mb", "sandbox_idle_ttl_minutes"}
	if err := hn.db.Model(&installationschema.Setting{}).Where(map[string]any{"key": keys}).Count(&persisted).Error; err != nil || persisted != 0 {
		t.Fatalf("runtime setting written to DB: rows=%d err=%v", persisted, err)
	}
	contract.assertGolden("settings_m4_contract.json")
}
